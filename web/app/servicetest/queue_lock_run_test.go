package servicetest

import (
	"context"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
)

// The studio may lock at any moment of a run: the idle lock does not wait for a clip of 30 minutes. What the run needs
// is gone then (the credential of the connection, the key of the fields), so a job whose task is saved goes back to
// the queue and waits for the sign-in, and nothing is sent, charged or recorded twice (SDD-005 section 14.9).

// wantWaiting checks that the job waits for the sign-in with its reservation and nothing else in the ledger.
func (g *generation) wantWaiting(id string) {
	g.env.t.Helper()

	if row := g.row(id); row.State != service.JobQueued || len(row.Error) != 0 {
		g.env.t.Fatalf("the job: %s, error %s, want queued with no error", row.State, row.Error)
	}

	if n, sum := g.ledgerOf(id); n != 1 || sum != g.price {
		g.env.t.Fatalf("ledger while the job waits: %d entries of %d, want one of %d", n, sum, g.price)
	}
}

// wantOnce signs in, delivers the job and checks that it gave one file for one submission and one cost.
func (g *generation) wantOnce(id string) {
	g.env.t.Helper()

	g.finish()
	g.st.unlock()

	if err := g.deliver(id); err != nil {
		g.env.t.Fatal(err)
	}

	if n := g.delivered(id); n != 1 || g.submits() != 1 {
		g.env.t.Errorf("delivered %d with %d submissions, want 1 and 1", n, g.submits())
	}

	if n, sum := g.ledgerOf(id); n != 1 || sum != g.price {
		g.env.t.Errorf("ledger: %d entries of %d, want one of %d", n, sum, g.price)
	}

	var files int

	err := g.env.store.DB().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM project_assets").Scan(&files)
	if err != nil || files != 1 {
		g.env.t.Errorf("files in the project = %d (%v), want 1", files, err)
	}
}

// The studio locks while the provider works, as often as it wants: the job waits and resumes the same task, and the
// locks do not use up the runs after which a job is given up.
func TestQueueLocked_AStudioThatLocksWhileAProviderWorksPutsTheJobBack(t *testing.T) {
	t.Parallel()

	eachGeneration(t, func(t *testing.T, g *generation) {
		t.Helper()

		id := g.start()

		for range 4 {
			polls := g.polls()
			ended := make(chan error, 1)

			go func() { ended <- g.env.runner.RunJob(context.Background(), id) }()

			eventually(t, "two polls", func() bool { return g.polls() >= polls+2 })
			g.st.lock()

			if err := <-ended; err != nil {
				t.Fatalf("a run that the lock ended returned %v", err)
			}

			g.wantWaiting(id)
			g.st.unlock()
		}

		// A crash of the run that follows is the first one: the job is not given up.
		if ok, err := g.env.store.Jobs().Claim(context.Background(), id, 1); err != nil || !ok {
			t.Fatalf("claim: %v %v", ok, err)
		}

		g.restart()
		g.wantWaiting(id)
		g.wantOnce(id)
	})
}

// The studio locks when the file is stored and the result is about to be sealed: the job waits, and the next run
// finds the same task and the same file.
func TestQueueLocked_AResultThatCannotBeSealedIsDeliveredAfterTheSignIn(t *testing.T) {
	t.Parallel()

	eachGeneration(t, func(t *testing.T, g *generation) {
		t.Helper()

		id := g.start()
		g.finish()

		hook := func(state string) {
			if state == service.JobSucceeded && g.row(id).State == service.JobRunning {
				g.st.finishHook.Store(nil)
				g.st.lock()
			}
		}

		// The ingest of the file ends with the same call, before the job does.
		skip := func(state string) {
			if state == service.JobSucceeded {
				g.st.finishHook.Store(&hook)
			}
		}
		g.st.finishHook.Store(&skip)

		if err := g.deliver(id); err != nil {
			t.Fatal(err)
		}

		g.wantWaiting(id)
		g.wantOnce(id)
	})
}

// A cancel while locked owes what a run left at the provider, and a claim that the lock ended before it did anything
// is not a run.
func TestQueueLocked_AClaimThatTheLockEndedIsNotARun(t *testing.T) {
	t.Parallel()

	p := &probe{estimate: usd(500_000)}
	l := newLockedProbe(t, p)
	id := l.approved()

	for range 4 {
		l.st.afterClaim(l.st.lock)

		if err := l.runner.RunJob(context.Background(), id); err != nil {
			t.Fatal(err)
		}

		if row := l.row(id); row.State != service.JobQueued || row.Attempts != 0 {
			t.Fatalf("the job: %s with %d attempts, want queued with 0", row.State, row.Attempts)
		}

		l.st.unlock()
	}

	l.st.lock()

	if err := l.runner.Cancel(context.Background(), id); err != nil {
		t.Fatal(err)
	}

	if l.entries(id) != 0 || p.calls.Load() != 0 {
		t.Errorf("%d entries and %d calls, want none: nothing was ever sent", l.entries(id), p.calls.Load())
	}
}

// The person signs in between the read that found the studio locked and the write that puts the job back. The sign-in
// looked at the queued jobs while this one was running, so the put back wakes it.
func TestQueueLocked_ASignInDuringThePutBackStillWakesTheJob(t *testing.T) {
	t.Parallel()

	p := &probe{estimate: usd(500_000)}
	l := newLockedProbe(t, p)
	id := l.approved()
	before := l.st.handedToTheQueue(id)

	l.st.afterClaim(l.st.lock)

	hook := func(row service.JobRow) {
		if row.State == service.JobRunning && row.InputLocked {
			l.st.readHook.Store(nil)
			l.st.unlock()
		}
	}
	l.st.readHook.Store(&hook)

	if err := l.runner.RunJob(context.Background(), id); err != nil {
		t.Fatal(err)
	}

	if row := l.row(id); row.State != service.JobQueued {
		t.Fatalf("the job is %s, want queued", row.State)
	}

	if n := l.st.handedToTheQueue(id); n != before+1 {
		t.Errorf("the job was handed to the queue %d times, want once: it has no message and nobody will sign in again",
			n-before)
	}
}
