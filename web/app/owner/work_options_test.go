package owner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/workspace"
	"github.com/AlexGalhardo/stuarty/web/app/jobs"
	"github.com/AlexGalhardo/stuarty/web/app/store"

	"github.com/AlexGalhardo/vukem/queue"
)

// The jobs that wait at a provider have workers of their own: the workers of the other queues are the ones they had
// before the queue existed, and every queue has workers in exactly one set (SDD-005 section 14.9).
func TestTheGenerationsHaveWorkersOfTheirOwn(t *testing.T) {
	t.Parallel()

	for _, lim := range []service.Limits{
		{MaxIngests: 1, MaxExports: 1}, {MaxIngests: 2, MaxExports: 1}, {MaxIngests: 4, MaxExports: 3},
	} {
		sets := (&Owner{limits: lim}).workOptions()
		if len(sets) != 2 {
			t.Fatalf("%d sets of workers, want 2", len(sets))
		}

		var queues []string

		for _, set := range sets {
			queues = append(queues, set.Queues...)

			if set.StopTimeout != ShutdownTimeout {
				t.Errorf("the workers of %v stop after %v, want %v", set.Queues, set.StopTimeout, ShutdownTimeout)
			}
		}

		if !slices.Equal(queues, jobs.Queues) {
			t.Errorf("queues = %v, want each of %v once", queues, jobs.Queues)
		}

		short, long := sets[0], sets[1]

		if short.Concurrency != lim.MaxIngests+lim.MaxExports+2 ||
			short.Limits[jobs.QueueIngest] != lim.MaxIngests || short.Limits[jobs.QueueExport] != lim.MaxExports {
			t.Errorf("limits %+v: the workers of the short jobs changed: %+v", lim, short)
		}

		if !slices.Equal(long.Queues, []string{jobs.QueueGenerate}) || long.Concurrency != jobs.MaxGenerations {
			t.Errorf("the workers of the generations are %+v, want %d on their queue", long, jobs.MaxGenerations)
		}
	}
}

// held is a runner that keeps every job until the test lets them go, and says which ones began.
type held struct {
	service.JobRunner
	release chan struct{}
	// changed holds a value when a job began since it was last read.
	changed chan struct{}

	mu    sync.Mutex
	began map[string]bool
}

func (h *held) RunJob(ctx context.Context, id string) error {
	h.mu.Lock()
	h.began[id] = true
	h.mu.Unlock()

	select {
	case h.changed <- struct{}{}:
	default:
	}

	select {
	case <-h.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *held) running(prefix string) int {
	h.mu.Lock()
	defer h.mu.Unlock()

	n := 0

	for id := range h.began {
		if strings.HasPrefix(id, prefix) {
			n++
		}
	}

	return n
}

// More jobs than all the workers on one side never keep the other side from running, whichever side came first, with
// the smallest limits there are; and the cap of the generations holds.
func TestTheWorkersOfOneQueueNeverStarveTheOther(t *testing.T) {
	t.Parallel()

	const many = 20

	for first, second := range map[string]string{
		service.QueueKindFrame: service.QueueKindGenerate, service.QueueKindGenerate: service.QueueKindFrame,
	} {
		t.Run(first+" first", func(t *testing.T) {
			t.Parallel()

			st, err := store.Open(context.Background(), workspace.Dir(t.TempDir()), store.Options{})
			if err != nil {
				t.Fatal(err)
			}

			defer func() { _ = st.Close() }()

			driver, err := queue.NewDatabase(st.DB(), store.QueueOptions)
			if err != nil {
				t.Fatal(err)
			}

			h := &held{release: make(chan struct{}), changed: make(chan struct{}, 1), began: map[string]bool{}}

			q, err := jobs.NewQueue(driver, h)
			if err != nil {
				t.Fatal(err)
			}

			send := func(kind, name string, n int) {
				for i := range n {
					payload := jobs.Payload{JobID: fmt.Sprintf("%s_%d", name, i)}
					if err := q.DispatchKind(context.Background(), kind, payload); err != nil {
						t.Fatal(err)
					}
				}
			}

			until := func(what string, cond func() bool) {
				t.Helper()

				limit := time.After(30 * time.Second)

				for !cond() {
					select {
					case <-h.changed:
					case <-limit:
						t.Fatalf("%s never happened: %d and %d jobs began",
							what, h.running("first"), h.running("second"))
					}
				}
			}

			ctx, stop := context.WithCancel(context.Background())
			ended := make(chan error, 1)
			o := &Owner{limits: service.Limits{MaxIngests: 1, MaxExports: 1}}

			send(first, "first", many)

			go func() { ended <- work(ctx, q, o.workOptions()) }()

			defer func() {
				close(h.release)
				stop()

				if err := <-ended; err != nil {
					t.Error(err)
				}
			}()

			workers := map[string]int{service.QueueKindFrame: 4, service.QueueKindGenerate: jobs.MaxGenerations}

			until("every worker of the first queue being busy", func() bool {
				return h.running("first") == workers[first]
			})
			send(second, "second", 1)
			until("the job of the other queue", func() bool { return h.running("second") == 1 })

			if n := h.running("first"); n != workers[first] {
				t.Errorf("%d jobs of the first queue run, want %d", n, workers[first])
			}
		})
	}
}

// A set of workers that cannot start stops the other, and its error is returned.
func TestWorkStopsEverySetWhenOneFails(t *testing.T) {
	t.Parallel()

	q, err := jobs.NewQueue(queue.Sync{}, &held{})
	if err != nil {
		t.Fatal(err)
	}

	err = work(context.Background(), q, []queue.WorkOptions{
		{Sleep: time.Millisecond}, {Limits: map[string]int{jobs.QueueExport: 0}},
	})
	if !errors.Is(err, queue.ErrInvalidLimit) {
		t.Errorf("work = %v, want the error of the limit", err)
	}
}
