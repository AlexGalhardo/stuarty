package service

import "testing"

func TestQueueKindFor(t *testing.T) {
	cases := map[string]string{
		JobIngest:     QueueKindIngest,
		JobTranscribe: QueueKindIngest,
		JobExport:     QueueKindExport,
		"frame":       QueueKindFrame,
		"unknown":     QueueKindFrame,
		// A job that waits at a provider has a queue of its own; every other kind that spends keeps the short one
		// (SDD-005 section 14.9).
		JobImageGenerate: QueueKindGenerate,
		JobImageEdit:     QueueKindGenerate,
		JobVideoGenerate: QueueKindGenerate,
		JobTextGenerate:  QueueKindFrame,
		JobTextDraft:     QueueKindFrame,
		JobVoiceGenerate: QueueKindFrame,
		JobPublishUpload: QueueKindFrame,
		JobExportBatch:   QueueKindExportBatch,
	}

	for kind, want := range cases {
		if got := queueKindFor(kind); got != want {
			t.Errorf("queueKindFor(%q) = %q, want %q", kind, got, want)
		}
	}
}
