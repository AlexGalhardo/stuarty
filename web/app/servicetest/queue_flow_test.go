package servicetest

import (
	"context"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/web/app/jobs"

	"github.com/AlexGalhardo/vukem/queue"
)

// The whole flow of an installation with an account, on the durable queue with real workers: the creator approves a
// generation, the provider takes the request and the server stops, the next start is locked and its workers take the
// messages of the job before anyone signs in, and the sign-in lets the job finish. There is one submission, one file
// and one entry of cost (SDD-005 section 14.9, SDD-016 sections 6.4 and 6.7).
func TestQueueFlow_ARestartThatStartsLockedStillDeliversOneFileForOneSubmissionAndOneCost(t *testing.T) {
	t.Parallel()

	eachGeneration(t, func(t *testing.T, g *generation) {
		t.Helper()

		ctx := context.Background()
		driver, ok := g.env.queue.Driver().(*queue.Database)

		if !ok {
			t.Fatalf("the queue is %T, want the database", g.env.queue.Driver())
		}

		pending := func() int {
			n, err := driver.Pending(ctx)
			if err != nil {
				t.Fatal(err)
			}

			return n
		}

		// The queue is open from the start: the message of the approval is in the table.
		g.env.hold.Store(false)

		id := g.start()
		if n := pending(); n != 1 {
			t.Fatalf("messages after the approval = %d, want 1", n)
		}

		g.interrupt(id)

		if n, sum := g.ledgerOf(id); n != 1 || sum != g.price || g.submits() != 1 {
			t.Fatalf("before the restart: %d entries of %d and %d submissions", n, sum, g.submits())
		}

		// The next start: locked, and the recovery adds a message for the job the queue already holds one for.
		g.restart()

		if n := pending(); n != 2 {
			t.Fatalf("messages after the recovery = %d, want 2", n)
		}

		wctx, stop := context.WithCancel(ctx)
		worked := make(chan error, 1)

		go func() {
			worked <- g.env.queue.Work(wctx, queue.WorkOptions{
				Queues: jobs.Queues, Concurrency: 4, Sleep: 10 * time.Millisecond, StopTimeout: 5 * time.Second,
			})
		}()

		defer func() {
			stop()
			<-worked
		}()

		eventually(
			t,
			"the workers to take both messages while the studio is locked",
			func() bool { return pending() == 0 },
		)

		if row := g.row(id); row.State != service.JobQueued || len(row.Error) != 0 {
			t.Fatalf("the job while locked: %s, error %s, want queued", row.State, row.Error)
		}

		if n, sum := g.ledgerOf(id); n != 1 || sum != g.price {
			t.Fatalf("ledger while locked: %d entries of %d, want one of %d", n, sum, g.price)
		}

		// The person signs in: the job is handed to the queue again and the workers finish it.
		g.finish()
		g.st.unlock()

		eventually(
			t,
			"the job to end after the sign-in",
			func() bool { return g.row(id).State == service.JobSucceeded },
		)

		if n := g.delivered(id); n != 1 {
			t.Errorf("files delivered = %d, want 1", n)
		}

		if n := g.submits(); n != 1 {
			t.Errorf("submissions = %d, want exactly 1", n)
		}

		if n := g.fetches(); n != 1 {
			t.Errorf("downloads = %d, want 1", n)
		}

		if n := g.st.claimsOf(id); n != 2 {
			t.Errorf("claims = %d, want 2: the run before the restart and the one after the sign-in", n)
		}

		if n, sum := g.ledgerOf(id); n != 1 || sum != g.price {
			t.Errorf("ledger: %d entries of %d, want one of %d", n, sum, g.price)
		}

		if n := g.env.spentToday(); n != g.price {
			t.Errorf("spent today = %d, want %d", n, g.price)
		}
	}, durable)
}
