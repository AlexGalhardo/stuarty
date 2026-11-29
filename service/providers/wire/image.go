package wire

import (
	"net/http"

	"github.com/AlexGalhardo/stuarty/service/providers"
)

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
