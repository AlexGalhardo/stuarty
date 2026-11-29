package wire

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
)

// Submission is JSON for the one call that spends, the submission of an image task (SDD-016 section 6.7), and it
// says what a failure of it may have cost: the request may have been charged when it may have reached the provider
// or when the provider accepted it, so those failures are a *providers.SubmittedError around the error that JSON
// would have returned, and a refusal, or a failure before anything was sent, is that error as it is. A 2xx answer
// that cannot be read, is too long or cannot be decoded, a connection that was cut, a timeout and a cancel are the
// first kind; a status of 4xx or 5xx (the provider answered and said no), a refusal of the gate and a request that
// could not be built are the second.
func Submission(ctx context.Context, c connections.Credential, call Call, out any) error {
	res, err := send(ctx, c, &call)
	if err != nil {
		if mayHaveReached(err) {
			return &providers.SubmittedError{Err: err}
		}

		return err
	}

	defer func() { _ = res.Body.Close() }()

	limit := call.MaxAnswer
	if limit <= 0 {
		limit = MaxAnswer
	}

	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return &providers.SubmittedError{Err: &providers.Error{Kind: providers.KindUnavailable, Status: res.StatusCode}}
	}

	if int64(len(raw)) > limit || json.Unmarshal(raw, out) != nil {
		return &providers.SubmittedError{Err: &providers.Error{Kind: providers.KindUnreadable, Status: res.StatusCode}}
	}

	return nil
}

// Spender is the call that makes the submission of an adapter: Submission for the one of an image task, which says
// what a failure may have cost, and JSON for the others, which stay as they were.
func Spender(image bool) func(context.Context, connections.Credential, Call, any) error {
	if image {
		return Submission
	}

	return JSON
}

// Unusable is the error of a 2xx answer to a submission that holds no usable task id: for an image task it is a task
// that may have been charged and is lost.
func Unusable(image bool) error {
	e := &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	if image {
		return &providers.SubmittedError{Err: e}
	}

	return e
}

// mayHaveReached says whether the error of a request that was not answered with a status leaves it possible that the
// provider has the request: a failure of the connection or a timeout (an error with no status), or the end of the
// context. The gate refuses before it dials, and an error that is not one of these happened before the send.
func mayHaveReached(err error) bool {
	if errors.Is(err, outbound.ErrNoConnection) || errors.Is(err, outbound.ErrDestination) ||
		errors.Is(err, outbound.ErrNotPublic) {
		return false
	}

	if pe, ok := providers.AsError(err); ok {
		return pe.Status == 0
	}

	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// JudgeImage is the verdict of the one-call form of an image task (GenerateImages) on the state of a task, for the
// loop of Every: pending goes on, done ends the wait, and a failed task ends it with its error. A task that failed
// and that the provider does not charge for lowers what owed says was billed.
func JudgeImage(st *providers.ImageStatus, owed *providers.ImageResult) (done bool, err error) {
	switch st.State {
	case providers.ImagePending:
		return false, nil
	case providers.ImageDone:
		return true, nil
	case providers.ImageFailed:
		if !st.Charged {
			owed.Billed = 0
		}

		if st.Err == nil {
			return false, &providers.Error{Kind: providers.KindUnavailable, Status: http.StatusOK}
		}

		return false, st.Err
	}

	return false, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
}
