package service

import (
	"context"
	"errors"
	"math"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
	"github.com/AlexGalhardo/stuarty/service/providers"
)

// The time limits of the resumable image (SDD-016 section 6.7), on a clock of the test: nothing here waits.

// slowTasks is a provider whose polls are pending and whose cancels never answer.
type slowTasks struct {
	providers.ImageTaskGenerator

	pollAfter time.Duration
	// cancelled is the tasks a cancel was asked for with time left to answer.
	cancelled []string
	onPoll    func()
}

func (g *slowTasks) CheckImageTask(connections.Credential, providers.ImageTask) error { return nil }

func (g *slowTasks) PollImage(
	ctx context.Context, _ connections.Credential, _ providers.ImageTask,
) (providers.ImageStatus, error) {
	if g.onPoll != nil {
		g.onPoll()
	}

	return providers.ImageStatus{State: providers.ImagePending, PollAfter: g.pollAfter}, ctx.Err()
}

func (g *slowTasks) CancelImage(
	ctx context.Context, _ connections.Credential, task providers.ImageTask,
) (bool, error) {
	if ctx.Err() == nil {
		g.cancelled = append(g.cancelled, task.ID)
	}

	<-ctx.Done()

	return false, ctx.Err()
}

func slowRun(h *connectionstest.Harness, gen *slowTasks, now func() time.Time, tasks ...imageTaskRow) (
	*svc, *imageTaskRun,
) {
	return &svc{conns: h.Manager, now: now}, &imageTaskRun{
		run: &JobRun{
			Report:          func(context.Context, float64, string) {},
			CancelRequested: func(context.Context) bool { return true },
		},
		gen: gen, connectionID: connectionstest.ID, req: provider.ImageRequest{Count: len(tasks)},
		st: &imageResume{Asked: len(tasks), Tasks: tasks},
	}
}

// A provider that never answers a cancel takes the time of that task and not the time of the next ones.
func TestImageResume_ACancelGivesEveryTaskATimeLimitOfItsOwn(t *testing.T) {
	h := connectionstest.New(t, "slow", "http://127.0.0.1:1", "a-secret-of-the-test")

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		gen := &slowTasks{}
		s, j := slowRun(h, gen, time.Now, imageTaskRow{ID: "one"}, imageTaskRow{ID: "two"}, imageTaskRow{ID: "three"})
		began := time.Now()

		res, err := s.imageInterrupted(ctx, j)
		if err == nil || res.Billed != 3 || len(gen.cancelled) != 3 {
			t.Errorf("billed %d, asked %v, %v; want three of both", res.Billed, gen.cancelled, err)
		}

		if took := time.Since(began); took != 3*imageCallTimeout {
			t.Errorf("the cancels took %v, want %v", took, 3*imageCallTimeout)
		}
	})
}

// The wait ends when its time does, whatever the wait between two polls is, and a clock that is set back during the
// run, a little or by a year, does not extend it.
func TestImageResume_TheWaitEndsOnTimeWhenTheClockGoesBack(t *testing.T) {
	h := connectionstest.New(t, "slow", "http://127.0.0.1:1", "a-secret-of-the-test")

	for name, back := range map[string]time.Duration{
		"not at all": 0, "a minute": time.Minute, "a year": 365 * 24 * time.Hour,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var moved time.Duration

				began := time.Now()
				now := func() time.Time { return time.Now().Add(-moved).Round(0) }
				gen := &slowTasks{pollAfter: 45 * time.Second}
				gen.onPoll = func() {
					// A wait that goes on is a wrong time and not a test that hangs.
					if time.Since(began) > time.Hour {
						t.Fatal("the wait goes on after an hour")
					}

					moved = back
				}

				// Submitted four minutes before this run.
				s, j := slowRun(h, gen, now, imageTaskRow{ID: "one", At: began.Add(-4 * time.Minute).Round(0)})

				res, err := s.runImageTasks(t.Context(), j)

				if took := time.Since(began); took != providers.MaxImageWait-4*time.Minute {
					t.Errorf("the wait took %v, want the %v that were left", took, providers.MaxImageWait-4*time.Minute)
				}

				if e, ok := errors.AsType[*Error](
					err,
				); !ok || e.Details["kind"] != providers.KindTimeout ||
					res.Billed != 1 {
					t.Errorf("%+v, %v; want a timeout that is owed", res, err)
				}
			})
		})
	}
}

func TestImageResume_WhatIsLeftOfTheWaitIsNeverMoreThanTheWait(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

	for name, tc := range map[string]struct {
		at   time.Time
		want time.Duration
	}{
		"now": {now, providers.MaxImageWait}, "a minute ago": {now.Add(-time.Minute), providers.MaxImageWait - time.Minute},
		"a moment after now": {now.Add(1), 0}, "far after now": {now.AddDate(5000, 0, 0), 0},
		"no time": {time.Time{}, 0}, "far before now": {now.AddDate(-2000, 0, 0), 0},
	} {
		if got := imageWaitLeft(tc.at, now); got != tc.want {
			t.Errorf("%s: %v is left, want %v", name, got, tc.want)
		}
	}

	if got := imagePollWait(math.MaxInt64, 6); got != imagePollCeiling {
		t.Errorf("the longest wait between two polls is %v, want %v", got, imagePollCeiling)
	}
}
