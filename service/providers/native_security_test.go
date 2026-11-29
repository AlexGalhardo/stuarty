package providers_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/bfl"
	"github.com/AlexGalhardo/stuarty/service/providers/elevenlabs"
	"github.com/AlexGalhardo/stuarty/service/providers/fal"
	"github.com/AlexGalhardo/stuarty/service/providers/higgsfield"
	"github.com/AlexGalhardo/stuarty/service/providers/ideogram"
	"github.com/AlexGalhardo/stuarty/service/providers/luma"
	"github.com/AlexGalhardo/stuarty/service/providers/providertest"
	"github.com/AlexGalhardo/stuarty/service/providers/recraft"
	"github.com/AlexGalhardo/stuarty/service/providers/replicate"
	"github.com/AlexGalhardo/stuarty/service/providers/runway"
	"github.com/AlexGalhardo/stuarty/service/providers/wire"
)

// The threat tests of epic 109 (SDD-007, the native providers of SDD-016 section 2.5). Every answer is written by
// hand from the documented formats of each API: nothing here was recorded from a real service, and no test
// reaches a network.

const nativeSecret = "native-SECRET-0123456789"

var nativePNG = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 64)...)

type nativeFlow struct {
	name string
	// kind is the connection kind and endpoint is the path appended to the fake server.
	kind, endpoint string
	// answers are the exchanges up to the one that names a file or an address.
	answers []providertest.Exchange
	// call makes the call of the adapter that the answers serve.
	call func(ctx context.Context, c connections.Credential) error
}

func jsonOK(method, path, body string) providertest.Exchange {
	return providertest.JSON(method, path, nil, 200, body)
}

const (
	rid  = "9b3c1f0e-1111-4222-8333-444455556666"
	evil = "https://evil.example.test/steal.bin"
)

func flowsNamingAForeignAddress() []nativeFlow {
	i := provider.ImageRequest{Prompt: "a fox", Size: "1024x1024", Count: 1}

	hi, fi, ri, li := i, i, i, i
	hi.Model, fi.Model = higgsfield.ImageModel, fal.ImageModel
	ri.Model, li.Model = replicate.ImageModel, luma.ImageModel
	bi := i
	bi.Model = "flux-2-pro"
	ii := i
	ii.Model = ideogram.Model

	adapterH, adapterF, adapterR := higgsfield.New(), fal.New(), replicate.New()
	adapterH.Interval, adapterF.Interval, adapterR.Interval = 1, 1, 1
	adapterL, adapterB := luma.New(), bfl.New()
	adapterL.Interval, adapterB.Interval = 1, 1

	img := func(f func(context.Context, connections.Credential) (providers.ImageResult, error)) func(context.Context, connections.Credential) error {
		return func(ctx context.Context, c connections.Credential) error { _, err := f(ctx, c); return err }
	}

	vid := func(f func(context.Context, connections.Credential) (providers.GeneratedFile, error)) func(context.Context, connections.Credential) error {
		return func(ctx context.Context, c connections.Credential) error { _, err := f(ctx, c); return err }
	}

	return []nativeFlow{
		{"higgsfield video", higgsfield.ID, "", []providertest.Exchange{
			jsonOK("GET", "/requests/"+rid+"/status", `{"status":"completed","video":{"url":"`+evil+`"}}`),
		}, vid(func(ctx context.Context, c connections.Credential) (providers.GeneratedFile, error) {
			return adapterH.Fetch(ctx, c, rid, 1<<20)
		})},
		{"higgsfield image", higgsfield.ID, "", []providertest.Exchange{
			jsonOK("POST", "/higgsfield-ai/soul/v2/standard", `{"request_id":"`+rid+`"}`),
			jsonOK("GET", "/requests/"+rid+"/status", `{"status":"completed","images":[{"url":"`+evil+`"}]}`),
		}, img(func(ctx context.Context, c connections.Credential) (providers.ImageResult, error) {
			return adapterH.GenerateImages(ctx, c, hi, 1<<20)
		})},
		{"fal video", fal.ID, "", []providertest.Exchange{
			jsonOK("GET", "/fal-ai/kling-video/requests/"+rid, `{"video":{"url":"`+evil+`"}}`),
		}, vid(func(ctx context.Context, c connections.Credential) (providers.GeneratedFile, error) {
			return adapterF.Fetch(ctx, c, rid+":fal-ai/kling-video", 1<<20)
		})},
		{"fal image", fal.ID, "", []providertest.Exchange{
			jsonOK("POST", "/fal-ai/flux/schnell", `{"request_id":"`+rid+`"}`),
			jsonOK("GET", "/fal-ai/flux/requests/"+rid+"/status", `{"status":"COMPLETED"}`),
			jsonOK("GET", "/fal-ai/flux/requests/"+rid, `{"images":[{"url":"`+evil+`"}]}`),
		}, img(func(ctx context.Context, c connections.Credential) (providers.ImageResult, error) {
			return adapterF.GenerateImages(ctx, c, fi, 1<<20)
		})},
		{"replicate video", replicate.ID, "/v1", []providertest.Exchange{
			jsonOK("GET", "/v1/predictions/"+rid, `{"id":"`+rid+`","status":"succeeded","output":"`+evil+`"}`),
		}, vid(func(ctx context.Context, c connections.Credential) (providers.GeneratedFile, error) {
			return adapterR.Fetch(ctx, c, rid, 1<<20)
		})},
		{"replicate image", replicate.ID, "/v1", []providertest.Exchange{
			jsonOK("POST", "/v1/models/black-forest-labs/flux-schnell/predictions", `{"id":"`+rid+`"}`),
			jsonOK("GET", "/v1/predictions/"+rid, `{"id":"`+rid+`","status":"succeeded","output":["`+evil+`"]}`),
		}, img(func(ctx context.Context, c connections.Credential) (providers.ImageResult, error) {
			return adapterR.GenerateImages(ctx, c, ri, 1<<20)
		})},
		{"runway video", runway.ID, "", []providertest.Exchange{
			jsonOK("GET", "/v1/tasks/"+rid, `{"id":"`+rid+`","status":"SUCCEEDED","output":["`+evil+`"]}`),
		}, vid(func(ctx context.Context, c connections.Credential) (providers.GeneratedFile, error) {
			return runway.New().Fetch(ctx, c, rid, 1<<20)
		})},
		{"luma video", luma.ID, "", []providertest.Exchange{
			jsonOK("GET", "/v1/generations/"+rid, `{"id":"`+rid+`","state":"completed","output":[{"url":"`+evil+`"}]}`),
		}, vid(func(ctx context.Context, c connections.Credential) (providers.GeneratedFile, error) {
			return adapterL.Fetch(ctx, c, rid, 1<<20)
		})},
		{"luma image", luma.ID, "", []providertest.Exchange{
			jsonOK("POST", "/v1/generations", `{"id":"`+rid+`"}`),
			jsonOK("GET", "/v1/generations/"+rid, `{"id":"`+rid+`","state":"completed","output":[{"url":"`+evil+`"}]}`),
		}, img(func(ctx context.Context, c connections.Credential) (providers.ImageResult, error) {
			return adapterL.GenerateImages(ctx, c, li, 1<<20)
		})},
		{"bfl image", bfl.ID, "", []providertest.Exchange{
			jsonOK("POST", "/v1/flux-2-pro", `{"id":"`+rid+`","polling_url":"{{ENDPOINT}}/v1/get_result?id=`+rid+`"}`),
			jsonOK("GET", "/v1/get_result?id="+rid, `{"id":"`+rid+`","status":"Ready","result":{"sample":"`+evil+`"}}`),
		}, img(func(ctx context.Context, c connections.Credential) (providers.ImageResult, error) {
			return adapterB.GenerateImages(ctx, c, bi, 1<<20)
		})},
		{"ideogram image", ideogram.ID, "", []providertest.Exchange{
			jsonOK("POST", "/v2/image/generate/ideogram-4-5", `{"data":[{"url":"`+evil+`","is_image_safe":true}]}`),
		}, img(func(ctx context.Context, c connections.Credential) (providers.ImageResult, error) {
			return ideogram.New().GenerateImages(ctx, c, ii, 1<<20)
		})},
	}
}

// TestSecurity_T189_AProviderAnswerCannotSteerARequestOrADownload: a result address that names a host the
// connection does not list is refused by the gate, no request is made to it, and the key is sent to no other host.
func TestSecurity_T189_AProviderAnswerCannotSteerARequestOrADownload(t *testing.T) {
	for _, f := range flowsNamingAForeignAddress() {
		t.Run(f.name, func(t *testing.T) {
			rec := providertest.Serve(t, "testdata", f.answers...)

			var err error

			connectionstest.New(t, f.kind, rec.Endpoint(f.endpoint), nativeSecret).Do(t,
				func(ctx context.Context, c connections.Credential) { err = f.call(ctx, c) })

			if !errors.Is(err, outbound.ErrDestination) {
				t.Fatalf("err = %v, want the destination error of the gate", err)
			}

			for _, r := range rec.Requests {
				if strings.Contains(r.Path, "steal") {
					t.Fatalf("the address of the answer was requested: %s", r.Path)
				}
			}
		})
	}
}

// TestSecurity_T189_BflPollingAddressesAreCheckedBeforeTheKeyIsSent covers the one provider whose documentation
// says to use the address the answer names: only its own host and the two regional hosts, over https.
func TestSecurity_T189_BflPollingAddressesAreCheckedBeforeTheKeyIsSent(t *testing.T) {
	for _, evilPoll := range []string{
		"https://evil.example.test/v1/get_result?id=1", "https://api.bfl.ai.evil.example.test/v1/get_result?id=1",
		"https://user:pw@api.bfl.ai/v1/get_result?id=1", "http://api.bfl.ai/v1/get_result?id=1", "https://api.bfl.ai:8443/v1/get_result?id=1",
		"{{ENDPOINT}}/admin", "{{ENDPOINT}}/v1/../admin", "{{ENDPOINT}}/v1/%2e%2e/admin", "{{ENDPOINT}}/v1/a%2f..%2fb",
	} {
		rec := providertest.Serve(t, "testdata",
			jsonOK("POST", "/v1/flux-2-pro", `{"id":"`+rid+`","polling_url":"`+evilPoll+`"}`))

		a := bfl.New()

		connectionstest.New(t, bfl.ID, rec.Endpoint(""), nativeSecret).
			Do(t, func(ctx context.Context, c connections.Credential) {
				_, err := a.GenerateImages(
					ctx,
					c,
					provider.ImageRequest{Model: "flux-2-pro", Prompt: "x", Size: "1024x1024"},
					1<<20,
				)
				if pe, ok := providers.AsError(err); !ok || pe.Kind != providers.KindUnreadable {
					t.Errorf("%s: err = %v, want unreadable", evilPoll, err)
				}
			})

		if len(rec.Requests) != 1 {
			t.Errorf("%s: %d requests, want only the submission", evilPoll, len(rec.Requests))
		}
	}
}

// mediaServer answers GET /f with the given type and body, and GET /r with a redirect to the watcher.
func mediaServer(t *testing.T, contentType string, body []byte, watcher *httptest.Server) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/r" {
			http.Redirect(w, r, watcher.URL+"/stolen", http.StatusFound)

			return
		}

		if r.Header.Get("Authorization") != "" || r.Header.Get("x-key") != "" {
			t.Errorf("a credential was sent to the media host: %v", r.Header)
		}

		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(body)
	}))

	t.Cleanup(srv.Close)

	return srv
}

// TestSecurity_T190_AGeneratedFileIsBoundedTypedAndNeverFollowedElsewhere: the download carries no credential,
// follows no redirect, and refuses a body that is too long, an HTML page or a JSON error where a file was named.
func TestSecurity_T190_AGeneratedFileIsBoundedTypedAndNeverFollowedElsewhere(t *testing.T) {
	var (
		mu     sync.Mutex
		stolen []string
	)

	watcher := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		stolen = append(stolen, r.URL.Path)
	}))
	defer watcher.Close()

	media := mediaServer(t, "image/png", nativePNG, watcher)
	html := mediaServer(t, "text/html", []byte("<html>"), watcher)
	typed := mediaServer(t, "application/octet-stream", nativePNG, watcher)

	connectionstest.New(t, "higgsfield", media.URL, nativeSecret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			if got, err := wire.Media(
				ctx,
				c,
				media.URL+"/f",
				1<<20,
				"image/",
			); err != nil ||
				!bytes.Equal(got, nativePNG) {
				t.Fatalf("a good file: %d bytes, %v", len(got), err)
			}

			if _, err := wire.Media(ctx, c, media.URL+"/f", 8, "image/"); err == nil {
				t.Error("a file over the limit was taken")
			}

			if _, err := wire.Media(ctx, c, media.URL+"/f", 1<<20, "video/"); err == nil {
				t.Error("an image was taken as a video")
			}

			if _, err := wire.Media(ctx, c, media.URL+"/r", 1<<20, "image/"); err == nil {
				t.Error("a redirect was followed")
			}

			if _, err := wire.Media(ctx, c, "ftp://127.0.0.1/f", 1<<20, "image/"); err == nil {
				t.Error("a scheme that is not http(s) was fetched")
			}

			if _, err := wire.Media(
				ctx,
				c,
				"https://user:pw@"+strings.TrimPrefix(media.URL, "http://")+"/f",
				1<<20,
				"image/",
			); err == nil {
				t.Error("an address with a password was fetched")
			}
		})

	connectionstest.New(t, "higgsfield", html.URL, nativeSecret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			if _, err := wire.Media(ctx, c, html.URL+"/f", 1<<20, "image/"); err == nil {
				t.Error("an HTML page was taken as an image")
			}
		})

	connectionstest.New(t, "higgsfield", typed.URL, nativeSecret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			if _, err := wire.Media(ctx, c, typed.URL+"/f", 1<<20, "image/"); err != nil {
				t.Errorf("an octet-stream body is for the signature check to judge: %v", err)
			}
		})

	mu.Lock()
	defer mu.Unlock()

	if len(stolen) != 0 {
		t.Fatalf("the redirect target was reached: %v", stolen)
	}
}

type nativeCall struct {
	name, kind, endpoint, path string
	call                       func(ctx context.Context, c connections.Credential) error
}

func nativeCalls() []nativeCall {
	v := provider.VideoRequest{Prompt: "a boat", Seconds: 5, Aspect: "16:9"}
	i := provider.ImageRequest{Prompt: "a fox", Size: "1024x1024", Count: 1}
	vr := provider.VoiceRequest{Text: "hello", Voice: "voice1", Format: "mp3", Model: "m"}

	v1, v2, v3, v4, v5 := v, v, v, v, v
	v1.Model, v2.Model, v3.Model, v4.Model, v5.Model = higgsfield.VideoModel, fal.VideoModel, replicate.VideoModel, runway.Model, luma.VideoModel
	i1, i2, i3, i4, i5, i6, i7 := i, i, i, i, i, i, i
	i1.Model, i2.Model, i3.Model, i4.Model, i5.Model, i6.Model, i7.Model =
		higgsfield.ImageModel, fal.ImageModel, replicate.ImageModel, luma.ImageModel, "flux-2-pro", ideogram.Model, recraft.ModelV4

	sub := func(f func(context.Context, connections.Credential) (string, error)) func(context.Context, connections.Credential) error {
		return func(ctx context.Context, c connections.Credential) error { _, err := f(ctx, c); return err }
	}

	gen := func(f func(context.Context, connections.Credential) (providers.ImageResult, error)) func(context.Context, connections.Credential) error {
		return func(ctx context.Context, c connections.Credential) error { _, err := f(ctx, c); return err }
	}

	return []nativeCall{
		{
			"higgsfield video",
			higgsfield.ID,
			"",
			"/kling-video/v3.0/pro/text-to-video",
			sub(func(ctx context.Context, c connections.Credential) (string, error) {
				return higgsfield.New().Submit(ctx, c, v1, nil)
			}),
		},
		{
			"fal video",
			fal.ID,
			"",
			"/fal-ai/kling-video/v2.5-turbo/pro/text-to-video",
			sub(func(ctx context.Context, c connections.Credential) (string, error) {
				return fal.New().Submit(ctx, c, v2, nil)
			}),
		},
		{
			"replicate video",
			replicate.ID,
			"/v1",
			"/v1/models/kwaivgi/kling-v2.5-turbo-pro/predictions",
			sub(func(ctx context.Context, c connections.Credential) (string, error) {
				return replicate.New().Submit(ctx, c, v3, nil)
			}),
		},
		{
			"runway video",
			runway.ID,
			"",
			"/v1/text_to_video",
			sub(func(ctx context.Context, c connections.Credential) (string, error) {
				return runway.New().Submit(ctx, c, v4, nil)
			}),
		},
		{
			"luma video",
			luma.ID,
			"",
			"/v1/generations",
			sub(func(ctx context.Context, c connections.Credential) (string, error) {
				return luma.New().Submit(ctx, c, v5, nil)
			}),
		},
		{
			"higgsfield image",
			higgsfield.ID,
			"",
			"/higgsfield-ai/soul/v2/standard",
			gen(func(ctx context.Context, c connections.Credential) (providers.ImageResult, error) {
				return higgsfield.New().GenerateImages(ctx, c, i1, 1<<20)
			}),
		},
		{
			"fal image",
			fal.ID,
			"",
			"/fal-ai/flux/schnell",
			gen(func(ctx context.Context, c connections.Credential) (providers.ImageResult, error) {
				return fal.New().GenerateImages(ctx, c, i2, 1<<20)
			}),
		},
		{
			"replicate image",
			replicate.ID,
			"/v1",
			"/v1/models/black-forest-labs/flux-schnell/predictions",
			gen(func(ctx context.Context, c connections.Credential) (providers.ImageResult, error) {
				return replicate.New().GenerateImages(ctx, c, i3, 1<<20)
			}),
		},
		{
			"luma image",
			luma.ID,
			"",
			"/v1/generations",
			gen(func(ctx context.Context, c connections.Credential) (providers.ImageResult, error) {
				return luma.New().GenerateImages(ctx, c, i4, 1<<20)
			}),
		},
		{
			"bfl image",
			bfl.ID,
			"",
			"/v1/flux-2-pro",
			gen(func(ctx context.Context, c connections.Credential) (providers.ImageResult, error) {
				return bfl.New().GenerateImages(ctx, c, i5, 1<<20)
			}),
		},
		{
			"ideogram image",
			ideogram.ID,
			"",
			"/v2/image/generate/ideogram-4-5",
			gen(func(ctx context.Context, c connections.Credential) (providers.ImageResult, error) {
				return ideogram.New().GenerateImages(ctx, c, i6, 1<<20)
			}),
		},
		{
			"recraft image",
			recraft.ID,
			"/v1",
			"/v1/images/generations",
			gen(func(ctx context.Context, c connections.Credential) (providers.ImageResult, error) {
				return recraft.New().GenerateImages(ctx, c, i7, 1<<20)
			}),
		},
		{
			"elevenlabs voice",
			elevenlabs.ID,
			"",
			"/v1/text-to-speech/voice1?output_format=mp3_44100_128",
			func(ctx context.Context, c connections.Credential) error {
				_, err := elevenlabs.New().GenerateVoice(ctx, c, vr, 1<<20)

				return err
			},
		},
	}
}

// TestSecurity_T191_TheKeyAndTheErrorBodyOfAnyNativeProviderNeverLeave: whatever a provider (or a server that
// speaks its protocol) puts in a failing answer, including the key it was sent, the error is a kind and a status.
func TestSecurity_T191_TheKeyAndTheErrorBodyOfAnyNativeProviderNeverLeave(t *testing.T) {
	for _, tc := range nativeCalls() {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write(
					[]byte(
						`{"error":{"code":"` + nativeSecret + `","type":"` + nativeSecret + `"},"detail":"ECHO ` + nativeSecret + `"}`,
					),
				)
			}))
			defer srv.Close()

			connectionstest.New(t, tc.kind, srv.URL+tc.endpoint, nativeSecret).
				Do(t, func(ctx context.Context, c connections.Credential) {
					err := tc.call(ctx, c)

					pe, ok := providers.AsError(err)
					if !ok || pe.Kind != providers.KindUnavailable {
						t.Fatalf("err = %v, want unavailable", err)
					}

					if strings.Contains(err.Error(), nativeSecret) || strings.Contains(err.Error(), "ECHO") ||
						strings.Contains(pe.Code, nativeSecret) {
						t.Fatalf("the error carries the key or the body: %+v", pe)
					}
				})
		})
	}
}

// TestSecurity_T192_AVideoTaskIsNeverSubmittedAgainByAReadACancelOrAResume: with a task id in hand, Poll, Fetch and
// Cancel of every video adapter ask for that task only, and never reach the endpoint that starts one. The job
// stores the id before it polls and a restart resumes at Poll (SDD-016 section 6.4), so one submission is one charge.
func TestSecurity_T192_AVideoTaskIsNeverSubmittedAgainByAReadACancelOrAResume(t *testing.T) {
	cases := []struct {
		kind, endpoint, task string
		submitPath           string
		a                    providers.VideoGenerator
	}{
		{higgsfield.ID, "", rid, "/kling-video/v3.0/pro/text-to-video", higgsfield.New()},
		{fal.ID, "", rid + ":fal-ai/kling-video", "/fal-ai/kling-video/v2.5-turbo/pro/text-to-video", fal.New()},
		{replicate.ID, "/v1", rid, "/v1/models/kwaivgi/kling-v2.5-turbo-pro/predictions", replicate.New()},
		{runway.ID, "", rid, "/v1/text_to_video", runway.New()},
		{luma.ID, "", rid, "/v1/generations", luma.New()},
	}

	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			var (
				mu   sync.Mutex
				seen []string
			)

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				seen = append(seen, r.Method+" "+r.URL.Path)
				mu.Unlock()

				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"status":"IN_PROGRESS"}`))
			}))
			defer srv.Close()

			connectionstest.New(t, tc.kind, srv.URL+tc.endpoint, nativeSecret).
				Do(t, func(ctx context.Context, c connections.Credential) {
					_, _ = tc.a.Poll(ctx, c, tc.task)
					_, _ = tc.a.Fetch(ctx, c, tc.task, 1<<20)
					_, _ = tc.a.Cancel(ctx, c, tc.task)
				})

			mu.Lock()
			defer mu.Unlock()

			for _, s := range seen {
				if s == "POST "+tc.submitPath {
					t.Fatalf("a resume, a read or a cancel submitted a task: %v", seen)
				}
			}
		})
	}
}

// TestSecurity_T193_AModelOrATaskIdTypedByAPersonNeverBecomesAnotherPath: the id of a model or of a task becomes a
// path at Higgsfield, fal.ai and Replicate, so an id with a dot segment, an empty segment or a query is refused
// before any request.
func TestSecurity_T193_AModelOrATaskIdTypedByAPersonNeverBecomesAnotherPath(t *testing.T) {
	for _, id := range []string{"", "..", "../x", "a/../b", "a//b", "/a", "a/", "a/./b", "a?b", "a#b", "a b", "a%2e%2e/b"} {
		if p, ok := wire.ModelPath(
			id,
		); ok &&
			(strings.Contains(p, "..") || strings.Contains(p, "//") || strings.ContainsAny(p, "?# %")) {
			t.Errorf("%q became the path %q", id, p)
		}
	}

	for _, id := range []string{"..", "../x", "a//b", "/a", "a/./b", "", "a%2e%2e/b", "a?b", "a b"} {
		if _, ok := wire.ModelPath(id); ok {
			t.Errorf("%q was accepted as a path", id)
		}
	}

	// At Higgsfield a model id is the whole path, so one that names another operation of the API is refused too.
	rec := providertest.Serve(t, "testdata")

	connectionstest.New(t, higgsfield.ID, rec.Endpoint(""), nativeSecret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			for _, id := range []string{"requests/" + rid + "/cancel", "Requests/x", "estimate/higgsfield-ai/soul", "requests"} {
				req := provider.ImageRequest{Model: id, Prompt: "x", Count: 1}
				if _, err := higgsfield.New().GenerateImages(ctx, c, req, 1<<20); err == nil {
					t.Errorf("the model %q was requested", id)
				}
			}
		})

	if len(rec.Requests) != 0 {
		t.Errorf("%d requests were made", len(rec.Requests))
	}
}
