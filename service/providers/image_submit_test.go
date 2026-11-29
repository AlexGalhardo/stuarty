package providers_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
	"github.com/AlexGalhardo/stuarty/service/providers"
)

// What a submission that came to nothing costs (SDD-016 section 6.7): an answer of the provider that cannot be
// used, or a request that may have reached it, is a task that may have been charged and is lost; a refusal, and a
// failure before the request is sent, cost nothing. The answers are written by hand from the documented formats.

// submitSpec is what differs between the five providers in the answer of a submission.
type submitSpec struct {
	name string
	// path is the path of the submission, after the prefix of the endpoint.
	path string
	// bad is a 2xx answer whose id is not an id, and empty is one with no id at all.
	bad, empty string
}

func submitSpecs() []submitSpec {
	return []submitSpec{
		{"higgsfield", "/higgsfield-ai/soul/v2/standard", `{"request_id":"a/b"}`, `{}`},
		{"fal", "/fal-ai/flux/schnell", `{"request_id":"a/b"}`, `{}`},
		{"replicate", "/v1/models/black-forest-labs/flux-schnell/predictions", `{"id":"../x"}`, `{}`},
		{"luma", "/v1/generations", `{"id":"../x"}`, `{}`},
		{"bfl", "/v1/flux-2-pro", `{"id":"a/b","polling_url":"{{SRV}}/v1/get_result?id=1"}`, `{}`},
	}
}

// answerMode is how the fake server answers the submission.
type answerMode struct {
	status int
	body   string
	// cut closes the connection after the headers and part of the body; drop closes it with no answer.
	cut, drop bool
	// location is the Location header of the answer, a path of the same server.
	location string
}

func serveSubmission(t *testing.T, m answerMode) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	var hits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)

		switch {
		case m.drop || m.cut:
			conn, buf, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Errorf("hijack: %v", err)

				return
			}

			if m.cut {
				_, _ = buf.WriteString(
					"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 500\r\n\r\n{\"id\":",
				)
				_ = buf.Flush()
			}

			_ = conn.(*net.TCPConn).SetLinger(0)
			_ = conn.Close()
		default:
			if m.location != "" {
				w.Header().Set("Location", m.location)
			}

			status := m.status
			if status == 0 {
				status = 200
			}

			jsonBody(w, status, strings.ReplaceAll(m.body, "{{SRV}}", "http://"+r.Host))
		}
	}))
	t.Cleanup(srv.Close)

	return srv, &hits
}

func flowByName(t *testing.T, name string) taskFlow {
	t.Helper()

	flows := taskFlows()
	for i := range flows {
		if flows[i].name == name {
			return flows[i]
		}
	}

	t.Fatalf("no flow %s", name)

	return taskFlow{}
}

// check asks for the image through both entry points and says what each of them says of the cost: lost is a task
// that may have been charged and cannot be found, and free is a request that cost nothing.
func checkSubmission(t *testing.T, name string, m answerMode, lost bool) {
	t.Helper()

	f := flowByName(t, name)

	srv, hits := serveSubmission(t, m)

	connectionstest.New(t, f.kind, srv.URL+f.prefix, f.secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			a := f.adapter()

			task, err := a.SubmitImage(ctx, c, f.req)
			_, isLost := errors.AsType[*providers.SubmittedError](err)

			if err == nil || task != (providers.ImageTask{}) || isLost != lost {
				t.Errorf("SubmitImage = %+v, %v; want no task and lost = %v", task, err, lost)
			}

			res, gerr := a.GenerateImages(ctx, c, f.req, 1<<20)

			want := 0
			if lost {
				want = 1
			}

			if gerr == nil || len(res.Files) != 0 || res.Billed != want {
				t.Errorf("GenerateImages = %+v, %v; want an error and billed %d", res, gerr, want)
			}
		})

	// One request for each entry point, and the one that spends is never repeated by an adapter.
	if n := hits.Load(); n != 2 {
		t.Errorf("%d requests, want 2 (one for each entry point)", n)
	}
}

func TestImageSubmit_AnAnswerThatCannotBeUsedMayHaveBeenChargedOnEveryProvider(t *testing.T) {
	big := strings.Repeat(" ", 5<<20) + "{}"

	for _, spec := range submitSpecs() {
		for what, m := range map[string]answerMode{
			"an id that is not an id":  {body: spec.bad},
			"no id":                    {body: spec.empty},
			"a body that is no JSON":   {body: "<html>ok</html>"},
			"a body that is too large": {body: big},
			"a body cut in the middle": {cut: true},
		} {
			t.Run(spec.name+"/"+what, func(t *testing.T) { checkSubmission(t, spec.name, m, true) })
		}
	}
}

func TestImageSubmit_ARequestThatMayHaveReachedTheProviderMayHaveBeenCharged(t *testing.T) {
	for _, spec := range submitSpecs() {
		t.Run(spec.name, func(t *testing.T) { checkSubmission(t, spec.name, answerMode{drop: true}, true) })
	}
}

func TestImageSubmit_ARefusalCostsNothing(t *testing.T) {
	for _, spec := range submitSpecs() {
		for _, status := range []int{400, 401, 429} {
			t.Run(spec.name+"/"+http.StatusText(status), func(t *testing.T) {
				checkSubmission(t, spec.name, answerMode{status: status, body: `{"error":{"code":"x"}}`}, false)
			})
		}
	}
}

// Luma says that a generation may have started when its submission answers 500, and that it must not be sent again.
func TestImageSubmit_LumaAnswerOf500MayHaveStartedAGeneration(t *testing.T) {
	checkSubmission(t, "luma", answerMode{status: 500, body: `{}`}, true)
}

// A request that fails before it is sent costs nothing: a model that is a path, and a connection that has no host.
func TestImageSubmit_AFailureBeforeTheRequestIsSentCostsNothing(t *testing.T) {
	for _, spec := range submitSpecs() {
		// The model of Luma is a member of the body and not a path, so nothing of it is refused before the send.
		if spec.name == "luma" {
			continue
		}

		t.Run(spec.name, func(t *testing.T) {
			f := flowByName(t, spec.name)
			srv, hits := serveSubmission(t, answerMode{body: `{}`})

			connectionstest.New(t, f.kind, srv.URL+f.prefix, f.secret).
				Do(t, func(ctx context.Context, c connections.Credential) {
					req := f.req
					req.Model = "../../x"

					task, err := f.adapter().SubmitImage(ctx, c, req)
					if _, lost := errors.AsType[*providers.SubmittedError](
						err,
					); err == nil || lost ||
						task != (providers.ImageTask{}) {
						t.Errorf("SubmitImage = %+v, %v; want a refusal that costs nothing", task, err)
					}

					if res, gerr := f.adapter().GenerateImages(ctx, c, req, 1<<20); gerr == nil || res.Billed != 0 {
						t.Errorf("GenerateImages = %+v, %v; want an error and nothing billed", res, gerr)
					}
				})

			if n := hits.Load(); n != 0 {
				t.Errorf("%d requests, want none", n)
			}
		})
	}
}

// The submission is the one call that spends and an adapter never repeats it, whatever the answer was: a refusal, a
// server error, a cut connection and an answer that cannot be used each cost one request.
func TestSecurity_T282_AnAdapterNeverRepeatsASubmission(t *testing.T) {
	modes := map[string]answerMode{
		"a rate limit": {status: 429, body: `{}`}, "an error": {status: 500, body: `{}`},
		"a cut connection": {drop: true}, "a body that is no JSON": {body: "no"},
	}

	for _, spec := range submitSpecs() {
		for what, m := range modes {
			t.Run(spec.name+"/"+what, func(t *testing.T) {
				f := flowByName(t, spec.name)
				srv, hits := serveSubmission(t, m)

				connectionstest.New(t, f.kind, srv.URL+f.prefix, f.secret).
					Do(t, func(ctx context.Context, c connections.Credential) {
						a := f.adapter()

						_, _ = a.SubmitImage(ctx, c, f.req)

						if n := hits.Load(); n != 1 {
							t.Errorf("SubmitImage made %d requests, want exactly 1: a submission is never repeated", n)
						}

						_, _ = a.GenerateImages(ctx, c, f.req, 1<<20)

						if n := hits.Load(); n != 2 {
							t.Errorf("GenerateImages made %d requests, want exactly 1", n-1)
						}
					})
			})
		}
	}
}
