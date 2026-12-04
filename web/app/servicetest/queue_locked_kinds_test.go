package servicetest

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	core "github.com/AlexGalhardo/stuarty/core/approval"
	"github.com/AlexGalhardo/stuarty/service"
)

// What a locked studio does to the jobs that are not a generation (SDD-005 section 14.9): every kind whose input is
// sealed waits for the sign-in, a kind that spends keeps its reservation, and a run that ends while the studio locks
// is settled and not released. The probe is a kind that spends and has no way to ask a provider anything.

// dropped is a queue that loses every message: the test delivers the job itself, as a worker would.
type dropped struct{}

func (dropped) Enqueue(context.Context, service.Tx, string, string) error { return nil }

// lockedProbe is an environment with an account, the probe registered and no worker.
type lockedProbe struct {
	*env
	st     *studio
	p      *probe
	runner service.JobRunner
	// onRun runs inside the probe, before it answers.
	onRun func()
}

func newLockedProbe(tb testing.TB, p *probe) *lockedProbe {
	tb.Helper()

	l := &lockedProbe{p: p, st: newStudio(tb)}

	l.env = newEnvWith(tb, func(e *env, o *service.Options) {
		o.Store = l.st.attach(e, o)
		o.Enqueue = l.st.watch(dropped{})

		kind := p.kind()
		run := kind.Run
		kind.Run = func(ctx context.Context, job service.JobRun) (service.JobOutcome, error) {
			if l.onRun != nil {
				l.onRun()
			}

			return run(ctx, job)
		}
		o.JobKinds = []service.ApprovableKind{kind}
	})

	r, ok := service.RunnerOf(l.svc)
	if !ok {
		tb.Fatal("the service has no job runner")
	}

	l.runner = r

	return l
}

// approved is a job of the probe that a person approved and nobody has run.
func (l *lockedProbe) approved() string {
	l.t.Helper()

	job, err := l.submit(l.as(token), l.newProject("p"))
	if err != nil {
		l.t.Fatal(err)
	}

	if err := l.approve(job.ApprovalID); err != nil {
		l.t.Fatal(err)
	}

	return job.JobID
}

func (l *lockedProbe) row(id string) service.JobRow {
	l.t.Helper()

	row, err := l.store.Jobs().Get(context.Background(), id)
	if err != nil {
		l.t.Fatal(err)
	}

	return row
}

// entries is the number of entries of the ledger of a job that count, reserved or settled.
func (l *lockedProbe) entries(id string) int {
	l.t.Helper()

	var n int

	err := l.store.DB().QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM cost_ledger WHERE job_id = ? AND state IN ('reserved','settled')", id).Scan(&n)
	if err != nil {
		l.t.Fatal(err)
	}

	return n
}

// ranBefore makes the job look like one an earlier run claimed and a shutdown queued again.
func (l *lockedProbe) ranBefore(id string) {
	l.t.Helper()

	ctx := context.Background()

	if ok, err := l.store.Jobs().Claim(ctx, id, 1); err != nil || !ok {
		l.t.Fatalf("claim: %v %v", ok, err)
	}

	if ok, err := l.store.Jobs().Requeue(ctx, id, "interrupted by shutdown", 2); err != nil || !ok {
		l.t.Fatalf("requeue: %v %v", ok, err)
	}
}

// A job of a kind that spends waits for the sign-in with its reservation and runs once after it.
func TestQueueLocked_AJobThatSpendsKeepsItsReservationAndRunsOnceAfterTheSignIn(t *testing.T) {
	t.Parallel()

	p := &probe{estimate: usd(500_000)}
	l := newLockedProbe(t, p)
	id := l.approved()

	l.st.lock()

	for range 3 {
		if err := l.runner.RunJob(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}

	if row := l.row(id); row.State != service.JobQueued || len(row.Error) != 0 || row.Attempts != 0 {
		t.Fatalf("the job while locked: %s, %d attempts, error %s", row.State, row.Attempts, row.Error)
	}

	if p.calls.Load() != 0 || l.st.claimsOf(id) != 0 || l.entries(id) != 1 || l.spentToday() != 500_000 {
		t.Errorf("while locked: %d calls, %d claims, %d entries, %d spent; want 0, 0, 1 and the estimate",
			p.calls.Load(), l.st.claimsOf(id), l.entries(id), l.spentToday())
	}

	before := l.st.handedToTheQueue(id)

	l.st.unlock()

	if l.st.handedToTheQueue(id) != before+1 {
		t.Fatalf("the sign-in handed the job to the queue %d times, want once", l.st.handedToTheQueue(id)-before)
	}

	for range 3 {
		if err := l.runner.RunJob(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}

	if row := l.row(id); row.State != service.JobSucceeded || p.calls.Load() != 1 || l.st.claimsOf(id) != 1 {
		t.Errorf("after the sign-in: %s, %d calls, %d claims, want succeeded, 1 and 1",
			row.State, p.calls.Load(), l.st.claimsOf(id))
	}

	if l.entries(id) != 1 || l.spentToday() != 500_000 {
		t.Errorf("ledger: %d entries, %d spent, want one entry of the estimate", l.entries(id), l.spentToday())
	}
}

// The studio locks while the job runs: the run does what it was asked, the result cannot be sealed, and the job ends
// failed with E_LOCKED. The cost it reports, or its estimate, is settled: a run that ended with no error is never
// released.
func TestQueueLocked_AStudioThatLocksWhileAJobRunsSettlesTheRun(t *testing.T) {
	t.Parallel()

	reported := usd(420_000)

	for name, tc := range map[string]struct {
		cost *core.Money
		want int64
	}{
		"a run that reports a cost":     {&reported, 420_000},
		"a run that reports none":       {nil, 500_000},
		"a run that reports a zero one": {&core.Money{Currency: "USD"}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := &probe{estimate: usd(500_000), cost: tc.cost}
			l := newLockedProbe(t, p)
			l.onRun = l.st.lock
			id := l.approved()

			if err := l.runner.RunJob(context.Background(), id); err != nil {
				t.Fatal(err)
			}

			row := l.row(id)
			if row.State != service.JobFailed || !strings.Contains(string(row.Error), service.CodeLocked) {
				t.Fatalf("the job: %s, error %s, want failed with E_LOCKED", row.State, row.Error)
			}

			if l.entries(id) != 1 {
				t.Errorf("entries = %d, want 1: the run is not released", l.entries(id))
			}

			if n := l.spentToday(); n != tc.want {
				t.Errorf("spent = %d, want %d", n, tc.want)
			}
		})
	}
}

// A read that fails after a claim may follow a run that did something: the reservation of such a job is not released
// (SDD-015 section 6). A claim that ran nothing and finds the store broken still gives it back.
func TestQueueUnknownSpend_AJobThatCannotBeReadAfterARunOwesItsEstimate(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		ranBefore bool
		entries   int
		spent     int64
	}{
		"a first claim that finds the store broken": {false, 0, 0},
		"a claim after a run that finds it broken":  {true, 1, 500_000},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := &probe{estimate: usd(500_000)}
			l := newLockedProbe(t, p)
			id := l.approved()

			if tc.ranBefore {
				l.ranBefore(id)
			}

			l.st.afterClaim(func() { l.st.failReads.Store(1) })

			if err := l.runner.RunJob(context.Background(), id); err == nil {
				t.Fatal("a delivery that could not read its job returned nil")
			}

			if row := l.row(
				id,
			); row.State != service.JobFailed || l.entries(id) != tc.entries ||
				l.spentToday() != tc.spent {
				t.Errorf("job %s with %d entries and %d spent, want failed with %d entries and %d spent",
					row.State, l.entries(id), l.spentToday(), tc.entries, tc.spent)
			}

			if p.calls.Load() != 0 {
				t.Errorf("the provider was reached %d times", p.calls.Load())
			}
		})
	}
}

// A cancel that reaches a locked studio for a kind that has no way to ask a provider: a job that ran before owes its
// estimate, once, and one that never ran gives the reservation back.
func TestQueueLocked_ACancelWhileLockedOwesTheEstimateOfAJobThatRanBefore(t *testing.T) {
	t.Parallel()

	p := &probe{estimate: usd(500_000)}
	l := newLockedProbe(t, p)

	never, ran := l.approved(), l.approved()
	l.ranBefore(ran)

	l.st.lock()

	for _, id := range []string{never, ran, ran} {
		if err := l.runner.Cancel(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}

	if l.entries(never) != 0 {
		t.Errorf("a job that never ran has %d entries, want none", l.entries(never))
	}

	if l.entries(ran) != 1 || l.spentToday() != 500_000 {
		t.Errorf("a job that ran has %d entries and %d spent, want one entry of the estimate",
			l.entries(ran), l.spentToday())
	}

	for _, id := range []string{never, ran} {
		if st := l.row(id).State; st != service.JobCancelled {
			t.Errorf("job %s is %s, want cancelled", id, st)
		}
	}

	if p.calls.Load() != 0 {
		t.Errorf("the provider was reached %d times", p.calls.Load())
	}
}

// A job that three runs began and none ended is given up by the recovery, which reads no sealed field and so runs
// while the studio is locked. Nothing is released or settled for it: what it may have spent is not known, so its
// reservation stays counted at the estimate (SDD-005 section 14.9 item 5).
func TestQueueLocked_AJobGivenUpAfterThreeRunsKeepsItsReservation(t *testing.T) {
	t.Parallel()

	p := &probe{estimate: usd(500_000)}
	l := newLockedProbe(t, p)
	id := l.approved()

	l.ranBefore(id)
	l.ranBefore(id)

	if ok, err := l.store.Jobs().Claim(context.Background(), id, 3); err != nil || !ok {
		t.Fatalf("claim: %v %v", ok, err)
	}

	l.st.lock()

	if err := l.runner.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}

	row := l.row(id)
	if row.State != service.JobFailed || row.Attempts != 3 || !strings.Contains(string(row.Error), "interrupted") {
		t.Fatalf(
			"the job: %s after %d attempts, error %s, want failed as interrupted",
			row.State,
			row.Attempts,
			row.Error,
		)
	}

	if l.entries(id) != 1 || l.spentToday() != 500_000 {
		t.Errorf(
			"ledger: %d entries and %d spent, want the reservation of the estimate to stay",
			l.entries(id),
			l.spentToday(),
		)
	}

	if p.calls.Load() != 0 {
		t.Errorf("the provider was reached %d times", p.calls.Load())
	}
}

// Every kind that has a sealed input waits and is handed to the queue at the sign-in; the others are never touched.
func TestQueueLocked_EveryKindWithASealedInputWaitsAndIsHandedToTheQueueAtTheSignIn(t *testing.T) {
	t.Parallel()

	l := newLockedProbe(t, &probe{estimate: usd(1)})
	ctx := context.Background()
	project := l.newProject("p")

	sealed := []string{
		service.JobTranscribe, service.JobFaceTrack, service.JobVideoAnalysis, service.JobTextGenerate,
		service.JobTextDraft, service.JobVoiceGenerate, service.JobImageGenerate, service.JobImageEdit,
		service.JobVideoGenerate, service.JobPublishUpload, testKind,
	}
	// An ingest belongs to an asset and an image export to no project: the table does not let a test make either of
	// them from a project, and their kinds are in the list all the same.
	inClear := []string{service.JobExport, service.JobExportBatch, service.JobFrame}

	for _, kind := range []string{service.JobIngest, service.JobImageExport} {
		if service.JobSealed(kind) {
			t.Errorf("%s is not in the list of the clear kinds", kind)
		}
	}

	ids := map[string]string{}

	for i, kind := range append(append([]string{}, sealed...), inClear...) {
		id := "job_" + strings.ReplaceAll(kind, ".", "_") + "_" + string(rune('a'+i))
		ids[kind] = id

		row := service.JobRow{
			ID: id, Kind: kind, ProjectID: &project, Actor: ui, State: service.JobQueued,
			Input: json.RawMessage(`{"words":"a brief"}`), CreatedMs: 1, UpdatedMs: 1,
		}
		if err := l.store.Jobs().CreateLimited(ctx, row, nil); err != nil {
			t.Fatal(err)
		}
	}

	l.st.lock()

	for _, kind := range sealed {
		id := ids[kind]

		if err := l.runner.RunJob(ctx, id); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}

		if row := l.row(
			id,
		); row.State != service.JobQueued || row.Attempts != 0 || len(row.Error) != 0 ||
			!row.InputLocked {
			t.Errorf("%s while locked: %s, %d attempts, error %s", kind, row.State, row.Attempts, row.Error)
		}

		if !service.JobSealed(kind) {
			t.Errorf("%s is in the list of the clear kinds", kind)
		}
	}

	l.st.unlock()

	for _, kind := range sealed {
		if n := l.st.handedToTheQueue(ids[kind]); n != 1 {
			t.Errorf("%s was handed to the queue %d times by the sign-in, want 1", kind, n)
		}
	}

	for _, kind := range inClear {
		if n := l.st.handedToTheQueue(ids[kind]); n != 0 {
			t.Errorf("%s has no sealed input and was handed to the queue %d times", kind, n)
		}

		if service.JobSealed(kind) {
			t.Errorf("%s is not in the list of the clear kinds", kind)
		}
	}

	if l.st.claims.Load() != 0 {
		t.Errorf("%d claims while the jobs waited", l.st.claims.Load())
	}
}

// A studio with no account is not touched: the sealer is a passthrough, no job is ever locked, and a sign-in that
// never happens hands nothing to the queue.
func TestQueueLocked_AWorkspaceWithNoAccountRunsItsJobsAsBefore(t *testing.T) {
	t.Parallel()

	p := &probe{estimate: usd(500_000)}
	e := newJobEnv(t, p)

	job, err := e.submit(e.as(token), e.newProject("p"))
	if err != nil {
		t.Fatal(err)
	}

	if err := e.approve(job.ApprovalID); err != nil {
		t.Fatal(err)
	}

	got, err := e.svc.JobGet(e.as(token), service.JobGetRequest{JobID: job.JobID})
	if err != nil || got.State != service.JobSucceeded || p.calls.Load() != 1 {
		t.Fatalf("job = %+v (%d calls), %v", got, p.calls.Load(), err)
	}

	if n := e.spentToday(); n != 500_000 {
		t.Errorf("spent = %d, want the estimate", n)
	}

	// A job that does not exist is still a message with nothing to do.
	if err := e.runnerOf().
		RunJob(context.Background(), "job_nothere"); err != nil &&
		!errors.Is(err, context.Canceled) {
		t.Errorf("a delivery of a job that is gone returned %v", err)
	}
}

func (e *env) runnerOf() service.JobRunner {
	e.t.Helper()

	r, ok := service.RunnerOf(e.svc)
	if !ok {
		e.t.Fatal("the service has no job runner")
	}

	return r
}
