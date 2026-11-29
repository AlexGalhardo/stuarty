package service

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	core "github.com/AlexGalhardo/stuarty/core/approval"
	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
)

// The resumable image (SDD-016 section 6.7): a provider whose image is a task is asked once, the task is saved in
// the input of the job before the first poll, and a run that finds it starts at the poll.

const (
	// imageCallTimeout bounds one request to the provider: a submission, a poll or a cancel. A fetch has imageTimeout.
	imageCallTimeout = 60 * time.Second
	// imagePollDefault is the wait between two polls when the adapter names none, and imagePollCeiling the longest
	// wait there is, whatever the adapter says.
	imagePollDefault = 2 * time.Second
	imagePollCeiling = 60 * time.Second
	// imagePollFailures is how many polls in a row may fail for a reason that may pass before the task is given up.
	imagePollFailures = 5
	// maxStoredAddress bounds the address of a task read back from a job.
	maxStoredAddress = 2048
	// codeNotResubmitted is the details.code of the image that a restart found possibly submitted and did not ask
	// for again.
	codeNotResubmitted = "not_resubmitted"
)

// imageTaskRow is one task of an image job, as it is saved: the task, and when it was submitted.
type imageTaskRow struct {
	ID      string    `json:"id"`
	Address string    `json:"address,omitempty"`
	At      time.Time `json:"at"`
}

// imageResume is what a run saves of its work at the provider, in the input of the job. Asked is how many
// submissions were begun, saved before each one, and Tasks are the answers, saved after: when Asked is higher than
// the tasks, a submission may have reached the provider and its answer was lost, so that image is never asked for
// again (SDD-016 section 6.7).
type imageResume struct {
	Asked int            `json:"asked,omitempty"`
	Tasks []imageTaskRow `json:"tasks,omitempty"`
}

// imageTaskRun is what the run of an image job through tasks needs, whichever the kind of the job.
type imageTaskRun struct {
	run          *JobRun
	gen          providers.ImageTaskGenerator
	connectionID string
	// req is the request of the job: Count is the images wanted, and each submission asks for one.
	req   provider.ImageRequest
	st    *imageResume
	limit int64
}

// taskBatch is what a run found out about the images of the request.
type taskBatch struct {
	files []providers.GeneratedFile
	// err is the first failure, and billed how many of the images that are not in files the provider may have
	// charged for.
	err    error
	billed int
}

func (b *taskBatch) fail(err error, owed bool, n int) {
	if b.err == nil {
		b.err = err
	}

	if owed {
		b.billed += n
	}
}

// taskOutcome is what became of one task.
type taskOutcome struct {
	file providers.GeneratedFile
	err  error
	owed bool
}

// checkImageStored checks what a job saved of its tasks against the images it asked for. The input of a job is data
// that a person may have changed, so it is checked as an answer of a provider is.
func checkImageStored(st *imageResume, count int) error {
	ok := st.Asked >= len(st.Tasks) && st.Asked <= count && len(st.Tasks) <= count

	for i := range st.Tasks {
		t := &st.Tasks[i]
		ok = ok && provider.ValidTaskID(t.ID) && len(t.Address) <= maxStoredAddress
	}

	if !ok {
		return newError(command.CodeInternal, "the saved state of the job is not valid.")
	}

	return nil
}

// runImageTasks is the run of an image job for a provider whose image is a task (SDD-016 section 6.7): it submits
// the images that were never asked for, one request each, saving the task before it waits, and then waits for each
// task. A task that is saved is never submitted again. The error is final: a shutdown is the error of the context, and
// the result says what the provider may have charged.
func (s *svc) runImageTasks(ctx context.Context, j *imageTaskRun) (providers.ImageResult, error) {
	st := j.st

	if ferr := provider.ValidateImage(j.req, j.gen.ImageLimits(j.req.Model)); ferr != nil {
		return providers.ImageResult{}, newError(
			command.CodeValidation,
			"%s",
			ferr.Message,
		).withPath("args." + ferr.Path)
	}

	if err := checkImageStored(st, j.req.Count); err != nil {
		// What the provider may have charged is not known, so the estimate stands.
		if st.Asked > 0 || len(st.Tasks) > 0 {
			return providers.ImageResult{Billed: j.req.Count}, err
		}

		return providers.ImageResult{}, err
	}

	// The limit counts from the submission, so a time that is later than now is not believed.
	now := s.now()
	for i := range st.Tasks {
		if st.Tasks[i].At.After(now) {
			st.Tasks[i].At = now
		}
	}

	var b taskBatch

	if lost := st.Asked - len(st.Tasks); lost > 0 {
		b.fail(&providers.Error{Kind: providers.KindUnavailable, Code: codeNotResubmitted}, true, lost)
	}

	if more := j.req.Count - st.Asked; more > 0 {
		if res, done, err := s.submitImages(ctx, j, more, &b); done {
			return res, err
		}
	}

	for i := range st.Tasks {
		j.run.Report(ctx, 0.1+0.8*float64(i)/float64(len(st.Tasks)), "the provider is making the image")

		out, interrupted := s.waitImageTask(ctx, j, &st.Tasks[i])
		if interrupted {
			return s.imageInterrupted(ctx, j)
		}

		if out.err != nil {
			b.fail(out.err, out.owed, 1)

			continue
		}

		b.files = append(b.files, out.file)
	}

	res := providers.ImageResult{Files: b.files, Failed: j.req.Count - len(b.files), Err: b.err, Billed: b.billed}

	if len(res.Files) > 0 {
		return res, nil
	}

	return res, finalImageError(b.err)
}

// finalImageError is the error of a request that delivered no image.
func finalImageError(err error) error {
	if err == nil {
		err = &providers.Error{Kind: providers.KindUnavailable}
	}

	if e, ok := errors.AsType[*Error](err); ok {
		return e
	}

	return providerError(err)
}

// submitImages asks for the images that were never asked for, one request each. The run is over when done is true,
// with the result and the error it ends with; otherwise the tasks are there to be waited for. A submission the provider
// refused ends the submissions, and the tasks already made are still waited for.
func (s *svc) submitImages(ctx context.Context, j *imageTaskRun, more int, b *taskBatch) (
	res providers.ImageResult, done bool, err error,
) {
	if lerr := s.checkFreeSpace(j.limit * int64(more)); lerr != nil {
		if len(j.st.Tasks) == 0 {
			return providers.ImageResult{}, true, lerr
		}

		b.fail(lerr, false, more)

		return res, false, nil
	}

	one := j.req
	one.Count = 1

	for range more {
		if ctx.Err() != nil {
			res, err = s.imageInterrupted(ctx, j)

			return res, true, err
		}

		j.run.Report(ctx, 0.05, "asking the provider")

		// Saved before the request leaves: a run that dies in the middle of it never asks for this image again.
		j.st.Asked++

		if serr := s.saveImageState(ctx, j); serr != nil {
			j.st.Asked--

			return s.abortImages(ctx, j, serr)
		}

		var task providers.ImageTask

		err = s.conns.WithTimeout(ctx, j.connectionID, imageCallTimeout, func(c connections.Credential) error {
			var serr error

			if task, serr = j.gen.SubmitImage(ctx, c, one); serr != nil {
				return serr
			}

			// A server that speaks the protocol may repeat the key it was sent (T-55).
			// The provider has the task and the answer is of no use: it may have been charged.
			if c.Echoes(task.ID) || c.Echoes(task.Address) || !validNewTask(&task) {
				return &providers.SubmittedError{Err: &providers.Error{Kind: providers.KindUnreadable}}
			}

			return nil
		})
		if err != nil {
			if ctx.Err() != nil {
				res, err = s.imageInterrupted(ctx, j)

				return res, true, err
			}

			_, lost := errors.AsType[*providers.SubmittedError](err)
			b.fail(err, lost, 1)

			return res, false, nil
		}

		j.st.Tasks = append(j.st.Tasks, imageTaskRow{ID: task.ID, Address: task.Address, At: s.now()})

		if serr := s.saveImageState(ctx, j); serr != nil {
			return s.abortImages(ctx, j, serr)
		}
	}

	return res, false, nil
}

// abortImages ends a run that cannot save its work, with the error of the save: the provider has the tasks and the job
// cannot keep them, so it is asked to stop every one, and what it does not confirm is recorded as owed.
func (s *svc) abortImages(ctx context.Context, j *imageTaskRun, cause error) (providers.ImageResult, bool, error) {
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), imageCallTimeout*time.Duration(len(j.st.Tasks)+1))
	defer cancel()

	return providers.ImageResult{Billed: s.cancelImageTasks(bg, j)}, true, cause
}

// validNewTask checks the task a submission answered as a task read back is checked.
func validNewTask(t *providers.ImageTask) bool {
	return provider.ValidTaskID(t.ID) && len(t.Address) <= maxStoredAddress
}

// saveImageState saves what the run knows of its tasks in the input of the job, with a context that a shutdown does
// not end: the provider has the work already.
func (s *svc) saveImageState(ctx context.Context, j *imageTaskRun) error {
	doc := map[string]json.RawMessage{}
	if err := json.Unmarshal(j.run.Input, &doc); err != nil {
		return newError(command.CodeInternal, "the input of the job is not readable.")
	}

	for key, v := range map[string]any{"asked": j.st.Asked, "tasks": j.st.Tasks} {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}

		doc[key] = raw
	}

	if len(j.st.Tasks) == 0 {
		delete(doc, "tasks")
	}

	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}

	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()

	if err := j.run.SaveInput(sctx, raw); err != nil {
		return err
	}

	j.run.Input = raw

	return nil
}

// waitImageTask polls a task until it is done and fetches the image. The wait lasts until the limit that counts from
// the submission, so a restart does not extend it; a task is polled once even when the limit has passed, so a task
// that finished meanwhile is delivered. interrupted says that the context ended.
func (s *svc) waitImageTask(ctx context.Context, j *imageTaskRun, t *imageTaskRow) (out taskOutcome, interrupted bool) {
	task := providers.ImageTask{ID: t.ID, Address: t.Address}
	deadline := t.At.Add(providers.MaxImageWait)
	failures := 0

	for {
		var st providers.ImageStatus

		err := s.conns.WithTimeout(ctx, j.connectionID, imageCallTimeout, func(c connections.Credential) error {
			if c.Echoes(t.ID) || c.Echoes(t.Address) {
				return &providers.Error{Kind: providers.KindBadRequest}
			}

			var perr error

			st, perr = j.gen.PollImage(ctx, c, task)

			return perr
		})

		if ctx.Err() != nil {
			return out, true
		}

		switch {
		case err != nil:
			failures++

			if !pollMayPass(err) || failures >= imagePollFailures {
				return taskOutcome{err: err, owed: true}, false
			}
		case st.State == providers.ImageDone:
			return s.fetchImageTask(ctx, j, &task)
		case st.State == providers.ImageFailed:
			if st.Err == nil {
				st.Err = &providers.Error{Kind: providers.KindUnavailable}
			}

			return taskOutcome{err: st.Err, owed: st.Charged}, false
		case st.State == providers.ImagePending:
			failures = 0
		default:
			return taskOutcome{err: &providers.Error{Kind: providers.KindUnreadable}, owed: true}, false
		}

		if !s.now().Before(deadline) {
			return taskOutcome{err: &providers.Error{Kind: providers.KindTimeout}, owed: true}, false
		}

		select {
		case <-ctx.Done():
			return out, true
		case <-time.After(imagePollWait(st.PollAfter, failures)):
		}
	}
}

// imagePollWait is the wait before the next poll: the one the adapter names, or two seconds, longer after a read
// that failed, and never more than a minute.
func imagePollWait(asked time.Duration, failures int) time.Duration {
	w := asked
	if w <= 0 {
		w = imagePollDefault
	}

	return min(w<<min(failures, 6), imagePollCeiling)
}

// fetchImageTask downloads the image of a done task. The provider finished it, so it billed it, whatever became of
// the download.
func (s *svc) fetchImageTask(
	ctx context.Context, j *imageTaskRun, task *providers.ImageTask,
) (out taskOutcome, interrupted bool) {
	j.run.Report(ctx, 0.9, "fetching the image")

	var file providers.GeneratedFile

	err := s.conns.WithTimeout(ctx, j.connectionID, imageTimeout, func(c connections.Credential) error {
		var ferr error

		file, ferr = j.gen.FetchImage(ctx, c, *task, j.limit)

		return ferr
	})
	if ctx.Err() != nil {
		return out, true
	}

	if err != nil {
		return taskOutcome{err: err, owed: true}, false
	}

	return taskOutcome{file: file}, false
}

// imageInterrupted ends a run whose context ended. A shutdown is not a cancellation: the job is queued again and the
// tasks go on at the provider. A person's cancel asks the provider to stop every task, and what the provider does not
// confirm, with every image that may have been submitted and has no task, is owed (SDD-016 section 6.7).
func (s *svc) imageInterrupted(ctx context.Context, j *imageTaskRun) (providers.ImageResult, error) {
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), imageCallTimeout)
	defer cancel()

	if j.run.CancelRequested == nil || !j.run.CancelRequested(bg) {
		return providers.ImageResult{}, ctx.Err()
	}

	return providers.ImageResult{Billed: s.cancelImageTasks(bg, j)}, ctx.Err()
}

// cancelImageTasks asks the provider to stop every saved task and says how many images are owed: the tasks it did not
// confirm as stopped, and the images that may have been submitted and have no task.
func (s *svc) cancelImageTasks(ctx context.Context, j *imageTaskRun) int {
	owed := j.st.Asked - len(j.st.Tasks)

	for i := range j.st.Tasks {
		t, confirmed := &j.st.Tasks[i], false

		err := s.conns.WithTimeout(ctx, j.connectionID, imageCallTimeout, func(c connections.Credential) error {
			if c.Echoes(t.ID) || c.Echoes(t.Address) {
				return &providers.Error{Kind: providers.KindBadRequest}
			}

			var cerr error

			confirmed, cerr = j.gen.CancelImage(ctx, c, providers.ImageTask{ID: t.ID, Address: t.Address})

			return cerr
		})
		if err != nil || !confirmed {
			owed++
		}
	}

	return max(owed, 0)
}

// abandonImage is the cancel of an image job queued again after a shutdown with tasks, or a submission that may have
// reached the provider, in its input: the tasks go on at the provider, so it is asked to stop them, and the images it
// does not confirm are owed (SDD-016 section 6.7). It is the Abandon of image.generate and of image.edit.
func (s *svc) abandonImage(ctx context.Context, job *JobRow) *core.Money {
	var in struct {
		ConnectionID string                 `json:"connection_id"`
		Provider     string                 `json:"provider"`
		Image        *provider.ImageRequest `json:"image"`
		Price        provider.Price         `json:"price"`
		Estimate     core.Money             `json:"estimate"`
		imageResume
	}

	if json.Unmarshal(job.Input, &in) != nil || in.Image == nil || in.Asked == 0 && len(in.Tasks) == 0 {
		return nil
	}

	gen, ok := s.providers.ImageTasks(in.Provider)
	if !ok {
		return nil
	}

	if checkImageStored(&in.imageResume, in.Image.Count) != nil {
		return &in.Estimate
	}

	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), imageCallTimeout*time.Duration(len(in.Tasks)+1))
	defer cancel()

	owed := s.cancelImageTasks(bg, &imageTaskRun{
		gen: gen, connectionID: in.ConnectionID, st: &in.imageResume,
	})
	if owed == 0 {
		return nil
	}

	spent := moneyOf(provider.ImageCost(owed, in.Price))

	return &spent
}
