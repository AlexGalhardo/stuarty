package servicetest

import (
	"testing"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service"
)

// image.edit with generate has the same restart as image.generate (SDD-016 section 6.7): one submission, the image in
// the document, and a cancel that asks for the task. The environment is the one of image_resume_test.go.

// startEdit asks for an image to be generated into a new document and approves the job.
func (r *resumeEnv) startEdit() *service.Job {
	r.t.Helper()

	doc, err := r.svc.ImageCreate(r.as(token), service.ImageCreateRequest{Preset: "video_thumbnail"})
	if err != nil {
		r.t.Fatal(err)
	}

	job, err := r.svc.ImageModelEdit(r.as(token), service.ImageModelEditRequest{
		ProjectID:    r.prj,
		ConnectionID: r.conn, ImageID: doc.ImageID, Operation: provider.OperationGenerate, Model: r.spec.model,
		Prompt: "A red fox", Size: "1024x1024",
	})
	if err != nil {
		r.t.Fatal(err)
	}

	if err := r.approve(job.ApprovalID); err != nil {
		r.t.Fatal(err)
	}

	return r.job(job.JobID)
}

func TestImageEdit_GenerateResumesAfterARestart(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		job := r.startEdit()

		r.interrupt(job.JobID, "two polls", func() bool { return r.polls.Load() >= 2 })

		if s := r.saved(job.JobID); s.Asked != 1 || len(s.Tasks) != 1 {
			t.Fatalf("the stored input = %+v", s)
		}

		r.setState("done")

		done := r.run(job.JobID)
		if done.State != service.JobSucceeded || done.Result.Generated.Image == nil ||
			!done.Result.Generated.Image.Applied {
			t.Fatalf("the resumed job = %+v (%+v)", done, done.Error)
		}

		if n := r.submits.Load(); n != 1 || r.spentToday() != resumePrice {
			t.Errorf("submissions = %d, spent = %d; want 1 and %d", n, r.spentToday(), resumePrice)
		}
	})
}

// A restart in the window never submits again, and the price of the image is recorded.
func TestImageEdit_GenerateARestartInTheWindowNeverSubmitsAgain(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.holdSubmit.Store(1)
		r.refuseSubmit.Store(2)

		job := r.startEdit()

		r.interrupt(job.JobID, "the submission", func() bool { return r.submits.Load() >= 1 })

		done := r.run(job.JobID)
		if done.State != service.JobFailed || done.Error == nil || done.Error.Details["code"] != "not_resubmitted" {
			t.Fatalf("the resumed job = %+v (%+v)", done, done.Error)
		}

		if n := r.submits.Load(); n != 1 || r.spentToday() != resumePrice {
			t.Errorf("submissions = %d, spent = %d; want 1 and %d", n, r.spentToday(), resumePrice)
		}
	})
}

// The cancel of an image.edit job queued again asks for its task as well, and records what is not confirmed.
func TestImageEdit_ACancelAfterARestartAbandonsTheTaskOfAGenerate(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		job := r.startEdit()

		r.interrupt(job.JobID, "a poll", func() bool { return r.polls.Load() >= 1 })

		if _, err := r.svc.JobCancel(r.as(token), service.JobCancelRequest{JobID: job.JobID}); err != nil {
			t.Fatal(err)
		}

		want, asks := int64(resumePrice), int32(0)
		if r.spec.confirms {
			want = 0
		}

		if r.spec.asks {
			asks = 1
		}

		if n := r.cancels.Load(); n != asks || r.spentToday() != want || r.submits.Load() != 1 {
			t.Errorf("cancels %d, spent %d, submissions %d; want %d, %d and 1",
				n, r.spentToday(), r.submits.Load(), asks, want)
		}
	})
}
