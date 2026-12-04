package servicetest

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
)

// What a job may have spent is never forgotten and never counted twice, whatever ends it and whether the studio is
// locked or open (SDD-015 section 6). A job that certainly sent nothing is never charged.

// The second run of a job fails and reports no cost. What the first did is not known, unless the kind says so.
func TestQueueUnknownSpend_AFailureAfterAnInterruptedRunKeepsTheEstimate(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		ranBefore, known bool
		spent            int64
	}{
		"a first run that fails":                       {false, false, 0},
		"a run that fails after one that was cut":      {true, false, 500_000},
		"a kind that knows what the one before it did": {true, true, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := &probe{estimate: usd(500_000), fail: errors.New("refused"), known: tc.known}
			l := newLockedProbe(t, p)
			id := l.approved()

			if tc.ranBefore {
				l.ranBefore(id)
			}

			if err := l.runner.RunJob(context.Background(), id); err != nil {
				t.Fatal(err)
			}

			if st := l.row(id).State; st != service.JobFailed || l.spentToday() != tc.spent {
				t.Errorf("job %s, spent %d, want failed and %d", st, l.spentToday(), tc.spent)
			}
		})
	}
}

// What an interrupted run reported is recorded on its own, so the estimate that is kept afterwards leaves it out.
func TestQueueUnknownSpend_WhatAnInterruptedRunReportedIsNotCountedTwice(t *testing.T) {
	t.Parallel()

	reported := usd(100_000)
	w := &waiting{p: &probe{estimate: usd(600_000)}, block: make(chan struct{}), interrupted: &reported}
	e, runner := newHeldEnv(t, w)
	job := e.approvedJob(e.newProject("p"))

	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)

	go func() { done <- runner.RunJob(ctx, job.JobID) }()

	eventually(t, "the run to start", func() bool { return w.p.calls.Load() > 0 })
	stop()

	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("the interrupted run returned %v", err)
	}

	if err := runner.Cancel(context.Background(), job.JobID); err != nil {
		t.Fatal(err)
	}

	if n := e.spentToday(); n != 600_000 {
		t.Errorf("spent = %d, want the estimate once, 600000", n)
	}
}

// A cancel of a job in the queue, with the studio open or locked, alone or twice at the same moment: a job that ran
// owes its estimate once, and one that never ran owes nothing.
func TestQueueUnknownSpend_CancelsInTheQueueKeepTheEstimateOnce(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ locked, ran bool }{
		"open, ran": {false, true}, "open, never ran": {false, false},
		"locked, ran": {true, true}, "locked, never ran": {true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			l := newLockedProbe(t, &probe{estimate: usd(500_000)})
			id := l.approved()
			entries := 0

			if tc.ran {
				l.ranBefore(id)

				entries = 1
			}

			if tc.locked {
				l.st.lock()
			}

			l.st.bothCancels(t, func() error { return l.runner.Cancel(context.Background(), id) })

			if l.row(id).State != service.JobCancelled || l.entries(id) != entries ||
				l.spentToday() != int64(entries)*500_000 {
				t.Errorf("job %s with %d entries and %d spent, want cancelled with %d entries of the estimate",
					l.row(id).State, l.entries(id), l.spentToday(), entries)
			}
		})
	}
}

// bothCancels runs two cancels that both read the job in the queue before either of them asks for the cancel.
func (s *studio) bothCancels(t *testing.T, cancel func() error) {
	t.Helper()

	var both, done sync.WaitGroup

	both.Add(2)

	hook := func() {
		both.Done()
		both.Wait()
	}
	s.cancelHook.Store(&hook)

	for range 2 {
		done.Go(func() {
			if err := cancel(); err != nil {
				t.Error(err)
			}
		})
	}

	done.Wait()
	s.cancelHook.Store(nil)
}

// Two cancels at the same time of a generation with a saved task ask the provider at most once and count the cost
// once, with the studio open and locked.
func TestQueueUnknownSpend_TwoCancelsOfAGenerationCountItOnce(t *testing.T) {
	t.Parallel()

	for _, locked := range []bool{false, true} {
		t.Run(map[bool]string{false: "open", true: "locked"}[locked], func(t *testing.T) {
			t.Parallel()

			eachGeneration(t, func(t *testing.T, g *generation) {
				t.Helper()

				id := g.start()
				g.interrupt(id)
				g.refuseCancel()

				if locked {
					g.st.lock()
				}

				g.st.bothCancels(t, func() error { return g.env.runner.Cancel(context.Background(), id) })

				if n, sum := g.ledgerOf(id); n != 1 || sum != g.price {
					t.Errorf("ledger: %d entries of %d, want one of %d", n, sum, g.price)
				}
			})
		})
	}
}

// A job read in the queue was claimed, ran and ended as cancelled before the cancel was written: the run settled it.
func TestQueueUnknownSpend_ACancelThatARunAlreadyEndedSettlesNothing(t *testing.T) {
	t.Parallel()

	reported := usd(420_000)
	p := &probe{estimate: usd(500_000), cost: &reported, fail: context.Canceled}
	l := newLockedProbe(t, p)
	id := l.approved()

	l.onRun = func() {
		if err := l.runner.Cancel(context.Background(), id); err != nil {
			t.Error(err)
		}
	}

	// The run stops between its end and the settling of its cost until the cancel is done.
	ended, settle, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)

	read := func(row service.JobRow) {
		if row.State == service.JobCancelled && l.st.readHook.Swap(nil) != nil {
			close(ended)
			<-settle
		}
	}

	hook := func() {
		l.st.cancelHook.Store(nil)
		l.st.readHook.Store(&read)

		go func() { done <- l.runner.RunJob(context.Background(), id) }()

		<-ended
	}
	l.st.cancelHook.Store(&hook)

	if err := l.runner.Cancel(context.Background(), id); err != nil {
		t.Fatal(err)
	}

	close(settle)

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	if st := l.row(id).State; st != service.JobCancelled || l.entries(id) != 1 || l.spentToday() != 420_000 {
		t.Errorf("job %s with %d entries and %d spent, want cancelled with one of 420000",
			st, l.entries(id), l.spentToday())
	}
}

// The request of a job cannot be found when its run ends, so its estimate is not known: the reservation stays, which
// counts the same.
func TestQueueUnknownSpend_WithNoRequestTheReservationStays(t *testing.T) {
	t.Parallel()

	for _, cancelled := range []bool{false, true} {
		t.Run(map[bool]string{false: "run", true: "cancel"}[cancelled], func(t *testing.T) {
			t.Parallel()

			l := newLockedProbe(t, &probe{estimate: usd(500_000)})
			id := l.approved()

			l.ranBefore(id)

			forget := func() {
				if _, err := l.store.DB().ExecContext(context.Background(),
					"UPDATE approval_requests SET job_id = NULL WHERE job_id = ?", id); err != nil {
					t.Error(err)
				}
			}

			if cancelled {
				l.st.lock()
				forget()

				if err := l.runner.Cancel(context.Background(), id); err != nil {
					t.Fatal(err)
				}
			} else {
				l.onRun = func() {
					forget()
					l.st.lock()
				}

				if err := l.runner.RunJob(context.Background(), id); err != nil {
					t.Fatal(err)
				}
			}

			if !service.JobFinal(l.row(id).State) || l.entries(id) != 1 || l.spentToday() != 500_000 {
				t.Errorf("job %s with %d entries and %d spent, want it final with its reservation",
					l.row(id).State, l.entries(id), l.spentToday())
			}
		})
	}
}

// An image job whose input is not the one that was approved, with no saved state, says nothing of its earlier run.
func TestQueueUnknownSpend_AnImageJobThatCannotBeTrustedKeepsTheEstimate(t *testing.T) {
	t.Parallel()

	for _, cancelled := range []bool{false, true} {
		t.Run(map[bool]string{false: "run", true: "cancel"}[cancelled], func(t *testing.T) {
			t.Parallel()

			r := newResumeEnv(t, resumeSpecs()[0], false)
			id := r.start(1).JobID

			claimAndRequeue(t, r.env, id)

			if _, err := r.store.DB().ExecContext(context.Background(),
				`UPDATE jobs SET input = json_set(input, '$.connection_id', 'con_other') WHERE id = ?`, id); err != nil {
				t.Fatal(err)
			}

			if cancelled {
				if err := r.runner.Cancel(context.Background(), id); err != nil {
					t.Fatal(err)
				}
			} else {
				r.run(id)
			}

			if st := r.job(id).State; !service.JobFinal(st) || r.spentToday() != resumePrice || r.submits.Load() != 0 {
				t.Errorf("job %s, spent %d with %d submissions, want it ended with the estimate and none",
					st, r.spentToday(), r.submits.Load())
			}
		})
	}
}

// cutVideo is a clip whose first run was cut in the middle of its submission, which may have reached the provider.
func cutVideo(t *testing.T) (v *videoEnv, id string) {
	t.Helper()

	v = newVideoEnv(t)
	v.maker.cutSubmit.Store(true)

	id = v.approved().JobID
	v.interruptVideo(t, id, func() bool { return v.maker.submits.Load() == 1 })
	v.maker.cutSubmit.Store(false)

	return v, id
}

func (v *videoEnv) interruptVideo(t *testing.T, id string, when func() bool) {
	t.Helper()

	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)

	go func() { ended <- v.runner.RunJob(ctx, id) }()

	eventually(t, "the moment to stop the run", when)
	stop()

	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Fatalf("the interrupted run returned %v", err)
	}
}

// A clip whose first run was cut in the middle of its submission may have been charged, whatever a later task costs.
func TestQueueUnknownSpend_AVideoCutInItsSubmissionKeepsTheEstimate(t *testing.T) {
	t.Parallel()

	refused := errors.New("refused")

	for name, end := range map[string]func(*testing.T, *videoEnv, string){
		"cancelled in the queue": func(t *testing.T, v *videoEnv, id string) {
			t.Helper()

			if err := v.runner.Cancel(context.Background(), id); err != nil {
				t.Fatal(err)
			}
		},
		"the second submission is refused": func(_ *testing.T, v *videoEnv, id string) {
			v.maker.set(func(c *clipMaker) { c.submitErr = refused })
			v.run(id)
		},
		"a later run finds that the second task is free": func(t *testing.T, v *videoEnv, id string) {
			t.Helper()

			v.maker.set(func(c *clipMaker) { c.pending = -1 })
			v.interruptVideo(t, id, func() bool { return v.maker.polls.Load() >= 1 })
			v.maker.set(func(c *clipMaker) { c.failed = refused })
			v.run(id)
		},
		"the second task is cancelled for free": func(t *testing.T, v *videoEnv, id string) {
			t.Helper()

			v.maker.set(func(c *clipMaker) { c.pending = -1 })
			v.interruptVideo(t, id, func() bool { return v.maker.polls.Load() >= 1 })

			if err := v.runner.Cancel(context.Background(), id); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			v, id := cutVideo(t)
			end(t, v, id)

			if st := v.job(id).State; !service.JobFinal(st) || st == service.JobSucceeded {
				t.Fatalf("the job is %s, want it ended with no clip", st)
			}

			if n := v.spent(); n != 2_000_000 {
				t.Errorf("spent = %d, want the estimate: the first submission may have been charged", n)
			}
		})
	}
}

// The provider that a saved task is at is gone: the clip is owed.
func TestQueueUnknownSpend_AVideoWhoseProviderIsGoneIsOwed(t *testing.T) {
	t.Parallel()

	v := newVideoEnv(t)
	v.maker.set(func(c *clipMaker) { c.pending = -1 })

	id := v.approved().JobID
	v.interruptVideo(t, id, func() bool { return v.maker.polls.Load() >= 1 })

	if _, err := v.store.DB().ExecContext(context.Background(),
		`UPDATE jobs SET input = json_set(input, '$.provider', 'gone') WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}

	if st := v.run(id).State; st != service.JobFailed || v.spent() != 2_000_000 {
		t.Errorf("job %s, spent %d, want failed and the estimate", st, v.spent())
	}
}

// The studio locks while the provider answers the submission of a clip, so the task cannot be saved: nobody will ever
// fetch the clip, and it is owed.
func TestQueueUnknownSpend_AVideoWhoseTaskCannotBeSavedIsOwed(t *testing.T) {
	t.Parallel()

	st := newStudio(t)
	v := newVideoEnvIn(t, false, st)
	lock := st.lock
	v.maker.onSubmit.Store(&lock)

	id := v.approved().JobID

	if err := v.runner.RunJob(context.Background(), id); err != nil {
		t.Fatal(err)
	}

	row, err := v.store.Jobs().Get(context.Background(), id)
	if err != nil || row.State != service.JobFailed || v.spent() != 2_000_000 || v.maker.submits.Load() != 1 {
		t.Errorf("job %s (%v), spent %d with %d submissions, want failed, the estimate and 1",
			row.State, err, v.spent(), v.maker.submits.Load())
	}
}

// A provider that answers at once saves nothing: an image or a speech that a run was cut in may have been charged,
// and a job that never ran was not.
func TestQueueUnknownSpend_ARequestAnsweredAtOnceThatWasCutIsOwed(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		kind        string
		locked, ran bool
	}{
		{"image", false, true},
		{"image", true, true},
		{"image", false, false},
		{"image", true, false},
		{"voice", false, true},
		{"voice", true, true},
	} {
		name := tc.kind + map[bool]string{false: " open", true: " locked"}[tc.locked] +
			map[bool]string{false: " never ran", true: " ran"}[tc.ran]

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			st, g, id := newHeldGeneration(t, tc.kind)

			want := g.spentToday()
			if want == 0 {
				t.Fatal("the approval reserved nothing")
			}

			if tc.ran {
				claimAndRequeue(t, g.env, id)
			} else {
				want = 0
			}

			if tc.locked {
				st.lock()
			}

			if err := g.runner.Cancel(context.Background(), id); err != nil {
				t.Fatal(err)
			}

			if n := g.spentToday(); n != want || g.providerCalls() != 0 {
				t.Errorf("spent = %d with %d calls, want %d with none", n, g.providerCalls(), want)
			}
		})
	}
}

func claimAndRequeue(t *testing.T, e *env, id string) {
	t.Helper()

	if ok, err := e.store.Jobs().Claim(context.Background(), id, 1); err != nil || !ok {
		t.Fatalf("claim: %v %v", ok, err)
	}

	if ok, err := e.store.Jobs().Requeue(context.Background(), id, "interrupted by shutdown", 2); err != nil || !ok {
		t.Fatalf("requeue: %v %v", ok, err)
	}
}

// newHeldGeneration is an approved image or speech of a provider that answers at once, in a workspace with an
// account, that nobody ran.
func newHeldGeneration(t *testing.T, kind string) (st *studio, g *genEnv, id string) {
	t.Helper()

	st = newStudio(t)
	g = newGenEnv(t, mediaCfg{studio: st})
	g.hold.Store(true)
	g.setPrice(imageModel, "image", 50_000)
	g.setPrice(voiceModel, "mchar", 15_000_000)

	var (
		job *service.Job
		err error
	)

	if kind == "image" {
		job, err = g.image(1, "A red fox")
	} else {
		job, err = g.voice("Hello there.", "wav")
	}

	return st, g, g.approved(job, err).JobID
}

// The studio locks after the job is read and before its connection is opened: nothing was sent, so the job waits, the
// claim is not a run, and it is asked for once after the sign-in. It is the same for every kind of generation.
func TestQueueLocked_ALockBeforeTheRequestSendsNothing(t *testing.T) {
	t.Parallel()

	lockAfterRead := func(st *studio) {
		hook := func(row service.JobRow) {
			if row.State == service.JobRunning && !row.InputLocked {
				st.readHook.Store(nil)
				st.lock()
			}
		}
		st.readHook.Store(&hook)
	}

	t.Run("tasks", func(t *testing.T) {
		t.Parallel()

		eachGeneration(t, func(t *testing.T, g *generation) {
			t.Helper()

			id := g.start()

			lockAfterRead(g.st)

			if err := g.deliver(id); err != nil {
				t.Fatal(err)
			}

			g.wantWaiting(id)

			if row := g.row(id); row.Attempts != 0 || g.submits() != 0 {
				t.Fatalf("%d attempts and %d submissions, want none", row.Attempts, g.submits())
			}

			g.wantOnce(id)
		})
	})

	for _, kind := range []string{"image", "voice"} {
		t.Run("answered at once, "+kind, func(t *testing.T) {
			t.Parallel()

			st, g, id := newHeldGeneration(t, kind)

			lockAfterRead(st)

			if err := g.runner.RunJob(context.Background(), id); err != nil {
				t.Fatal(err)
			}

			row, err := g.store.Jobs().Get(context.Background(), id)
			if err != nil || row.State != service.JobQueued || row.Attempts != 0 || g.providerCalls() != 0 {
				t.Fatalf("job %s with %d attempts and %d calls (%v, %s), want it waiting and nothing sent",
					row.State, row.Attempts, g.providerCalls(), err, row.Error)
			}

			st.unlock()
			g.hold.Store(false)

			if err := g.runner.RunJob(context.Background(), id); err != nil {
				t.Fatal(err)
			}

			if got := g.jobOf(id); got.State != service.JobSucceeded || g.providerCalls() != 1 {
				t.Errorf("job %s (%v) with %d calls, want succeeded with 1", got.State, got.Error, g.providerCalls())
			}
		})
	}
}
