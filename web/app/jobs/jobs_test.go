package jobs

import (
	"slices"
	"testing"
	"time"
)

// The limits of the queue are numbers that the specification promises (SDD-005 section 14.9), so they are pinned.

// A generation waits at its provider for up to 30 minutes (a clip) and downloads for up to 10, with a minute to
// submit and a minute for the ingest of the file: its limit is more than all of it, and the limit of a short job is
// the one it had.
func TestTheLimitOfAGenerationCoversItsWaitAndTheOthersAreUnchanged(t *testing.T) {
	t.Parallel()

	const needed = 30*time.Minute + 10*time.Minute + time.Minute + time.Minute

	if GenerateTimeout <= needed {
		t.Errorf("GenerateTimeout = %v, want more than %v", GenerateTimeout, needed)
	}

	if FrameTimeout != 2*time.Minute || IngestTimeout != 4*time.Hour+10*time.Minute ||
		ExportTimeout != 2*time.Hour+10*time.Minute || BatchTimeout != 24*time.Hour {
		t.Errorf("a limit of another kind changed: frame %v, ingest %v, export %v, batch %v",
			FrameTimeout, IngestTimeout, ExportTimeout, BatchTimeout)
	}
}

// The wait of a generation has a queue of its own, after the three of before, and the queue has a cap.
func TestTheGenerationQueueIsLastAndCapped(t *testing.T) {
	t.Parallel()

	if !slices.Equal(Queues, []string{QueueIngest, QueueExport, QueueDefault, QueueGenerate}) {
		t.Errorf("Queues = %v", Queues)
	}

	if MaxGenerations < 1 {
		t.Errorf("MaxGenerations = %d, want at least one", MaxGenerations)
	}
}
