package owner

import (
	"slices"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/web/app/jobs"
)

// The wait of a generation, which may last 30 minutes, never holds the worker of a short job: the queue of the
// generations is capped, and whatever the other queues take, the workers that are left are the ones of the short
// jobs, the same number as before the queue existed (SDD-005 section 14.9).
func TestTheWorkersLeaveTheSameRoomToShortJobsWhileGenerationsWait(t *testing.T) {
	t.Parallel()

	for _, lim := range []service.Limits{
		{MaxIngests: 1, MaxExports: 1}, {MaxIngests: 2, MaxExports: 1}, {MaxIngests: 4, MaxExports: 3},
	} {
		w := (&Owner{limits: lim}).workOptions()

		if !slices.Equal(w.Queues, jobs.Queues) || !slices.Contains(w.Queues, jobs.QueueGenerate) {
			t.Errorf("queues = %v, want %v", w.Queues, jobs.Queues)
		}

		if got := w.Limits[jobs.QueueGenerate]; got != jobs.MaxGenerations {
			t.Errorf("the generation queue is capped at %d, want %d", got, jobs.MaxGenerations)
		}

		capped := w.Limits[jobs.QueueIngest] + w.Limits[jobs.QueueExport] + w.Limits[jobs.QueueGenerate]
		if left := w.Concurrency - capped; left != 2 {
			t.Errorf("limits %+v: %d workers are left for the short jobs when every capped queue is full, want 2",
				lim, left)
		}
	}
}
