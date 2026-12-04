package servicetest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/engine/ingest"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/bfl"
	"github.com/AlexGalhardo/stuarty/service/providers/fal"
	"github.com/AlexGalhardo/stuarty/service/providers/higgsfield"
	"github.com/AlexGalhardo/stuarty/service/providers/luma"
	"github.com/AlexGalhardo/stuarty/service/providers/recraft"
	"github.com/AlexGalhardo/stuarty/service/providers/replicate"
)

// The restart of an image job whose provider makes the image as a task (epic 119, SDD-016 section 6.7), for the five
// providers that do, against a local server that answers as each of them does, from the documented formats, and
// counts the submissions, the polls and the cancels. Nothing here reaches a network or needs a key. The fake clock of
// the environment is the clock of the service, so no test depends on how long it takes.

const (
	resumePrice = 50_000
	// resumeInterval is the wait between two polls. Each poll is a connection of its own, as the gate makes them, and
	// the system keeps its port for a while: with no wait, one test uses hundreds of them.
	resumeInterval = 20 * time.Millisecond
)

// resumeSpec is what differs between the five providers: the paths of their API and the answers of each state.
type resumeSpec struct {
	name, kind, prefix, model, secret string
	adapter                           func() providers.ImageTaskGenerator
	isSubmit                          func(r *http.Request) bool
	submitBody                        func(id, base string) string
	// poll and result give the task id of a read of the status and of the result (the same read for most).
	poll, result func(r *http.Request) (string, bool)
	// body is the answer of a read in a state: pending, done or failed.
	body func(state, id, base string) string
	// cancel gives the task id of a cancel, and answer the status and body of the answer to it.
	cancel func(r *http.Request) (string, bool)
	answer func(confirm bool) (int, string)
	// asks is whether the API has a cancel at all, and confirms whether it can confirm one.
	asks, confirms bool
}

func between(path, prefix, suffix string) (string, bool) {
	rest, ok := strings.CutPrefix(path, prefix)
	if !ok {
		return "", false
	}

	if suffix == "" {
		return rest, rest != "" && !strings.Contains(rest, "/")
	}

	id, ok := strings.CutSuffix(rest, suffix)

	return id, ok && id != "" && !strings.Contains(id, "/")
}

func resumeSpecs() []resumeSpec {
	image := func(base string) string { return `"` + base + `/out.png"` }

	return []resumeSpec{
		{
			name: "higgsfield", kind: higgsfield.ID, model: higgsfield.ImageModel, secret: "keyid:" + apiKey,
			adapter: func() providers.ImageTaskGenerator { return &higgsfield.Adapter{Interval: resumeInterval} },
			isSubmit: func(r *http.Request) bool {
				return r.Method == http.MethodPost && r.URL.Path == "/higgsfield-ai/soul/v2/standard"
			},
			submitBody: func(id, _ string) string { return `{"request_id":"` + id + `","status":"queued"}` },
			poll: func(r *http.Request) (string, bool) {
				return between(r.URL.Path, "/requests/", "/status")
			},
			result: func(r *http.Request) (string, bool) { return between(r.URL.Path, "/requests/", "/status") },
			body: func(state, _, base string) string {
				return map[string]string{
					"pending": `{"status":"in_progress"}`,
					"done":    `{"status":"completed","images":[{"url":` + image(base) + `}]}`,
					"failed":  `{"status":"failed"}`,
				}[state]
			},
			cancel: func(r *http.Request) (string, bool) {
				id, ok := between(r.URL.Path, "/requests/", "/cancel")

				return id, ok && r.Method == http.MethodPost
			},
			answer: func(confirm bool) (int, string) {
				if confirm {
					return 202, `{}`
				}

				return 400, `{}`
			},
			asks: true, confirms: true,
		},
		{
			name: "fal", kind: fal.ID, model: fal.ImageModel, secret: apiKey,
			adapter: func() providers.ImageTaskGenerator { return &fal.Adapter{Interval: resumeInterval} },
			isSubmit: func(r *http.Request) bool {
				return r.Method == http.MethodPost && r.URL.Path == "/fal-ai/flux/schnell"
			},
			submitBody: func(id, _ string) string { return `{"request_id":"` + id + `"}` },
			poll: func(r *http.Request) (string, bool) {
				return between(r.URL.Path, "/fal-ai/flux/requests/", "/status")
			},
			result: func(r *http.Request) (string, bool) { return between(r.URL.Path, "/fal-ai/flux/requests/", "") },
			body: func(state, _, base string) string {
				return map[string]string{
					"pending": `{"status":"IN_PROGRESS"}`,
					"done":    `{"status":"COMPLETED","images":[{"url":` + image(base) + `}]}`,
					"failed":  `{"status":"COMPLETED","error":"x","error_type":"runtime"}`,
				}[state]
			},
			cancel: func(r *http.Request) (string, bool) {
				id, ok := between(r.URL.Path, "/fal-ai/flux/requests/", "/cancel")

				return id, ok && r.Method == http.MethodPut
			},
			answer: func(confirm bool) (int, string) {
				if confirm {
					return 200, `{"status":"OK"}`
				}

				return 202, `{"status":"CANCELLATION_REQUESTED"}`
			},
			asks: true, confirms: true,
		},
		{
			name: "replicate", kind: replicate.ID, prefix: "/v1", model: replicate.ImageModel, secret: apiKey,
			adapter: func() providers.ImageTaskGenerator { return &replicate.Adapter{Interval: resumeInterval} },
			isSubmit: func(r *http.Request) bool {
				return r.Method == http.MethodPost &&
					r.URL.Path == "/v1/models/black-forest-labs/flux-schnell/predictions"
			},
			submitBody: func(id, _ string) string { return `{"id":"` + id + `","status":"starting"}` },
			poll: func(r *http.Request) (string, bool) {
				return between(r.URL.Path, "/v1/predictions/", "")
			},
			result: func(r *http.Request) (string, bool) { return between(r.URL.Path, "/v1/predictions/", "") },
			body: func(state, id, base string) string {
				status := map[string]string{"pending": "processing", "done": "succeeded", "failed": "failed"}[state]

				return `{"id":"` + id + `","status":"` + status + `","output":[` + image(base) + `]}`
			},
			cancel: func(r *http.Request) (string, bool) {
				id, ok := between(r.URL.Path, "/v1/predictions/", "/cancel")

				return id, ok && r.Method == http.MethodPost
			},
			answer: func(bool) (int, string) { return 200, `{"status":"canceled"}` },
			asks:   true,
		},
		{
			name: "luma", kind: luma.ID, model: luma.ImageModel, secret: apiKey,
			adapter: func() providers.ImageTaskGenerator { return &luma.Adapter{Interval: resumeInterval} },
			isSubmit: func(r *http.Request) bool {
				return r.Method == http.MethodPost && r.URL.Path == "/v1/generations"
			},
			submitBody: func(id, _ string) string { return `{"id":"` + id + `","state":"queued"}` },
			poll: func(r *http.Request) (string, bool) {
				return between(r.URL.Path, "/v1/generations/", "")
			},
			result: func(r *http.Request) (string, bool) { return between(r.URL.Path, "/v1/generations/", "") },
			body: func(state, _, base string) string {
				return map[string]string{
					"pending": `{"state":"processing"}`,
					"done":    `{"state":"completed","output":[{"url":` + image(base) + `}]}`,
					"failed":  `{"state":"failed","failure_code":"budget_exhausted"}`,
				}[state]
			},
			cancel: func(*http.Request) (string, bool) { return "", false },
			answer: func(bool) (int, string) { return 409, `{}` },
		},
		{
			name: "bfl", kind: bfl.ID, model: "flux-2-pro", secret: apiKey,
			adapter: func() providers.ImageTaskGenerator { return &bfl.Adapter{Interval: resumeInterval} },
			isSubmit: func(r *http.Request) bool {
				return r.Method == http.MethodPost && r.URL.Path == "/v1/flux-2-pro"
			},
			submitBody: func(id, base string) string {
				return `{"id":"` + id + `","polling_url":"` + base + `/v1/get_result?id=` + id + `"}`
			},
			poll: func(r *http.Request) (string, bool) {
				return r.URL.Query().Get("id"), r.URL.Path == "/v1/get_result" && r.URL.Query().Get("id") != ""
			},
			result: func(r *http.Request) (string, bool) {
				return r.URL.Query().Get("id"), r.URL.Path == "/v1/get_result" && r.URL.Query().Get("id") != ""
			},
			body: func(state, _, base string) string {
				return map[string]string{
					"pending": `{"status":"Pending"}`,
					"done":    `{"status":"Ready","result":{"sample":` + image(base) + `}}`,
					"failed":  `{"status":"Error"}`,
				}[state]
			},
			cancel: func(*http.Request) (string, bool) { return "", false },
			answer: func(bool) (int, string) { return 404, `{}` },
		},
	}
}

// wideAdapter lets a request ask for three images, which none of the five documents: the contract and the job do not
// assume that a request is one image, and this is how the batch is tested against the real adapters.
type wideAdapter struct{ providers.ImageTaskGenerator }

// Descriptor says images only: the wrapper has no video of its own to offer.
func (w wideAdapter) Descriptor() providers.Descriptor {
	d := w.ImageTaskGenerator.Descriptor()
	d.Capabilities = []string{provider.CapabilityImage}

	return d
}

func (w wideAdapter) ImageLimits(model string) provider.ImageLimits {
	l := w.ImageTaskGenerator.ImageLimits(model)
	l.MaxCount = 3

	return l
}

// resumeEnv is an environment with one provider of the five registered and one loopback server that answers as it
// does, and a queue that holds what is enqueued until the test runs it.
type resumeEnv struct {
	*mediaEnv

	spec resumeSpec
	srv  *httptest.Server
	conn string
	prj  string

	// polls counts every read of a task, pending counts the ones that answered pending, and others the requests to
	// a path that is not the API of the provider.
	submits, polls, pending, cancels, files, others, keyInAddress atomic.Int32
	// holdSubmit blocks the nth submission (1 based) until its request ends, as a crash between the request and the
	// answer does; holdFile blocks the download of an image; submitStatus makes the submission answer that status.
	holdSubmit atomic.Int32
	holdFile   atomic.Bool
	// onePicture makes every download give the same bytes, as the file of one task does, and onFile runs in a
	// download.
	onePicture   atomic.Bool
	onFile       atomic.Pointer[func()]
	submitStatus atomic.Int32
	// beforeAnswer runs before the answer to the nth read that answered pending, counted from the start of the test.
	beforeAnswer atomic.Pointer[func(n int32)]
	jobID        atomic.Value
	release      chan struct{}
	// park holds the reads of a task, which are then not counted, and parked is how many were held.
	park   atomic.Bool
	parked atomic.Int32

	mu       sync.Mutex
	fallback string
	confirm  bool
	// submitOverride is what the submissions answer, when it is set.
	submitOverride string
	// states is the state of a task that is not the one of the others, by its id.
	states map[string]string

	// refuseSubmit makes the nth submission (1 based) answer 422. A test that allows one submission refuses the
	// second, so a run that submits again ends at once with a wrong count and does not wait for a new task.
	refuseSubmit atomic.Int32
	// Hooks of the store of the service: what they return, or how long they wait, is the fault of a test.
	saveInput    atomic.Pointer[func(json.RawMessage) error]
	write        atomic.Pointer[func()]
	beforeCancel atomic.Pointer[func()]
	cancelRow    atomic.Pointer[func(*service.JobRow)]
	// wrap replaces the adapter that is registered, when it is set.
	wrap func(providers.ImageTaskGenerator) providers.ImageTaskGenerator
}

// faultyStore is the store of the service with the hooks of a test.
type faultyStore struct {
	service.Store
	r *resumeEnv
}

func (s faultyStore) Write(ctx context.Context, fn func(context.Context, service.Tx) error) error {
	if hook := s.r.write.Load(); hook != nil {
		(*hook)()
	}

	return s.Store.Write(ctx, fn)
}

func (s faultyStore) Jobs() service.JobRepo { return faultyJobs{s.Store.Jobs(), s.r} }

type faultyJobs struct {
	service.JobRepo
	r *resumeEnv
}

func (j faultyJobs) SaveInput(ctx context.Context, id string, in json.RawMessage, now int64) (bool, error) {
	if hook := j.r.saveInput.Load(); hook != nil {
		if err := (*hook)(in); err != nil {
			return false, err
		}
	}

	return j.JobRepo.SaveInput(ctx, id, in, now)
}

func (j faultyJobs) RequestCancel(ctx context.Context, id string, now int64) (service.JobRow, error) {
	if hook := j.r.beforeCancel.Load(); hook != nil {
		(*hook)()
	}

	row, err := j.JobRepo.RequestCancel(ctx, id, now)
	if hook := j.r.cancelRow.Load(); hook != nil && err == nil {
		(*hook)(&row)
	}

	return row, err
}

func newResumeEnv(tb testing.TB, spec resumeSpec, wide bool) *resumeEnv {
	tb.Helper()

	return newWrappedResumeEnv(tb, spec, wide, nil)
}

func newWrappedResumeEnv(
	tb testing.TB, spec resumeSpec, wide bool, wrap func(providers.ImageTaskGenerator) providers.ImageTaskGenerator,
) *resumeEnv {
	tb.Helper()

	return newResumeEnvIn(tb, spec, wide, wrap, nil)
}

// newResumeEnvIn is newWrappedResumeEnv in a workspace that has an account, when st is not nil.
func newResumeEnvIn(
	tb testing.TB, spec resumeSpec, wide bool, wrap func(providers.ImageTaskGenerator) providers.ImageTaskGenerator,
	st *studio, tune ...func(*mediaCfg),
) *resumeEnv {
	tb.Helper()

	r := &resumeEnv{
		spec: spec, fallback: "pending", confirm: true, release: make(chan struct{}), wrap: wrap,
		states: map[string]string{},
	}

	r.srv = httptest.NewServer(http.HandlerFunc(r.handle))
	tb.Cleanup(r.srv.Close)
	// A held request is let go before the server closes, whatever the transport did with its connection.
	tb.Cleanup(func() { close(r.release) })

	cfg := mediaCfg{studio: st}
	for _, fn := range tune {
		fn(&cfg)
	}

	// A generated image is an image once it is ingested, as the editor needs it to be.
	cfg.ingest = func(_ context.Context, in ingest.Input) (*ingest.Result, error) {
		res, err := fakeResult(r.ws, in)
		if err != nil {
			return nil, err
		}

		res.Kind, res.Summary.Kind = ingest.KindImage, ingest.KindImage
		// An image has no sound, and a document refuses one that has.
		res.Facts.SampleCount = 0

		return res, nil
	}
	cfg.with = func(e *env, o *service.Options) {
		m := connections.NewManager(connections.Options{
			Store: o.Store.Connections(), Now: e.clock.now,
			Vault: st.vault(filepath.Join(string(e.dir), "vault.json")),
		})
		reg := providers.NewRegistry(
			m, providers.NewPriceBook(filepath.Join(string(e.dir), "providers", providers.PriceFile)), e.clock.now,
		)

		gen := spec.adapter()
		if r.wrap != nil {
			gen = r.wrap(gen)
		}

		var p providers.Provider = gen
		if wide {
			p = wideAdapter{gen}
		}

		// Recraft answers with the image in the request: it is the provider a changed job may be pointed at.
		for _, one := range []providers.Provider{p, recraft.New()} {
			if err := reg.Register(one); err != nil {
				tb.Fatal(err)
			}
		}

		o.Connections, o.Providers = m, reg
	}

	cfg.wrapStore = func(s service.Store) service.Store { return faultyStore{s, r} }

	r.mediaEnv = newMediaEnv(tb, cfg)
	r.hold.Store(true)
	r.prj = r.newProject("p")

	c, err := r.svc.ConnectionCreate(r.as(ui), service.ConnectionCreateRequest{
		Kind: spec.kind, Label: spec.kind, Endpoint: r.srv.URL + spec.prefix, Accepts: []string{"text"},
		Secret: spec.secret,
	})
	if err != nil {
		tb.Fatal(err)
	}

	r.conn = c.ID

	micros := int64(resumePrice)
	if _, err := r.svc.ProviderPriceSet(r.asPerson(), service.ProviderPriceSetRequest{
		Provider: spec.kind, Model: spec.model, Currency: "USD", Unit: provider.UnitImage, UnitMicros: &micros,
	}); err != nil {
		tb.Fatal(err)
	}

	return r
}

func taskNumber(n int32) string { return fmt.Sprintf("%08d-1111-4222-8333-444455556666", n) }

// setState is the state every task of the provider is in: pending, done or failed.
func (r *resumeEnv) setState(state string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.fallback = state
}

func (r *resumeEnv) stateNow() string {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.fallback
}

func (r *resumeEnv) confirms() bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.confirm
}

// holdRequest keeps a request until it ends or the test is over.
func (r *resumeEnv) holdRequest(req *http.Request) {
	select {
	case <-req.Context().Done():
	case <-r.release:
	}
}

func (r *resumeEnv) handle(w http.ResponseWriter, req *http.Request) {
	base := "http://" + req.Host

	// The key is sent in a header, and never in an address.
	if strings.Contains(req.URL.String(), apiKey) {
		r.keyInAddress.Add(1)
	}
	write := func(status int, body string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}

	if _, ok := r.spec.cancel(req); ok {
		r.cancels.Add(1)

		status, body := r.spec.answer(r.confirms())
		write(status, body)

		return
	}

	pollID, isPoll := r.spec.poll(req)
	resultID, isResult := r.spec.result(req)

	switch {
	case r.spec.isSubmit(req):
		n := r.submits.Add(1)

		if r.holdSubmit.Load() == n {
			r.holdRequest(req)

			return
		}

		if r.refuseSubmit.Load() == n {
			write(http.StatusUnprocessableEntity, `{}`)

			return
		}

		if status := r.submitStatus.Load(); status != 0 {
			write(int(status), `{}`)

			return
		}

		r.mu.Lock()
		override := r.submitOverride
		r.mu.Unlock()

		if override != "" {
			write(200, override)

			return
		}

		write(200, r.spec.submitBody(taskNumber(n), base))
	case (isPoll || isResult) && r.park.Load():
		r.parked.Add(1)
		r.holdRequest(req)
	case isPoll || isResult:
		id := pollID
		if !isPoll {
			id = resultID
		}

		state := r.stateNow()

		r.mu.Lock()
		// The task of fal.ai is the id with the owner and the app, and its address has the id alone.
		if own := r.states[id]; own != "" {
			state = own
		}
		r.mu.Unlock()

		if isPoll {
			r.polls.Add(1)
		}

		if state == "pending" {
			n := r.pending.Add(1)

			if hook := r.beforeAnswer.Load(); hook != nil {
				(*hook)(n)
			}
		}

		write(200, r.spec.body(state, id, base))
	case req.URL.Path == "/out.png":
		n := r.files.Add(1)

		if r.holdFile.Load() {
			r.holdRequest(req)

			return
		}

		if r.onePicture.Load() {
			n = 1
		}

		runHook(&r.onFile)

		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngOf(int(n)))
	default:
		r.others.Add(1)
		http.NotFound(w, req)
	}
}

// start asks for count images and approves the job, which waits in the queue until the test runs it.
func (r *resumeEnv) start(count int) *service.Job {
	r.t.Helper()

	job, err := r.svc.ImageGenerate(r.as(token), service.ImageGenerateRequest{
		ProjectID: r.prj, ConnectionID: r.conn,
		Model: r.spec.model, Prompt: "A red fox", Size: "1024x1024", Count: count,
	})
	if err != nil {
		r.t.Fatal(err)
	}

	if job.State != service.JobWaitingApproval {
		r.t.Fatalf("the job is %s, want waiting_approval", job.State)
	}

	if n := r.submits.Load(); n != 0 {
		r.t.Fatalf("%d submissions before a person approved", n)
	}

	if err := r.approve(job.ApprovalID); err != nil {
		r.t.Fatal(err)
	}

	return r.job(job.JobID)
}

// run runs a queued job to its end, with the queue open so that the ingest of what it stores runs.
func (r *resumeEnv) run(id string) *service.Job {
	r.t.Helper()

	r.hold.Store(false)
	defer r.hold.Store(true)

	if err := r.runner.RunJob(context.Background(), id); err != nil {
		r.t.Fatal(err)
	}

	return r.job(id)
}

// interrupt runs the job until cond holds and then ends the context, as a shutdown does: the job is queued again.
func (r *resumeEnv) interrupt(id, what string, cond func() bool) {
	r.t.Helper()

	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)

	go func() { ended <- r.runner.RunJob(ctx, id) }()

	eventually(r.t, what, cond)

	// The run is stopped while the one request it makes is held. A read that was cut on its way could reach the
	// server after the run ended, and would be counted as one of the next run.
	if r.holdSubmit.Load() == 0 && !r.holdFile.Load() {
		held := r.parked.Load()

		r.park.Store(true)
		eventually(r.t, what+", and a read that is held", func() bool { return r.parked.Load() > held })
	}

	stop()

	err := <-ended

	r.park.Store(false)

	if !errors.Is(err, context.Canceled) {
		r.t.Fatalf("the interrupted run returned %v", err)
	}

	if st := r.job(id).State; st != service.JobQueued {
		r.t.Fatalf("the interrupted job is %s, want queued", st)
	}
}

// saved is what the interrupted job left in its input.
type savedTasks struct {
	Asked int `json:"asked"`
	Tasks []struct {
		ID      string `json:"id"`
		Address string `json:"address"`
	} `json:"tasks"`
}

func (r *resumeEnv) saved(id string) savedTasks {
	r.t.Helper()

	row, err := r.store.Jobs().Get(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}

	var s savedTasks
	if err := json.Unmarshal(row.Input, &s); err != nil {
		r.t.Fatal(err)
	}

	return s
}

// eachResume runs a test for each of the five providers, in an environment of its own.
func eachResume(t *testing.T, wide bool, fn func(t *testing.T, r *resumeEnv)) {
	t.Helper()

	specs := resumeSpecs()
	for i := range specs {
		spec := specs[i]

		t.Run(spec.name, func(t *testing.T) {
			t.Parallel()
			fn(t, newResumeEnv(t, spec, wide))
		})
	}
}

// Acceptance criterion 1 of epic 119: a restart during the polling, after the task was saved, makes exactly one
// submission, delivers the image and records one cost.
func TestImageResume_ARestartAfterTheTaskWasSavedMakesOneSubmission(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		job := r.start(1)

		r.interrupt(job.JobID, "two polls", func() bool { return r.polls.Load() >= 2 })

		s := r.saved(job.JobID)
		if s.Asked != 1 || len(s.Tasks) != 1 || s.Tasks[0].ID == "" {
			t.Fatalf("the stored input has no task: %+v", s)
		}

		if n := r.spentToday(); n != resumePrice {
			t.Errorf("the reservation of an interrupted job stays counted: spent = %d", n)
		}

		r.setState("done")

		done := r.run(job.JobID)
		if done.State != service.JobSucceeded || done.Result == nil || done.Result.Generated.Delivered != 1 {
			t.Fatalf("the resumed job = %+v (%+v)", done, done.Error)
		}

		if n := r.submits.Load(); n != 1 {
			t.Fatalf("submissions = %d, want exactly 1 across the restart", n)
		}

		t.Logf(
			"one image, %s: %d submission, %d polls, ledger %d",
			r.spec.name,
			r.submits.Load(),
			r.polls.Load(),
			r.spentToday(),
		)

		if n := r.spentToday(); n != resumePrice {
			t.Errorf("a restarted job is charged once: spent = %d, want %d", n, resumePrice)
		}

		if got := r.saved(job.JobID); len(got.Tasks) != 1 || got.Tasks[0].ID != s.Tasks[0].ID {
			t.Errorf("the task changed across the restart: %+v", got)
		}
	})
}

// A restart during the download of the image: the task is done at the provider, the file is fetched again.
func TestImageResume_ARestartDuringTheDownloadFetchesTheImageAgain(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.setState("done")
		r.holdFile.Store(true)

		job := r.start(1)

		r.interrupt(job.JobID, "the download", func() bool { return r.files.Load() >= 1 })
		r.holdFile.Store(false)

		done := r.run(job.JobID)
		if done.State != service.JobSucceeded || done.Result.Generated.Delivered != 1 {
			t.Fatalf("the resumed job = %+v (%+v)", done, done.Error)
		}

		if n := r.submits.Load(); n != 1 {
			t.Fatalf("submissions = %d, want 1", n)
		}

		if n := r.spentToday(); n != resumePrice {
			t.Errorf("spent = %d, want %d", n, resumePrice)
		}
	})
}

// A restart before the run: nothing was asked, so the run is the first and asks once.
func TestImageResume_ARunAsksOnceAndSavesTheTaskBeforeItsFirstPoll(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		var atFirstPoll atomic.Value

		// The first read answers pending, and the input is read as it stands when that read is answered.
		hook := func(n int32) {
			if n != 1 {
				return
			}

			if id, _ := r.jobID.Load().(string); id != "" {
				if row, err := r.store.Jobs().Get(context.Background(), id); err == nil {
					atFirstPoll.Store(row.Input)
				}
			}
		}
		r.beforeAnswer.Store(&hook)

		job := r.start(1)
		r.jobID.Store(job.JobID)

		r.interrupt(job.JobID, "a poll", func() bool { return r.pending.Load() >= 2 })
		r.setState("done")

		done := r.run(job.JobID)
		if done.State != service.JobSucceeded || r.submits.Load() != 1 || r.spentToday() != resumePrice {
			t.Fatalf("job = %+v, submissions %d, spent %d", done, r.submits.Load(), r.spentToday())
		}

		raw, _ := atFirstPoll.Load().(json.RawMessage)

		var s savedTasks
		if err := json.Unmarshal(raw, &s); err != nil || len(s.Tasks) != 1 {
			t.Fatalf("the input at the first poll = %s (%v): the task was not saved before it", raw, err)
		}
	})
}

// The window that stays open (SDD-016 section 6.7): a restart between the request and the answer never asks for the
// image again; it is not delivered, and its price is recorded, since the provider may have charged it.
func TestImageResume_ARestartInTheWindowNeverSubmitsAgainAndRecordsThePrice(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.holdSubmit.Store(1)
		r.refuseSubmit.Store(2)

		job := r.start(1)

		r.interrupt(job.JobID, "the submission", func() bool { return r.submits.Load() >= 1 })

		if s := r.saved(job.JobID); s.Asked != 1 || len(s.Tasks) != 0 {
			t.Fatalf("the stored input = %+v, want one submission begun and no task", s)
		}

		done := r.run(job.JobID)
		if done.State != service.JobFailed || done.Error == nil || done.Error.Code != service.CodeProvider ||
			done.Error.Details["code"] != "not_resubmitted" {
			t.Fatalf("the resumed job = %+v (%+v)", done, done.Error)
		}

		if n := r.submits.Load(); n != 1 {
			t.Fatalf("submissions = %d, want 1: the image is never asked for again", n)
		}

		if n := r.spentToday(); n != resumePrice {
			t.Errorf("the image the provider may have charged is recorded: spent = %d, want %d", n, resumePrice)
		}
	})
}

// A batch that restarts after some of its tasks were submitted submits only the missing ones, and the image whose
// answer was lost is not asked for again. Acceptance criterion 2.
func TestImageResume_ABatchSubmitsOnlyTheImagesThatWereNeverAsked(t *testing.T) {
	t.Parallel()

	eachResume(t, true, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.holdSubmit.Store(2)

		job := r.start(3)

		r.interrupt(job.JobID, "the second submission", func() bool { return r.submits.Load() >= 2 })

		if s := r.saved(job.JobID); s.Asked != 2 || len(s.Tasks) != 1 {
			t.Fatalf("the stored input = %+v, want two begun and one task", s)
		}

		r.setState("done")

		done := r.run(job.JobID)
		if done.State != service.JobSucceeded || done.Result.Generated.Delivered != 2 ||
			done.Result.Generated.Requested != 3 || len(done.Result.Generated.Notes) != 1 {
			t.Fatalf("the resumed job = %+v (%+v)", done, done.Error)
		}

		if n := r.submits.Load(); n != 3 {
			t.Fatalf("submissions = %d, want 3: the first, the lost one and the one never asked for", n)
		}

		t.Logf("batch of 3, %s: %d submissions, ledger %d", r.spec.name, r.submits.Load(), r.spentToday())

		// Two images delivered and one the provider may have charged.
		if n := r.spentToday(); n != 3*resumePrice {
			t.Errorf("spent = %d, want %d", n, 3*resumePrice)
		}
	})
}

// All the tasks of a batch were saved: a restart submits nothing and delivers every image.
func TestImageResume_ABatchWithEveryTaskSavedSubmitsNothingMore(t *testing.T) {
	t.Parallel()

	eachResume(t, true, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		job := r.start(3)

		r.interrupt(job.JobID, "polls", func() bool { return r.polls.Load() >= 3 })

		if s := r.saved(job.JobID); s.Asked != 3 || len(s.Tasks) != 3 {
			t.Fatalf("the stored input = %+v, want three tasks", s)
		}

		r.setState("done")

		done := r.run(job.JobID)
		if done.State != service.JobSucceeded || done.Result.Generated.Delivered != 3 ||
			len(done.Result.Generated.Notes) != 0 {
			t.Fatalf("the resumed job = %+v (%+v)", done, done.Error)
		}

		if n := r.submits.Load(); n != 3 {
			t.Fatalf("submissions = %d, want 3", n)
		}

		if n := r.spentToday(); n != 3*resumePrice {
			t.Errorf("spent = %d, want %d", n, 3*resumePrice)
		}
	})
}

// The limit counts from the submission: a restart does not extend it. The task is polled once after the limit, and
// then it is a timeout that is owed.
func TestImageResume_TheTimeLimitCountsFromTheSubmissionNotFromTheRestart(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.refuseSubmit.Store(2)

		job := r.start(1)

		r.interrupt(job.JobID, "polls", func() bool { return r.polls.Load() >= 2 })

		// Nine minutes pass while the server is down; the restart still has a minute left, and two more pass in it.
		r.clock.advance(9 * time.Minute)

		before := r.pending.Load()
		hook := func(n int32) {
			if n == before+3 {
				r.clock.advance(2 * time.Minute)
			}
		}
		r.beforeAnswer.Store(&hook)

		done := r.run(job.JobID)
		if done.State != service.JobFailed || done.Error == nil || done.Error.Details["kind"] != providers.KindTimeout {
			t.Fatalf("the resumed job = %+v (%+v)", done, done.Error)
		}

		if n := r.pending.Load() - before; n != 3 {
			t.Errorf("the restart polled %d times, want 3: the limit passed at the third", n)
		}

		if r.submits.Load() != 1 || r.spentToday() != resumePrice {
			t.Errorf("submissions %d, spent %d; want 1 and %d", r.submits.Load(), r.spentToday(), resumePrice)
		}
	})
}

// A restart after the limit polls once, and a task that is still pending is a timeout that is owed.
func TestImageResume_ARestartAfterTheLimitPollsOnceAndTimesOut(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.refuseSubmit.Store(2)

		job := r.start(1)

		r.interrupt(job.JobID, "polls", func() bool { return r.pending.Load() >= 2 })
		r.clock.advance(11 * time.Minute)

		before := r.pending.Load()

		done := r.run(job.JobID)
		if done.State != service.JobFailed || done.Error == nil || done.Error.Details["kind"] != providers.KindTimeout {
			t.Fatalf("the resumed job = %+v (%+v)", done, done.Error)
		}

		if n := r.pending.Load() - before; n != 1 {
			t.Errorf("the restart polled %d times, want 1", n)
		}

		if r.submits.Load() != 1 || r.spentToday() != resumePrice {
			t.Errorf("submissions %d, spent %d; want 1 and %d", r.submits.Load(), r.spentToday(), resumePrice)
		}
	})
}

// A restart after the limit polls once, so a task that finished while the server was down is delivered.
func TestImageResume_ARestartAfterTheLimitStillDeliversATaskThatFinished(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		job := r.start(1)

		r.interrupt(job.JobID, "polls", func() bool { return r.polls.Load() >= 2 })
		r.clock.advance(time.Hour)
		r.setState("done")

		before := r.pending.Load()

		done := r.run(job.JobID)
		if done.State != service.JobSucceeded || done.Result.Generated.Delivered != 1 {
			t.Fatalf("the resumed job = %+v (%+v)", done, done.Error)
		}

		if n := r.pending.Load() - before; n != 0 {
			t.Errorf("a task that finished was read as pending %d times after the restart", n)
		}
	})
}

// Acceptance criterion 3: a cancel after a restart asks the provider to cancel every saved task and records the cost
// when the provider does not confirm it.
func TestImageResume_ACancelAfterARestartAsksForEveryTaskAndRecordsWhatIsNotConfirmed(t *testing.T) {
	t.Parallel()

	specs := resumeSpecs()

	for i := range specs {
		spec := specs[i]

		for _, confirm := range []bool{true, false} {
			confirmed := confirm && spec.confirms

			t.Run(fmt.Sprintf("%s/confirm=%v", spec.name, confirm), func(t *testing.T) {
				t.Parallel()

				e := newResumeEnv(t, spec, true)
				e.mu.Lock()
				e.confirm = confirm
				e.mu.Unlock()

				job := e.start(2)

				e.interrupt(job.JobID, "polls", func() bool { return e.polls.Load() >= 2 })

				if s := e.saved(job.JobID); len(s.Tasks) != 2 {
					t.Fatalf("the stored input = %+v, want two tasks", s)
				}

				if _, err := e.svc.JobCancel(e.as(token), service.JobCancelRequest{JobID: job.JobID}); err != nil {
					t.Fatal(err)
				}

				if st := e.job(job.JobID).State; st != service.JobCancelled {
					t.Fatalf("job = %s, want cancelled", st)
				}

				wantAsks := int32(0)
				if e.spec.asks {
					wantAsks = 2
				}

				if n := e.cancels.Load(); n != wantAsks {
					t.Errorf("cancels = %d, want %d: every saved task is asked for", n, wantAsks)
				}

				want := int64(2 * resumePrice)
				if confirmed {
					want = 0
				}

				if n := e.spentToday(); n != want {
					t.Errorf("spent = %d, want %d", n, want)
				}

				if n := e.submits.Load(); n != 2 {
					t.Errorf("submissions = %d, want 2", n)
				}
			})
		}
	}
}

// A cancel of a job that is running stops the polling, asks for the task and records what is not confirmed.
func TestImageResume_ACancelWhileRunningAsksForTheTaskAndRecordsWhatIsOwed(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		job := r.start(1)
		ended := make(chan error, 1)

		go func() { ended <- r.runner.RunJob(context.Background(), job.JobID) }()

		eventually(t, "two polls", func() bool { return r.polls.Load() >= 2 })

		if _, err := r.svc.JobCancel(r.as(token), service.JobCancelRequest{JobID: job.JobID}); err != nil {
			t.Fatal(err)
		}

		if err := <-ended; err != nil {
			t.Fatal(err)
		}

		if st := r.job(job.JobID).State; st != service.JobCancelled {
			t.Fatalf("job = %s, want cancelled", st)
		}

		wantAsks, want := int32(0), int64(resumePrice)

		if r.spec.asks {
			wantAsks = 1
		}

		if r.spec.confirms {
			want = 0
		}

		if n := r.cancels.Load(); n != wantAsks {
			t.Errorf("cancels = %d, want %d", n, wantAsks)
		}

		if n := r.spentToday(); n != want {
			t.Errorf("spent = %d, want %d", n, want)
		}

		if r.files.Load() != 0 {
			t.Error("a cancelled job downloaded an image")
		}
	})
}

// A job that fails after the provider accepted it is recorded as the provider says: free when it says the task is
// free, owed when it does not.
func TestImageResume_AFailedTaskIsRecordedAsTheProviderSaysItIsCharged(t *testing.T) {
	t.Parallel()

	free := map[string]bool{"higgsfield": true}

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.setState("failed")

		done := r.run(r.start(1).JobID)
		if done.State != service.JobFailed || done.Error == nil || done.Error.Code != service.CodeProvider {
			t.Fatalf("job = %+v (%+v)", done, done.Error)
		}

		want := int64(resumePrice)
		if free[r.spec.name] {
			want = 0
		}

		if n := r.spentToday(); n != want || r.submits.Load() != 1 {
			t.Errorf("spent = %d with %d submissions, want %d with 1", n, r.submits.Load(), want)
		}
	})
}

// The one submission goes through the same job when the answer of the provider cannot be used: the job records the
// price, saves nothing, and does not ask again.
func TestImageResume_AnAnswerWithNoUsableTaskIsRecordedAndNeverRepeated(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.mu.Lock()
		r.submitOverride = `{"id":"a/b","request_id":"a/b","polling_url":"` + r.srv.URL + `/v1/x"}`
		r.mu.Unlock()

		job := r.start(1)

		done := r.run(job.JobID)
		if done.State != service.JobFailed || done.Error == nil {
			t.Fatalf("job = %+v", done)
		}

		if n := r.submits.Load(); n != 1 {
			t.Fatalf("submissions = %d, want 1", n)
		}

		if n := r.spentToday(); n != resumePrice {
			t.Errorf("spent = %d, want %d: the task may have been charged", n, resumePrice)
		}

		if s := r.saved(job.JobID); len(s.Tasks) != 0 {
			t.Errorf("a task that cannot be used was saved: %+v", s)
		}
	})
}

// A refusal costs nothing and is not asked again.
func TestImageResume_ARefusedSubmissionCostsNothing(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.submitStatus.Store(http.StatusUnprocessableEntity)

		done := r.run(r.start(1).JobID)
		if done.State != service.JobFailed || r.submits.Load() != 1 || r.spentToday() != 0 {
			t.Fatalf("job = %s, submissions %d, spent %d", done.State, r.submits.Load(), r.spentToday())
		}
	})
}
