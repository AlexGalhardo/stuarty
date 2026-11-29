package providers_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/bfl"
	"github.com/AlexGalhardo/stuarty/service/providers/fal"
	"github.com/AlexGalhardo/stuarty/service/providers/higgsfield"
	"github.com/AlexGalhardo/stuarty/service/providers/ideogram"
	"github.com/AlexGalhardo/stuarty/service/providers/luma"
	"github.com/AlexGalhardo/stuarty/service/providers/openai"
	"github.com/AlexGalhardo/stuarty/service/providers/recraft"
	"github.com/AlexGalhardo/stuarty/service/providers/replicate"
)

// The contract of an image task (SDD-016 section 6.7) on the five adapters that have it, against a local server
// per provider that counts what it is asked. The answers are written by hand from the documentation read on
// 2026-11-29: nothing here was recorded from a real service, and no test reaches a network.

const taskSecret = "task-SECRET-0123456789"

var taskPNG = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{2}, 64)...)

// taskServer is the fake server of one provider. state is the answer of the status of its one task.
type taskServer struct {
	srv *httptest.Server

	// others counts the requests to a path that is not an API path of the provider; none may be made.
	submits, polls, fetches, cancels, others atomic.Int32

	mu    sync.Mutex
	state string
}

func (s *taskServer) set(state string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.state = state
}

func (s *taskServer) current() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.state
}

// taskFlow is what differs between the providers: where the task is, what a state looks like, and what a cancel
// answers.
type taskFlow struct {
	name, kind, prefix string
	adapter            func() providers.ImageTaskGenerator
	req                provider.ImageRequest
	secret             string
	// handle serves one request of the provider; it reports false for a path it does not know.
	handle func(s *taskServer, w http.ResponseWriter, r *http.Request) bool
	// task is the task the submission of this provider returns, given the address of the server.
	task func(base string) providers.ImageTask
	// states maps pending, done, charged and free (a failure that is not charged, empty when none) to the answer.
	free, charged bool
	// confirmed is whether a cancel while the task is pending is a confirmation.
	confirmed bool
	// cancelAsks is false for a provider whose API has no cancel: no request is made.
	cancelAsks bool
}

func jsonBody(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func taskFlows() []taskFlow {
	const id = "9b3c1f0e-1111-4222-8333-444455556666"

	img := func(s *taskServer, w http.ResponseWriter) {
		s.fetches.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(taskPNG)
	}

	file := func(s *taskServer) string { return s.srv.URL + "/out.png" }

	return []taskFlow{
		{
			name: "higgsfield", kind: higgsfield.ID, secret: "keyid:" + taskSecret,
			adapter: func() providers.ImageTaskGenerator { return &higgsfield.Adapter{Interval: 1} },
			req: provider.ImageRequest{
				Model: higgsfield.ImageModel, Prompt: "a fox", Size: "1024x1024", Count: 1,
			},
			task: func(string) providers.ImageTask { return providers.ImageTask{ID: id} },
			handle: func(s *taskServer, w http.ResponseWriter, r *http.Request) bool {
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/higgsfield-ai/soul/v2/standard":
					s.submits.Add(1)
					jsonBody(w, 200, `{"request_id":"`+id+`","status":"queued"}`)
				case r.URL.Path == "/requests/"+id+"/status":
					s.polls.Add(1)
					status := map[string]string{
						"pending": "in_progress", "done": "completed", "charged": "", "free": "failed",
					}[s.current()]
					jsonBody(w, 200, `{"status":"`+status+`","images":[{"url":"`+file(s)+`"}]}`)
				case r.Method == http.MethodPost && r.URL.Path == "/requests/"+id+"/cancel":
					s.cancels.Add(1)
					jsonBody(w, 202, `{}`)
				case r.URL.Path == "/out.png":
					img(s, w)
				default:
					return false
				}

				return true
			},
			free: true, confirmed: true, cancelAsks: true,
		},
		{
			name: "fal", kind: fal.ID, secret: taskSecret,
			adapter: func() providers.ImageTaskGenerator { return &fal.Adapter{Interval: 1} },
			req:     provider.ImageRequest{Model: fal.ImageModel, Prompt: "a fox", Size: "1024x1024", Count: 1},
			task:    func(string) providers.ImageTask { return providers.ImageTask{ID: id + ":fal-ai/flux"} },
			handle: func(s *taskServer, w http.ResponseWriter, r *http.Request) bool {
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/fal-ai/flux/schnell":
					s.submits.Add(1)
					jsonBody(w, 200, `{"request_id":"`+id+`"}`)
				case r.URL.Path == "/fal-ai/flux/requests/"+id+"/status":
					s.polls.Add(1)
					body := map[string]string{
						"pending": `{"status":"IN_PROGRESS"}`, "done": `{"status":"COMPLETED"}`,
						"charged": `{"status":"COMPLETED","error":"x","error_type":"runtime"}`,
					}[s.current()]
					jsonBody(w, 200, body)
				case r.URL.Path == "/fal-ai/flux/requests/"+id:
					jsonBody(w, 200, `{"images":[{"url":"`+file(s)+`"}]}`)
				case r.Method == http.MethodPut && r.URL.Path == "/fal-ai/flux/requests/"+id+"/cancel":
					s.cancels.Add(1)
					jsonBody(w, 200, `{"status":"OK"}`)
				case r.URL.Path == "/out.png":
					img(s, w)
				default:
					return false
				}

				return true
			},
			charged: true, confirmed: true, cancelAsks: true,
		},
		{
			name: "replicate", kind: replicate.ID, prefix: "/v1", secret: taskSecret,
			adapter: func() providers.ImageTaskGenerator { return &replicate.Adapter{Interval: 1} },
			req:     provider.ImageRequest{Model: replicate.ImageModel, Prompt: "a fox", Size: "1024x1024", Count: 1},
			task:    func(string) providers.ImageTask { return providers.ImageTask{ID: id} },
			handle: func(s *taskServer, w http.ResponseWriter, r *http.Request) bool {
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/v1/models/black-forest-labs/flux-schnell/predictions":
					s.submits.Add(1)
					jsonBody(w, 201, `{"id":"`+id+`","status":"starting"}`)
				case r.Method == http.MethodGet && r.URL.Path == "/v1/predictions/"+id:
					s.polls.Add(1)
					status := map[string]string{
						"pending": "processing", "done": "succeeded", "charged": "failed", "free": "aborted",
					}[s.current()]
					jsonBody(w, 200, `{"id":"`+id+`","status":"`+status+`","output":["`+file(s)+`"]}`)
				case r.Method == http.MethodPost && r.URL.Path == "/v1/predictions/"+id+"/cancel":
					s.cancels.Add(1)
					jsonBody(w, 200, `{"id":"`+id+`","status":"canceled"}`)
				case r.URL.Path == "/out.png":
					img(s, w)
				default:
					return false
				}

				return true
			},
			free: true, charged: true, cancelAsks: true,
		},
		{
			name: "luma", kind: luma.ID, secret: taskSecret,
			adapter: func() providers.ImageTaskGenerator { return &luma.Adapter{Interval: 1} },
			req:     provider.ImageRequest{Model: luma.ImageModel, Prompt: "a fox", Size: "1024x1024", Count: 1},
			task:    func(string) providers.ImageTask { return providers.ImageTask{ID: id} },
			handle: func(s *taskServer, w http.ResponseWriter, r *http.Request) bool {
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/v1/generations":
					s.submits.Add(1)
					jsonBody(w, 201, `{"id":"`+id+`","state":"queued"}`)
				case r.Method == http.MethodGet && r.URL.Path == "/v1/generations/"+id:
					s.polls.Add(1)
					body := map[string]string{
						"pending": `{"state":"processing"}`,
						"done":    `{"state":"completed","output":[{"url":"` + file(s) + `"}]}`,
						"charged": `{"state":"failed","failure_code":"budget_exhausted"}`,
						"free":    `{"state":"failed","failure_code":"generation_failed"}`,
					}[s.current()]
					jsonBody(w, 200, body)
				case r.URL.Path == "/out.png":
					img(s, w)
				default:
					return false
				}

				return true
			},
			free: true, charged: true,
		},
		{
			name: "bfl", kind: bfl.ID, secret: taskSecret,
			adapter: func() providers.ImageTaskGenerator { return &bfl.Adapter{Interval: 1} },
			req:     provider.ImageRequest{Model: "flux-2-pro", Prompt: "a fox", Size: "1024x1024", Count: 1},
			task: func(base string) providers.ImageTask {
				return providers.ImageTask{ID: id, Address: base + "/v1/get_result?id=" + id}
			},
			handle: func(s *taskServer, w http.ResponseWriter, r *http.Request) bool {
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/v1/flux-2-pro":
					s.submits.Add(1)
					jsonBody(w, 200, `{"id":"`+id+`","polling_url":"`+s.srv.URL+`/v1/get_result?id=`+id+`"}`)
				case r.Method == http.MethodGet && r.URL.Path == "/v1/get_result":
					s.polls.Add(1)
					body := map[string]string{
						"pending": `{"status":"Pending"}`,
						"done":    `{"status":"Ready","result":{"sample":"` + file(s) + `"}}`,
						"charged": `{"status":"Error"}`,
					}[s.current()]
					jsonBody(w, 200, body)
				case r.URL.Path == "/out.png":
					img(s, w)
				default:
					return false
				}

				return true
			},
			charged: true,
		},
	}
}

// start runs the fake server of a flow and calls fn with a credential of a connection to it.
func (f *taskFlow) start(t *testing.T, fn func(ctx context.Context, c connections.Credential, s *taskServer)) {
	t.Helper()

	s := &taskServer{state: "pending"}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/out.png" && (r.Header.Get("Authorization") != "" || r.Header.Get("x-key") != "") {
			t.Errorf("the key was sent with the download of the file")
		}

		if !f.handle(s, w, r) {
			s.others.Add(1)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.srv.Close)

	connectionstest.New(t, f.kind, s.srv.URL+f.prefix, f.secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			fn(ctx, c, s)
		})
}

// A task is submitted once, polled in each state, fetched and cancelled, and the counts are the ones asked for.
func TestImageTask_SubmitPollFetchAndCancelOnEveryProvider(t *testing.T) {
	for _, f := range taskFlows() {
		t.Run(f.name, func(t *testing.T) {
			f.start(t, func(ctx context.Context, c connections.Credential, s *taskServer) {
				a := f.adapter()

				task, err := a.SubmitImage(ctx, c, f.req)
				if want := f.task(s.srv.URL); err != nil || task != want {
					t.Fatalf("task = %+v, %v; want %+v", task, err, want)
				}

				if n := s.submits.Load(); n != 1 {
					t.Fatalf("submissions = %d, want 1", n)
				}

				st, err := a.PollImage(ctx, c, task)
				if err != nil || st.State != providers.ImagePending || st.PollAfter <= 0 {
					t.Fatalf("pending poll = %+v, %v", st, err)
				}

				if ok, cerr := a.CancelImage(ctx, c, task); cerr != nil || ok != f.confirmed {
					t.Fatalf("cancel = %v, %v; want confirmed %v", ok, cerr, f.confirmed)
				}

				wantCancels := map[bool]int32{true: 1, false: 0}[f.cancelAsks]
				if n := s.cancels.Load(); n != wantCancels {
					t.Fatalf("cancels = %d, want %d", n, wantCancels)
				}

				s.set("done")

				if st, err = a.PollImage(ctx, c, task); err != nil || st.State != providers.ImageDone {
					t.Fatalf("done poll = %+v, %v", st, err)
				}

				file, err := a.FetchImage(ctx, c, task, 1<<20)
				if err != nil || !bytes.Equal(file.Data, taskPNG) {
					t.Fatalf("fetch = %d bytes, %v", len(file.Data), err)
				}

				if s.submits.Load() != 1 {
					t.Errorf("polling, fetching and cancelling submitted again: %d", s.submits.Load())
				}

				if n := s.others.Load(); n != 0 {
					t.Errorf("%d requests to a path that is not the API of the provider", n)
				}
			})
		})
	}
}

// A failed task says whether the provider may have charged for it, as section 2.5 rule 6 says of each.
func TestImageTask_AFailedTaskSaysWhetherItMayBeCharged(t *testing.T) {
	for _, f := range taskFlows() {
		t.Run(f.name, func(t *testing.T) {
			f.start(t, func(ctx context.Context, c connections.Credential, s *taskServer) {
				a := f.adapter()
				task := f.task(s.srv.URL)

				for _, tc := range []struct {
					state   string
					exists  bool
					charged bool
				}{{"charged", f.charged, true}, {"free", f.free, false}} {
					if !tc.exists {
						continue
					}

					s.set(tc.state)

					st, err := a.PollImage(ctx, c, task)
					if err != nil || st.State != providers.ImageFailed || st.Charged != tc.charged || st.Err == nil {
						t.Errorf(
							"%s: poll = %+v, %v; want a failed task with charged %v",
							tc.state,
							st,
							err,
							tc.charged,
						)
					}
				}
			})
		})
	}
}

// A task that was read back from a job and changed by hand is refused by every member before any request: an id
// that is a path, an empty one, an address on a provider that has none.
func TestSecurity_T280_AChangedTaskIsRefusedBeforeARequestOnEveryProvider(t *testing.T) {
	for _, f := range taskFlows() {
		t.Run(f.name, func(t *testing.T) {
			f.start(t, func(ctx context.Context, c connections.Credential, s *taskServer) {
				a := f.adapter()
				good := f.task(s.srv.URL)

				bad := []providers.ImageTask{
					{},
					{ID: "../admin", Address: good.Address},
					{ID: "a/b/c", Address: good.Address},
					{ID: good.ID + "/../x", Address: good.Address},
					{ID: good.ID + "?x=1", Address: good.Address},
					{ID: strings.Repeat("a", 600), Address: good.Address},
				}

				if good.Address == "" {
					bad = append(bad, providers.ImageTask{ID: good.ID, Address: "https://evil.example.test/steal"},
						providers.ImageTask{ID: good.ID, Address: s.srv.URL + "/requests/other/status"})
				}

				for _, task := range bad {
					if _, err := a.PollImage(ctx, c, task); err == nil {
						t.Errorf("PollImage took %+v", task)
					}

					if _, err := a.FetchImage(ctx, c, task, 1<<20); err == nil {
						t.Errorf("FetchImage took %+v", task)
					}

					if ok, err := a.CancelImage(ctx, c, task); err == nil || ok {
						t.Errorf("CancelImage took %+v", task)
					}
				}

				if n := s.polls.Load() + s.cancels.Load() + s.fetches.Load() + s.submits.Load() + s.others.Load(); n != 0 {
					t.Errorf("%d requests were made for tasks that are not tasks", n)
				}
			})
		})
	}
}

// The one provider that names a polling address checks it again when a task is read: only the host of the
// connection, over the same scheme, under /v1/ with no dot segment, and nothing else.
func TestSecurity_T280_BflPollingAddressIsCheckedAgainAtTheRead(t *testing.T) {
	var f taskFlow

	for _, x := range taskFlows() {
		if x.name == "bfl" {
			f = x
		}
	}

	evil := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("the evil server was reached: %s %s", r.Method, r.URL)
	}))
	t.Cleanup(evil.Close)

	f.start(t, func(ctx context.Context, c connections.Credential, s *taskServer) {
		a := f.adapter()
		id := f.task("").ID

		for _, address := range []string{
			evil.URL + "/v1/get_result?id=" + id, "https://evil.example.test/v1/get_result?id=" + id,
			"https://api.bfl.ai.evil.example.test/v1/get_result?id=" + id,
			"https://user:pw@api.bfl.ai/v1/get_result?id=" + id, "http://api.bfl.ai/v1/get_result?id=" + id,
			"https://api.bfl.ai:8443/v1/get_result?id=" + id, s.srv.URL + "/admin", s.srv.URL + "/v1/../admin",
			s.srv.URL + "/v1/%2e%2e/admin", s.srv.URL + "/v1/a%2f..%2fb", s.srv.URL + "/v1/get_result#x",
			s.srv.URL + "/V1/get_result", "//" + s.srv.Listener.Addr().String() + "/v1/get_result", "", " " + s.srv.URL,
		} {
			task := providers.ImageTask{ID: id, Address: address}

			if _, err := a.PollImage(ctx, c, task); err == nil {
				t.Errorf("PollImage took the address %q", address)
			}

			if _, err := a.FetchImage(ctx, c, task, 1<<20); err == nil {
				t.Errorf("FetchImage took the address %q", address)
			}

			if _, err := a.CancelImage(ctx, c, task); err == nil {
				t.Errorf("CancelImage took the address %q", address)
			}
		}

		if n := s.polls.Load() + s.others.Load(); n != 0 {
			t.Errorf("%d requests were made to the server of the connection", n)
		}
	})
}

// A submission whose answer names an address that is not allowed is a task that exists and cannot be found: the
// error says so, so the job records the price of the image.
func TestImageTask_BflASubmissionWithAnUnusableAnswerMayHaveBeenCharged(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		jsonBody(w, 200, `{"id":"9b3c1f0e-1111-4222-8333-444455556666","polling_url":"https://evil.example.test/v1/x"}`)
	}))
	t.Cleanup(srv.Close)

	connectionstest.New(t, bfl.ID, srv.URL, taskSecret).Do(t, func(ctx context.Context, c connections.Credential) {
		_, err := (&bfl.Adapter{Interval: 1}).SubmitImage(ctx, c, provider.ImageRequest{
			Model: "flux-2-pro", Prompt: "a fox", Size: "1024x1024", Count: 1,
		})

		_, lost := errors.AsType[*providers.SubmittedError](err)

		if pe, ok := providers.AsError(err); !ok || pe.Kind != providers.KindUnreadable || !lost {
			t.Fatalf("err = %v, want an unreadable answer of a task that may have started", err)
		}
	})
}

// A provider that answers an id that is not an id, or that repeats nothing usable, never becomes a task.
func TestImageTask_ASubmissionWithAnIdThatIsNotAnIdIsUnreadable(t *testing.T) {
	for _, f := range taskFlows() {
		if f.name == "bfl" {
			continue
		}

		t.Run(f.name, func(t *testing.T) {
			var hits atomic.Int32

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				jsonBody(w, 200, `{"id":"../x","request_id":"a/b","state":"queued"}`)
			}))
			t.Cleanup(srv.Close)

			connectionstest.New(t, f.kind, srv.URL+f.prefix, f.secret).
				Do(t, func(ctx context.Context, c connections.Credential) {
					task, err := f.adapter().SubmitImage(ctx, c, f.req)
					if pe, ok := providers.AsError(
						err,
					); !ok || pe.Kind != providers.KindUnreadable ||
						task != (providers.ImageTask{}) {
						t.Fatalf("task = %+v, err = %v; want an unreadable answer and no task", task, err)
					}
				})

			if hits.Load() != 1 {
				t.Errorf("requests = %d, want the one submission", hits.Load())
			}
		})
	}
}

// The registry says which providers have image tasks: the five of epic 119, and none that answers with the image in
// the request.
func TestImageTask_TheRegistryOffersTasksOnlyToTheFiveProviders(t *testing.T) {
	h := connectionstest.New(t, "none", "http://127.0.0.1:1", "x")
	reg := providers.NewRegistry(h.Manager, providers.NewPriceBook(t.TempDir()+"/prices.json"), time.Now)

	for _, p := range []providers.Provider{
		higgsfield.New(), fal.New(), replicate.New(), luma.New(), bfl.New(), ideogram.New(), recraft.New(),
		openai.New(),
	} {
		if err := reg.Register(p); err != nil {
			t.Fatal(err)
		}
	}

	for kind, want := range map[string]bool{
		higgsfield.ID: true, fal.ID: true, replicate.ID: true, luma.ID: true, bfl.ID: true,
		ideogram.ID: false, recraft.ID: false, openai.ID: false, "nobody": false,
	} {
		g, ok := reg.ImageTasks(kind)
		if ok != want || (ok && g == nil) {
			t.Errorf("ImageTasks(%s) = %v, want %v", kind, ok, want)
		}

		if _, plain := reg.Image(kind); kind != "nobody" && !plain {
			t.Errorf("%s lost its ImageGenerator", kind)
		}
	}
}
