package recraft_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/providertest"
	"github.com/AlexGalhardo/stuarty/service/providers/recraft"
)

// The answers below are written by hand from the documentation of the Recraft API (SDD-016 section 2.5, read on
// 2026-11-28): no key and no call to the real service was available, so nothing here was recorded from it.

const secret = "rc-SECRET-0123456789"

var (
	auth = map[string]string{"Authorization": "Bearer " + secret}
	png  = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 64)...)
	req  = provider.ImageRequest{Model: recraft.ModelV4, Prompt: "a logo", Size: "1024x1024", Count: 2}
)

func run(
	t *testing.T,
	fn func(ctx context.Context, c connections.Credential, a *recraft.Adapter),
	xs ...providertest.Exchange,
) *providertest.Recorder {
	t.Helper()

	rec := providertest.Serve(t, "testdata", xs...)

	connectionstest.New(t, recraft.ID, rec.Endpoint("/v1"), secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			fn(ctx, c, recraft.New())
		})

	return rec
}

func TestGenerateAsksForBase64PngAndReadsEachImage(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString(png)

	rec := run(t, func(ctx context.Context, c connections.Credential, a *recraft.Adapter) {
		res, err := a.GenerateImages(ctx, c, req, 1<<20)
		if err != nil || len(res.Files) != 2 || res.Failed != 0 || !bytes.Equal(res.Files[0].Data, png) {
			t.Fatalf("result = %+v, %v", res, err)
		}
	}, providertest.JSON("POST", "/v1/images/generations", auth, 200, `{"data":[{"b64_json":"`+b64+`"},{"b64_json":"`+b64+`"}],"credits":1}`))

	for _, want := range []string{`"response_format":"b64_json"`, `"image_format":"png"`, `"n":2`, `"model":"recraftv4_1"`, `"size":"1024x1024"`} {
		if !strings.Contains(rec.Body(0), want) {
			t.Errorf("body %s lacks %s", rec.Body(0), want)
		}
	}
}

func TestAnUndecodableOrOversizeImageIsOneThatDidNotArrive(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString(png)

	run(
		t,
		func(ctx context.Context, c connections.Credential, a *recraft.Adapter) {
			// None arrived: the batch fails with the error of the first, and the two images were made and charged.
			res, err := a.GenerateImages(ctx, c, req, 16)
			if pe, ok := providers.AsError(err); !ok || pe.Kind != providers.KindUnreadable || res.Billed != 2 {
				t.Fatalf("result = %+v, %v", res, err)
			}

			res, err = a.GenerateImages(ctx, c, req, 1<<20)
			if err != nil || len(res.Files) != 1 || res.Failed != 1 || res.Err == nil || res.Billed != 1 {
				t.Fatalf("result = %+v, %v", res, err)
			}
		},
		providertest.JSON(
			"POST",
			"/v1/images/generations",
			auth,
			200,
			`{"data":[{"b64_json":"%%%"},{"b64_json":"`+b64+`"}]}`,
		),
		providertest.JSON(
			"POST",
			"/v1/images/generations",
			auth,
			200,
			`{"data":[{"b64_json":"%%%"},{"b64_json":"`+b64+`"}]}`,
		),
	)
}

func TestMoreImagesThanAskedForAreNotKept(t *testing.T) {
	one := `{"b64_json":"` + base64.StdEncoding.EncodeToString(png) + `"}`

	run(t, func(ctx context.Context, c connections.Credential, a *recraft.Adapter) {
		res, err := a.GenerateImages(ctx, c, req, 1<<20)
		if err != nil || len(res.Files) != req.Count {
			t.Fatalf("%d files, %v; want %d", len(res.Files), err, req.Count)
		}
	}, providertest.JSON("POST", "/v1/images/generations", auth, 200, `{"data":[`+one+`,`+one+`,`+one+`]}`))
}

func TestAVectorModelIsNeverRequested(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *recraft.Adapter) {
		r := req
		r.Model = "recraftv3_vector"

		if _, err := a.GenerateImages(ctx, c, r, 1<<20); err == nil {
			t.Fatal("a vector model was requested")
		}
	})

	if len(rec.Requests) != 0 {
		t.Fatalf("%d requests were made", len(rec.Requests))
	}
}

func TestModelsReadTheAccountToProveTheKey(t *testing.T) {
	run(t, func(ctx context.Context, c connections.Credential, a *recraft.Adapter) {
		ms, err := a.Models(ctx, c)
		if err != nil || len(ms) != 2 {
			t.Fatalf("models = %v, %v", ms, err)
		}
	}, providertest.JSON("GET", "/v1/users/me", auth, 200, `{"credits":10}`))

	run(t, func(ctx context.Context, c connections.Credential, a *recraft.Adapter) {
		if _, err := a.Models(ctx, c); err == nil {
			t.Fatal("a refused key listed models")
		}
	}, providertest.JSON("GET", "/v1/users/me", auth, 401, `{"message":"bad key"}`))
}

func TestLimitsPerModel(t *testing.T) {
	a := recraft.New()

	if l := a.ImageLimits(recraft.ModelV3); l.MaxCount != 6 || len(l.Sizes) != 14 || l.Sizes[1] != "2048x1024" {
		t.Errorf("v3 limits = %+v", l)
	}

	if l := a.ImageLimits(recraft.ModelV4); l.MaxCount != 6 || len(l.Sizes) != 14 || l.Sizes[1] != "1536x768" {
		t.Errorf("v4 limits = %+v", l)
	}
}

func TestErrorsNeverCarryTheKeyOrTheBody(t *testing.T) {
	for status, kind := range map[int]string{401: providers.KindAuth, 429: providers.KindRateLimited, 500: providers.KindUnavailable, 400: providers.KindBadRequest} {
		run(t, func(ctx context.Context, c connections.Credential, a *recraft.Adapter) {
			_, err := a.GenerateImages(ctx, c, req, 1<<20)

			pe, ok := providers.AsError(err)
			if !ok || pe.Kind != kind {
				t.Fatalf("status %d: err = %v, want %s", status, err, kind)
			}

			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "ECHO") {
				t.Fatalf("the error holds the key or the body: %v", err)
			}
		}, providertest.JSON("POST", "/v1/images/generations", auth, status, `{"message":"ECHO `+secret+`"}`))
	}
}
