package servicetest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/bfl"
	"github.com/AlexGalhardo/stuarty/service/providers/elevenlabs"
	"github.com/AlexGalhardo/stuarty/service/providers/fal"
	"github.com/AlexGalhardo/stuarty/service/providers/higgsfield"
	"github.com/AlexGalhardo/stuarty/service/providers/ideogram"
	"github.com/AlexGalhardo/stuarty/service/providers/luma"
	"github.com/AlexGalhardo/stuarty/service/providers/recraft"
	"github.com/AlexGalhardo/stuarty/service/providers/replicate"
	"github.com/AlexGalhardo/stuarty/service/providers/runway"
	"github.com/AlexGalhardo/stuarty/service/vault"
)

const (
	nativeTask  = "9b3c1f0e-1111-4222-8333-444455556666"
	nativePrice = 50_000
)

// nativeEnv is an environment with the nine native providers of epic 109 registered and one loopback server, which
// answers as Higgsfield does, as the only place any of them may reach.
type nativeEnv struct {
	*mediaEnv

	srv           *httptest.Server
	hits, submits atomic.Int32
	prj           string

	mu sync.Mutex
	// status is the answer of the status of a request.
	status string
}

func newNativeEnv(t *testing.T) *nativeEnv {
	t.Helper()

	n := &nativeEnv{status: `{"status":"in_progress"}`}
	n.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.hits.Add(1)

		n.mu.Lock()
		defer n.mu.Unlock()

		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/cancel"):
			// A request that already started cannot be cancelled (the billing page of Higgsfield): no confirmation.
			w.WriteHeader(http.StatusBadRequest)
		case r.Method == http.MethodPost:
			n.submits.Add(1)

			_, _ = fmt.Fprintf(w, `{"request_id":%q}`, nativeTask)
		case strings.HasSuffix(r.URL.Path, "/status"):
			_, _ = w.Write([]byte(n.status))
		case r.URL.Path == "/out.png" && r.Header.Get("Authorization") == "":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngOf(7))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(n.srv.Close)

	var cfg mediaCfg

	cfg.with = func(e *env, o *service.Options) {
		m := connections.NewManager(connections.Options{
			Store: o.Store.Connections(), Now: e.clock.now,
			Vault: vault.Open(filepath.Join(string(e.dir), "vault.json"), vault.NewMemoryProvider(nil)),
		})
		reg := providers.NewRegistry(
			m, providers.NewPriceBook(filepath.Join(string(e.dir), "providers", providers.PriceFile)), e.clock.now,
		)

		for _, p := range []providers.Provider{
			&higgsfield.Adapter{Interval: 1}, fal.New(), replicate.New(), runway.New(), luma.New(), bfl.New(),
			ideogram.New(), recraft.New(), elevenlabs.New(),
		} {
			if err := reg.Register(p); err != nil {
				t.Fatal(err)
			}
		}

		o.Connections, o.Providers = m, reg
	}

	n.mediaEnv = newMediaEnv(t, cfg)
	n.prj = n.newProject("p")

	return n
}

func (n *nativeEnv) answer(status string) {
	n.mu.Lock()
	defer n.mu.Unlock()

	n.status = status
}

// connect makes a connection of a provider to the loopback server and prices a model of it.
func (n *nativeEnv) connect(kind, model, unit string) string {
	n.t.Helper()

	c, err := n.svc.ConnectionCreate(n.as(ui), service.ConnectionCreateRequest{
		Kind: kind, Label: kind, Endpoint: n.srv.URL, Accepts: []string{"text"}, Secret: "keyid:" + apiKey,
	})
	if err != nil {
		n.t.Fatal(err)
	}

	micros := int64(nativePrice)
	if _, err := n.svc.ProviderPriceSet(n.asPerson(), service.ProviderPriceSetRequest{
		Provider: kind, Model: model, Currency: "USD", Unit: unit, UnitMicros: &micros,
	}); err != nil {
		n.t.Fatal(err)
	}

	return c.ID
}

func (n *nativeEnv) higgsfieldImage() *service.Job {
	n.t.Helper()

	job, err := n.svc.ImageGenerate(n.as(token), service.ImageGenerateRequest{
		ProjectID: n.prj, ConnectionID: n.connect(higgsfield.ID, higgsfield.ImageModel, provider.UnitImage),
		Model: higgsfield.ImageModel, Prompt: "A red fox", Size: "1024x1024", Count: 1,
	})
	if err != nil {
		n.t.Fatal(err)
	}

	return job
}

// Every native provider waits for a person: an agent's request stays in the queue, the agent cannot approve it, and
// the provider is asked nothing.
func TestNativeGenerate_EveryProviderWaitsForAPersonAndAsksNothing(t *testing.T) {
	t.Parallel()

	n := newNativeEnv(t)

	for _, tc := range []struct{ kind, model, unit string }{
		{higgsfield.ID, higgsfield.ImageModel, provider.UnitImage},
		{higgsfield.ID, higgsfield.VideoModel, provider.UnitSecond},
		{fal.ID, fal.ImageModel, provider.UnitImage},
		{fal.ID, fal.VideoModel, provider.UnitSecond},
		{replicate.ID, replicate.ImageModel, provider.UnitImage},
		{replicate.ID, replicate.VideoModel, provider.UnitSecond},
		{runway.ID, runway.Model, provider.UnitSecond},
		{luma.ID, luma.ImageModel, provider.UnitImage},
		{luma.ID, luma.VideoModel, provider.UnitSecond},
		{bfl.ID, "flux-2-pro", provider.UnitImage},
		{ideogram.ID, ideogram.Model, provider.UnitImage},
		{recraft.ID, recraft.ModelV4, provider.UnitImage},
		{elevenlabs.ID, "eleven_multilingual_v2", provider.UnitMChar},
	} {
		conn := n.connect(tc.kind, tc.model, tc.unit)

		var (
			job *service.Job
			err error
		)

		switch tc.unit {
		case provider.UnitImage:
			job, err = n.svc.ImageGenerate(n.as(token), service.ImageGenerateRequest{
				ProjectID: n.prj, ConnectionID: conn,
				Model: tc.model, Prompt: "p", Size: "1024x1024", Count: 1,
			})
		case provider.UnitSecond:
			job, err = n.svc.VideoGenerate(n.as(token), service.VideoGenerateRequest{
				ProjectID: n.prj, ConnectionID: conn, Model: tc.model, Prompt: "p", Seconds: 5, Aspect: "16:9",
			})
		default:
			job, err = n.svc.VoiceGenerate(n.as(token), service.VoiceGenerateRequest{
				ProjectID: n.prj, ConnectionID: conn,
				Model: tc.model, Text: "hello", Voice: "Rachel01", Format: "mp3",
			})
		}

		if err != nil || job.State != service.JobWaitingApproval || job.Estimate == nil || job.Estimate.Micros <= 0 {
			t.Errorf("%s %s: job = %+v, %v; want it waiting with an estimate", tc.kind, tc.model, job, err)

			continue
		}

		_, aerr := n.svc.ApprovalDecide(
			n.as(token), service.ApprovalDecideRequest{ID: job.ApprovalID, Decision: "approve"},
		)
		if code(aerr) != service.CodePrivilegedSession {
			t.Errorf("%s %s: an agent approved its own request: %v", tc.kind, tc.model, aerr)
		}
	}

	if hits := n.hits.Load(); hits != 0 {
		t.Errorf("%d requests were made before a person approved", hits)
	}
}

func TestNativeGenerate_AnApprovedImageIsAnAssetWithACompleteOrigin(t *testing.T) {
	t.Parallel()

	n := newNativeEnv(t)
	n.answer(`{"status":"completed","images":[{"url":"` + n.srv.URL + `/out.png"}]}`)

	job := n.higgsfieldImage()
	if err := n.approve(job.ApprovalID); err != nil {
		t.Fatal(err)
	}

	done := n.job(job.JobID)
	if done.State != service.JobSucceeded || len(done.Result.Generated.Items) != 1 {
		t.Fatalf("job = %+v (%+v)", done, done.Error)
	}

	a, err := n.svc.AssetGet(n.as(token), service.AssetRef{Hash: done.Result.Generated.Items[0].Hash})
	if err != nil {
		t.Fatal(err)
	}

	if o := a.Origin; o.Kind != "generated" || o.Provider != higgsfield.ID || o.Model != higgsfield.ImageModel ||
		o.Prompt != "A red fox" || o.CostMicros == nil || *o.CostMicros != nativePrice || a.CreatedBy != token {
		t.Errorf("origin = %+v, created by %q", o, a.CreatedBy)
	}

	if spent := n.spentToday(); spent != nativePrice || n.submits.Load() != 1 {
		t.Errorf("spent %d with %d submissions, want %d with 1", spent, n.submits.Load(), nativePrice)
	}
}

// The first generation of a provider that documents no host ends here: the image was made and charged, so the
// ledger has it, and the error names the host that a person must check and add.
func TestNativeGenerate_AnImageOnAnUnlistedHostIsChargedAndNamesTheHost(t *testing.T) {
	t.Parallel()

	n := newNativeEnv(t)
	n.answer(`{"status":"completed","images":[{"url":"https://cdn.example.test/i.png"}]}`)

	job := n.higgsfieldImage()
	if err := n.approve(job.ApprovalID); err != nil {
		t.Fatal(err)
	}

	done := n.job(job.JobID)
	if done.State != service.JobFailed || done.Error == nil ||
		done.Error.Code != service.CodeConnectionDestination ||
		!strings.Contains(done.Error.Message, "cdn.example.test") ||
		done.Error.Details["reason"] != "media_host" || done.Error.Details["host"] != "cdn.example.test" ||
		!strings.Contains(done.Error.Hint, "Connections page") {
		t.Fatalf("job = %+v (%+v)", done, done.Error)
	}

	if spent := n.spentToday(); spent != nativePrice {
		t.Errorf("spent %d, want %d", spent, nativePrice)
	}

	// The same file asked for from the image editor is charged too.
	doc, err := n.svc.ImageCreate(n.as(token), service.ImageCreateRequest{Preset: "video_thumbnail"})
	if err != nil {
		t.Fatal(err)
	}

	job, err = n.svc.ImageModelEdit(n.as(token), service.ImageModelEditRequest{
		ProjectID:    n.prj,
		ConnectionID: n.connect(higgsfield.ID, higgsfield.ImageModel, provider.UnitImage), ImageID: doc.ImageID,
		Operation: provider.OperationGenerate, Model: higgsfield.ImageModel, Prompt: "A red fox", Size: "1024x1024",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := n.approve(job.ApprovalID); err != nil {
		t.Fatal(err)
	}

	done = n.job(job.JobID)
	if done.State != service.JobFailed || done.Error == nil || done.Error.Details["host"] != "cdn.example.test" {
		t.Fatalf("job = %+v (%+v)", done, done.Error)
	}

	if spent := n.spentToday(); spent != 2*nativePrice {
		t.Errorf("spent %d, want %d", spent, 2*nativePrice)
	}
}

// Cancelling the job stops the polling. The request goes on at the provider, so its cost stays in the ledger.
func TestNativeGenerate_ACancelledImageRecordsWhatMayBeCharged(t *testing.T) {
	t.Parallel()

	n := newNativeEnv(t)
	n.hold.Store(true)

	job := n.higgsfieldImage()
	if err := n.approve(job.ApprovalID); err != nil {
		t.Fatal(err)
	}

	ended := make(chan error, 1)

	go func() { ended <- n.runner.RunJob(context.Background(), job.JobID) }()

	eventually(t, "two polls", func() bool { return n.hits.Load() >= 3 })

	if _, err := n.svc.JobCancel(n.as(token), service.JobCancelRequest{JobID: job.JobID}); err != nil {
		t.Fatal(err)
	}

	if err := <-ended; err != nil {
		t.Fatal(err)
	}

	if done := n.job(job.JobID); done.State != service.JobCancelled {
		t.Fatalf("job = %+v (%+v)", done, done.Error)
	}

	if spent := n.spentToday(); spent != nativePrice || n.submits.Load() != 1 {
		t.Errorf("spent %d with %d submissions, want %d with 1", spent, n.submits.Load(), nativePrice)
	}
}

// The test of a provider with a documented list of models makes no request, so it does not say that the provider
// answered; one that reads an endpoint does.
func TestConnectionTest_AKeyThatWasNotSentIsNotSaidToBeChecked(t *testing.T) {
	t.Parallel()

	n := newNativeEnv(t)

	for _, kind := range []string{higgsfield.ID, fal.ID, replicate.ID, runway.ID, luma.ID, ideogram.ID} {
		res, err := n.svc.ConnectionTest(n.as(ui), service.ConnectionRef{ID: n.connect(kind, "m", provider.UnitImage)})
		if err != nil || !res.OK || res.Status != 0 || !strings.Contains(res.Message, "was not checked") {
			t.Errorf("%s: %+v, %v; want it to say the key was not checked", kind, res, err)
		}
	}

	if hits := n.hits.Load(); hits != 0 {
		t.Fatalf("%d requests were made", hits)
	}

	for _, kind := range []string{bfl.ID, recraft.ID, elevenlabs.ID} {
		res, err := n.svc.ConnectionTest(n.as(ui), service.ConnectionRef{ID: n.connect(kind, "m", provider.UnitImage)})
		if err != nil || res.OK || res.Status != http.StatusNotFound {
			t.Errorf("%s: %+v, %v; want the status the provider answered", kind, res, err)
		}
	}
}

// A connection made on any surface lists the hosts the documentation of the provider names, unless the request
// names its own hosts or none.
func TestConnectionCreate_AProviderListsItsDocumentedHostsUnlessTheRequestNamesHosts(t *testing.T) {
	t.Parallel()

	n := newNativeEnv(t)

	for name, tc := range map[string]struct {
		given, want []string
	}{
		"left out":       {nil, []string{"queue.fal.run", "v3.fal.media", "fal.media"}},
		"an empty list":  {[]string{}, []string{"queue.fal.run"}},
		"its own choice": {[]string{"cdn.example.com"}, []string{"queue.fal.run", "cdn.example.com"}},
	} {
		c, err := n.svc.ConnectionCreate(n.as(ui), service.ConnectionCreateRequest{
			Kind: fal.ID, Label: name, Endpoint: fal.DefaultEndpoint, Hosts: tc.given, Accepts: []string{"text"},
			Secret: apiKey,
		})
		if err != nil || !slices.Equal(c.Hosts, tc.want) {
			t.Errorf("%s: %+v, %v; want %v", name, c, err, tc.want)
		}
	}
}
