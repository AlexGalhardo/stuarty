package providers_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
	"github.com/AlexGalhardo/stuarty/service/providers"
)

// Every status a submission can be answered with, on every provider (SDD-016 section 6.7). A 4xx is a refusal and
// costs nothing. A redirect is not followed and does not say that nothing was started, and neither does a 5xx,
// except at fal.ai, whose documentation says that a failure answered with a 5xx is free.
func TestImageSubmit_EveryStatusIsCountedOnEveryProvider(t *testing.T) {
	for _, spec := range submitSpecs() {
		for status, lost := range map[int]bool{
			301: true, 302: true, 303: true, 307: true, 308: true,
			400: false, 401: false, 402: false, 403: false, 404: false, 408: false, 409: false, 422: false, 429: false,
			500: spec.name != "fal", 502: spec.name != "fal", 503: spec.name != "fal", 504: spec.name != "fal",
		} {
			t.Run(spec.name+"/"+strconv.Itoa(status), func(t *testing.T) {
				checkSubmission(t, spec.name, answerMode{status: status, body: `{}`, location: "/again"}, lost)
			})
		}
	}
}

// checkUnsent asks for the image at an address where no request can be sent, through both entry points.
func checkUnsent(t *testing.T, name, endpoint string) {
	t.Helper()

	f := flowByName(t, name)

	connectionstest.New(t, f.kind, endpoint+f.prefix, f.secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			_, err := f.adapter().SubmitImage(ctx, c, f.req)
			if _, lost := errors.AsType[*providers.SubmittedError](err); err == nil || lost {
				t.Errorf("SubmitImage = %v (lost %v); want a failure that costs nothing", err, lost)
			}

			if res, gerr := f.adapter().GenerateImages(ctx, c, f.req, 1<<20); gerr == nil || res.Billed != 0 {
				t.Errorf("GenerateImages = %+v, %v; want an error and nothing billed", res, gerr)
			}
		})
}

// A request that never had a connection to leave on was not sent, so it certainly cost nothing: a refused
// connection, and a TLS handshake that fails.
func TestImageSubmit_ARequestWithNoConnectionCostsNothing(t *testing.T) {
	for _, spec := range submitSpecs() {
		t.Run(spec.name+"/refused", func(t *testing.T) {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}

			addr := l.Addr().String()
			if err := l.Close(); err != nil {
				t.Fatal(err)
			}

			checkUnsent(t, spec.name, "http://"+addr)
		})

		t.Run(spec.name+"/tls", func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Error("a request was sent without TLS")
			}))
			t.Cleanup(srv.Close)

			checkUnsent(t, spec.name, strings.Replace(srv.URL, "http://", "https://", 1))
		})
	}
}

// The end of the context costs nothing before the request leaves, and may have cost once the provider has it.
func TestImageSubmit_TheEndOfTheContextCountsFromTheMomentTheRequestLeaves(t *testing.T) {
	for _, spec := range submitSpecs() {
		t.Run(spec.name, func(t *testing.T) {
			f := flowByName(t, spec.name)
			release := make(chan struct{})

			var (
				hits atomic.Int32
				stop atomic.Pointer[context.CancelFunc]
			)

			srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				hits.Add(1)
				(*stop.Load())()
				<-release
			}))
			t.Cleanup(srv.Close)
			t.Cleanup(func() { close(release) })

			connectionstest.New(t, f.kind, srv.URL+f.prefix, f.secret).
				Do(t, func(ctx context.Context, c connections.Credential) {
					ended, cancel := context.WithCancel(ctx)
					cancel()

					_, err := f.adapter().SubmitImage(ended, c, f.req)
					if _, lost := errors.AsType[*providers.SubmittedError](
						err,
					); err == nil || lost ||
						hits.Load() != 0 {
						t.Errorf("before the send: %v (lost %v) with %d requests", err, lost, hits.Load())
					}

					live, cancel := context.WithCancel(ctx)
					stop.Store(&cancel)

					_, err = f.adapter().SubmitImage(live, c, f.req)
					if _, lost := errors.AsType[*providers.SubmittedError](err); !lost || hits.Load() != 1 {
						t.Errorf("after the send: %v (lost %v) with %d requests", err, lost, hits.Load())
					}
				})
		})
	}
}
