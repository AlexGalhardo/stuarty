package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/url"
	"runtime/debug"
	"slices"
	"strings"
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
	// for again, and codeRefusedBefore the one of the images that a restart did not ask for because the provider had
	// refused one of them, or its request could not be sent.
	codeNotResubmitted = "not_resubmitted"
	codeRefusedBefore  = "refused_before_restart"
)

// ownImageCode is the code of an error this file made. A provider may answer with the same word as its own code, and
// such an error has the status of its answer.
func ownImageCode(pe *providers.Error) string {
	if pe.Status != 0 {
		return ""
	}

	return pe.Code
}

// imageTaskRow is one task of an image job, as it is saved: the task, and when it was submitted.
type imageTaskRow struct {
	ID      string    `json:"id"`
	Address string    `json:"address,omitempty"`
	At      time.Time `json:"at"`

	// since is when this run began to count the wait of the task, on the clock that never goes back, and left how
	// much of the wait was left then. Neither is saved.
	since time.Time
	left  time.Duration
}

func (t *imageTaskRow) task() providers.ImageTask {
	return providers.ImageTask{ID: t.ID, Address: t.Address}
}

// imageResume is what a run saves of its work at the provider, in the input of the job. Asked is how many
// submissions were begun, saved before each one. Each one ends as a task, saved in Tasks, or as one that certainly
// cost nothing, counted in Refused: what is left may have reached the provider and its answer was lost, so that
// image is never asked for again (SDD-016 section 6.7). A submission that is refused ends the submissions of the
// job, so Refused is never above one.
type imageResume struct {
	Asked   int            `json:"asked,omitempty"`
	Refused int            `json:"refused,omitempty"`
	Tasks   []imageTaskRow `json:"tasks,omitempty"`
}

// imageStateMembers are the members of imageResume.
var imageStateMembers = []string{"asked", "refused", "tasks"}

// owed is how many images the provider may have charged for, with no word from it, and lost how many of those have
// no task.
func (st *imageResume) owed() int { return st.Asked - st.Refused }
func (st *imageResume) lost() int { return st.owed() - len(st.Tasks) }

// imageTaskRun is what the run of an image job through tasks needs, whichever the kind of the job.
type imageTaskRun struct {
	run          *JobRun
	gen          providers.ImageTaskGenerator
	connectionID string
	// req is the request of the job: Count is the images wanted, and each submission asks for one.
	req   provider.ImageRequest
	price provider.Price
	st    *imageResume
	limit int64
	// locked says that the studio locked and that what is saved is what the run knows, so the job waits for the
	// sign-in with nothing lost.
	locked bool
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

func badImageState() *Error {
	return newError(command.CodeInternal, "the saved state of the job is not valid.")
}

// checkImageStored checks what a job saved of its tasks against the images it asked for. The input of a job is data
// that a person may have changed, so it is checked as an answer of a provider is.
func checkImageStored(st *imageResume, count int) error {
	ok := st.Refused >= 0 && st.Refused <= 1 && st.Asked >= 0 && st.Asked <= count && st.lost() >= 0

	seen := map[string]bool{}

	for i := range st.Tasks {
		t := &st.Tasks[i]
		ok = ok && validTask(t.task()) && !seen[t.ID] && (t.Address == "" || !seen[t.Address])
		seen[t.ID], seen[t.Address] = true, true
	}

	if !ok {
		return badImageState()
	}

	return nil
}

func validTask(t providers.ImageTask) bool {
	return provider.ValidTaskID(t.ID) && len(t.Address) <= maxStoredAddress
}

// echoesTask says whether a task repeats the key (T-55), also in an address that escapes it. An address that cannot
// be read to its end is taken as one that does.
func echoesTask(c connections.Credential, t providers.ImageTask) bool {
	if c.Echoes(t.ID) {
		return true
	}

	for address := t.Address; ; {
		plain, err := url.PathUnescape(address)
		if err != nil || c.Echoes(address) {
			return true
		}

		if plain == address {
			return false
		}

		address = plain
	}
}

// hasImageState says whether the input of a job has a member of imageResume, whatever its value, whether one of
// them is written in a way the product never writes it, and whether the input is an object at all. The names are
// compared as the decoder compares them, so that a member such as ASKED, which it would read in the place of the one
// that was saved, cannot hide it.
func hasImageState(input json.RawMessage) (has, odd, readable bool) {
	doc := map[string]json.RawMessage{}
	if json.Unmarshal(input, &doc) != nil {
		return false, false, false
	}

	for key := range doc {
		if isImageState(key) {
			has, odd = true, odd || !slices.Contains(imageStateMembers, key)
		}
	}

	return has, odd, true
}

func isImageState(key string) bool {
	for _, m := range imageStateMembers {
		if strings.EqualFold(key, m) {
			return true
		}
	}

	return false
}

// openImageTasks reads the input of an image job, which may have been changed by hand, and returns the run through
// tasks it stands for, or nil when the job is not one. The request that was approved is in another table, so it is
// what the input is held to: the connection, the kind of that connection and the cost. With an error, owed is what
// the job may owe: the estimate that was approved when a submission may have been made, since nothing that the input
// says of the cost is believed then.
func (s *svc) openImageTasks(ctx context.Context, run *JobRun) (j *imageTaskRun, owed *core.Money, err error) {
	// Read whatever became of the caller: a read that fails would hide what is owed.
	ctx = context.WithoutCancel(ctx)

	var in struct {
		ConnectionID string                 `json:"connection_id"`
		Provider     string                 `json:"provider"`
		Operation    string                 `json:"operation"`
		Image        *provider.ImageRequest `json:"image"`
		Price        provider.Price         `json:"price"`
		Estimate     core.Money             `json:"estimate"`
		imageResume
	}

	saved, odd, readable := hasImageState(run.Input)
	derr := json.Unmarshal(run.Input, &in)
	req, rerr := s.store.Approvals().RequestOfJob(ctx, run.ID)

	// The kind of the approved connection says which provider was approved, unless the connection was removed.
	kind, known, approvedTask := "", false, false
	if rerr == nil {
		kind, known, approvedTask = s.approvedProvider(ctx, req.ConnectionID)
	}

	gen, byTask := s.providers.ImageTasks(in.Provider)
	generate := run.Kind != JobImageEdit || in.Operation == provider.OperationGenerate

	// A provider that answers at once has no state to resume, and its jobs run as they did before.
	if !saved && (derr != nil || !byTask || !generate) &&
		(known && !approvedTask || readable && (!approvedTask || in.Provider == kind)) {
		return nil, nil, nil
	}

	if saved || !readable {
		owed = &in.Estimate
		if rerr == nil {
			owed = &req.Estimate
		}
	}

	if derr != nil || odd || !generate || in.Image == nil || rerr != nil || in.ConnectionID != req.ConnectionID ||
		known && in.Provider != kind || run.Kind == JobImageEdit && in.Image.Count != 1 {
		return nil, owed, badImageState()
	}

	if !byTask {
		return nil, owed, providerGone(in.Provider)
	}

	if ferr := provider.ValidateImage(*in.Image, gen.ImageLimits(in.Image.Model)); ferr != nil {
		return nil, owed, newError(command.CodeValidation, "%s", ferr.Message).withPath("args." + ferr.Path)
	}

	// A cost of nothing has no currency to compare.
	cost := moneyOf(provider.EstimateImage(*in.Image, in.Price))
	if cost != req.Estimate && (cost.Micros != 0 || req.Estimate.Micros != 0) {
		return nil, owed, badImageState()
	}

	if serr := checkImageStored(&in.imageResume, in.Image.Count); serr != nil {
		return nil, owed, serr
	}

	return &imageTaskRun{
		run: run, gen: gen, connectionID: in.ConnectionID, req: *in.Image, price: in.Price, st: &in.imageResume,
		limit: s.generationLimit(maxGeneratedImage),
	}, owed, nil
}

// approvedProvider is the kind of a connection, whether the connection is still there, and whether its provider
// makes an image as a task.
func (s *svc) approvedProvider(ctx context.Context, connectionID string) (kind string, known, byTask bool) {
	row, err := s.store.Connections().Get(ctx, connectionID)
	if err != nil {
		return "", false, false
	}

	_, byTask = s.providers.ImageTasks(row.Kind)

	return row.Kind, true, byTask
}

// withImageTasks runs an image job: do is given the run through tasks, or nil for a provider that answers at once.
func (s *svc) withImageTasks(
	ctx context.Context, run *JobRun, do func(*imageTaskRun) (JobOutcome, error),
) (out JobOutcome, err error) {
	j, owed, oerr := s.openImageTasks(ctx, run)

	switch {
	case oerr != nil:
		out, err = JobOutcome{Cost: owed}, oerr
	case j == nil:
		return do(nil)
	default:
		out, err = s.guardImageTasks(ctx, j, do)
	}

	// A job that will run again records nothing: the run that ends it finds the same tasks and records them once.
	if err != nil && imageRunsAgain(ctx, run) {
		return JobOutcome{}, ctx.Err()
	}

	// The state in the input says what every run asked for, and what is owed counts all of them. An input that was
	// refused says nothing.
	out.EarlierKnown = oerr == nil

	return out, err
}

// guardImageTasks calls do, and records what was asked for when it panics: the queue would fail the job and give
// its reservation back.
func (s *svc) guardImageTasks(
	ctx context.Context, j *imageTaskRun, do func(*imageTaskRun) (JobOutcome, error),
) (out JobOutcome, err error) {
	defer func() {
		if p := recover(); p != nil {
			s.log.LogAttrs(ctx, slog.LevelError, "image job panicked", slog.String("job", j.run.ID),
				slog.Any("panic", p), slog.String("stack", string(debug.Stack())))

			out, err = billedOutcome(&providers.ImageResult{Billed: j.st.owed()}, j.price), internalError()
		}
	}()

	return do(j)
}

// imageRunsAgain says whether the context of a run ended in a way that queues the job again: a shutdown does, and a
// cancel of a person and the deadline of the queue do not.
func imageRunsAgain(ctx context.Context, run *JobRun) bool {
	if !errors.Is(ctx.Err(), context.Canceled) {
		return false
	}

	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()

	return run.CancelRequested == nil || !run.CancelRequested(bg)
}

// runImageTasks is the run of an image job for a provider whose image is a task (SDD-016 section 6.7): it submits
// the images that were never asked for, one request each, saving the task before it waits, and then waits for each
// task. A task that is saved is never submitted again. The error is final: a shutdown is the error of the context, and
// the result says what the provider may have charged.
func (s *svc) runImageTasks(ctx context.Context, j *imageTaskRun) (providers.ImageResult, error) {
	st := j.st

	if len(st.Tasks) > 0 {
		if res, err := s.openSavedTasks(ctx, j); err != nil {
			return res, err
		}
	}

	var b taskBatch

	if lost := st.lost(); lost > 0 {
		b.fail(&providers.Error{Kind: providers.KindUnavailable, Code: codeNotResubmitted}, true, lost)
	}

	if st.Refused > 0 {
		b.fail(&providers.Error{Kind: providers.KindUnavailable, Code: codeRefusedBefore}, false, 0)
	} else if more := j.req.Count - st.Asked; more > 0 {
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

// openSavedTasks checks every task read back from the job with the credential and the adapter, before anything is
// sent, and starts the count of their waits. A connection that cannot be opened leaves every task owed.
func (s *svc) openSavedTasks(ctx context.Context, j *imageTaskRun) (providers.ImageResult, error) {
	bad, err := s.badSavedTask(ctx, j)

	switch {
	case bad:
		// What the provider may have charged is not known, so the estimate stands.
		return providers.ImageResult{Billed: j.req.Count}, badImageState()
	case ctx.Err() != nil || s.lockedRun(ctx, j, err):
		return s.imageInterrupted(ctx, j)
	case err != nil:
		return providers.ImageResult{Billed: j.st.owed()}, providerError(err)
	}

	now, since := s.now(), time.Now()

	for i := range j.st.Tasks {
		t := &j.st.Tasks[i]
		t.since, t.left = since, imageWaitLeft(t.At, now)
	}

	return providers.ImageResult{}, nil
}

// lockedRun says whether the studio locked and that is why a step of the run failed with err. What the run knows must
// be what is saved.
func (s *svc) lockedRun(ctx context.Context, j *imageTaskRun, err error) bool {
	j.locked = err != nil && s.studioLocked(ctx, j.run.ID)

	return j.locked
}

// badSavedTask says whether a saved task is not one the adapter would take or repeats the key. The error is the one
// of a connection that cannot be opened, with which nothing was checked.
func (s *svc) badSavedTask(ctx context.Context, j *imageTaskRun) (bad bool, err error) {
	err = s.conns.WithTimeout(ctx, j.connectionID, imageCallTimeout, func(c connections.Credential) error {
		for i := range j.st.Tasks {
			t := j.st.Tasks[i].task()
			bad = bad || echoesTask(c, t) || j.gen.CheckImageTask(c, t) != nil
		}

		return nil
	})

	return bad, err
}

// imageWaitLeft is how much of the wait of a task submitted at a time is left now. A time that is later than now is
// not believed (the clock went back, or the time was changed), and nothing is left then: a restart never extends
// the wait.
func imageWaitLeft(at, now time.Time) time.Duration {
	if at.After(now) {
		return 0
	}

	return max(providers.MaxImageWait-now.Sub(at), 0)
}

// timeLeft is how much of the wait of a task is left: the least of what the clock of the service says and what the
// clock that never goes back says, so a clock that is set back during the run does not extend it.
func (s *svc) timeLeft(t *imageTaskRow) time.Duration {
	return min(t.At.Add(providers.MaxImageWait).Sub(s.now()), t.left-time.Since(t.since))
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
// with the result and the error it ends with; otherwise the tasks are there to be waited for. A submission that
// failed ends the submissions, and the tasks already made are still waited for.
func (s *svc) submitImages(ctx context.Context, j *imageTaskRun, more int, b *taskBatch) (
	res providers.ImageResult, done bool, err error,
) {
	if lerr := s.checkFreeSpace(j.limit * int64(more)); lerr != nil {
		b.fail(lerr, false, more)

		return res, false, nil
	}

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

			if ctx.Err() == nil && s.lockedRun(ctx, j, serr) {
				res, err = s.imageInterrupted(ctx, j)

				return res, true, err
			}

			return s.abortImages(ctx, j, serr)
		}

		// The wait counts from the submission and not from its answer.
		at, since := s.now(), time.Now()
		task, called, serr := s.submitImage(ctx, j)

		if serr == nil {
			j.st.Tasks = append(j.st.Tasks, imageTaskRow{
				ID: task.ID, Address: task.Address, At: at, since: since, left: providers.MaxImageWait,
			})

			if serr = s.saveImageState(ctx, j); serr != nil {
				return s.abortImages(ctx, j, serr)
			}

			continue
		}

		_, lost := errors.AsType[*providers.SubmittedError](serr)

		if !lost {
			if ctx.Err() != nil && !called {
				// The shutdown came before the adapter was called at all: the next run asks for this image.
				j.st.Asked--
			} else {
				j.st.Refused++
			}

			// Without this save a restart would take the image for a lost one: it is recorded, and never asked for
			// again, so a save that fails is not a reason to stop.
			if verr := s.saveImageState(ctx, j); verr != nil {
				s.log.LogAttrs(ctx, slog.LevelWarn, "a refused image submission was not saved",
					slog.String("job", j.run.ID), slog.String("error", verr.Error()))
			}
		}

		if ctx.Err() != nil {
			res, err = s.imageInterrupted(ctx, j)

			return res, true, err
		}

		b.fail(serr, lost, 1)

		return res, false, nil
	}

	return res, false, nil
}

// submitImage is the one call that spends. called says whether the adapter was called, which a connection that
// cannot be opened prevents.
func (s *svc) submitImage(ctx context.Context, j *imageTaskRun) (
	task providers.ImageTask, called bool, err error,
) {
	one := j.req
	one.Count = 1

	err = s.conns.WithTimeout(ctx, j.connectionID, imageCallTimeout, func(c connections.Credential) error {
		called = true

		var serr error

		if task, serr = j.gen.SubmitImage(ctx, c, one); serr != nil {
			return serr
		}

		// The provider has the task and an answer that cannot be saved is of no use: it may have been charged. A
		// server that speaks the protocol may repeat the key it was sent (T-55), or the task it gave before.
		st := imageResume{Asked: j.st.Asked, Tasks: append(
			append([]imageTaskRow{}, j.st.Tasks...), imageTaskRow{ID: task.ID, Address: task.Address},
		)}

		if echoesTask(c, task) || checkImageStored(&st, j.req.Count) != nil {
			return &providers.SubmittedError{Err: &providers.Error{Kind: providers.KindUnreadable}}
		}

		return nil
	})

	return task, called, err
}

// abortImages ends a run that cannot save its work, with the error of the save: the provider has the tasks and the job
// cannot keep them, so it is asked to stop every one, and what it does not confirm is recorded as owed. A shutdown
// is not that: the tasks go on and the next run finds what was saved.
func (s *svc) abortImages(ctx context.Context, j *imageTaskRun, cause error) (providers.ImageResult, bool, error) {
	if imageRunsAgain(ctx, j.run) {
		return providers.ImageResult{}, true, ctx.Err()
	}

	return providers.ImageResult{Billed: s.cancelImageTasks(ctx, j)}, true, cause
}

// saveImageState saves what the run knows of its tasks in the input of the job, with a context that a shutdown does
// not end: the provider has the work already.
func (s *svc) saveImageState(ctx context.Context, j *imageTaskRun) error {
	doc := map[string]json.RawMessage{}
	if err := json.Unmarshal(j.run.Input, &doc); err != nil {
		return newError(command.CodeInternal, "the input of the job is not readable.")
	}

	// The members that are zero are left out below, so what was saved before goes first.
	maps.DeleteFunc(doc, func(key string, _ json.RawMessage) bool { return isImageState(key) })

	state, err := json.Marshal(j.st)
	if err != nil {
		return err
	}

	if err := json.Unmarshal(state, &doc); err != nil {
		return err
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
	failures := 0

	for {
		st, err := s.pollImageTask(ctx, j, t)

		if ctx.Err() != nil {
			return out, true
		}

		switch {
		case s.lockedRun(ctx, j, err):
			return out, true
		case err != nil:
			failures++

			if !pollMayPass(err) || failures >= imagePollFailures {
				return taskOutcome{err: err, owed: true}, false
			}
		case st.State == providers.ImageDone:
			return s.fetchImageTask(ctx, j, t.task())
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

		left := s.timeLeft(t)
		if left <= 0 {
			return taskOutcome{err: &providers.Error{Kind: providers.KindTimeout}, owed: true}, false
		}

		select {
		case <-ctx.Done():
			return out, true
		case <-time.After(min(imagePollWait(st.PollAfter, failures), left)):
		}
	}
}

// pollImageTask reads the state of a task, with a credential it does not repeat.
func (s *svc) pollImageTask(
	ctx context.Context, j *imageTaskRun, t *imageTaskRow,
) (st providers.ImageStatus, err error) {
	err = s.conns.WithTimeout(ctx, j.connectionID, imageCallTimeout, func(c connections.Credential) error {
		// The key of the connection may have changed since the task was checked.
		if echoesTask(c, t.task()) {
			return &providers.Error{Kind: providers.KindBadRequest}
		}

		var perr error

		st, perr = j.gen.PollImage(ctx, c, t.task())

		return perr
	})

	return st, err
}

// imagePollWait is the wait before the next poll: the one the adapter names, or two seconds, longer after a read
// that failed, and never more than a minute.
func imagePollWait(asked time.Duration, failures int) time.Duration {
	w := min(asked, imagePollCeiling)
	if w <= 0 {
		w = imagePollDefault
	}

	return min(w<<min(failures, 6), imagePollCeiling)
}

// fetchImageTask downloads the image of a done task. The provider finished it, so it billed it, whatever became of
// the download.
func (s *svc) fetchImageTask(
	ctx context.Context, j *imageTaskRun, task providers.ImageTask,
) (out taskOutcome, interrupted bool) {
	j.run.Report(ctx, 0.9, "fetching the image")

	var file providers.GeneratedFile

	err := s.conns.WithTimeout(ctx, j.connectionID, imageTimeout, func(c connections.Credential) error {
		if echoesTask(c, task) {
			return &providers.Error{Kind: providers.KindBadRequest}
		}

		var ferr error

		file, ferr = j.gen.FetchImage(ctx, c, task, j.limit)
		file = echoFree(c, []providers.GeneratedFile{file})[0]

		return ferr
	})
	if ctx.Err() != nil || s.lockedRun(ctx, j, err) {
		return out, true
	}

	if err != nil {
		return taskOutcome{err: err, owed: true}, false
	}

	return taskOutcome{file: file}, false
}

// imageInterrupted ends a run whose context ended. A shutdown is not a cancellation: the job is queued again and the
// tasks go on at the provider. A person's cancel and the deadline of the queue end the job: the provider is asked to
// stop every task, and what it does not confirm, with every image that may have been submitted and has no task, is
// owed (SDD-016 section 6.7). A run that the lock of the studio stopped waits for the sign-in with its tasks.
func (s *svc) imageInterrupted(ctx context.Context, j *imageTaskRun) (providers.ImageResult, error) {
	if j.locked {
		return providers.ImageResult{}, &waitSignInError{ran: j.st.Asked > 0}
	}

	if imageRunsAgain(ctx, j.run) {
		return providers.ImageResult{}, ctx.Err()
	}

	return providers.ImageResult{Billed: s.cancelImageTasks(ctx, j)}, ctx.Err()
}

// cancelImageTasks asks the provider to stop every saved task, each within a time limit of its own, and says how
// many images are owed: the tasks the provider did not say are free, and the images that may have been submitted and
// have no task. A task that is not confirmed is read once, since one that had failed cannot be stopped and the
// provider may say that it is free.
func (s *svc) cancelImageTasks(ctx context.Context, j *imageTaskRun) int {
	owed := j.st.lost()

	for i := range j.st.Tasks {
		t := &j.st.Tasks[i]

		if !s.cancelImageTask(ctx, j, t) && !s.imageTaskIsFree(ctx, j, t) {
			owed++
		}
	}

	return owed
}

func (s *svc) cancelImageTask(ctx context.Context, j *imageTaskRun, t *imageTaskRow) (confirmed bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), imageCallTimeout)
	defer cancel()

	err := s.conns.WithTimeout(ctx, j.connectionID, imageCallTimeout, func(c connections.Credential) error {
		if echoesTask(c, t.task()) {
			return &providers.Error{Kind: providers.KindBadRequest}
		}

		var cerr error

		confirmed, cerr = j.gen.CancelImage(ctx, c, t.task())

		return cerr
	})

	return err == nil && confirmed
}

// imageTaskIsFree reads a task once and says whether the provider says that it ended and is not charged.
func (s *svc) imageTaskIsFree(ctx context.Context, j *imageTaskRun, t *imageTaskRow) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), imageCallTimeout)
	defer cancel()

	st, err := s.pollImageTask(ctx, j, t)

	return err == nil && st.State == providers.ImageFailed && !st.Charged
}

// abandonImage is the cancel of an image job queued again after a shutdown with tasks, or a submission that may have
// reached the provider, in its input: the tasks go on at the provider, so it is asked to stop them, and the images it
// does not confirm are owed (SDD-016 section 6.7). It is the Abandon of image.generate and of image.edit. With a
// provider that answers at once nothing is saved, so what an earlier run did is not known.
func (s *svc) abandonImage(ctx context.Context, job *JobRow) (owed *core.Money, known bool) {
	ctx = context.WithoutCancel(ctx)

	j, owed, err := s.openImageTasks(ctx, &JobRun{ID: job.ID, Kind: job.Kind, Input: job.Input})

	switch {
	case err != nil:
		return owed, false
	case j == nil:
		return nil, false
	case j.st.Asked == 0:
		return nil, true
	}

	if bad, _ := s.badSavedTask(ctx, j); bad {
		return owed, true
	}

	return billedOutcome(&providers.ImageResult{Billed: s.cancelImageTasks(ctx, j)}, j.price).Cost, true
}
