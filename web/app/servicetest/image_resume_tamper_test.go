package servicetest

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/providers/recraft"
)

// The input of an image job is held to the request that was approved, which is in another table (SDD-007 T-283), and
// its saved state to what a run can have left (T-280). The environment is the one of image_resume_test.go.

// member reads one member of the input of a job, to change a part of it.
func (r *resumeEnv) member(id, name string) map[string]any {
	r.t.Helper()

	row, err := r.store.Jobs().Get(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}

	var doc map[string]json.RawMessage
	if err := json.Unmarshal(row.Input, &doc); err != nil {
		r.t.Fatal(err)
	}

	out := map[string]any{}
	if err := json.Unmarshal(doc[name], &out); err != nil {
		r.t.Fatal(err)
	}

	return out
}

// with is a copy of a member with one of its values changed.
func with(m map[string]any, key string, v any) map[string]any {
	out := maps.Clone(m)
	out[key] = v

	return out
}

// otherHost is a server nothing may reach, with a connection of its own to it.
func (r *resumeEnv) otherHost(kind string) (connection string, hits *atomic.Int32) {
	r.t.Helper()

	hits = &atomic.Int32{}

	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	r.t.Cleanup(srv.Close)

	c, err := r.svc.ConnectionCreate(r.as(ui), service.ConnectionCreateRequest{
		Kind: kind, Label: "other", Endpoint: srv.URL, Accepts: []string{"text"}, Secret: "other-" + r.spec.secret,
	})
	if err != nil {
		r.t.Fatal(err)
	}

	return c.ID, hits
}

// changedInputs are the members of an input that was changed by hand after its task was saved.
func (r *resumeEnv) changedInputs(id, otherConn string) map[string]map[string]any {
	image, price := r.member(id, "image"), r.member(id, "price")
	task := r.saved(id).Tasks[0]
	row := savedTask{ID: task.ID, Address: task.Address, At: r.clock.now()}

	return map[string]map[string]any{
		"another connection":         {"connection_id": otherConn},
		"no connection":              {"connection_id": ""},
		"a provider that is at once": {"provider": recraft.ID},
		"a provider nobody knows":    {"provider": "nobody"},
		"a lower price":              {"price": with(price, "unit_micros", 1), "estimate": map[string]any{}},
		"a price of nothing":         {"price": with(price, "unit_micros", 0), "estimate": map[string]any{}},
		"a price below nothing":      {"price": with(price, "unit_micros", -5), "estimate": map[string]any{}},
		"another currency":           {"price": with(price, "currency", "BRL")},
		"a price of no kind":         {"price": "free", "estimate": map[string]any{}},
		"no image":                   {"image": nil},
		"more images":                {"image": with(image, "count", 2)},
		"no images":                  {"image": with(image, "count", 0)},
		"fewer than no images":       {"image": with(image, "count", -1)},
		"a huge number of images":    {"image": with(image, "count", 1<<60)},
		"a size of no kind":          {"image": with(image, "size", "../x")},
		"fewer asked than tasks":     {"asked": 0},
		"fewer asked than nothing":   {"asked": -1 << 62},
		"more asked than images":     {"asked": 1 << 62},
		"an asked of no kind":        {"asked": "none"},
		"an asked out of range":      {"asked": json.Number("1e400")},
		"refused and a task":         {"refused": 1},
		"refused below nothing":      {"refused": -1},
		"refused out of range":       {"asked": 1, "tasks": nil, "refused": 1 << 62},
		"a time of no kind":          {"tasks": []map[string]any{{"id": task.ID, "at": "yesterday"}}},
		"tasks of no kind":           {"tasks": "none"},
		"the same task twice":        {"asked": 2, "tasks": []savedTask{row, row}},
		"an asked written as another": {
			"aſked": 0, "asked": 1, "tasKs": []savedTask{},
		},
	}
}

// TestSecurity_T283 changes each member of the saved input after the task was saved. The job is refused before any
// request, also when it is cancelled in the queue, and the estimate that was approved is recorded, whatever the price
// in the input is.
func TestSecurity_T283_AChangedInputIsRefusedAndRecordsTheApprovedEstimate(t *testing.T) {
	t.Parallel()

	for _, cancelled := range []bool{false, true} {
		t.Run(map[bool]string{false: "run", true: "cancel"}[cancelled], func(t *testing.T) {
			t.Parallel()

			eachResume(t, false, func(t *testing.T, r *resumeEnv) {
				t.Helper()

				other, hits := r.otherHost(recraft.ID)

				first := r.start(1)
				r.interrupt(first.JobID, "a poll", func() bool { return r.polls.Load() >= 1 })
				names := r.changedInputs(first.JobID, other)
				r.cancelJob(first.JobID)

				for name := range names {
					r.setState("pending")

					before, polls := r.spentToday(), r.polls.Load()

					r.submits.Store(0)

					job := r.start(1)
					r.interrupt(job.JobID, "a poll", func() bool { return r.polls.Load() > polls })
					r.tamper(job.JobID, r.changedInputs(job.JobID, other)[name])

					// A task that is read as it stands finishes at once, so a missing check delivers an image.
					r.setState("done")

					polls = r.polls.Load()
					cancels, files := r.cancels.Load(), r.files.Load()

					if cancelled {
						r.cancelJob(job.JobID)
					} else if done := r.run(job.JobID); done.State != service.JobFailed {
						t.Errorf("%s: job = %s, want failed", name, done.State)
					}

					asked := r.polls.Load() - polls + r.cancels.Load() - cancels + r.files.Load() - files
					if asked != 0 || r.submits.Load() != 1 || r.others.Load() != 0 || hits.Load() != 0 {
						t.Errorf(
							"%s: %d reads, cancels and files, %d submissions, %d to another path, %d to another host",
							name,
							asked,
							r.submits.Load(),
							r.others.Load(),
							hits.Load(),
						)
					}

					if got := r.spentToday() - before; got != resumePrice {
						t.Errorf("%s: recorded %d, want the approved estimate, %d", name, got, resumePrice)
					}
				}
			})
		})
	}
}

// A job that never asked for anything and was changed is refused with no request and costs nothing.
func TestSecurity_T283_AChangedInputThatNeverAskedIsRefusedAndFree(t *testing.T) {
	t.Parallel()

	eachResume(t, true, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		other, hits := r.otherHost(recraft.ID)

		for name, change := range map[string]func(id string) map[string]any{
			"another connection": func(string) map[string]any { return map[string]any{"connection_id": other} },
			"another provider":   func(string) map[string]any { return map[string]any{"provider": recraft.ID} },
			"more images": func(id string) map[string]any {
				return map[string]any{"image": with(r.member(id, "image"), "count", 3)}
			},
			"another price": func(id string) map[string]any {
				return map[string]any{"price": with(r.member(id, "price"), "unit_micros", 1)}
			},
		} {
			for kind, start := range map[string]func() *service.Job{
				"image.generate": func() *service.Job { return r.start(1) }, "image.edit": r.startEdit,
			} {
				job := start()
				r.tamper(job.JobID, change(job.JobID))

				if done := r.run(job.JobID); done.State != service.JobFailed {
					t.Errorf("%s, %s: job = %s, want failed", kind, name, done.State)
				}

				if r.submits.Load()+r.others.Load()+hits.Load() != 0 || r.spentToday() != 0 {
					t.Errorf("%s, %s: %d submissions, %d to another path, %d to another host, %d spent", kind, name,
						r.submits.Load(), r.others.Load(), hits.Load(), r.spentToday())
				}
			}
		}
	})
}

// One task of a batch that is not valid stops the job before anything is sent, so the images that were never asked
// for are not submitted and the good task is not read.
func TestSecurity_T280_OneChangedTaskOfABatchStopsTheJobBeforeAnyRequest(t *testing.T) {
	t.Parallel()

	eachResume(t, true, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.setState("done")

		job := r.start(3)
		good := savedTask{ID: taskNumber(1), At: r.clock.now()}
		bad := savedTask{ID: taskNumber(2), Address: r.srv.URL + "/admin", At: r.clock.now()}

		if r.spec.name == "bfl" {
			good.Address = r.srv.URL + "/v1/get_result?id=" + good.ID
		}

		if r.spec.name == "fal" {
			good.ID += ":fal-ai/flux"
		}

		r.tamper(job.JobID, map[string]any{"asked": 2, "tasks": []savedTask{good, bad}})

		done := r.run(job.JobID)
		if n := r.submits.Load() + r.polls.Load() + r.files.Load() + r.others.Load(); done.State != service.JobFailed ||
			n != 0 || r.spentToday() != 3*resumePrice {
			t.Errorf(
				"job = %s, %d requests, spent %d; want failed, none and the estimate",
				done.State,
				n,
				r.spentToday(),
			)
		}
	})
}

// A second answer with the task of the first is no task: it would be saved, read and delivered twice.
func TestImageResume_ATaskGivenTwiceIsNotSavedTwice(t *testing.T) {
	t.Parallel()

	eachResume(t, true, func(t *testing.T, r *resumeEnv) {
		t.Helper()

		r.setState("done")
		r.mu.Lock()
		r.submitOverride = r.spec.submitBody(taskNumber(1), r.srv.URL)
		r.mu.Unlock()

		job := r.start(2)

		done := r.run(job.JobID)
		if done.State != service.JobSucceeded || done.Result.Generated.Delivered != 1 || r.submits.Load() != 2 ||
			r.spentToday() != 2*resumePrice || len(r.saved(job.JobID).Tasks) != 1 {
			t.Errorf("job = %s, submissions %d, spent %d, saved %+v", done.State, r.submits.Load(), r.spentToday(),
				r.saved(job.JobID))
		}
	})
}

// An address that writes the key with its characters escaped, once or twice, repeats the key: it is neither saved nor
// read.
func TestSecurity_T281_AnAddressWithTheKeyEscapedIsRefused(t *testing.T) {
	t.Parallel()

	var once strings.Builder
	for _, b := range []byte(apiKey) {
		fmt.Fprintf(&once, "%%%02x", b)
	}

	for name, escaped := range map[string]string{
		"once": once.String(), "twice": strings.ReplaceAll(once.String(), "%", "%25"),
		"with an escape that cannot be read": once.String() + "&x=%zz",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := newResumeEnv(t, specNamed(t, "bfl"), false)
			address := r.srv.URL + "/v1/get_result?id=" + escaped

			r.setState("done")
			r.mu.Lock()
			r.submitOverride = `{"id":"` + taskNumber(1) + `","polling_url":"` + address + `"}`
			r.mu.Unlock()

			job := r.start(1)

			done := r.run(job.JobID)
			if done.State != service.JobFailed || r.polls.Load() != 0 || r.submits.Load() != 1 ||
				r.spentToday() != resumePrice || len(r.saved(job.JobID).Tasks) != 0 {
				t.Errorf("job = %s, polls %d, submissions %d, spent %d, saved %+v", done.State, r.polls.Load(),
					r.submits.Load(), r.spentToday(), r.saved(job.JobID))
			}

			r.submits.Store(0)

			read := r.start(1)
			r.tamper(read.JobID, map[string]any{
				"asked": 1, "tasks": []savedTask{{ID: taskNumber(1), Address: address, At: r.clock.now()}},
			})

			if done := r.run(read.JobID); done.State != service.JobFailed || r.polls.Load() != 0 ||
				r.submits.Load() != 0 {
				t.Errorf("read back: job = %s, polls %d, submissions %d", done.State, r.polls.Load(), r.submits.Load())
			}
		})
	}
}

func specNamed(t *testing.T, name string) resumeSpec {
	t.Helper()

	specs := resumeSpecs()
	for i := range specs {
		if specs[i].name == name {
			return specs[i]
		}
	}

	t.Fatalf("no provider %s", name)

	return resumeSpec{}
}
