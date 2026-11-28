package replicate_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/providertest"
	"github.com/AlexGalhardo/stuarty/service/providers/replicate"
)

// The answers below are written by hand from the documentation of Replicate (SDD-016 section 2.5, read on
// 2026-11-28): no token and no call to the real service was available, so nothing here was recorded from it.

const (
	secret = "r8_SECRET0123456789"
	pid    = "gm3qorzdhgbfurvjtvhg6dckhu"
)

var (
	auth = map[string]string{"Authorization": "Bearer " + secret}
	mp4  = append([]byte("\x00\x00\x00\x18ftypisom"), bytes.Repeat([]byte{1}, 64)...)
	png  = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 64)...)
	vreq = provider.VideoRequest{Model: replicate.VideoModel, Prompt: "a boat", Seconds: 10, Aspect: "1:1"}
)

func run(
	t *testing.T,
	fn func(ctx context.Context, c connections.Credential, a *replicate.Adapter),
	xs ...providertest.Exchange,
) *providertest.Recorder {
	t.Helper()

	rec := providertest.Serve(t, "testdata", xs...)
	a := &replicate.Adapter{Interval: 1}

	connectionstest.New(t, replicate.ID, rec.Endpoint("/v1"), secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			fn(ctx, c, a)
		})

	return rec
}

func pred(status, output string) string {
	return `{"id":"` + pid + `","status":"` + status + `","output":` + output +
		`,"urls":{"get":"https://evil.example.test/get","cancel":"https://evil.example.test/cancel"}}`
}

func TestVideoCreatePollFetchCancel(t *testing.T) {
	rec := run(
		t,
		func(ctx context.Context, c connections.Credential, a *replicate.Adapter) {
			id, err := a.Submit(ctx, c, vreq, nil)
			if err != nil || id != pid {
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

			if ok, cerr := a.Cancel(ctx, c, id); cerr != nil || ok {
				t.Fatalf("cancel = %v, %v; a canceled prediction is billed, so it is never a confirmation", ok, cerr)
			}
		},
		providertest.JSON(
			"POST",
			"/v1/models/kwaivgi/kling-v2.5-turbo-pro/predictions",
			auth,
			201,
			pred("starting", "null"),
		),
		providertest.JSON("GET", "/v1/predictions/"+pid, auth, 200, pred("starting", "null")),
		providertest.JSON("GET", "/v1/predictions/"+pid, auth, 200, pred("processing", "null")),
		providertest.JSON("GET", "/v1/predictions/"+pid, auth, 200, pred("succeeded", `"{{ENDPOINT}}/d/v.mp4"`)),
		providertest.JSON("GET", "/v1/predictions/"+pid, auth, 200, pred("succeeded", `"{{ENDPOINT}}/d/v.mp4"`)),
		providertest.Exchange{
			Method:      "GET",
			Path:        "/d/v.mp4",
			Absent:      []string{"Authorization"},
			Status:      200,
			Body:        mp4,
			ContentType: "video/mp4",
		},
		providertest.JSON("POST", "/v1/predictions/"+pid+"/cancel", auth, 200, pred("canceled", "null")),
	)

	for _, want := range []string{`"input":{`, `"prompt":"a boat"`, `"duration":10`, `"aspect_ratio":"1:1"`} {
		if !strings.Contains(rec.Body(0), want) {
			t.Errorf("create body %s lacks %s", rec.Body(0), want)
		}
	}
}

func TestPollFailedAndCanceledAreChargedAndAbortedIsNot(t *testing.T) {
	run(t, func(ctx context.Context, c connections.Credential, a *replicate.Adapter) {
		for _, want := range []bool{true, true, false} {
			st, err := a.Poll(ctx, c, pid)
			if err != nil || st.State != providers.VideoFailed || st.Charged != want {
				t.Fatalf("poll = %+v, %v; want charged %v", st, err, want)
			}
		}
	},
		providertest.JSON("GET", "/v1/predictions/"+pid, auth, 200, pred("failed", "null")),
		providertest.JSON("GET", "/v1/predictions/"+pid, auth, 200, pred("canceled", "null")),
		providertest.JSON("GET", "/v1/predictions/"+pid, auth, 200, pred("aborted", "null")),
	)
}

func TestImageOutputIsAListAndIsDownloadedWithoutTheKey(t *testing.T) {
	rec := run(
		t,
		func(ctx context.Context, c connections.Credential, a *replicate.Adapter) {
			res, err := a.GenerateImages(ctx, c, provider.ImageRequest{
				Model: replicate.ImageModel, Prompt: "a fox", Size: "1536x1024", Count: 1,
			}, 1<<20)
			if err != nil || len(res.Files) != 1 || !bytes.Equal(res.Files[0].Data, png) {
				t.Fatalf("result = %+v, %v", res, err)
			}
		},
		providertest.JSON(
			"POST",
			"/v1/models/black-forest-labs/flux-schnell/predictions",
			auth,
			201,
			pred("starting", "null"),
		),
		providertest.JSON("GET", "/v1/predictions/"+pid, auth, 200, pred("processing", "null")),
		providertest.JSON("GET", "/v1/predictions/"+pid, auth, 200, pred("succeeded", `["{{ENDPOINT}}/d/i.png"]`)),
		providertest.Exchange{
			Method:      "GET",
			Path:        "/d/i.png",
			Absent:      []string{"Authorization"},
			Status:      200,
			Body:        png,
			ContentType: "image/png",
		},
	)

	if b := rec.Body(0); !strings.Contains(b, `"aspect_ratio":"3:2"`) || !strings.Contains(b, `"num_outputs":1`) {
		t.Errorf("create body = %s", b)
	}
}

func TestAResultOnAHostTheConnectionDoesNotListIsRefused(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *replicate.Adapter) {
		_, err := a.Fetch(ctx, c, pid, 1<<20)
		if !errors.Is(err, outbound.ErrDestination) {
			t.Fatalf("err = %v, want the destination error of the gate", err)
		}
	}, providertest.JSON("GET", "/v1/predictions/"+pid, auth, 200, pred("succeeded", `"https://pbxt.replicate.delivery/v.mp4"`)))

	if len(rec.Requests) != 1 {
		t.Fatalf("%d requests, want only the prediction", len(rec.Requests))
	}
}

func TestAModelOrIdThatIsNotAPathIsRefusedBeforeARequest(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *replicate.Adapter) {
		for _, m := range []string{"../x", "a/b/c", "single", "a//b"} {
			v := vreq
			v.Model = m

			if _, err := a.Submit(ctx, c, v, nil); err == nil {
				t.Errorf("model %q was submitted", m)
			}
		}

		for _, id := range []string{"../predictions", "a/b"} {
			if _, err := a.Poll(ctx, c, id); err == nil {
				t.Errorf("id %q was polled", id)
			}
		}

		v := vreq
		v.Seconds = 6

		if _, err := a.Submit(ctx, c, v, nil); err == nil {
			t.Error("6 seconds was submitted")
		}
	})

	if len(rec.Requests) != 0 {
		t.Fatalf("%d requests were made", len(rec.Requests))
	}
}

func TestErrorsNeverCarryTheKeyOrTheBody(t *testing.T) {
	for status, kind := range map[int]string{401: providers.KindAuth, 429: providers.KindRateLimited, 500: providers.KindUnavailable, 422: providers.KindBadRequest} {
		run(t, func(ctx context.Context, c connections.Credential, a *replicate.Adapter) {
			_, err := a.Submit(ctx, c, vreq, nil)

			pe, ok := providers.AsError(err)
			if !ok || pe.Kind != kind {
				t.Fatalf("status %d: err = %v, want %s", status, err, kind)
			}

			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "ECHO") {
				t.Fatalf("the error holds the key or the body: %v", err)
			}
		}, providertest.JSON("POST", "/v1/models/kwaivgi/kling-v2.5-turbo-pro/predictions", auth, status, `{"detail":"ECHO `+secret+`"}`))
	}
}
