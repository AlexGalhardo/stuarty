package servicetest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
)

// The threats of the resumable image (SDD-007 T-280 to T-282, SDD-016 section 6.7): the task of a job is read back
// from its input, which may have been changed by hand, so it is checked as an answer of a provider is.

// tamper replaces the input of a queued job with its own members and the ones given, as a hand that edits the
// database would.
func (r *resumeEnv) tamper(id string, members map[string]any) {
	r.t.Helper()

	row, err := r.store.Jobs().Get(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}

	doc := map[string]json.RawMessage{}
	if err := json.Unmarshal(row.Input, &doc); err != nil {
		r.t.Fatal(err)
	}

	for k, v := range members {
		raw, merr := json.Marshal(v)
		if merr != nil {
			r.t.Fatal(merr)
		}

		doc[k] = raw
	}

	raw, err := json.Marshal(doc)
	if err != nil {
		r.t.Fatal(err)
	}

	if _, err := r.store.DB().ExecContext(
		context.Background(), "UPDATE jobs SET input = ? WHERE id = ?", string(raw), id,
	); err != nil {
		r.t.Fatal(err)
	}
}

type savedTask struct {
	ID      string    `json:"id"`
	Address string    `json:"address,omitempty"`
	At      time.Time `json:"at"`
}

// A task read back from a job that was changed by hand reaches no other host, no other path and no other
// credential: nothing is asked of the provider or of the other host, the job fails, and what the provider may have
// charged is recorded.
func TestSecurity_T280_AChangedSavedTaskReachesNoOtherHostOrPath(t *testing.T) {
	t.Parallel()

	var evilHits atomic.Int32

	evil := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { evilHits.Add(1) }))
	t.Cleanup(evil.Close)

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		good := taskNumber(1)

		// A task that is read as it stands finishes at once, so a check that is missing shows as a delivered image.
		r.setState("done")

		for name, members := range map[string]map[string]any{
			"an id that is a path": {
				"asked": 1, "tasks": []savedTask{{ID: "../../admin", At: r.clock.now()}},
			},
			"an id with a slash": {"asked": 1, "tasks": []savedTask{{ID: "a/b/c", At: r.clock.now()}}},
			"an address on another host": {
				"asked": 1, "tasks": []savedTask{{ID: good, Address: evil.URL + "/v1/get_result?id=" + good, At: r.clock.now()}},
			},
			"an address on the same host, on another path": {
				"asked": 1, "tasks": []savedTask{{ID: good, Address: r.srv.URL + "/admin", At: r.clock.now()}},
			},
			"an address that has the key": {
				"asked": 1, "tasks": []savedTask{{ID: good, Address: r.srv.URL + "/v1/" + apiKey, At: r.clock.now()}},
			},
			"more tasks than images": {
				"asked": 2, "tasks": []savedTask{{ID: good, At: r.clock.now()}, {ID: taskNumber(2), At: r.clock.now()}},
			},
			"a count that is not the images asked": {"asked": 5},
		} {
			before := r.spentToday()

			job := r.start(1)
			r.tamper(job.JobID, members)

			done := r.run(job.JobID)
			if done.State != service.JobFailed || done.Error == nil {
				t.Errorf("%s: job = %+v, want it failed", name, done)
			}

			if n := r.submits.Load() + r.polls.Load() + r.cancels.Load() + r.files.Load() + r.others.Load(); n != 0 {
				t.Errorf("%s: %d requests were made to the provider for a task that is not one", name, n)
			}

			if n := evilHits.Load(); n != 0 {
				t.Errorf("%s: the other host was reached %d times", name, n)
			}

			if n := r.keyInAddress.Load(); n != 0 {
				t.Errorf("%s: the key was put in an address %d times", name, n)
			}

			if got := r.spentToday() - before; got != resumePrice {
				t.Errorf("%s: recorded %d, want %d: what may have been charged is not known", name, got, resumePrice)
			}
		}
	})
}

// No credential is stored in the input of a job, and a task that repeats the key is refused where it is saved and
// where it is read.
func TestSecurity_T281_TheKeyIsNeverStoredInTheInputOfAJob(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		// What a run saves holds no key.
		job := r.start(1)

		r.interrupt(job.JobID, "polls", func() bool { return r.polls.Load() >= 2 })

		row, err := r.store.Jobs().Get(context.Background(), job.JobID)
		if err != nil || strings.Contains(string(row.Input), apiKey) {
			t.Fatalf("the saved input holds the key or cannot be read: %v", err)
		}

		// A task that repeats the key is refused when it is read: the provider is asked nothing.
		id := apiKey
		if r.spec.name == "fal" {
			id += ":fal-ai/flux"
		}

		polls := r.polls.Load()

		r.setState("done")
		r.tamper(job.JobID, map[string]any{"asked": 1, "tasks": []savedTask{{ID: id, At: r.clock.now()}}})

		done := r.run(job.JobID)
		if done.State != service.JobFailed {
			t.Fatalf("job = %+v", done)
		}

		if n := r.polls.Load() - polls; n != 0 || r.keyInAddress.Load() != 0 {
			t.Errorf("the provider was asked %d times about a task that repeats the key (key in an address: %d)",
				n, r.keyInAddress.Load())
		}
	})
}

// A submission whose answer repeats the key is not saved as a task: the job is failed, the price is recorded because
// the provider may have the task, and nothing is asked again.
func TestSecurity_T281_AnAnswerThatRepeatsTheKeyIsNotSaved(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		// A task that is saved would finish at once, so a check that is missing shows as a delivered image.
		r.setState("done")

		r.mu.Lock()
		r.submitOverride = r.spec.submitBody(apiKey, r.srv.URL)
		r.mu.Unlock()

		job := r.start(1)

		done := r.run(job.JobID)
		if done.State != service.JobFailed || r.submits.Load() != 1 || r.spentToday() != resumePrice {
			t.Fatalf("job = %s, submissions %d, spent %d", done.State, r.submits.Load(), r.spentToday())
		}

		row, err := r.store.Jobs().Get(context.Background(), job.JobID)
		if err != nil || strings.Contains(string(row.Input), apiKey) || strings.Contains(string(row.Result), apiKey) ||
			strings.Contains(string(row.Error), apiKey) {
			t.Errorf(
				"the key reached the input, the result or the error of the job: %s %s (%v)",
				row.Input,
				row.Error,
				err,
			)
		}

		if s := r.saved(job.JobID); len(s.Tasks) != 0 {
			t.Errorf("a task that repeats the key was saved: %+v", s)
		}
	})
}

// A restart, or any number of them, never submits a second time: the job asks once and every run after it starts at
// the poll or, when the answer was lost, does not ask for the image again.
func TestSecurity_T282_ARestartNeverSubmitsTwice(t *testing.T) {
	t.Parallel()

	eachResume(t, false, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		job := r.start(1)

		var first string

		for round := range 3 {
			want := int32(2 * (round + 1))

			r.interrupt(job.JobID, "polls", func() bool { return r.polls.Load() >= want })

			s := r.saved(job.JobID)
			if len(s.Tasks) != 1 {
				t.Fatalf("round %d: the stored input = %+v", round, s)
			}

			if first == "" {
				first = s.Tasks[0].ID
			}

			if s.Tasks[0].ID != first || r.submits.Load() != 1 {
				t.Fatalf("round %d: task %q (first %q), submissions %d", round, s.Tasks[0].ID, first, r.submits.Load())
			}
		}

		r.setState("done")

		done := r.run(job.JobID)
		if done.State != service.JobSucceeded || r.submits.Load() != 1 || r.spentToday() != resumePrice {
			t.Fatalf("job = %s, submissions %d, spent %d", done.State, r.submits.Load(), r.spentToday())
		}
	})
}
