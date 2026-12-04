package servicetest

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/web/app/jobs"

	"github.com/AlexGalhardo/vukem/queue"
)

// The queue ends a run at a deadline of its own (SDD-005 section 14.1). A generation waits at a provider for up to 10
// minutes (an image, SDD-016 section 6.7) or 30 minutes (a video, section 6.4), so its deadline must be longer than
// that wait, and the wait must not hold a worker that a short job needs. Nothing here waits for a deadline: the limit
// is read from the message that the queue stores, and the end of a run is made by a context that the test ends.

const (
	// The longest a run of each kind may wait at its provider, as the specification says it, plus the longest request
	// it makes after the wait: the download. A deadline below these ends a wait that the specification promises.
	imageRunNeeds = 10*time.Minute + 3*time.Minute + time.Minute
	videoRunNeeds = 30*time.Minute + 10*time.Minute + time.Minute
)

// messageOf is the queue and the deadline the queue stored for the message of a job.
func messageOf(t *testing.T, m *mediaEnv, jobID string) (name string, limit time.Duration) {
	t.Helper()

	var ms int64

	err := m.store.DB().QueryRowContext(context.Background(),
		"SELECT queue, timeout_ms FROM queue_jobs WHERE payload LIKE ?", "%"+jobID+"%").Scan(&name, &ms)
	if err != nil {
		t.Fatalf("the message of %s: %v", jobID, err)
	}

	return name, time.Duration(ms) * time.Millisecond
}

func durable(c *mediaCfg) { c.durable = true }

// VV-456: the deadline of the queue is not shorter than the wait the specification gives the job.
func TestQueueDeadline_AGenerationIsGivenMoreTimeThanItsLongestWait(t *testing.T) {
	t.Parallel()

	t.Run("image", func(t *testing.T) {
		t.Parallel()

		r := newResumeEnvIn(t, resumeSpecs()[0], false, nil, nil, durable)
		r.hold.Store(false)

		job := r.start(1)

		name, limit := messageOf(t, r.mediaEnv, job.JobID)
		if limit < imageRunNeeds {
			t.Errorf(
				"an image job has %v on the %q queue, want at least %v: its wait is 10 minutes",
				limit,
				name,
				imageRunNeeds,
			)
		}
	})

	t.Run("video", func(t *testing.T) {
		t.Parallel()

		v := newVideoEnvIn(t, false, nil, durable)
		v.hold.Store(false)

		job := v.approved()

		name, limit := messageOf(t, v.mediaEnv, job.JobID)
		if limit < videoRunNeeds {
			t.Errorf(
				"a video job has %v on the %q queue, want at least %v: its wait is 30 minutes",
				limit,
				name,
				videoRunNeeds,
			)
		}
	})
}

// The wait of a generation does not hold a worker of the queue that short jobs share: it has a queue of its own, which
// the workers cap.
func TestQueueDeadline_AGenerationWaitsOnAQueueOfItsOwn(t *testing.T) {
	t.Parallel()

	r := newResumeEnvIn(t, resumeSpecs()[0], false, nil, nil, durable)
	v := newVideoEnvIn(t, false, nil, durable)

	r.hold.Store(false)
	v.hold.Store(false)

	imageQueue, _ := messageOf(t, r.mediaEnv, r.start(1).JobID)
	videoQueue, _ := messageOf(t, v.mediaEnv, v.approved().JobID)

	if imageQueue != videoQueue || imageQueue == "default" || imageQueue == "ingest" || imageQueue == "export" {
		t.Errorf(
			"the queues of the image and the video are %q and %q, want one queue of the generations",
			imageQueue,
			videoQueue,
		)
	}
}

// VV-456: at the deadline a video job asks the provider to stop the task and records what is owed, as an image job
// does (TestImageResume_TheDeadlineOfTheQueueRecordsWhatIsOwed) and as a cancel of a person does: the provider may
// have charged for a clip nobody will ever fetch.
func TestQueueDeadline_AVideoThatOutlastsTheDeadlineIsStoppedAndRecorded(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		confirm bool
		spent   int64
	}{
		"a provider that confirms the cancel is paid nothing": {true, 0},
		"a provider that does not confirm may have charged":   {false, 2_000_000},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			v := newVideoEnv(t)
			v.maker.set(func(c *clipMaker) { c.pending, c.confirm = -1, tc.confirm })

			job := v.approved()
			ctx := expiring{context.Background(), make(chan struct{})}
			ended := make(chan error, 1)

			go func() { ended <- v.runner.RunJob(ctx, job.JobID) }()

			eventually(t, "two polls", func() bool { return v.maker.polls.Load() >= 2 })
			close(ctx.done)

			if err := <-ended; err != nil {
				t.Fatalf("the run that reached its deadline returned %v", err)
			}

			got := v.job(job.JobID)
			if got.State != service.JobFailed || got.Error == nil ||
				!strings.Contains(got.Error.Message, "time limit") {
				t.Fatalf("the job = %s (%+v), want failed for its time limit", got.State, got.Error)
			}

			if n := v.maker.cancels.Load(); n != 1 {
				t.Errorf("cancels = %d, want 1: the task is still at the provider", n)
			}

			if n := v.spent(); n != tc.spent {
				t.Errorf("spent = %d, want %d", n, tc.spent)
			}

			if n := v.maker.submits.Load(); n != 1 {
				t.Errorf("submissions = %d, want 1", n)
			}
		})
	}
}

// A generation that an earlier version approved has its message on the queue of the short jobs, with the 2 minutes
// it had, and it is still delivered: the job runs, once, with the limit of a generation (SDD-005 section 14.9).
func TestQueueDeadline_AMessageOfAnEarlierVersionStillRunsItsJob(t *testing.T) {
	t.Parallel()

	v := newVideoEnvIn(t, false, nil, durable)
	job := v.approved()

	if err := v.queue.DispatchKind(
		context.Background(),
		service.QueueKindFrame,
		jobs.Payload{JobID: job.JobID},
	); err != nil {
		t.Fatal(err)
	}

	if name, limit := messageOf(t, v.mediaEnv, job.JobID); name != jobs.QueueDefault || limit != jobs.FrameTimeout {
		t.Fatalf(
			"the message of the earlier version is %v on %q, want %v on %q",
			limit,
			name,
			jobs.FrameTimeout,
			jobs.QueueDefault,
		)
	}

	v.hold.Store(false)

	// The worker of the short jobs does not run it: it hands it to the queue of the generations, with their limit.
	if err := v.queue.Work(context.Background(), queue.WorkOptions{
		Queues: []string{jobs.QueueDefault}, MaxJobs: 1,
	}); err != nil {
		t.Fatal(err)
	}

	if name, limit := messageOf(t, v.mediaEnv, job.JobID); name != jobs.QueueGenerate ||
		limit != jobs.GenerateTimeout || v.maker.submits.Load() != 0 {
		t.Fatalf("after its delivery the job has %v on %q and %d submissions, want %v on %q and none",
			limit, name, v.maker.submits.Load(), jobs.GenerateTimeout, jobs.QueueGenerate)
	}

	ctx, stop := context.WithCancel(context.Background())
	worked := make(chan error, 1)

	go func() {
		worked <- v.queue.Work(ctx, queue.WorkOptions{
			Queues: jobs.Queues, Concurrency: 4, Sleep: 10 * time.Millisecond, StopTimeout: 5 * time.Second,
		})
	}()

	defer func() {
		stop()
		<-worked
	}()

	eventually(t, "the job to end", func() bool { return v.job(job.JobID).State == service.JobSucceeded })

	if n := v.maker.submits.Load(); n != 1 {
		t.Errorf("submissions = %d, want 1", n)
	}

	if n := v.spent(); n != 2_000_000 {
		t.Errorf("spent = %d, want the estimate once", n)
	}
}
