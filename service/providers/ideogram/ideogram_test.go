package ideogram_test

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
	"github.com/AlexGalhardo/stuarty/service/providers/ideogram"
	"github.com/AlexGalhardo/stuarty/service/providers/providertest"
)

// The answers below are written by hand from the documentation of the Ideogram API v2 (SDD-016 section 2.5, read
// on 2026-11-28): no key and no call to the real service was available, so nothing here was recorded from it.

const secret = "ideo-SECRET-0123456789"

var (
	auth = map[string]string{"Api-Key": secret}
	png  = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 64)...)
	req  = provider.ImageRequest{Model: ideogram.Model, Prompt: "a poster", Size: "1024x1024", Count: 2}
)

func run(
	t *testing.T,
	fn func(ctx context.Context, c connections.Credential, a *ideogram.Adapter),
	xs ...providertest.Exchange,
) *providertest.Recorder {
	t.Helper()

	rec := providertest.Serve(t, "testdata", xs...)

	connectionstest.New(t, ideogram.ID, rec.Endpoint(""), secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			fn(ctx, c, ideogram.New())
		})

	return rec
}

func TestGenerateSendsAFormAndDownloadsEachImageWithoutTheKey(t *testing.T) {
	rec := run(
		t,
		func(ctx context.Context, c connections.Credential, a *ideogram.Adapter) {
			res, err := a.GenerateImages(ctx, c, req, 1<<20)
			if err != nil || len(res.Files) != 2 || res.Failed != 0 || !bytes.Equal(res.Files[1].Data, png) {
				t.Fatalf("result = %+v, %v", res, err)
			}
		},
		providertest.JSON(
			"POST",
			"/v2/image/generate/ideogram-4-5",
			auth,
			200,
			`{"generation_kind":"sampling","generation_id":"abc","seed":1,"data":[{"url":"{{ENDPOINT}}/e/1.png","is_image_safe":true},{"url":"{{ENDPOINT}}/e/2.png","is_image_safe":true}]}`,
		),
		providertest.Exchange{
			Method:      "GET",
			Path:        "/e/1.png",
			Absent:      []string{"Api-Key"},
			Status:      200,
			Body:        png,
			ContentType: "image/png",
		},
		providertest.Exchange{
			Method:      "GET",
			Path:        "/e/2.png",
			Absent:      []string{"Api-Key"},
			Status:      200,
			Body:        png,
			ContentType: "image/png",
		},
	)

	got := rec.Requests[0]
	if ct := got.Header.Get("Content-Type"); !strings.HasPrefix(ct, "multipart/form-data; boundary=") {
		t.Errorf("content type = %q", ct)
	}

	for _, want := range []string{`name="prompt"`, "a poster", `name="num_images"`, "\r\n2\r\n", `name="size"`, "1024x1024"} {
		if !strings.Contains(string(got.Body), want) {
			t.Errorf("form lacks %q:\n%s", want, got.Body)
		}
	}
}

func TestAnImageMarkedNotSafeIsAnImageThatDidNotArrive(t *testing.T) {
	run(t, func(ctx context.Context, c connections.Credential, a *ideogram.Adapter) {
		res, err := a.GenerateImages(ctx, c, req, 1<<20)
		if err != nil || len(res.Files) != 1 || res.Failed != 1 {
			t.Fatalf("result = %+v, %v", res, err)
		}

		if pe, ok := providers.AsError(res.Err); !ok || pe.Kind != providers.KindRefused {
			t.Fatalf("res.Err = %v, want a refusal", res.Err)
		}
	},
		providertest.JSON("POST", "/v2/image/generate/ideogram-4-5", auth, 200,
			`{"data":[{"url":"","is_image_safe":false},{"url":"{{ENDPOINT}}/e/2.png","is_image_safe":true}]}`),
		providertest.Exchange{Method: "GET", Path: "/e/2.png", Status: 200, Body: png, ContentType: "image/png"},
	)
}

func TestAnImageOnAHostTheConnectionDoesNotListIsRefused(t *testing.T) {
	one := req
	one.Count = 1

	rec := run(t, func(ctx context.Context, c connections.Credential, a *ideogram.Adapter) {
		_, err := a.GenerateImages(ctx, c, one, 1<<20)
		if !errors.Is(err, outbound.ErrDestination) {
			t.Fatalf("err = %v, want the destination error of the gate", err)
		}
	}, providertest.JSON("POST", "/v2/image/generate/ideogram-4-5", auth, 200, `{"data":[{"url":"https://ideogram.ai.evil.example.test/a.png","is_image_safe":true}]}`))

	if len(rec.Requests) != 1 {
		t.Fatalf("%d requests, want only the generation", len(rec.Requests))
	}
}

func TestAModelThatIsAPathIsRefusedBeforeARequest(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *ideogram.Adapter) {
		for _, m := range []string{"../x", "a/b", "ideogram-4-5/"} {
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
	for status, kind := range map[int]string{401: providers.KindAuth, 402: providers.KindBadRequest, 429: providers.KindRateLimited, 500: providers.KindUnavailable} {
		run(t, func(ctx context.Context, c connections.Credential, a *ideogram.Adapter) {
			_, err := a.GenerateImages(ctx, c, req, 1<<20)

			pe, ok := providers.AsError(err)
			if !ok || pe.Kind != kind {
				t.Fatalf("status %d: err = %v, want %s", status, err, kind)
			}

			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "ECHO") {
				t.Fatalf("the error holds the key or the body: %v", err)
			}
		}, providertest.JSON("POST", "/v2/image/generate/ideogram-4-5", auth, status, `{"error":"ECHO `+secret+`"}`))
	}
}
