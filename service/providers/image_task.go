package providers

import (
	"context"
	"errors"
	"time"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
)

// The states of an image task of a provider (SDD-016 section 6.7).
const (
	ImagePending = "pending"
	ImageDone    = "done"
	ImageFailed  = "failed"
)

// MaxImageWait is how long a task is waited for, counted from its submission (SDD-016 section 6.7).
const MaxImageWait = 10 * time.Minute

// ImageTask is what is needed to find an image task again after a restart. It is saved in the input of a job, so
// it is data that a person may have changed: every member that takes one checks it again.
type ImageTask struct {
	// ID is the task id of the provider: it matches provider.ValidTaskID and is never an address.
	ID string
	// Address is the polling address the answer named, set only by an adapter whose documentation requires it
	// (Black Forest Labs, SDD-016 section 2.5 rule 2); empty for every other provider.
	Address string
}

// ImageStatus is what a provider says of an image task.
type ImageStatus struct {
	// State is ImagePending, ImageDone or ImageFailed.
	State string
	// PollAfter is how long to wait before the next poll; zero leaves it to the caller.
	PollAfter time.Duration
	// Err explains a failed task: a *Error, such as a refusal of the prompt.
	Err error
	// Charged says, of a failed task, that the provider may have charged for it (SDD-016 section 2.5 rule 6).
	Charged bool
}

// SubmittedError is the error of a submission that the provider accepted and whose answer cannot be used to find
// the task again: the task exists, it may be charged, and it is lost. The job records the price of the image.
type SubmittedError struct{ Err error }

func (e *SubmittedError) Error() string { return e.Err.Error() }
func (e *SubmittedError) Unwrap() error { return e.Err }

// FailedSubmission is the result of GenerateImages when its submission failed: one image is billed when the error says
// the provider may have the task (a SubmittedError), none when the request was refused or never sent.
func FailedSubmission(err error) ImageResult {
	if _, lost := errors.AsType[*SubmittedError](err); lost {
		return ImageResult{Billed: 1}
	}

	return ImageResult{}
}

// ImageTaskGenerator is a provider whose image is a task: it is started, read and fetched in separate calls, so
// a job can save the task before it waits and resume it after a restart (SDD-016 section 6.7). It keeps
// GenerateImages, the one-call form of the same four members, which a job does not use for it.
type ImageTaskGenerator interface {
	ImageGenerator
	// CheckImageTask checks a task read back from a job with no request, as every member that takes one does first:
	// a job checks all of its tasks with it before it sends anything.
	CheckImageTask(c connections.Credential, task ImageTask) error
	// SubmitImage starts the generation of one image and returns its task. It is the only call that spends, it is
	// never retried, and req.Count is 1.
	SubmitImage(ctx context.Context, c connections.Credential, req provider.ImageRequest) (ImageTask, error)
	// PollImage reads the state of a task. It costs nothing and may be repeated.
	PollImage(ctx context.Context, c connections.Credential, task ImageTask) (ImageStatus, error)
	// FetchImage reads the result of a done task and downloads the image through the gated client. The file is no
	// larger than maxBytes.
	FetchImage(ctx context.Context, c connections.Credential, task ImageTask, maxBytes int64) (GeneratedFile, error)
	// CancelImage asks the provider to stop a task and says whether it confirmed that nothing is charged.
	CancelImage(ctx context.Context, c connections.Credential, task ImageTask) (confirmed bool, err error)
}
