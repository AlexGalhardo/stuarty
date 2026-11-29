package runway_test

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
	"github.com/AlexGalhardo/stuarty/service/providers/runway"
)

// The answers below are written by hand from the documentation of the Runway API (SDD-016 section 2.5, read on
// 2026-11-28): no key and no call to the real service was available, so nothing here was recorded from it.

const (
	secret = "key_SECRET0123456789"
	tid    = "17f20503-6c24-4c16-946b-35dbbce2af2f"
)

var (
	auth = map[string]string{"Authorization": "Bearer " + secret, "X-Runway-Version": "2024-11-06"}
	mp4  = append([]byte("\x00\x00\x00\x18ftypisom"), bytes.Repeat([]byte{1}, 64)...)
	vreq = provider.VideoRequest{Model: runway.Model, Prompt: "a boat", Seconds: 6, Aspect: "9:16"}
)

func run(
	t *testing.T,
	fn func(ctx context.Context, c connections.Credential, a *runway.Adapter),
	xs ...providertest.Exchange,
) *providertest.Recorder {
	t.Helper()

	rec := providertest.Serve(t, "testdata", xs...)

	connectionstest.New(t, runway.ID, rec.Endpoint(""), secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			fn(ctx, c, runway.New())
		})

	return rec
}

func task(status, output string) string {
	return `{"id":"` + tid + `","status":"` + status + `","output":` + output + `}`
}

func TestSubmitPollFetchCancel(t *testing.T) {
	rec := run(
		t,
		func(ctx context.Context, c connections.Credential, a *runway.Adapter) {
			id, err := a.Submit(ctx, c, vreq, nil)
			if err != nil || id != tid {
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
				t.Fatalf("cancel = %v, %v", ok, cerr)
			}
		},
		providertest.JSON("POST", "/v1/text_to_video", auth, 200, `{"id":"`+tid+`"}`),
		providertest.JSON("GET", "/v1/tasks/"+tid, auth, 200, task("THROTTLED", "null")),
		providertest.JSON("GET", "/v1/tasks/"+tid, auth, 200, task("RUNNING", "null")),
		providertest.JSON("GET", "/v1/tasks/"+tid, auth, 200, task("SUCCEEDED", `["{{ENDPOINT}}/o/v.mp4"]`)),
		providertest.JSON("GET", "/v1/tasks/"+tid, auth, 200, task("SUCCEEDED", `["{{ENDPOINT}}/o/v.mp4"]`)),
		providertest.Exchange{
			Method:      "GET",
			Path:        "/o/v.mp4",
			Absent:      []string{"Authorization"},
			Status:      200,
			Body:        mp4,
			ContentType: "video/mp4",
		},
		providertest.Exchange{Method: "DELETE", Path: "/v1/tasks/" + tid, Header: auth, Status: 204},
	)

	for _, want := range []string{`"model":"gen4.5"`, `"promptText":"a boat"`, `"ratio":"720:1280"`, `"duration":6`} {
		if !strings.Contains(rec.Body(0), want) {
			t.Errorf("submit body %s lacks %s", rec.Body(0), want)
		}
	}
}

// promptText is measured in UTF-16 code units, where an emoji is two.
func TestAPromptOverTheLimitInUTF16UnitsIsRefusedBeforeARequest(t *testing.T) {
	long := vreq
	long.Prompt = strings.Repeat(string(rune(0x1F98A)), 501)

	rec := run(t, func(ctx context.Context, c connections.Credential, a *runway.Adapter) {
		if _, err := a.Submit(ctx, c, long, nil); err == nil {
			t.Error("a prompt of 1002 units was submitted")
		}
	})

	if len(rec.Requests) != 0 {
		t.Errorf("%d requests were made", len(rec.Requests))
	}
}

// A task that ended says what it cost: one that does not, or that cost something, is charged; "fully refunded tasks
// report 0". A failure whose code says it was moderated is a refusal.
func TestATaskThatEndedIsFreeOnlyWhenItSaysItCostNothing(t *testing.T) {
	cases := []struct {
		answer, kind string
		charged      bool
	}{
		{`{"id":"` + tid + `","status":"FAILED"}`, providers.KindUnavailable, true},
		{
			`{"id":"` + tid + `","status":"FAILED","failureCode":"INTERNAL","cost":{"credits":0}}`,
			providers.KindUnavailable,
			false,
		},
		{
			`{"id":"` + tid + `","status":"FAILED","failureCode":"SAFETY.INPUT.TEXT","cost":{"credits":60}}`,
			providers.KindRefused,
			true,
		},
		{
			`{"id":"` + tid + `","status":"FAILED","failureCode":"INPUT_PREPROCESSING.SAFETY.TEXT","cost":{"credits":0}}`,
			providers.KindRefused,
			false,
		},
		{`{"id":"` + tid + `","status":"CANCELLED"}`, providers.KindUnavailable, true},
		{`{"id":"` + tid + `","status":"CANCELLED","cost":{"credits":0}}`, providers.KindUnavailable, false},
	}

	for _, tc := range cases {
		run(t, func(ctx context.Context, c connections.Credential, a *runway.Adapter) {
			st, err := a.Poll(ctx, c, tid)
			pe, ok := providers.AsError(st.Err)

			if err != nil || !ok || st.State != providers.VideoFailed || st.Charged != tc.charged ||
				pe.Kind != tc.kind {
				t.Errorf("%s: poll = %+v, %v; want charged %v and %s", tc.answer, st, err, tc.charged, tc.kind)
			}
		}, providertest.JSON("GET", "/v1/tasks/"+tid, auth, 200, tc.answer))
	}
}

func TestAResultOnAHostTheConnectionDoesNotListIsRefused(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *runway.Adapter) {
		_, err := a.Fetch(ctx, c, tid, 1<<20)
		if !errors.Is(err, outbound.ErrDestination) {
			t.Fatalf("err = %v, want the destination error of the gate", err)
		}
	}, providertest.JSON("GET", "/v1/tasks/"+tid, auth, 200, task("SUCCEEDED", `["https://cdn.example.test/v.mp4"]`)))

	if len(rec.Requests) != 1 {
		t.Fatalf("%d requests, want only the task", len(rec.Requests))
	}
}

func TestARequestTheModelCannotTakeIsRefusedBeforeARequest(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *runway.Adapter) {
		bad := []provider.VideoRequest{
			{Model: "gen4_turbo", Prompt: "x", Seconds: 5, Aspect: "16:9"},
			{Model: runway.Model, Prompt: "x", Seconds: 5, Aspect: "1:1"},
			{Model: runway.Model, Prompt: strings.Repeat("x", 1001), Seconds: 5, Aspect: "16:9"},
		}

		for _, r := range bad {
			if _, err := a.Submit(ctx, c, r, nil); err == nil {
				t.Errorf("%+v was submitted", r)
			}
		}

		if _, err := a.Poll(ctx, c, "../tasks"); err == nil {
			t.Error("a task id with a path was polled")
		}
	})

	if len(rec.Requests) != 0 {
		t.Fatalf("%d requests were made", len(rec.Requests))
	}
}

func TestErrorsNeverCarryTheKeyOrTheBody(t *testing.T) {
	for status, kind := range map[int]string{401: providers.KindAuth, 429: providers.KindRateLimited, 500: providers.KindUnavailable, 400: providers.KindBadRequest} {
		run(t, func(ctx context.Context, c connections.Credential, a *runway.Adapter) {
			_, err := a.Submit(ctx, c, vreq, nil)

			pe, ok := providers.AsError(err)
			if !ok || pe.Kind != kind {
				t.Fatalf("status %d: err = %v, want %s", status, err, kind)
			}

			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "ECHO") {
				t.Fatalf("the error holds the key or the body: %v", err)
			}
		}, providertest.JSON("POST", "/v1/text_to_video", auth, status, `{"error":"ECHO `+secret+`"}`))
	}
}

// The documentation caps promptText at 1000 UTF-16 code units, so the limits the screen shows and the check before a
// person is asked say 1000 characters, not the 4000 of the product.
func TestVideoLimits_SayTheLongestPromptOfTheDocumentation(t *testing.T) {
	t.Parallel()

	l := (&runway.Adapter{}).VideoLimits(runway.Model)
	if b := l.Bounds(); b.PromptChars != 1000 || b.MaxSeconds != 10 || b.FirstFrame {
		t.Errorf("bounds = %+v", b)
	}

	long := vreq
	long.Prompt = strings.Repeat("a", 1001)

	if f := provider.ValidateVideo(long, l); f == nil || f.Path != "prompt" {
		t.Errorf("a prompt of 1001 characters must be refused before a person is asked: %v", f)
	}

	// 501 emoji are 501 characters and 1002 UTF-16 code units, which the adapter refuses.
	long.Prompt = strings.Repeat("\U0001F98A", 501)

	if f := provider.ValidateVideo(long, l); f == nil || f.Path != "prompt" {
		t.Errorf("a prompt of 1002 UTF-16 code units must be refused before a person is asked: %v", f)
	}
}
