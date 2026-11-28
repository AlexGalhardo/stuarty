package luma_test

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
	"github.com/AlexGalhardo/stuarty/service/providers/luma"
	"github.com/AlexGalhardo/stuarty/service/providers/providertest"
)

// The answers below are written by hand from the documentation of the Luma Agents API (SDD-016 section 2.5, read
// on 2026-11-28): no key and no call to the real service was available, so nothing here was recorded from it.

const (
	secret = "luma-SECRET-0123456789"
	gid    = "3f9a1c2e-0000-4000-8000-000000000000"
)

var (
	auth = map[string]string{"Authorization": "Bearer " + secret}
	mp4  = append([]byte("\x00\x00\x00\x18ftypisom"), bytes.Repeat([]byte{1}, 64)...)
	png  = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 64)...)
	vreq = provider.VideoRequest{Model: luma.VideoModel, Prompt: "a boat", Seconds: 5, Aspect: "16:9"}
)

func run(
	t *testing.T, fn func(ctx context.Context, c connections.Credential, a *luma.Adapter), xs ...providertest.Exchange,
) *providertest.Recorder {
	t.Helper()

	rec := providertest.Serve(t, "testdata", xs...)
	a := &luma.Adapter{Interval: 1}

	connectionstest.New(t, luma.ID, rec.Endpoint(""), secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			fn(ctx, c, a)
		})

	return rec
}

func gen(state, code, output string) string {
	return `{"id":"` + gid + `","type":"video","state":"` + state + `","failure_code":` + code + `,"output":` + output + `}`
}

func TestVideoSubmitPollFetchWithAFirstFrameAndNoCancel(t *testing.T) {
	rec := run(
		t,
		func(ctx context.Context, c connections.Credential, a *luma.Adapter) {
			id, err := a.Submit(ctx, c, vreq, &providers.VideoFrame{Data: []byte("frame"), Format: "png"})
			if err != nil || id != gid {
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

			if ok, cerr := a.Cancel(ctx, c, id); ok || cerr != nil {
				t.Fatalf("cancel = %v, %v; the API has none", ok, cerr)
			}
		},
		providertest.JSON("POST", "/v1/generations", auth, 201, gen("queued", "null", "[]")),
		providertest.JSON("GET", "/v1/generations/"+gid, auth, 200, gen("processing", "null", "[]")),
		providertest.JSON(
			"GET",
			"/v1/generations/"+gid,
			auth,
			200,
			gen("completed", "null", `[{"type":"video","url":"{{ENDPOINT}}/s/v.mp4"}]`),
		),
		providertest.JSON(
			"GET",
			"/v1/generations/"+gid,
			auth,
			200,
			gen("completed", "null", `[{"type":"video","url":"{{ENDPOINT}}/s/v.mp4"}]`),
		),
		providertest.Exchange{
			Method:      "GET",
			Path:        "/s/v.mp4",
			Absent:      []string{"Authorization"},
			Status:      200,
			Body:        mp4,
			ContentType: "video/mp4",
		},
	)

	for _, want := range []string{
		`"model":"ray-3.2"`, `"type":"video"`, `"aspect_ratio":"16:9"`, `"duration":"5s"`, `"resolution":"720p"`,
		`"start_frame":{"data":"ZnJhbWU=","media_type":"image/png"}`,
	} {
		if !strings.Contains(rec.Body(0), want) {
			t.Errorf("submit body %s lacks %s", rec.Body(0), want)
		}
	}
}

func TestFailuresAreRefusedOrChargedByTheirCode(t *testing.T) {
	run(t, func(ctx context.Context, c connections.Credential, a *luma.Adapter) {
		for _, want := range []struct {
			kind    string
			charged bool
		}{{providers.KindRefused, false}, {providers.KindUnavailable, false}, {providers.KindUnavailable, true}} {
			st, err := a.Poll(ctx, c, gid)
			pe, _ := providers.AsError(st.Err)

			if err != nil || st.State != providers.VideoFailed || st.Charged != want.charged || pe == nil ||
				pe.Kind != want.kind {
				t.Fatalf("poll = %+v, %v; want %+v", st, err, want)
			}
		}
	},
		providertest.JSON("GET", "/v1/generations/"+gid, auth, 200, gen("failed", `"content_moderated"`, "[]")),
		providertest.JSON("GET", "/v1/generations/"+gid, auth, 200, gen("failed", `"generation_failed"`, "[]")),
		providertest.JSON("GET", "/v1/generations/"+gid, auth, 200, gen("failed", `"budget_exhausted"`, "[]")),
	)
}

func TestImageSubmitsPollsAndDownloads(t *testing.T) {
	rec := run(
		t,
		func(ctx context.Context, c connections.Credential, a *luma.Adapter) {
			res, err := a.GenerateImages(ctx, c, provider.ImageRequest{
				Model: luma.ImageModel, Prompt: "a fox", Size: "720x1280", Count: 1,
			}, 1<<20)
			if err != nil || len(res.Files) != 1 || !bytes.Equal(res.Files[0].Data, png) {
				t.Fatalf("result = %+v, %v", res, err)
			}
		},
		providertest.JSON("POST", "/v1/generations", auth, 201, gen("queued", "null", "[]")),
		providertest.JSON(
			"GET",
			"/v1/generations/"+gid,
			auth,
			200,
			gen("completed", "null", `[{"type":"image","url":"{{ENDPOINT}}/s/i.png"}]`),
		),
		providertest.Exchange{
			Method:      "GET",
			Path:        "/s/i.png",
			Absent:      []string{"Authorization"},
			Status:      200,
			Body:        png,
			ContentType: "image/png",
		},
	)

	for _, want := range []string{`"type":"image"`, `"model":"uni-1"`, `"aspect_ratio":"9:16"`, `"output_format":"png"`} {
		if !strings.Contains(rec.Body(0), want) {
			t.Errorf("submit body %s lacks %s", rec.Body(0), want)
		}
	}
}

func TestAnImageRefusedForItsContentIsARefusal(t *testing.T) {
	run(t, func(ctx context.Context, c connections.Credential, a *luma.Adapter) {
		_, err := a.GenerateImages(
			ctx,
			c,
			provider.ImageRequest{Model: luma.ImageModel, Prompt: "x", Size: "1024x1024", Count: 1},
			1<<20,
		)

		if pe, ok := providers.AsError(err); !ok || pe.Kind != providers.KindRefused {
			t.Fatalf("err = %v, want a refusal", err)
		}
	},
		providertest.JSON("POST", "/v1/generations", auth, 201, gen("queued", "null", "[]")),
		providertest.JSON("GET", "/v1/generations/"+gid, auth, 200, gen("failed", `"content_moderated"`, "[]")),
	)
}

func TestAResultOnAHostTheConnectionDoesNotListIsRefused(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *luma.Adapter) {
		_, err := a.Fetch(ctx, c, gid, 1<<20)
		if !errors.Is(err, outbound.ErrDestination) {
			t.Fatalf("err = %v, want the destination error of the gate", err)
		}
	}, providertest.JSON("GET", "/v1/generations/"+gid, auth, 200,
		gen("completed", "null", `[{"type":"video","url":"https://bucket.s3.amazonaws.com/v.mp4?X-Amz-Signature=1"}]`)))

	if len(rec.Requests) != 1 {
		t.Fatalf("%d requests, want only the generation", len(rec.Requests))
	}
}

func TestARequestTheApiCannotTakeIsRefusedBeforeARequest(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *luma.Adapter) {
		long := vreq
		long.Seconds = 7

		tenWithFrame := vreq
		tenWithFrame.Seconds = 10

		if _, err := a.Submit(ctx, c, long, nil); err == nil {
			t.Error("7 seconds was submitted")
		}

		if _, err := a.Submit(
			ctx,
			c,
			tenWithFrame,
			&providers.VideoFrame{Data: []byte("x"), Format: "png"},
		); err == nil {
			t.Error("a 10 second clip with a first frame was submitted")
		}

		if _, err := a.Poll(ctx, c, "../generations"); err == nil {
			t.Error("a generation id with a path was polled")
		}
	})

	if len(rec.Requests) != 0 {
		t.Fatalf("%d requests were made", len(rec.Requests))
	}
}

func TestErrorsNeverCarryTheKeyOrTheBodyAndA500IsNotRetried(t *testing.T) {
	for status, kind := range map[int]string{401: providers.KindAuth, 429: providers.KindRateLimited, 500: providers.KindUnavailable, 422: providers.KindBadRequest} {
		rec := run(t, func(ctx context.Context, c connections.Credential, a *luma.Adapter) {
			_, err := a.Submit(ctx, c, vreq, nil)

			pe, ok := providers.AsError(err)
			if !ok || pe.Kind != kind {
				t.Fatalf("status %d: err = %v, want %s", status, err, kind)
			}

			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "ECHO") {
				t.Fatalf("the error holds the key or the body: %v", err)
			}
		}, providertest.JSON("POST", "/v1/generations", auth, status, `{"detail":"ECHO `+secret+`"}`))

		if len(rec.Requests) != 1 {
			t.Fatalf("status %d: %d submissions, want one", status, len(rec.Requests))
		}
	}
}
