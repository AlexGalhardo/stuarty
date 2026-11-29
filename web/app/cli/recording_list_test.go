package cli

import (
	"context"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
)

type recordingListService struct{ fakeService }

func (*recordingListService) RecordingList(
	context.Context, service.RecordingListRequest,
) (*service.RecordingListResult, error) {
	return &service.RecordingListResult{Text: "the text of the service"}, nil
}

// The CLI prints the text the service made (SDD-003 section 1.2 rule 3) and makes none of its own.
func TestRecordingListPrintsTheTextOfTheService(t *testing.T) {
	h := newHarness(t)
	h.res.svc = &recordingListService{}

	if code := h.run("recording:list"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}

	if got := h.stdout.String(); got != "the text of the service\n" {
		t.Errorf("output = %q", got)
	}
}
