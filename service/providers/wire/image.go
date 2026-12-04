package wire

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptrace"
	"sync/atomic"

	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
)

// Submission is JSON for the one call that spends, the submission of an image task (SDD-016 section 6.7), and it
// says what a failure of it may have cost: a failure after which the provider may have the request is a
// *providers.SubmittedError around the error that JSON would have returned, and one that certainly cost nothing is
// that error as it is. Only two kinds certainly cost nothing: a request that never had a connection to leave on (it
// could not be built, the gate refused it, the name, the dial or the TLS handshake failed, or the context ended
// first), and a 4xx, with which the provider refuses the request. Every other failure may have been charged: a
// connection that was cut, a timeout or a cancel after that, a redirect (never followed) or a 5xx, which do not say
// that nothing was started, and a 2xx answer that cannot be read, is too long or cannot be decoded.
func Submission(ctx context.Context, c connections.Credential, call Call, out any) error {
	var connected atomic.Bool

	// GotConn is called once the connection is ready, its TLS handshake included, and before a byte is written.
	res, err := send(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	}), c, &call)
	if err != nil {
		if pe, ok := providers.AsError(err); !connected.Load() || ok && pe.Status >= 400 && pe.Status <= 499 {
			return err
		}

		return &providers.SubmittedError{Err: err}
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
