package fal_test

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
	"github.com/AlexGalhardo/stuarty/service/providers/fal"
	"github.com/AlexGalhardo/stuarty/service/providers/providertest"
)

// The answers below are written by hand from the documentation of fal.ai (SDD-016 section 2.5, read on
// 2026-11-28): no key and no call to the real service was available, so nothing here was recorded from it.

const (
	secret = "fal-SECRET-0123456789"
	rid    = "764cabcf-b745-4b3e-ae38-1200304cf45b"
	task   = rid + ":fal-ai/kling-video"
)

var (
	auth = map[string]string{"Authorization": "Key " + secret}
	mp4  = append([]byte("\x00\x00\x00\x18ftypisom"), bytes.Repeat([]byte{1}, 64)...)
	png  = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 64)...)
	vreq = provider.VideoRequest{Model: fal.VideoModel, Prompt: "a boat", Seconds: 5, Aspect: "9:16"}
)

func run(
	t *testing.T, fn func(ctx context.Context, c connections.Credential, a *fal.Adapter), xs ...providertest.Exchange,
) *providertest.Recorder {
	t.Helper()

	rec := providertest.Serve(t, "testdata", xs...)
	a := &fal.Adapter{Interval: 1}

	connectionstest.New(t, fal.ID, rec.Endpoint(""), secret).Do(t, func(ctx context.Context, c connections.Credential) {
		fn(ctx, c, a)
	})

	return rec
}

func queued(app string) string {
	return `{"status":"IN_QUEUE","request_id":"` + rid + `","response_url":"https://queue.fal.run/` + app + `/requests/` + rid +
		`","status_url":"https://queue.fal.run/` + app + `/requests/` + rid + `/status","cancel_url":"https://evil.example.test/cancel","queue_position":0}`
}

func TestVideoUsesTheOwnerAndTheAppOnlyAndNeverTheAddressesOfTheAnswer(t *testing.T) {
	rec := run(
		t,
		func(ctx context.Context, c connections.Credential, a *fal.Adapter) {
			id, err := a.Submit(ctx, c, vreq, nil)
			if err != nil || id != task {
				t.Fatalf("submit = %q, %v", id, err)
			}

			for _, want := range []string{providers.VideoPending, providers.VideoDone} {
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
				t.Fatalf("cancel of a running request = %v, %v; want no confirmation and no error", ok, cerr)
			}
		},
		providertest.JSON(
			"POST",
			"/fal-ai/kling-video/v2.5-turbo/pro/text-to-video",
			auth,
			200,
			queued("fal-ai/kling-video"),
		),
		providertest.JSON("GET", "/fal-ai/kling-video/requests/"+rid+"/status", auth, 200, `{"status":"IN_PROGRESS"}`),
		providertest.JSON("GET", "/fal-ai/kling-video/requests/"+rid+"/status", auth, 200, `{"status":"COMPLETED"}`),
		providertest.JSON(
			"GET",
			"/fal-ai/kling-video/requests/"+rid,
			auth,
			200,
			`{"video":{"url":"{{ENDPOINT}}/o/v.mp4"}}`,
		),
		providertest.Exchange{
			Method:      "GET",
			Path:        "/o/v.mp4",
			Absent:      []string{"Authorization"},
			Status:      200,
			Body:        mp4,
			ContentType: "video/mp4",
		},
		providertest.JSON("PUT", "/fal-ai/kling-video/requests/"+rid+"/cancel", auth, 200, `{"status":"OK"}`),
		providertest.JSON(
			"PUT",
			"/fal-ai/kling-video/requests/"+rid+"/cancel",
			auth,
			202,
			`{"status":"CANCELLATION_REQUESTED"}`,
		),
	)

	for _, want := range []string{`"prompt":"a boat"`, `"duration":"5"`, `"aspect_ratio":"9:16"`} {
		if !strings.Contains(rec.Body(0), want) {
			t.Errorf("submit body %s lacks %s", rec.Body(0), want)
		}
	}
}

func TestImageSubmitsPollsReadsTheResultAndDownloads(t *testing.T) {
	rec := run(
		t,
		func(ctx context.Context, c connections.Credential, a *fal.Adapter) {
			res, err := a.GenerateImages(ctx, c, provider.ImageRequest{
				Model: fal.ImageModel, Prompt: "a fox", Size: "1280x720", Count: 1,
			}, 1<<20)
			if err != nil || len(res.Files) != 1 || !bytes.Equal(res.Files[0].Data, png) {
				t.Fatalf("result = %+v, %v", res, err)
			}
		},
		providertest.JSON("POST", "/fal-ai/flux/schnell", auth, 200, queued("fal-ai/flux")),
		providertest.JSON("GET", "/fal-ai/flux/requests/"+rid+"/status", auth, 200, `{"status":"IN_QUEUE"}`),
		providertest.JSON("GET", "/fal-ai/flux/requests/"+rid+"/status", auth, 200, `{"status":"COMPLETED"}`),
		providertest.JSON(
			"GET",
			"/fal-ai/flux/requests/"+rid,
			auth,
			200,
			`{"images":[{"url":"{{ENDPOINT}}/o/i.png","width":1280,"height":720,"content_type":"image/png"}],"seed":1}`,
		),
		providertest.Exchange{
			Method:      "GET",
			Path:        "/o/i.png",
			Absent:      []string{"Authorization"},
			Status:      200,
			Body:        png,
			ContentType: "image/png",
		},
	)

	if b := rec.Body(
		0,
	); !strings.Contains(b, `"image_size":{"height":720,"width":1280}`) ||
		!strings.Contains(b, `"num_images":1`) {
		t.Errorf("submit body = %s", b)
	}
}

func TestAResultOnAHostTheConnectionDoesNotListIsRefused(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *fal.Adapter) {
		_, err := a.Fetch(ctx, c, task, 1<<20)
		if !errors.Is(err, outbound.ErrDestination) {
			t.Fatalf("err = %v, want the destination error of the gate", err)
		}
	}, providertest.JSON("GET", "/fal-ai/kling-video/requests/"+rid, auth, 200, `{"video":{"url":"https://169.254.169.254/latest/meta-data"}}`))

	if len(rec.Requests) != 1 {
		t.Fatalf("%d requests, want only the result", len(rec.Requests))
	}
}

func TestATaskIdOrModelThatIsNotAPathIsRefusedBeforeARequest(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *fal.Adapter) {
		for _, id := range []string{"x:../admin", "x:a/b/c", "nocolon", rid + ":fal-ai", ":fal-ai/x"} {
			if _, err := a.Poll(ctx, c, id); err == nil {
				t.Errorf("task id %q was polled", id)
			}
		}

		for _, m := range []string{"../x/y", "a//b", "single", "a/./b"} {
			v := vreq
			v.Model = m

			if _, err := a.Submit(ctx, c, v, nil); err == nil {
				t.Errorf("model %q was submitted", m)
			}
		}

		v := vreq
		v.Seconds = 7

		if _, err := a.Submit(ctx, c, v, nil); err == nil {
			t.Error("7 seconds was submitted, the model makes 5 or 10")
		}
	})

	if len(rec.Requests) != 0 {
		t.Fatalf("%d requests were made", len(rec.Requests))
	}
}

func TestErrorsNeverCarryTheKeyOrTheBody(t *testing.T) {
	for status, kind := range map[int]string{401: providers.KindAuth, 429: providers.KindRateLimited, 500: providers.KindUnavailable, 422: providers.KindBadRequest} {
		run(t, func(ctx context.Context, c connections.Credential, a *fal.Adapter) {
			_, err := a.Submit(ctx, c, vreq, nil)

			pe, ok := providers.AsError(err)
			if !ok || pe.Kind != kind {
				t.Fatalf("status %d: err = %v, want %s", status, err, kind)
			}

			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "ECHO") {
				t.Fatalf("the error holds the key or the body: %v", err)
			}
		}, providertest.JSON("POST", "/fal-ai/kling-video/v2.5-turbo/pro/text-to-video", auth, status, `{"detail":"ECHO `+secret+`"}`))
	}
}

func TestDescriptorNamesTheDocumentedMediaHostsAndTheLimits(t *testing.T) {
	a := fal.New()

	if d := a.Descriptor(); len(d.MediaHosts) != 2 || d.MediaHosts[0] != "v3.fal.media" {
		t.Errorf("descriptor = %+v", d)
	}

	if l := a.VideoLimits(fal.VideoModel); l.MinSeconds != 5 || l.MaxSeconds != 10 || !l.NoFirstFrame {
		t.Errorf("video limits = %+v", l)
	}
}
