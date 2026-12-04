package servicetest

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/web/app/store"
)

// The function of the sign-in may fail, and a job may begin to wait with no sign-in to come. The timer of the owner
// hands such jobs to the queue, and does nothing when there are none or while the studio is locked (SDD-005 section
// 14.9 item 3).

func TestQueueLocked_TheTimerWakesWhatTheSignInDidNot(t *testing.T) {
	t.Parallel()

	for name, open := range map[string]func(*lockedProbe){
		"the function of the sign-in failed": func(l *lockedProbe) {
			l.st.failEnqueues.Store(1)
			l.st.unlock()
		},
		// Another function of the sign-in stopped it, or the job was delivered while the account was being made.
		"the studio opened without it": func(l *lockedProbe) { l.st.seal.locked.Store(false) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := &probe{estimate: usd(500_000)}
			l := newLockedProbe(t, p)
			id := l.approved()

			l.st.lock()

			if err := l.runner.RunJob(context.Background(), id); err != nil {
				t.Fatal(err)
			}

			before := l.st.handedToTheQueue(id)

			service.WakeWaitingJobs(l.svc)

			if n := l.st.handedToTheQueue(id); n != before {
				t.Fatalf("the timer handed the job to the queue %d times while the studio was locked", n-before)
			}

			open(l)

			before = l.st.handedToTheQueue(id)

			for range 3 {
				service.WakeWaitingJobs(l.svc)
			}

			if n := l.st.handedToTheQueue(id); n != before+1 {
				t.Fatalf("the timer handed the job to the queue %d times, want once", n-before)
			}

			if err := l.runner.RunJob(context.Background(), id); err != nil {
				t.Fatal(err)
			}

			if l.row(id).State != service.JobSucceeded || p.calls.Load() != 1 {
				t.Errorf("job %s with %d calls, want succeeded with 1", l.row(id).State, p.calls.Load())
			}
		})
	}
}

// The studio locks while the file is downloaded: it cannot be stored, and the run after the sign-in downloads it again.
func TestQueueLocked_ALockDuringTheDownloadPutsTheJobBack(t *testing.T) {
	t.Parallel()

	eachGeneration(t, func(t *testing.T, g *generation) {
		t.Helper()

		id := g.start()
		g.finish()

		hook := func() {
			g.onFetch.Store(nil)
			g.st.lock()
		}
		g.onFetch.Store(&hook)

		if err := g.deliver(id); err != nil {
			t.Fatal(err)
		}

		g.wantWaiting(id)
		g.wantOnce(id)
	})
}

// image.edit waits as image.generate does, also when the studio locks before the document is changed, and changes the
// document once.
func TestQueueLocked_AnImageEditIsAppliedOnceAfterTheSignIn(t *testing.T) {
	t.Parallel()

	for _, stored := range []bool{false, true} {
		t.Run(map[bool]string{false: "while the provider works", true: "before the change"}[stored],
			func(t *testing.T) {
				t.Parallel()

				st := newStudio(t)
				r := newResumeEnvIn(t, resumeSpecs()[0], false, nil, st)
				r.onePicture.Store(true)

				id := r.startEdit().JobID
				before := r.documentRevision()

				if stored {
					r.setState("done")

					// The ingest of the file ends, and then the document would be changed.
					hook := func(string) {
						st.finishHook.Store(nil)
						st.lock()
					}
					st.finishHook.Store(&hook)
					r.hold.Store(false)
				}

				ended := make(chan error, 1)

				go func() { ended <- r.runner.RunJob(context.Background(), id) }()

				if !stored {
					eventually(t, "two polls", func() bool { return r.polls.Load() >= 2 })
					st.lock()
				}

				if err := <-ended; err != nil {
					t.Fatal(err)
				}

				r.hold.Store(true)

				row, err := r.store.Jobs().Get(context.Background(), id)
				if err != nil || row.State != service.JobQueued || row.Attempts != 1 {
					t.Fatalf("job %s with %d attempts (%v, %s), want it waiting as one that ran",
						row.State, row.Attempts, err, row.Error)
				}

				st.unlock()
				r.setState("done")

				done := r.run(id)
				if done.State != service.JobSucceeded || done.Result.Generated.Image == nil ||
					!done.Result.Generated.Image.Applied {
					t.Fatalf("the job = %+v (%+v), want it applied", done, done.Error)
				}

				if n := r.documentRevision() - before; n != 1 || r.submits.Load() != 1 ||
					r.spentToday() != resumePrice {
					t.Errorf("%d changes with %d submissions and %d spent, want 1, 1 and %d",
						n, r.submits.Load(), r.spentToday(), resumePrice)
				}
			})
	}
}

// lockAtStore reads as a locked studio from the moment a publication was claimed and read: its input is gone and its
// connection cannot be opened.
type lockAtStore struct {
	service.Store
	hit *atomic.Int32
}

func (s lockAtStore) Jobs() service.JobRepo { return lockAtJobs{s.Store.Jobs(), s} }

type lockAtJobs struct {
	service.JobRepo
	s lockAtStore
}

func (j lockAtJobs) Get(ctx context.Context, id string) (service.JobRow, error) {
	row, err := j.JobRepo.Get(ctx, id)
	if err != nil || row.Kind != service.JobPublishUpload || row.State != service.JobRunning && j.s.hit.Load() == 0 {
		return row, err
	}

	if j.s.hit.Add(1) > 1 {
		row.Input, row.InputLocked = nil, true

		return row, nil
	}

	_, err = j.s.Store.(*store.Store).DB().ExecContext(ctx, "DELETE FROM connections")

	return row, err
}

// A publication whose connection could not be opened because the studio locked sent nothing, and waits.
func TestQueueLocked_APublicationThatSentNothingWaits(t *testing.T) {
	t.Parallel()

	var hit atomic.Int32

	p := newPubEnvWrapped(t, nil, nil, nil, func(s service.Store) service.Store { return lockAtStore{s, &hit} })

	job, err := p.now(p.as(token), p.args(
		p.seedExport(p.project, "job_0000000951", ".mp4", []byte("fake mp4 bytes")),
	))
	if err != nil {
		t.Fatal(err)
	}

	p.decide(job, "approve")

	row, err := p.store.Jobs().Get(context.Background(), job.JobID)
	if err != nil || row.State != service.JobQueued || row.Attempts != 0 || len(p.conn.Uploaded()) != 0 {
		t.Errorf("job %s with %d attempts (%v, %s) and uploads %v, want it waiting and nothing sent",
			row.State, row.Attempts, err, row.Error, p.conn.Uploaded())
	}
}

// documentRevision is the revision of the one image document of the workspace.
func (r *resumeEnv) documentRevision() int {
	r.t.Helper()

	var n int

	err := r.store.DB().QueryRowContext(context.Background(), "SELECT revision FROM image_documents").Scan(&n)
	if err != nil {
		r.t.Fatal(err)
	}

	return n
}

// The deadline of the queue ends a run even when the studio locks at the same moment: the job does not wait.
func TestQueueLocked_TheDeadlineWhileLockedIsNotAWait(t *testing.T) {
	t.Parallel()

	eachGeneration(t, func(t *testing.T, g *generation) {
		t.Helper()

		id := g.start()
		ctx := expiring{context.Background(), make(chan struct{})}
		ended := make(chan error, 1)

		go func() { ended <- g.env.runner.RunJob(ctx, id) }()

		eventually(t, "a poll", func() bool { return g.polls() >= 1 })
		close(ctx.done)
		g.st.lock()

		select {
		case err := <-ended:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Minute):
			t.Fatal("the run never ended")
		}

		if n, _ := g.ledgerOf(id); !service.JobFinal(g.row(id).State) || n > 1 {
			t.Errorf("job %s with %d entries, want it ended and at most one", g.row(id).State, n)
		}
	})
}
