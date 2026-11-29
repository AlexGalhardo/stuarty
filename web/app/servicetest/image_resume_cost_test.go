package servicetest

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
)

// What an image job by tasks records, and how often it asks, when something fails between its steps (SDD-016 section
// 6.7). The environment is the one of image_resume_test.go.

// ledger is the number of entries of a job that count, reserved or settled, and their sum.
func (r *resumeEnv) ledger(jobID string) (entries int, micros int64) {
	r.t.Helper()

	err := r.store.DB().QueryRowContext(context.Background(), `SELECT COUNT(*), COALESCE(SUM(
 CASE WHEN state = 'settled' THEN COALESCE(actual_micros, 0) ELSE estimate_micros END), 0)
 FROM cost_ledger WHERE job_id = ? AND state IN ('reserved','settled')`, jobID).Scan(&entries, &micros)
	if err != nil {
		r.t.Fatal(err)
	}

	return entries, micros
}

func (r *resumeEnv) cancelJob(id string) {
	r.t.Helper()

	if _, err := r.svc.JobCancel(r.as(token), service.JobCancelRequest{JobID: id}); err != nil {
		r.t.Fatal(err)
	}

	if st := r.job(id).State; st != service.JobCancelled {
		r.t.Fatalf("job = %s, want cancelled", st)
	}
}

// owedUnconfirmed is what count tasks cost after a cancel the provider confirms when it can.
func (r *resumeEnv) owedUnconfirmed(count int64) int64 {
	if r.spec.confirms {
		return 0
	}

	return count * resumePrice
}

// A submission of a batch that the provider refused stays free and is not repeated after a restart, and the images
// after it are not asked for either.
func TestImageResume_ARefusedSubmissionOfABatchStaysFreeAfterARestart(t *testing.T) {
	t.Parallel()

	eachResume(t, true, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.refuseSubmit.Store(2)

		job := r.start(3)

		r.interrupt(job.JobID, "a poll", func() bool { return r.polls.Load() >= 1 })
		r.setState("done")

		done := r.run(job.JobID)
		if done.State != service.JobSucceeded || done.Result.Generated.Delivered != 1 ||
			len(done.Result.Generated.Notes) != 1 {
			t.Fatalf("the resumed job = %+v (%+v)", done, done.Error)
		}

		if n := r.submits.Load(); n != 2 {
			t.Errorf("submissions = %d, want 2: the refused one is not repeated and ends the batch", n)
		}

		if n := r.spentToday(); n != resumePrice {
			t.Errorf("spent = %d, want %d: a refused submission is free", n, resumePrice)
		}
	})
}

// The same batch, cancelled while it waits in the queue: only the saved task may be owed.
func TestImageResume_ARefusedSubmissionOfABatchStaysFreeWhenTheJobIsAbandoned(t *testing.T) {
	t.Parallel()

	eachResume(t, true, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.refuseSubmit.Store(2)

		job := r.start(3)

		r.interrupt(job.JobID, "a poll", func() bool { return r.polls.Load() >= 1 })
		r.cancelJob(job.JobID)

		if n, want := r.spentToday(), r.owedUnconfirmed(1); n != want || r.submits.Load() != 2 {
			t.Errorf("spent = %d with %d submissions, want %d with 2", n, r.submits.Load(), want)
		}
	})
}

// expiring is a context whose deadline passes when the test says so, as the deadline of the queue does.
type expiring struct {
	context.Context
	done chan struct{}
}

func (e expiring) Done() <-chan struct{} { return e.done }

func (e expiring) Err() error {
	select {
	case <-e.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

// The deadline of the queue ends the job for good, so nothing is left to resume: every task is asked to stop, and
// what is not confirmed is recorded.
func TestImageResume_TheDeadlineOfTheQueueRecordsWhatIsOwed(t *testing.T) {
	t.Parallel()

	eachResume(t, true, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		job := r.start(2)
		ctx := expiring{context.Background(), make(chan struct{})}
		ended := make(chan error, 1)

		go func() { ended <- r.runner.RunJob(ctx, job.JobID) }()

		eventually(t, "a poll", func() bool { return r.polls.Load() >= 1 })
		close(ctx.done)
		<-ended

		if st := r.job(job.JobID).State; st != service.JobFailed {
			t.Fatalf("job = %s, want failed", st)
		}

		asks := int32(0)
		if r.spec.asks {
			asks = 2
		}

		if n := r.cancels.Load(); n != asks {
			t.Errorf("cancels = %d, want %d", n, asks)
		}

		if n, want := r.spentToday(), r.owedUnconfirmed(2); n != want {
			t.Errorf("spent = %d, want %d", n, want)
		}
	})
}

// A shutdown while the image is stored, after the provider delivered it, keeps the one reservation: the run that
// follows fetches the image again and records it once.
func TestImageResume_AShutdownWhileTheImageIsStoredIsRecordedOnce(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		for name, start := range map[string]func() *service.Job{
			"image.generate": func() *service.Job { return r.start(1) }, "image.edit": r.startEdit,
		} {
			spent, fetched := r.spentToday(), r.files.Load()

			r.setState("done")
			r.submits.Store(0)

			job := start()
			ctx, stop := context.WithCancel(context.Background())

			hook := func() {
				if r.files.Load() > fetched {
					stop()
				}
			}
			r.write.Store(&hook)

			err := r.runner.RunJob(ctx, job.JobID)

			r.write.Store(nil)
			stop()

			if !errors.Is(err, context.Canceled) || r.job(job.JobID).State != service.JobQueued {
				t.Fatalf("%s: the run returned %v and left the job %s", name, err, r.job(job.JobID).State)
			}

			if n, sum := r.ledger(job.JobID); n != 1 || sum != resumePrice {
				t.Errorf("%s: the interrupted job has %d entries of %d, want the one reservation", name, n, sum)
			}

			done := r.run(job.JobID)
			if done.State != service.JobSucceeded || r.submits.Load() != 1 {
				t.Fatalf("%s: the resumed job = %+v (%+v), %d submissions", name, done, done.Error, r.submits.Load())
			}

			if got := r.spentToday() - spent; got != resumePrice {
				t.Errorf("%s: recorded %d, want %d", name, got, resumePrice)
			}
		}
	})
}

var errSave = errors.New("the disk is full")

// failSave makes the nth save of the input fail.
func (r *resumeEnv) failSave(n int, then func()) {
	var mu sync.Mutex

	hook := func(json.RawMessage) error {
		mu.Lock()
		defer mu.Unlock()

		n--
		if n != 0 {
			return nil
		}

		if then != nil {
			then()
		}

		return errSave
	}
	r.saveInput.Store(&hook)
}

// With no save before the request, the request is not sent and costs nothing.
func TestImageResume_AFailedSaveBeforeTheSubmissionSendsNothing(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.failSave(1, nil)

		done := r.run(r.start(1).JobID)
		if done.State != service.JobFailed || r.submits.Load() != 0 || r.spentToday() != 0 {
			t.Errorf("job = %s, submissions %d, spent %d; want failed, 0 and 0",
				done.State, r.submits.Load(), r.spentToday())
		}
	})
}

// A task that cannot be saved is asked to stop once, and it is owed when that is not confirmed.
func TestImageResume_ATaskThatCannotBeSavedIsCancelledAndRecorded(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.failSave(2, nil)

		done := r.run(r.start(1).JobID)

		asks := int32(0)
		if r.spec.asks {
			asks = 1
		}

		if done.State != service.JobFailed || r.submits.Load() != 1 || r.cancels.Load() != asks ||
			r.spentToday() != r.owedUnconfirmed(1) {
			t.Errorf("job = %s, submissions %d, cancels %d, spent %d",
				done.State, r.submits.Load(), r.cancels.Load(), r.spentToday())
		}
	})
}

// A shutdown is not a cancel, also when the task could not be saved: nothing is asked to stop, the image is not asked
// for again, and its price is recorded once.
func TestImageResume_AShutdownWhileTheTaskIsSavedCancelsNothingAndIsRecordedOnce(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		ctx, stop := context.WithCancel(context.Background())
		defer stop()

		r.failSave(2, stop)
		r.refuseSubmit.Store(2)

		job := r.start(1)

		if err := r.runner.RunJob(ctx, job.JobID); !errors.Is(err, context.Canceled) {
			t.Fatalf("the interrupted run returned %v", err)
		}

		r.saveInput.Store(nil)

		if n := r.cancels.Load(); n != 0 {
			t.Errorf("a shutdown asked for %d cancels", n)
		}

		done := r.run(job.JobID)
		if done.State != service.JobFailed || done.Error.Details["code"] != "not_resubmitted" || r.submits.Load() != 1 {
			t.Fatalf("the resumed job = %+v (%+v), %d submissions", done, done.Error, r.submits.Load())
		}

		if n, sum := r.ledger(job.JobID); n != 1 || sum != resumePrice {
			t.Errorf("the ledger has %d entries of %d, want one of %d", n, sum, resumePrice)
		}
	})
}

// A disk with no room does not hide an image whose answer was lost before the restart.
func TestImageResume_ALostImageIsRecordedWhenTheDiskIsFullAfterTheRestart(t *testing.T) {
	t.Parallel()

	eachResume(t, true, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.holdSubmit.Store(1)

		job := r.start(3)

		r.interrupt(job.JobID, "the submission", func() bool { return r.submits.Load() >= 1 })
		r.free.Store(1)

		done := r.run(job.JobID)
		if done.State != service.JobFailed || r.submits.Load() != 1 || r.spentToday() != resumePrice {
			t.Errorf("job = %s, submissions %d, spent %d; want failed, 1 and %d",
				done.State, r.submits.Load(), r.spentToday(), resumePrice)
		}
	})
}

// A task that already failed for free is not owed when the rest of its batch is cancelled, running or queued.
func TestImageResume_ACancelDoesNotRecordATaskThatFailedForFree(t *testing.T) {
	t.Parallel()

	for _, queued := range []bool{false, true} {
		name := map[bool]string{false: "running", true: "queued"}[queued]

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := newResumeEnv(t, resumeSpecs()[0], true)
			r.confirm = false
			r.states[taskNumber(1)] = "failed"

			job := r.start(2)

			if queued {
				r.interrupt(job.JobID, "a poll of the second task", func() bool { return r.pending.Load() >= 1 })
				r.cancelJob(job.JobID)
			} else {
				ended := make(chan error, 1)

				go func() { ended <- r.runner.RunJob(context.Background(), job.JobID) }()

				eventually(t, "a poll of the second task", func() bool { return r.pending.Load() >= 1 })

				if _, err := r.svc.JobCancel(r.as(token), service.JobCancelRequest{JobID: job.JobID}); err != nil {
					t.Fatal(err)
				}

				<-ended
			}

			if n := r.spentToday(); n != resumePrice || r.cancels.Load() != 2 {
				t.Errorf("spent = %d with %d cancels, want %d (the second task alone) with 2",
					n, r.cancels.Load(), resumePrice)
			}
		})
	}
}

// Two cancels of one queued job at the same time ask the provider once and record the cost once.
func TestImageResume_TwoCancelsAtOnceAskOnceAndRecordOnce(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.mu.Lock()
		r.confirm = false
		r.mu.Unlock()

		job := r.start(1)

		r.interrupt(job.JobID, "a poll", func() bool { return r.polls.Load() >= 1 })

		var both, done sync.WaitGroup

		both.Add(2)

		// Each cancel goes on only when both read the job as queued.
		hook := func() {
			both.Done()
			both.Wait()
		}
		r.beforeCancel.Store(&hook)

		for range 2 {
			done.Go(func() {
				if _, err := r.svc.JobCancel(r.as(token), service.JobCancelRequest{JobID: job.JobID}); err != nil {
					t.Error(err)
				}
			})
		}

		done.Wait()

		asks := int32(0)
		if r.spec.asks {
			asks = 1
		}

		if n, sum := r.ledger(job.JobID); n != 1 || sum != resumePrice || r.cancels.Load() != asks {
			t.Errorf("%d entries of %d with %d cancels, want one of %d with %d",
				n, sum, r.cancels.Load(), resumePrice, asks)
		}
	})
}

// The input of a job cannot be read while the studio is locked: a job that ran may owe its estimate.
func TestImageResume_AQueuedJobThatRanAndCannotBeReadKeepsItsEstimate(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		hook := func(row *service.JobRow) { row.Input, row.InputLocked = nil, true }

		never := r.start(1)

		r.cancelRow.Store(&hook)
		r.cancelJob(never.JobID)

		if n := r.spentToday(); n != 0 {
			t.Errorf("a job that never ran recorded %d", n)
		}

		job := r.start(1)

		r.interrupt(job.JobID, "a poll", func() bool { return r.polls.Load() >= 1 })
		r.cancelJob(job.JobID)

		if n := r.spentToday(); n != resumePrice {
			t.Errorf("spent = %d, want the estimate, %d", n, resumePrice)
		}
	})
}

// panicking is an adapter that fails in a way nobody foresaw.
type panicking struct{ providers.ImageTaskGenerator }

func (panicking) PollImage(
	context.Context, connections.Credential, providers.ImageTask,
) (providers.ImageStatus, error) {
	panic("an adapter that panics")
}

// A panic after a submission fails the job, and what was asked for is recorded.
func TestImageResume_APanicAfterASubmissionIsRecorded(t *testing.T) {
	t.Parallel()

	r := newWrappedResumeEnv(t, resumeSpecs()[0], true,
		func(g providers.ImageTaskGenerator) providers.ImageTaskGenerator { return panicking{g} })

	done := r.run(r.start(1).JobID)
	if done.State != service.JobFailed || r.submits.Load() != 1 || r.spentToday() != resumePrice {
		t.Errorf("job = %s, submissions %d, spent %d", done.State, r.submits.Load(), r.spentToday())
	}
}

// A connection removed while the job waited reaches no provider, and what was asked for is owed, whether the job runs
// or is cancelled.
func TestImageResume_ARemovedConnectionAsksNothingAndTheTaskIsOwed(t *testing.T) {
	t.Parallel()

	for _, cancelled := range []bool{false, true} {
		t.Run(map[bool]string{false: "run", true: "cancel"}[cancelled], func(t *testing.T) {
			t.Parallel()

			r := newResumeEnv(t, resumeSpecs()[0], false)
			job := r.start(1)

			r.interrupt(job.JobID, "a poll", func() bool { return r.polls.Load() >= 1 })

			if err := r.store.Connections().Delete(context.Background(), r.conn); err != nil {
				t.Fatal(err)
			}

			polls := r.polls.Load()

			if cancelled {
				r.cancelJob(job.JobID)
			} else if done := r.run(job.JobID); done.State != service.JobFailed {
				t.Errorf("job = %s, want failed", done.State)
			}

			if r.polls.Load() != polls || r.cancels.Load() != 0 || r.submits.Load() != 1 ||
				r.spentToday() != resumePrice {
				t.Errorf("polls %d, cancels %d, submissions %d, spent %d", r.polls.Load()-polls, r.cancels.Load(),
					r.submits.Load(), r.spentToday())
			}
		})
	}
}

// The clock went back, or the stored time was moved to the future: the restart polls once and does not wait again.
func TestImageResume_ATimeInTheFutureNeverExtendsTheWait(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		job := r.start(1)

		r.interrupt(job.JobID, "a poll", func() bool { return r.polls.Load() >= 1 })
		r.tamper(job.JobID, map[string]any{"tasks": []savedTask{{
			ID: r.saved(job.JobID).Tasks[0].ID, Address: r.saved(job.JobID).Tasks[0].Address,
			At: r.clock.now().Add(time.Hour),
		}}})

		before := r.pending.Load()

		// A second poll ends the task as failed, so a wait that goes on is a wrong error and not a test that hangs.
		hook := func(int32) { r.setState("failed") }
		r.beforeAnswer.Store(&hook)

		done := r.run(job.JobID)
		if done.State != service.JobFailed || done.Error.Details["kind"] != providers.KindTimeout {
			t.Fatalf("the resumed job = %+v (%+v)", done, done.Error)
		}

		if n := r.pending.Load() - before; n != 1 || r.spentToday() != resumePrice {
			t.Errorf("%d polls and %d spent, want 1 and %d", n, r.spentToday(), resumePrice)
		}
	})
}
