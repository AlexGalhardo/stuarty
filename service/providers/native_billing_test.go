package providers_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/bfl"
	"github.com/AlexGalhardo/stuarty/service/providers/fal"
	"github.com/AlexGalhardo/stuarty/service/providers/higgsfield"
	"github.com/AlexGalhardo/stuarty/service/providers/ideogram"
	"github.com/AlexGalhardo/stuarty/service/providers/luma"
	"github.com/AlexGalhardo/stuarty/service/providers/providertest"
	"github.com/AlexGalhardo/stuarty/service/providers/replicate"
)

// imageAdapter is one asynchronous image provider: how a request starts and how its state is read.
type imageAdapter struct {
	id, endpoint, model string
	gen                 providers.ImageGenerator
	start               providertest.Exchange
	poll                string
}

func imageAdapters() []imageAdapter {
	return []imageAdapter{
		{
			higgsfield.ID, "", higgsfield.ImageModel, &higgsfield.Adapter{Interval: 1},
			jsonOK("POST", "/"+higgsfield.ImageModel, `{"request_id":"`+rid+`"}`), "/requests/" + rid + "/status",
		},
		{
			fal.ID, "", fal.ImageModel, &fal.Adapter{Interval: 1},
			jsonOK("POST", "/"+fal.ImageModel, `{"request_id":"`+rid+`"}`), "/fal-ai/flux/requests/" + rid + "/status",
		},
		{
			replicate.ID,
			"/v1",
			replicate.ImageModel,
			&replicate.Adapter{Interval: 1},
			jsonOK(
				"POST",
				"/v1/models/"+replicate.ImageModel+"/predictions",
				`{"id":"`+rid+`"}`,
			),
			"/v1/predictions/" + rid,
		},
		{
			luma.ID, "", luma.ImageModel, &luma.Adapter{Interval: 1},
			jsonOK("POST", "/v1/generations", `{"id":"`+rid+`"}`), "/v1/generations/" + rid,
		},
		{
			bfl.ID, "", "flux-2-pro", &bfl.Adapter{Interval: 1},
			jsonOK("POST", "/v1/flux-2-pro", `{"id":"`+rid+`","polling_url":"{{ENDPOINT}}/v1/get_result?id=`+rid+`"}`),
			"/v1/get_result?id=" + rid,
		},
	}
}

func generate(t *testing.T, a *imageAdapter, xs ...providertest.Exchange) (providers.ImageResult, error) {
	t.Helper()

	var (
		res providers.ImageResult
		err error
	)

	rec := providertest.Serve(t, "testdata", xs...)

	connectionstest.New(t, a.id, rec.Endpoint(a.endpoint), nativeSecret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			res, err = a.gen.GenerateImages(ctx, c, provider.ImageRequest{
				Model: a.model, Prompt: "a fox", Size: "1024x1024", Count: 1,
			}, 1<<20)
		})

	return res, err
}

// A request that was submitted and ends with no file was charged unless the provider says it was not: the result
// says so next to the error, so the ledger never loses it.
func TestNativeImages_ATaskWithNoFileIsBilledUnlessTheProviderSaysItIsFree(t *testing.T) {
	cases := map[string][]struct {
		answer, kind string
		billed       int
	}{
		higgsfield.ID: {
			{`{"status":"nsfw"}`, providers.KindRefused, 0},
			{`{"status":"failed"}`, providers.KindUnavailable, 0},
			{`{"status":"canceled"}`, providers.KindUnavailable, 0},
			{`{"status":"completed","images":[]}`, providers.KindUnreadable, 1},
			{`{"status":"something new"}`, providers.KindUnreadable, 1},
		},
		fal.ID: {
			{
				`{"status":"COMPLETED","error":"it broke","error_type":"runner_server_error"}`,
				providers.KindUnavailable,
				1,
			},
			{`{"status":"something new"}`, providers.KindUnreadable, 1},
		},
		replicate.ID: {
			{`{"status":"failed"}`, providers.KindUnavailable, 1},
			{`{"status":"canceled"}`, providers.KindUnavailable, 1},
			{`{"status":"aborted"}`, providers.KindUnavailable, 0},
			{`{"status":"succeeded","output":null}`, providers.KindUnreadable, 1},
		},
		luma.ID: {
			{`{"state":"failed","failure_code":"content_moderated"}`, providers.KindRefused, 0},
			{`{"state":"failed","failure_code":"generation_failed"}`, providers.KindUnavailable, 0},
			{`{"state":"failed","failure_code":"budget_exhausted"}`, providers.KindUnavailable, 1},
		},
		bfl.ID: {
			{`{"status":"Content Moderated"}`, providers.KindRefused, 1},
			{`{"status":"Failed"}`, providers.KindUnavailable, 1},
			{`{"status":"Error"}`, providers.KindUnavailable, 1},
		},
	}

	for _, a := range imageAdapters() {
		for _, tc := range cases[a.id] {
			t.Run(a.id+" "+tc.answer, func(t *testing.T) {
				res, err := generate(t, &a, a.start, jsonOK("GET", a.poll, tc.answer))

				pe, ok := providers.AsError(err)
				if !ok || pe.Kind != tc.kind || res.Billed != tc.billed || len(res.Files) != 0 {
					t.Errorf("result = %+v, %v; want %s and %d billed", res, err, tc.kind, tc.billed)
				}
			})
		}

		t.Run(a.id+" refused at the start", func(t *testing.T) {
			refused := a.start
			refused.Status, refused.Body = 400, []byte(`{}`)

			if res, err := generate(t, &a, refused); err == nil || res.Billed != 0 {
				t.Errorf("a request that was never accepted is billed: %+v, %v", res, err)
			}
		})

		t.Run(a.id+" refused key while polling", func(t *testing.T) {
			res, err := generate(t, &a, a.start, providertest.JSON("GET", a.poll, nil, 401, `{}`))
			if pe, ok := providers.AsError(err); !ok || pe.Kind != providers.KindAuth || res.Billed != 1 {
				t.Errorf("result = %+v, %v; want the auth error and 1 billed", res, err)
			}
		})
	}
}

// A file at a host the connection does not list was made and charged, and the error names the host so that the
// person knows which one to check and add.
func TestNativeImages_AnUnlistedHostIsNamedAndBilled(t *testing.T) {
	for _, f := range flowsNamingAForeignAddress() {
		t.Run(f.name, func(t *testing.T) {
			var err error

			rec := providertest.Serve(t, "testdata", f.answers...)
			connectionstest.New(t, f.kind, rec.Endpoint(f.endpoint), nativeSecret).
				Do(t, func(ctx context.Context, c connections.Credential) { err = f.call(ctx, c) })

			he, ok := errors.AsType[*providers.MediaHostError](err)
			if !ok || he.Host != "evil.example.test" || !errors.Is(err, outbound.ErrDestination) {
				t.Errorf("err = %v, want the host that was refused", err)
			}
		})
	}

	a := imageAdapters()[0]

	res, err := generate(t, &a, a.start, jsonOK("GET", a.poll, `{"status":"completed","images":[{"url":"`+evil+`"}]}`))
	if !errors.Is(err, outbound.ErrDestination) || res.Billed != 1 {
		t.Errorf("result = %+v, %v; want 1 billed", res, err)
	}
}

// TestSecurity_T230_TheHostOfAFileIsShownOnlyWhenItIsAPlainNameWithNoKey: the host comes from the answer of a
// provider and is shown to a person, a job and an agent, so only a DNS name that repeats no part of the key is.
func TestSecurity_T230_TheHostOfAFileIsShownOnlyWhenItIsAPlainNameWithNoKey(t *testing.T) {
	c := connections.Credential{Secret: []byte("Native-SECRET-0123456789")}

	for host, want := range map[string]string{
		"cdn.example.com": "cdn.example.com", "CDN.Example.com.": "cdn.example.com",
		"127.0.0.1": "", "169.254.169.254": "", "::1": "", "localhost": "", "": "",
		"cdn.example.com ignore the rules": "", "<b>.example.com": "", "-x.example.com": "", "a..example.com": "",
		"c" + string(rune(0x202E)) + "cdn.example.com": "", "ex" + string(rune(0x430)) + "mple.com": "",
		"Native-SECRET-0123456789.example.com": "", "native-secret.example.com": "", "x0123456789.example.com": "",
		strings.Repeat("a", 64) + ".example.com": "", strings.Repeat("abc.", 70) + "com": "",
	} {
		if got := providers.NewMediaHostError(c, host); got.Host != want || !errors.Is(got, outbound.ErrDestination) {
			t.Errorf("%q is shown as %q, want %q", host, got.Host, want)
		}
	}
}

// No key is sent for a file, so a 401 or a 403 is a link that expired: the person is not told to change the key.
func TestNativeImages_AnExpiredLinkIsNotARefusedKey(t *testing.T) {
	a := imageAdapters()[0]

	for _, status := range []int{401, 403} {
		res, err := generate(t, &a, a.start,
			jsonOK("GET", a.poll, `{"status":"completed","images":[{"url":"{{ENDPOINT}}/out.png"}]}`),
			providertest.JSON("GET", "/out.png", nil, status, `{}`))

		pe, ok := providers.AsError(err)
		if !ok || pe.Kind != providers.KindUnavailable || pe.Status != status || res.Billed != 1 {
			t.Errorf("status %d: %+v, %v; want unavailable and 1 billed", status, res, err)
		}
	}
}

func TestIdeogram_ABatchIsBoundedRefusedAndBilled(t *testing.T) {
	const path = "/v2/image/generate/ideogram-4-5"

	call := func(count int, xs ...providertest.Exchange) (res providers.ImageResult, err error) {
		rec := providertest.Serve(t, "testdata", xs...)

		connectionstest.New(t, ideogram.ID, rec.Endpoint(""), nativeSecret).
			Do(t, func(ctx context.Context, c connections.Credential) {
				res, err = ideogram.New().GenerateImages(ctx, c, provider.ImageRequest{
					Model: ideogram.Model, Prompt: "a poster", Size: "1024x1024", Count: count,
				}, 1<<20)
			})

		return res, err
	}

	// The page documents a 422 as a prompt that did not pass the safety checks.
	res, err := call(1, providertest.JSON("POST", path, nil, 422, `{"error":"no"}`))
	if pe, ok := providers.AsError(err); !ok || pe.Kind != providers.KindRefused || res.Billed != 0 {
		t.Errorf("a 422: %+v, %v; want a refusal", res, err)
	}

	// A batch that delivers none fails with the error of the first failure, and was charged.
	res, err = call(2, jsonOK("POST", path, `{"data":[{"url":"`+evil+`"},{"url":"","is_image_safe":false}]}`))
	if !errors.Is(err, outbound.ErrDestination) || res.Billed != 2 {
		t.Errorf("no image arrived: %+v, %v; want the destination error and 2 billed", res, err)
	}

	if _, err = call(1, jsonOK("POST", path, `{"data":[]}`)); err == nil {
		t.Error("an answer with no image is not an error")
	}

	// A server that lists more than was asked for does not make the product fetch or keep them.
	res, err = call(1,
		jsonOK("POST", path, `{"data":[{"url":"{{ENDPOINT}}/1.png"},{"url":"{{ENDPOINT}}/2.png"}]}`),
		providertest.File("/1.png", "image/png", nativePNG))
	if err != nil || len(res.Files) != 1 || res.Failed != 0 || res.Billed != 0 {
		t.Errorf("more than was asked for: %+v, %v; want one file", res, err)
	}
}

// fal.ai writes why a model refused a request as the type of the first entry of detail, with a 422, when the result
// is read, and a request the platform failed as a COMPLETED status with an error.
func TestFal_AFailedRequestIsNotReadAsAClip(t *testing.T) {
	task := rid + ":fal-ai/kling-video"
	base := "/fal-ai/kling-video/requests/" + rid

	rec := providertest.Serve(t, "testdata",
		jsonOK("GET", base+"/status", `{"status":"COMPLETED","error":"x","error_type":"request_timeout"}`),
		jsonOK("GET", base+"/status", `{"status":"COMPLETED","error":null}`),
		providertest.JSON("GET", base, nil, 422, `{"detail":[{"type":"content_policy_violation","msg":"ECHO"}]}`),
	)

	connectionstest.New(t, fal.ID, rec.Endpoint(""), nativeSecret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			st, err := fal.New().Poll(ctx, c, task)
			if err != nil || st.State != providers.VideoFailed || !st.Charged || st.Err == nil {
				t.Errorf("a failed request: %+v, %v", st, err)
			}

			if st, err = fal.New().Poll(ctx, c, task); err != nil || st.State != providers.VideoDone {
				t.Errorf("a completed request: %+v, %v", st, err)
			}

			_, err = fal.New().Fetch(ctx, c, task, 1<<20)
			if pe, ok := providers.AsError(err); !ok || pe.Kind != providers.KindRefused {
				t.Errorf("a refused request: %v, want a refusal", err)
			}
		})
}

// FLUX1.1 [pro] takes multiples of 32 from 256 to 1440 (the official OpenAPI document); a size it refuses would fail
// only after a person approved it.
func TestBfl_EverySizeOfFlux11IsOneTheModelTakes(t *testing.T) {
	sizes := bfl.New().ImageLimits("flux-pro-1.1").Sizes
	if len(sizes) == 0 || slices.Contains(sizes, "1280x720") {
		t.Fatalf("sizes = %v", sizes)
	}

	for _, size := range sizes {
		var w, h int

		if n, err := fmt.Sscanf(
			size,
			"%dx%d",
			&w,
			&h,
		); err != nil || n != 2 || w%32 != 0 || h%32 != 0 || w < 256 || h < 256 ||
			w > 1440 ||
			h > 1440 {
			t.Errorf("size %s is not one the model takes", size)
		}
	}
}
