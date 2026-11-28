package bfl_test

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
	"github.com/AlexGalhardo/stuarty/service/providers/bfl"
	"github.com/AlexGalhardo/stuarty/service/providers/providertest"
)

// The answers below are written by hand from the documentation and the official OpenAPI document of Black Forest
// Labs (SDD-016 section 2.5, read on 2026-11-28): no key and no call to the real service was available, so
// nothing here was recorded from it.

const (
	secret = "bfl-SECRET-0123456789"
	tid    = "9f2a7c1e-0000-4000-8000-000000000001"
)

var (
	auth = map[string]string{"x-key": secret}
	png  = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 64)...)
	req  = provider.ImageRequest{Model: "flux-2-pro", Prompt: "a fox", Size: "1280x720", Count: 1}
)

func run(
	t *testing.T, fn func(ctx context.Context, c connections.Credential, a *bfl.Adapter), xs ...providertest.Exchange,
) *providertest.Recorder {
	t.Helper()

	rec := providertest.Serve(t, "testdata", xs...)
	a := &bfl.Adapter{Interval: 1}

	connectionstest.New(t, bfl.ID, rec.Endpoint(""), secret).Do(t, func(ctx context.Context, c connections.Credential) {
		fn(ctx, c, a)
	})

	return rec
}

func submitted(pollingURL string) string {
	return `{"id":"` + tid + `","polling_url":"` + pollingURL + `","cost":4.5,"input_mp":0,"output_mp":0.92}`
}

func TestGenerateSubmitsPollsTheCheckedAddressAndDownloadsWithoutTheKey(t *testing.T) {
	poll := "/v1/get_result?id=" + tid

	rec := run(
		t,
		func(ctx context.Context, c connections.Credential, a *bfl.Adapter) {
			res, err := a.GenerateImages(ctx, c, req, 1<<20)
			if err != nil || len(res.Files) != 1 || !bytes.Equal(res.Files[0].Data, png) {
				t.Fatalf("result = %+v, %v", res, err)
			}
		},
		providertest.JSON("POST", "/v1/flux-2-pro", auth, 200, submitted("{{ENDPOINT}}"+poll)),
		providertest.JSON("GET", poll, auth, 200, `{"id":"`+tid+`","status":"Pending","result":null}`),
		providertest.JSON("GET", poll, auth, 200, `{"id":"`+tid+`","status":"Generating","progress":0.5}`),
		providertest.JSON(
			"GET",
			poll,
			auth,
			200,
			`{"id":"`+tid+`","status":"Ready","result":{"sample":"{{ENDPOINT}}/d/i.png"}}`,
		),
		providertest.Exchange{
			Method:      "GET",
			Path:        "/d/i.png",
			Absent:      []string{"x-key"},
			Status:      200,
			Body:        png,
			ContentType: "image/png",
		},
	)

	for _, want := range []string{`"prompt":"a fox"`, `"width":1280`, `"height":720`, `"output_format":"png"`} {
		if !strings.Contains(rec.Body(0), want) {
			t.Errorf("submit body %s lacks %s", rec.Body(0), want)
		}
	}
}

func TestAPollingAddressOnAnotherHostIsNeverCalledAndTheKeyIsNeverSentThere(t *testing.T) {
	for _, evil := range []string{
		"https://evil.example.test/v1/get_result?id=1",
		"https://api.bfl.ai.evil.example.test/v1/get_result?id=1",
		"https://user:pw@api.bfl.ai/v1/get_result?id=1",
		"http://169.254.169.254/v1/get_result?id=1",
		"{{ENDPOINT}}/admin",
		"file:///etc/passwd",
	} {
		rec := run(t, func(ctx context.Context, c connections.Credential, a *bfl.Adapter) {
			_, err := a.GenerateImages(ctx, c, req, 1<<20)

			if pe, ok := providers.AsError(err); !ok || pe.Kind != providers.KindUnreadable {
				t.Fatalf("%s: err = %v, want unreadable", evil, err)
			}
		}, providertest.JSON("POST", "/v1/flux-2-pro", auth, 200, submitted(evil)))

		if len(rec.Requests) != 1 {
			t.Fatalf("%s: %d requests, want only the submission", evil, len(rec.Requests))
		}
	}
}

func TestARegionalPollingAddressPassesTheCheckAndTheGateStopsAHostTheConnectionDoesNotList(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *bfl.Adapter) {
		_, err := a.GenerateImages(ctx, c, req, 1<<20)
		if !errors.Is(err, outbound.ErrDestination) {
			t.Fatalf("err = %v, want the destination error of the gate", err)
		}
	}, providertest.JSON("POST", "/v1/flux-2-pro", auth, 200, submitted("https://api.eu.bfl.ai/v1/get_result?id="+tid)))

	if len(rec.Requests) != 1 {
		t.Fatalf("%d requests", len(rec.Requests))
	}
}

func TestModerationIsARefusalAndAResultOnAForeignHostIsRefused(t *testing.T) {
	poll := "/v1/get_result?id=" + tid

	run(
		t,
		func(ctx context.Context, c connections.Credential, a *bfl.Adapter) {
			_, err := a.GenerateImages(ctx, c, req, 1<<20)
			if pe, ok := providers.AsError(err); !ok || pe.Kind != providers.KindRefused {
				t.Fatalf("err = %v, want a refusal", err)
			}

			_, err = a.GenerateImages(ctx, c, req, 1<<20)
			if !errors.Is(err, outbound.ErrDestination) {
				t.Fatalf("err = %v, want the destination error of the gate", err)
			}
		},
		providertest.JSON("POST", "/v1/flux-2-pro", auth, 200, submitted("{{ENDPOINT}}"+poll)),
		providertest.JSON("GET", poll, auth, 200, `{"id":"`+tid+`","status":"Content Moderated"}`),
		providertest.JSON("POST", "/v1/flux-2-pro", auth, 200, submitted("{{ENDPOINT}}"+poll)),
		providertest.JSON(
			"GET",
			poll,
			auth,
			200,
			`{"id":"`+tid+`","status":"Ready","result":{"sample":"https://delivery.example.test/i.png"}}`,
		),
	)
}

func TestModelsReadTheCreditsToProveTheKey(t *testing.T) {
	run(t, func(ctx context.Context, c connections.Credential, a *bfl.Adapter) {
		ms, err := a.Models(ctx, c)
		if err != nil || len(ms) != 4 {
			t.Fatalf("models = %v, %v", ms, err)
		}
	}, providertest.JSON("GET", "/v1/credits", auth, 200, `{"credits":1.5}`))

	run(t, func(ctx context.Context, c connections.Credential, a *bfl.Adapter) {
		if _, err := a.Models(ctx, c); err == nil {
			t.Fatal("a refused key listed models")
		}
	}, providertest.JSON("GET", "/v1/credits", auth, 403, `{"detail":"Not authenticated"}`))
}

func TestAModelThatIsAPathIsRefusedBeforeARequest(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *bfl.Adapter) {
		for _, m := range []string{"../credits", "flux/pro", "flux-2-pro/"} {
			r := req
			r.Model = m

			if _, err := a.GenerateImages(ctx, c, r, 1<<20); err == nil {
				t.Errorf("model %q was submitted", m)
			}
		}
	})

	if len(rec.Requests) != 0 {
		t.Fatalf("%d requests were made", len(rec.Requests))
	}
}

func TestErrorsNeverCarryTheKeyOrTheBody(t *testing.T) {
	for status, kind := range map[int]string{402: providers.KindBadRequest, 403: providers.KindAuth, 429: providers.KindRateLimited, 500: providers.KindUnavailable} {
		run(t, func(ctx context.Context, c connections.Credential, a *bfl.Adapter) {
			_, err := a.GenerateImages(ctx, c, req, 1<<20)

			pe, ok := providers.AsError(err)
			if !ok || pe.Kind != kind {
				t.Fatalf("status %d: err = %v, want %s", status, err, kind)
			}

			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "ECHO") {
				t.Fatalf("the error holds the key or the body: %v", err)
			}
		}, providertest.JSON("POST", "/v1/flux-2-pro", auth, status, `{"detail":"ECHO `+secret+`"}`))
	}
}
