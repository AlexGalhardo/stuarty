package servicetest

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
)

// A studio with an account starts locked, and the queue may hand a job to a worker before the person signs in. The
// input of the job is sealed, so it cannot be read: the job waits for the sign-in, whole, with its reservation and
// the task it saved, and is handed to the queue again when the studio opens (SDD-005 section 14.8, SDD-016 section
// 6.7). These tests run the five image providers that make an image as a task and the video provider, against fake
// providers that count what they are asked, and read the claims and the ledger from the store.

// generation is one kind of job that waits at a provider, in a workspace that has an account.
type generation struct {
	name  string
	st    *studio
	env   *mediaEnv
	price int64
	// start approves a job and leaves it queued; interrupt runs it until the provider has its task and ends the
	// context, as a shutdown does; finish makes the task of the provider done.
	start     func() string
	interrupt func(id string)
	finish    func()
	submits   func() int32
	polls     func() int32
	// fetches is how many times the provider was asked for the file.
	fetches func() int32
	// onFetch is what runs while the file is downloaded, and refuseCancel makes the provider confirm no cancel.
	onFetch      *atomic.Pointer[func()]
	refuseCancel func()
}

// deliver is a worker taking the message of the job: RunJob with the queue open, so that the ingest of the file the
// job stores runs.
func (g *generation) deliver(id string) error {
	g.env.hold.Store(false)
	defer g.env.hold.Store(true)

	return g.env.runner.RunJob(context.Background(), id)
}

// ledgerOf is the number of entries of a job that count, reserved or settled, and their sum.
func (g *generation) ledgerOf(jobID string) (entries int, micros int64) {
	g.env.t.Helper()

	err := g.env.store.DB().QueryRowContext(context.Background(), `SELECT COUNT(*), COALESCE(SUM(
 CASE WHEN state = 'settled' THEN COALESCE(actual_micros, 0) ELSE estimate_micros END), 0)
 FROM cost_ledger WHERE job_id = ? AND state IN ('reserved','settled')`, jobID).Scan(&entries, &micros)
	if err != nil {
		g.env.t.Fatal(err)
	}

	return entries, micros
}

// row reads the job from the store, which reads a sealed job while the studio is locked, without its input.
func (g *generation) row(id string) service.JobRow {
	g.env.t.Helper()

	row, err := g.env.store.Jobs().Get(context.Background(), id)
	if err != nil {
		g.env.t.Fatal(err)
	}

	return row
}

// delivered is the number of files of a job that succeeded, read the way a person sees it, which needs the studio to
// be open.
func (g *generation) delivered(id string) int {
	g.env.t.Helper()

	job := g.env.job(id)
	if job.State != service.JobSucceeded || job.Result == nil || job.Result.Generated == nil {
		g.env.t.Fatalf("the job is %s (%s), want succeeded with a result", job.State, g.row(id).Error)
	}

	return job.Result.Generated.Delivered
}

// restart is what the next start of the server does with the jobs, while the studio is locked: the recovery of
// 14.5 finds the jobs and hands the stale ones to the queue again.
func (g *generation) restart() {
	g.env.t.Helper()

	g.st.lock()
	g.env.clock.advance(2 * time.Minute)

	if err := g.env.runner.Recover(context.Background()); err != nil {
		g.env.t.Fatalf("the recovery of a locked studio: %v", err)
	}
}

func imageGeneration(t *testing.T, spec resumeSpec, tune ...func(*mediaCfg)) *generation {
	t.Helper()

	st := newStudio(t)
	r := newResumeEnvIn(t, spec, false, nil, st, tune...)
	r.onePicture.Store(true)

	return &generation{
		name: spec.name, st: st, env: r.mediaEnv, price: resumePrice,
		start: func() string { return r.start(1).JobID },
		interrupt: func(id string) {
			r.interrupt(id, "two polls", func() bool { return r.polls.Load() >= 2 })
		},
		finish:  func() { r.setState("done") },
		submits: r.submits.Load,
		polls:   r.polls.Load,
		fetches: r.files.Load,
		onFetch: &r.onFile,
		refuseCancel: func() {
			r.mu.Lock()
			defer r.mu.Unlock()

			r.confirm = false
		},
	}
}

func videoGeneration(t *testing.T, tune ...func(*mediaCfg)) *generation {
	t.Helper()

	st := newStudio(t)
	v := newVideoEnvIn(t, false, st, tune...)
	v.maker.set(func(c *clipMaker) { c.pending = -1 })

	return &generation{
		name: "video", st: st, env: v.mediaEnv, price: 2_000_000,
		start: func() string { return v.approved().JobID },
		interrupt: func(id string) {
			ctx, stop := context.WithCancel(context.Background())
			ended := make(chan error, 1)

			go func() { ended <- v.runner.RunJob(ctx, id) }()

			eventually(t, "two polls", func() bool { return v.maker.polls.Load() >= 2 })
			stop()

			if err := <-ended; !errors.Is(err, context.Canceled) {
				t.Fatalf("the interrupted run returned %v", err)
			}
		},
		finish:  func() { v.maker.set(func(c *clipMaker) { c.pending = 0 }) },
		submits: v.maker.submits.Load,
		polls:   v.maker.polls.Load,
		fetches: v.maker.fetches.Load,
		onFetch: &v.maker.onFetch,
		refuseCancel: func() {
			v.maker.set(func(c *clipMaker) { c.confirm = false })
		},
	}
}

// eachGeneration runs a test for each image provider that makes a task and for the video provider.
func eachGeneration(t *testing.T, fn func(t *testing.T, g *generation), tune ...func(*mediaCfg)) {
	t.Helper()

	specs := resumeSpecs()
	for i := range specs {
		spec := specs[i]

		t.Run(spec.name, func(t *testing.T) {
			t.Parallel()
			fn(t, imageGeneration(t, spec, tune...))
		})
	}

	t.Run("video", func(t *testing.T) {
		t.Parallel()
		fn(t, videoGeneration(t, tune...))
	})
}

// VV-457: with an account, a job that the queue delivers before the person signs in is not claimed, is not failed
// and keeps its reservation; the sign-in hands it to the queue again and it resumes the task it saved, with one
// submission, one file and one entry of cost, however many times the studio opens and the message is delivered.
func TestQueueLocked_ARestartedJobWaitsForTheSignInAndRunsOnce(t *testing.T) {
	t.Parallel()

	eachGeneration(t, func(t *testing.T, g *generation) {
		t.Helper()

		id := g.start()
		g.interrupt(id)

		claimed := g.st.claimsOf(id)
		if claimed != 1 || g.submits() != 1 {
			t.Fatalf("before the restart: %d claims, %d submissions, want 1 and 1", claimed, g.submits())
		}

		g.restart()

		// The queue delivers the message of the job twice: the one it kept and the one the recovery added.
		for range 2 {
			if err := g.deliver(id); err != nil {
				t.Fatalf("a delivery while locked returned %v", err)
			}
		}

		row := g.row(id)
		if row.State != service.JobQueued || len(row.Error) != 0 {
			t.Errorf("the job while locked: state %s, error %s, want queued with no error", row.State, row.Error)
		}

		if n := g.st.claimsOf(id); n != claimed {
			t.Errorf("claims = %d while locked, want %d: a locked job is not claimed", n, claimed)
		}

		if n, sum := g.ledgerOf(id); n != 1 || sum != g.price {
			t.Errorf("ledger while locked: %d entries of %d, want one of %d: the reservation stays", n, sum, g.price)
		}

		before := g.st.handedToTheQueue(id)

		g.st.unlock()
		g.finish()

		if n := g.st.handedToTheQueue(id); n <= before {
			t.Fatalf("the sign-in handed the job to the queue %d times (was %d): it must hand it again", n, before)
		}

		if err := g.deliver(id); err != nil {
			t.Fatal(err)
		}

		if n := g.delivered(id); n != 1 {
			t.Errorf("files delivered = %d, want 1", n)
		}

		// The studio opens again and the queue delivers the same job again: it is final, nothing runs.
		g.st.unlock()

		if err := g.deliver(id); err != nil {
			t.Fatal(err)
		}

		if n := g.st.claimsOf(id); n != claimed+1 {
			t.Errorf("claims = %d, want %d: one run after the sign-in", n, claimed+1)
		}

		if n := g.submits(); n != 1 {
			t.Errorf("submissions = %d, want exactly 1 across the restart and the sign-in", n)
		}

		if n, sum := g.ledgerOf(id); n != 1 || sum != g.price {
			t.Errorf("ledger: %d entries of %d, want one of %d", n, sum, g.price)
		}
	})
}

// A job that never ran has no task and no cost to lose, and waits too: its first submission is made after the
// sign-in, once.
func TestQueueLocked_AJobThatNeverRanWaitsAndSubmitsOnceAfterTheSignIn(t *testing.T) {
	t.Parallel()

	eachGeneration(t, func(t *testing.T, g *generation) {
		t.Helper()

		id := g.start()

		g.restart()

		if err := g.deliver(id); err != nil {
			t.Fatal(err)
		}

		if row := g.row(id); row.State != service.JobQueued || row.Attempts != 0 || g.submits() != 0 {
			t.Fatalf("the job while locked: %s, %d attempts, %d submissions", row.State, row.Attempts, g.submits())
		}

		g.st.unlock()
		g.finish()

		if err := g.deliver(id); err != nil {
			t.Fatal(err)
		}

		if n := g.delivered(id); n != 1 || g.submits() != 1 || g.st.claimsOf(id) != 1 {
			t.Errorf("delivered %d, submissions %d, claims %d, want 1, 1 and 1", n, g.submits(), g.st.claimsOf(id))
		}

		if n, sum := g.ledgerOf(id); n != 1 || sum != g.price {
			t.Errorf("ledger: %d entries of %d, want one of %d", n, sum, g.price)
		}
	})
}

// The studio locks between the claim and the read of the input: the job goes back to the queue as it was, and the
// reservation it holds is not released, since what it did is not known.
func TestQueueLocked_ALockBetweenTheClaimAndTheReadPutsTheJobBack(t *testing.T) {
	t.Parallel()

	eachGeneration(t, func(t *testing.T, g *generation) {
		t.Helper()

		id := g.start()
		g.interrupt(id)

		claimed := g.st.claimsOf(id)

		g.st.afterClaim(func() { g.st.lock() })

		if err := g.deliver(id); err != nil {
			t.Fatalf("a delivery that found the studio locked returned %v", err)
		}

		g.st.afterClaim(nil)

		row := g.row(id)
		if row.State != service.JobQueued || len(row.Error) != 0 {
			t.Fatalf("the job: state %s, error %s, want queued with no error", row.State, row.Error)
		}

		if n, sum := g.ledgerOf(id); n != 1 || sum != g.price {
			t.Errorf("ledger: %d entries of %d, want one of %d: the reservation stays", n, sum, g.price)
		}

		g.st.unlock()
		g.finish()

		if err := g.deliver(id); err != nil {
			t.Fatal(err)
		}

		if n := g.delivered(id); n != 1 || g.submits() != 1 {
			t.Errorf("delivered %d with %d submissions, want 1 and 1", n, g.submits())
		}

		if n := g.st.claimsOf(id); n != claimed+2 {
			t.Errorf(
				"claims = %d, want %d: the one that found the studio locked and the one after the sign-in",
				n,
				claimed+2,
			)
		}

		if n, sum := g.ledgerOf(id); n != 1 || sum != g.price {
			t.Errorf("ledger: %d entries of %d, want one of %d", n, sum, g.price)
		}
	})
}

// The sign-in and the delivery at the same moment, and the sign-in twice: the job runs once.
func TestQueueLocked_ASignInAtTheSameTimeAsADeliveryRunsTheJobOnce(t *testing.T) {
	t.Parallel()

	eachGeneration(t, func(t *testing.T, g *generation) {
		t.Helper()

		id := g.start()
		g.interrupt(id)
		g.restart()
		g.finish()

		// One delivery finds the studio locked before the race begins.
		if err := g.deliver(id); err != nil {
			t.Fatal(err)
		}

		var wg sync.WaitGroup

		errs := make(chan error, 8)

		// The queue stays open for the whole race: a run that ends while another still stores its file would
		// otherwise close it under the other.
		g.env.hold.Store(false)

		defer g.env.hold.Store(true)

		for range 2 {
			wg.Go(func() { g.st.unlock() })
		}

		for range 4 {
			wg.Go(func() { errs <- g.env.runner.RunJob(context.Background(), id) })
		}

		wg.Wait()
		close(errs)

		for err := range errs {
			if err != nil {
				t.Errorf("a delivery returned %v", err)
			}
		}

		// A delivery that came before the sign-in found the job waiting; the sign-in handed it again.
		if row := g.row(id); row.State == service.JobQueued {
			if err := g.deliver(id); err != nil {
				t.Fatal(err)
			}
		}

		if n := g.delivered(id); n != 1 || g.submits() != 1 || g.st.claimsOf(id) != 2 {
			t.Errorf("delivered %d, submissions %d, claims %d, want 1, 1 and 2", n, g.submits(), g.st.claimsOf(id))
		}

		if n, sum := g.ledgerOf(id); n != 1 || sum != g.price {
			t.Errorf("ledger: %d entries of %d, want one of %d", n, sum, g.price)
		}
	})
}

// A crash leaves the job running: the recovery at the next start, with the studio locked, queues it again, and it
// waits like any other.
func TestQueueLocked_ACrashedRunRecoveredWhileLockedWaitsForTheSignIn(t *testing.T) {
	t.Parallel()

	eachGeneration(t, func(t *testing.T, g *generation) {
		t.Helper()

		id := g.start()
		g.interrupt(id)

		// The process died instead of ending the run: the row says running.
		if _, err := g.env.store.DB().ExecContext(context.Background(),
			"UPDATE jobs SET state = 'running' WHERE id = ? AND state = 'queued'", id); err != nil {
			t.Fatal(err)
		}

		g.restart()

		if row := g.row(id); row.State != service.JobQueued || row.Attempts != 1 {
			t.Fatalf("the recovered job: %s with %d attempts, want queued with 1", row.State, row.Attempts)
		}

		if err := g.deliver(id); err != nil {
			t.Fatal(err)
		}

		if row := g.row(id); row.State != service.JobQueued {
			t.Fatalf("the job after a delivery while locked: %s, want queued (%s)", row.State, row.Error)
		}

		g.st.unlock()
		g.finish()

		if err := g.deliver(id); err != nil {
			t.Fatal(err)
		}

		if n := g.delivered(id); n != 1 || g.submits() != 1 {
			t.Errorf("delivered %d with %d submissions, want 1 and 1", n, g.submits())
		}

		if n, sum := g.ledgerOf(id); n != 1 || sum != g.price {
			t.Errorf("ledger: %d entries of %d, want one of %d", n, sum, g.price)
		}
	})
}

// A cancel that reaches a job while the studio is locked (the trash of a project asks for it; a person's own cancel
// is refused by the gate) cannot read what the job did. A job that never ran spent nothing and gives the reservation
// back; one that ran may have been charged for its task, and its estimate stays in the ledger, once.
func TestQueueLocked_ACancelWhileLockedKeepsWhatARunMayHaveCost(t *testing.T) {
	t.Parallel()

	eachGeneration(t, func(t *testing.T, g *generation) {
		t.Helper()

		never := g.start()
		ran := g.start()
		g.interrupt(ran)

		g.restart()

		for _, id := range []string{never, ran, ran} {
			if err := g.env.runner.Cancel(context.Background(), id); err != nil {
				t.Fatal(err)
			}
		}

		if n, sum := g.ledgerOf(never); n != 0 || sum != 0 {
			t.Errorf("a job that never ran: %d entries of %d, want none", n, sum)
		}

		// Some providers confirm a cancel and some cannot: with the input sealed nobody can ask, so the estimate stays.
		if n, sum := g.ledgerOf(ran); n != 1 || sum != g.price {
			t.Errorf("a job that ran: %d entries of %d, want one of %d", n, sum, g.price)
		}

		for _, id := range []string{never, ran} {
			if row := g.row(id); row.State != service.JobCancelled {
				t.Errorf("job %s is %s, want cancelled", id, row.State)
			}
		}
	})
}
