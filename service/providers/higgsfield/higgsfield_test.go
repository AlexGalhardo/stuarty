package higgsfield_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/higgsfield"
	"github.com/AlexGalhardo/stuarty/service/providers/providertest"
)

// The answers below are written by hand from the documentation of the Higgsfield API (SDD-016 section 2.5, read
// on 2026-11-28): no key and no call to the real service was available, so nothing here was recorded from it.

const (
	secret = "hfkeyid:hf-SECRET-0123456789"
	rid    = "9b3c1f0e-1111-4222-8333-444455556666"
)

var (
	auth   = map[string]string{"Authorization": "Key " + secret}
	mp4    = append([]byte("\x00\x00\x00\x18ftypisom"), bytes.Repeat([]byte{1}, 64)...)
	png    = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 64)...)
	status = "/requests/" + rid + "/status"
)

func run(
	t *testing.T,
	fn func(ctx context.Context, c connections.Credential, a *higgsfield.Adapter),
	xs ...providertest.Exchange,
) *providertest.Recorder {
	t.Helper()

	rec := providertest.Serve(t, "testdata", xs...)
	a := &higgsfield.Adapter{Interval: 1}

	connectionstest.New(t, higgsfield.ID, rec.Endpoint(""), secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			fn(ctx, c, a)
		})

	return rec
}

func queued() string {
	return `{"status":"queued","request_id":"` + rid + `","status_url":"{{ENDPOINT}}/requests/` + rid + `/status","cancel_url":"{{ENDPOINT}}/requests/` + rid + `/cancel"}`
}

func TestModelsAreTheDocumentedOnesAndMakeNoRequest(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *higgsfield.Adapter) {
		ms, err := a.Models(ctx, c)
		if err != nil || len(ms) != 2 {
			t.Fatalf("models = %v, %v", ms, err)
		}
	})

	if len(rec.Requests) != 0 {
		t.Fatalf("Models made %d requests", len(rec.Requests))
	}
}

func TestVideoSubmitPollFetchAndCancel(t *testing.T) {
	req := provider.VideoRequest{Model: higgsfield.VideoModel, Prompt: "a boat", Seconds: 5, Aspect: "16:9"}

	rec := run(
		t,
		func(ctx context.Context, c connections.Credential, a *higgsfield.Adapter) {
			id, err := a.Submit(ctx, c, req, nil)
			if err != nil || id != rid {
				t.Fatalf("submit = %q, %v", id, err)
			}

			for _, want := range []string{providers.VideoPending, providers.VideoPending, providers.VideoDone} {
				st, perr := a.Poll(ctx, c, id)
				if perr != nil || st.State != want {
					t.Fatalf("poll = %+v, %v; want %s", st, perr, want)
				}
			}

			f, err := a.Fetch(ctx, c, id, 1<<20)
			if err != nil || !bytes.Equal(f.Data, mp4) {
				t.Fatalf("fetch = %d bytes, %v", len(f.Data), err)
			}

			if ok, cerr := a.Cancel(ctx, c, id); cerr != nil || !ok {
				t.Fatalf("cancel = %v, %v", ok, cerr)
			}

			if ok, cerr := a.Cancel(ctx, c, id); cerr != nil || ok {
				t.Fatalf("cancel of a started request = %v, %v; want no confirmation and no error", ok, cerr)
			}
		},
		providertest.JSON("POST", "/kling-video/v3.0/pro/text-to-video", auth, 200, queued()),
		providertest.JSON("GET", status, auth, 200, `{"status":"queued","request_id":"`+rid+`"}`),
		providertest.JSON("GET", status, auth, 200, `{"status":"in_progress","request_id":"`+rid+`"}`),
		providertest.JSON(
			"GET",
			status,
			auth,
			200,
			`{"status":"completed","request_id":"`+rid+`","video":{"url":"{{ENDPOINT}}/out/v.mp4"}}`,
		),
		providertest.JSON(
			"GET",
			status,
			auth,
			200,
			`{"status":"completed","request_id":"`+rid+`","video":{"url":"{{ENDPOINT}}/out/v.mp4"}}`,
		),
		providertest.Exchange{
			Method:      "GET",
			Path:        "/out/v.mp4",
			Absent:      []string{"Authorization"},
			Status:      200,
			Body:        mp4,
			ContentType: "video/mp4",
		},
		providertest.Exchange{Method: "POST", Path: "/requests/" + rid + "/cancel", Header: auth, Status: 202},
		providertest.JSON("POST", "/requests/"+rid+"/cancel", auth, 400, `{"detail":"started"}`),
	)

	body := rec.Body(0)
	for _, want := range []string{`"prompt":"a boat"`, `"duration":5`, `"aspect_ratio":"16:9"`} {
		if !strings.Contains(body, want) {
			t.Errorf("submit body %s lacks %s", body, want)
		}
	}

	if rec.Requests[0].Header.Get("Idempotency-Key") == "" {
		t.Error("a submission carries an Idempotency-Key")
	}
}

func TestPollNsfwIsARefusalAndNotCharged(t *testing.T) {
	run(t, func(ctx context.Context, c connections.Credential, a *higgsfield.Adapter) {
		st, err := a.Poll(ctx, c, rid)
		if err != nil || st.State != providers.VideoFailed || st.Charged {
			t.Fatalf("poll = %+v, %v", st, err)
		}

		if pe, ok := providers.AsError(st.Err); !ok || pe.Kind != providers.KindRefused {
			t.Fatalf("err = %v, want a refusal", st.Err)
		}
	}, providertest.JSON("GET", status, auth, 200, `{"status":"nsfw","request_id":"`+rid+`"}`))
}

func TestImageSubmitsPollsAndDownloadsWithoutTheKey(t *testing.T) {
	rec := run(
		t,
		func(ctx context.Context, c connections.Credential, a *higgsfield.Adapter) {
			res, err := a.GenerateImages(ctx, c, provider.ImageRequest{
				Model: higgsfield.ImageModel, Prompt: "a fox", Size: "1280x720", Count: 1,
			}, 1<<20)
			if err != nil || len(res.Files) != 1 || !bytes.Equal(res.Files[0].Data, png) {
				t.Fatalf("result = %+v, %v", res, err)
			}
		},
		providertest.JSON("POST", "/higgsfield-ai/soul/v2/standard", auth, 200, queued()),
		providertest.JSON("GET", status, auth, 200, `{"status":"in_progress","request_id":"`+rid+`"}`),
		providertest.JSON(
			"GET",
			status,
			auth,
			200,
			`{"status":"completed","request_id":"`+rid+`","images":[{"url":"{{ENDPOINT}}/out/i.png"}]}`,
		),
		providertest.Exchange{
			Method:      "GET",
			Path:        "/out/i.png",
			Absent:      []string{"Authorization"},
			Status:      200,
			Body:        png,
			ContentType: "image/png",
		},
	)

	if b := rec.Body(0); !strings.Contains(b, `"aspect_ratio":"16:9"`) || !strings.Contains(b, `"batch_size":1`) {
		t.Errorf("submit body = %s", b)
	}
}

func TestAResultOnAHostTheConnectionDoesNotListIsRefusedAndNothingIsSent(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *higgsfield.Adapter) {
		_, err := a.Fetch(ctx, c, rid, 1<<20)
		if !errors.Is(err, outbound.ErrDestination) {
			t.Fatalf("err = %v, want the destination error of the gate", err)
		}
	}, providertest.JSON("GET", status, auth, 200, `{"status":"completed","request_id":"`+rid+`","video":{"url":"https://evil.example.test/v.mp4"}}`))

	if len(rec.Requests) != 1 {
		t.Fatalf("%d requests, want only the status", len(rec.Requests))
	}
}

func TestAMediaAnswerThatIsNotAFileOrIsTooLongIsRefused(t *testing.T) {
	done := `{"status":"completed","request_id":"` + rid + `","video":{"url":"{{ENDPOINT}}/out/v.mp4"}}`

	run(
		t,
		func(ctx context.Context, c connections.Credential, a *higgsfield.Adapter) {
			if _, err := a.Fetch(ctx, c, rid, 1<<20); err == nil {
				t.Fatal("an HTML page was taken as a clip")
			}

			if _, err := a.Fetch(ctx, c, rid, 8); err == nil {
				t.Fatal("a file over the limit was taken")
			}
		},
		providertest.JSON("GET", status, auth, 200, done),
		providertest.Exchange{
			Method:      "GET",
			Path:        "/out/v.mp4",
			Status:      200,
			Body:        []byte("<html>"),
			ContentType: "text/html",
		},
		providertest.JSON("GET", status, auth, 200, done),
		providertest.Exchange{Method: "GET", Path: "/out/v.mp4", Status: 200, Body: mp4, ContentType: "video/mp4"},
	)
}

func TestARedirectIsNotFollowed(t *testing.T) {
	done := `{"status":"completed","request_id":"` + rid + `","video":{"url":"{{ENDPOINT}}/out/v.mp4"}}`

	rec := run(t, func(ctx context.Context, c connections.Credential, a *higgsfield.Adapter) {
		if _, err := a.Fetch(ctx, c, rid, 1<<20); err == nil {
			t.Fatal("a redirect was followed")
		}
	},
		providertest.JSON("GET", status, auth, 200, done),
		providertest.Exchange{
			Method: "GET", Path: "/out/v.mp4", Status: http.StatusFound,
			ResponseHeader: map[string]string{"Location": "http://127.0.0.1:1/steal"},
		},
	)

	if len(rec.Requests) != 2 {
		t.Fatalf("%d requests", len(rec.Requests))
	}
}

func TestErrorsNeverCarryTheKeyOrTheBody(t *testing.T) {
	for status, kind := range map[int]string{401: providers.KindAuth, 429: providers.KindRateLimited, 500: providers.KindUnavailable, 422: providers.KindBadRequest} {
		run(t, func(ctx context.Context, c connections.Credential, a *higgsfield.Adapter) {
			_, err := a.Submit(
				ctx,
				c,
				provider.VideoRequest{Model: higgsfield.VideoModel, Prompt: "x", Seconds: 5, Aspect: "16:9"},
				nil,
			)

			pe, ok := providers.AsError(err)
			if !ok || pe.Kind != kind {
				t.Fatalf("status %d: err = %v, want %s", status, err, kind)
			}

			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "ECHO") {
				t.Fatalf("the error holds the key or the body: %v", err)
			}
		}, providertest.JSON("POST", "/kling-video/v3.0/pro/text-to-video", auth, status, `{"detail":"ECHO `+secret+`"}`))
	}
}

func TestAModelThatIsNotAPathIsRefusedBeforeARequest(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *higgsfield.Adapter) {
		for _, m := range []string{"../admin", "a//b", "a/./b", "a/b/"} {
			if _, err := a.Submit(
				ctx,
				c,
				provider.VideoRequest{Model: m, Prompt: "x", Seconds: 5, Aspect: "16:9"},
				nil,
			); err == nil {
				t.Errorf("model %q was sent", m)
			}
		}
	})

	if len(rec.Requests) != 0 {
		t.Fatal("a request was made")
	}
}

func TestLimits(t *testing.T) {
	a := higgsfield.New()

	if l := a.VideoLimits(higgsfield.VideoModel); l.MinSeconds != 3 || l.MaxSeconds != 15 || !l.NoFirstFrame {
		t.Errorf("video limits = %+v", l)
	}

	if l := a.ImageLimits(higgsfield.ImageModel); l.MaxCount != 1 || len(l.Sizes) != 7 {
		t.Errorf("image limits = %+v", l)
	}
}
