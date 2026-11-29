package servicetest

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/testproject"
)

// A confirm imports the files of a take before it writes its row, so what else happens to the take meanwhile must
// not be decided between the two (SDD-025 section 21.6).

// gatedEnv is a recording environment whose imports ask the gate for the free space of the disk.
type gatedEnv struct {
	*recEnv
	gate atomic.Pointer[func() uint64]
}

func newGatedEnv(t *testing.T) *gatedEnv {
	t.Helper()

	g := &gatedEnv{recEnv: &recEnv{cap: &fakeCapture{}}}
	g.mediaEnv = newMediaEnv(t, mediaCfg{with: func(_ *env, o *service.Options) {
		o.Capture = g.cap
		o.Limits.MinFreeBytes = 1 << 20
		o.Media.FreeBytes = func(string) (uint64, error) {
			if gate := g.gate.Load(); gate != nil {
				return (*gate)(), nil
			}

			return 1 << 40, nil
		}
	}})

	return g
}

// holdImport makes the next import wait until release is called, and closes entered when it waits.
func (g *gatedEnv) holdImport() (entered <-chan struct{}, release func()) {
	in, out := make(chan struct{}), make(chan struct{})

	var first, once sync.Once

	gate := func() uint64 {
		first.Do(func() {
			close(in)
			<-out
		})

		return 1 << 40
	}
	g.gate.Store(&gate)

	return in, func() { once.Do(func() { close(out) }) }
}

func (g *gatedEnv) library(t *testing.T, project string) int {
	t.Helper()

	got, err := g.svc.MediaList(personCtx(), service.MediaListRequest{ProjectID: project})
	if err != nil {
		t.Fatal(err)
	}

	return len(got.Assets)
}

func TestADecisionWaitsForTheConfirmOfTheSameRecording(t *testing.T) {
	for name, decide := range map[string]func(*gatedEnv, string, string) error{
		"confirm to another project": func(g *gatedEnv, id, other string) error {
			_, err := g.svc.RecordingConfirm(personCtx(), service.RecordingConfirmRequest{ID: id, ProjectID: other})

			return err
		},
		"dismiss": func(g *gatedEnv, id, _ string) error {
			_, err := g.svc.RecordingDismiss(personCtx(), service.RecordingRef{ID: id})

			return err
		},
		"delete": func(g *gatedEnv, id, _ string) error {
			_, err := g.svc.RecordingCancel(personCtx(), service.RecordingRef{ID: id})

			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := newGatedEnv(t)
			first, other := g.newProject("first"), g.newProject("other")
			take := g.standaloneTake(t)

			entered, release := g.holdImport()
			t.Cleanup(release)

			confirmed := make(chan error, 1)

			go func() {
				_, err := g.svc.RecordingConfirm(
					personCtx(), service.RecordingConfirmRequest{ID: take.ID, ProjectID: first})
				confirmed <- err
			}()

			<-entered

			decided := make(chan error, 1)

			go func() { decided <- decide(g, take.ID, other) }()

			// The second decision must wait for the first one: give it the time to go ahead if it does not.
			select {
			case err := <-decided:
				t.Errorf("the decision did not wait for the confirm: %v", err)

				decided <- err
			case <-time.After(500 * time.Millisecond):
			}

			release()

			if err := <-confirmed; err != nil {
				t.Errorf("the confirm that came first: %v", err)
			}

			if err := <-decided; code(err) != "E_INVALID_STATE" {
				t.Errorf("the decision that came second: %v, want E_INVALID_STATE", err)
			}

			got, err := g.svc.RecordingGet(personCtx(), service.RecordingRef{ID: take.ID})
			if err != nil || got.ProjectID != first || got.Review != "added" {
				t.Errorf("the take = %+v, %v; want it added to the first project", got, err)
			}

			if a, b := g.library(t, first), g.library(t, other); a != len(take.Tracks) || b != 0 {
				t.Errorf("the first project has %d files and the other %d, want %d and 0", a, b, len(take.Tracks))
			}
		})
	}
}

// An import that stops half way leaves the take as it was, and the same request finishes it: the timeline that was
// made and the files that went in are used again.
func TestAConfirmThatStoppedHalfWayIsRepeatedSafely(t *testing.T) {
	g := newGatedEnv(t)

	text, err := testproject.Create(personCtx(), g.svc, "Only words")
	if err != nil {
		t.Fatal(err)
	}

	take := g.standaloneTake(t)
	req := service.RecordingConfirmRequest{ID: take.ID, ProjectID: text.ProjectID}

	var asked atomic.Int64

	full := func() uint64 {
		if asked.Add(1) == 1 {
			return 1 << 40
		}

		return 0
	}
	g.gate.Store(&full)

	if _, err = g.svc.RecordingConfirm(personCtx(), req); code(err) != "E_LIMIT_EXCEEDED" {
		t.Fatalf("a disk that filled up: %v", err)
	}

	got, err := g.svc.RecordingGet(personCtx(), service.RecordingRef{ID: take.ID})
	if err != nil || got.Review != "pending" || got.ProjectID != take.ProjectID {
		t.Fatalf("the refused confirm changed the take: %+v, %v", got, err)
	}

	g.gate.Store(nil)

	added, err := g.svc.RecordingConfirm(personCtx(), req)
	if err != nil || added.ProjectID != text.ProjectID {
		t.Fatalf("the same request again: %+v, %v", added, err)
	}

	if n := g.library(t, added.TimelineID); n != len(take.Tracks) {
		t.Errorf("the project has %d files, want %d", n, len(take.Tracks))
	}

	if n := g.timelines(t, text.ProjectID); n != 1 {
		t.Errorf("the project has %d timelines, want 1", n)
	}

	g.placeTake(t, take.ID)
}

func (r *recEnv) timelines(t *testing.T, project string) int {
	t.Helper()

	got, err := r.svc.ProjectGet(personCtx(), service.ProjectGetRequest{ProjectID: project})
	if err != nil {
		t.Fatal(err)
	}

	n := 0

	for i := range got.Items {
		if got.Items[i].Kind == "timeline" {
			n++
		}
	}

	return n
}

// Two takes for a project with no timeline make one, not one each: the second would be added to a timeline that is
// not the first, and could never be placed.
func TestTwoTakesForAProjectWithNoTimelineMakeOne(t *testing.T) {
	r := newRecEnv(t)

	for range 6 {
		text, err := testproject.Create(personCtx(), r.svc, "Only words")
		if err != nil {
			t.Fatal(err)
		}

		takes := []string{r.readyIn(t, ""), r.readyIn(t, "")}
		begin, errs := make(chan struct{}), make(chan error, len(takes))

		for _, id := range takes {
			go func() {
				<-begin

				_, cerr := r.svc.RecordingConfirm(
					personCtx(), service.RecordingConfirmRequest{ID: id, ProjectID: text.ProjectID})
				errs <- cerr
			}()
		}

		close(begin)

		for range takes {
			if cerr := <-errs; cerr != nil {
				t.Fatal(cerr)
			}
		}

		if n := r.timelines(t, text.ProjectID); n != 1 {
			t.Fatalf("the project has %d timelines, want 1", n)
		}
	}
}

// The timeline of an added take is the one that holds it, also after the person puts another timeline first.
func TestAnAddedTakeStaysInItsTimelineWhenAnotherComesFirst(t *testing.T) {
	r := newRecEnv(t)
	project := r.newProject("p")
	id := r.readyIn(t, project)

	added, err := r.svc.RecordingConfirm(personCtx(), service.RecordingConfirmRequest{ID: id})
	if err != nil || added.TimelineID != project {
		t.Fatalf("added = %+v, %v", added, err)
	}

	if _, err = r.svc.ProjectItemAdd(personCtx(), service.ProjectItemAddRequest{
		ProjectID: project, Kind: "timeline", Title: "Short", Preset: "9:16", Position: new(int),
	}); err != nil {
		t.Fatal(err)
	}

	got, err := r.svc.RecordingGet(personCtx(), service.RecordingRef{ID: id})
	if err != nil || got.TimelineID != project {
		t.Errorf("the take is in %s, want %s, %v", got.TimelineID, project, err)
	}

	r.placeTake(t, id)

	doc, err := r.svc.ProjectGet(personCtx(), service.ProjectGetRequest{
		ProjectID: project, TimelineID: project, Detail: "document",
	})
	if err != nil || len(doc.Document.Items) != 1 {
		t.Errorf("the timeline of the take: %+v, %v; want its clip", doc, err)
	}
}

// SDD-007 T-250: the confirm itself refuses a project that is not the caller's, before the import, the timeline or
// the rule of the sessions is reached. The take of Alice is in her own session and the project of Bob has no
// timeline, so nothing later may be what answers, and nothing of Bob's changes.
func TestSecurity_T250_TheProjectOfAnotherUserIsRefusedFirst(t *testing.T) {
	r := newRecEnv(t)
	as := func(user string) service.Caller {
		return service.Caller{Actor: user, OwnerUserID: user, Browser: true, Scopes: service.AllScopes}
	}
	alice := service.WithCaller(t.Context(), as("alice"))
	bob := service.WithCaller(t.Context(), as("bob"))

	take, err := r.svc.RecordingStart(alice, service.RecordingStartRequest{
		Source: service.RecordingSource{Kind: "display", ID: "d1"}, FPS: 30,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err = r.svc.RecordingStop(alice, service.RecordingRef{ID: take.ID}); err != nil {
		t.Fatal(err)
	}

	r.waitState(t, take.ID, "ready")

	production, err := testproject.Create(bob, r.svc, "Private of Bob")
	if err != nil {
		t.Fatal(err)
	}

	session, err := r.svc.StandaloneVideoCreate(bob, service.StandaloneVideoCreateRequest{Name: "Session of Bob"})
	if err != nil {
		t.Fatal(err)
	}

	// The session of Bob shows the check on its own: without it, the rule of the sessions answers E_INVALID_STATE,
	// which says that the id exists.
	for name, id := range map[string]string{
		"a project": production.ProjectID, "a session": session.ProjectID, "nothing": "prj_0000000000",
	} {
		if _, cerr := r.svc.RecordingConfirm(
			alice, service.RecordingConfirmRequest{ID: take.ID, ProjectID: id},
		); code(cerr) != "E_NOT_FOUND" {
			t.Errorf("%s of another user: %v, want E_NOT_FOUND", name, cerr)
		}
	}

	got, err := r.svc.ProjectGet(bob, service.ProjectGetRequest{ProjectID: production.ProjectID})
	if err != nil || len(got.Items) != 0 {
		t.Errorf("the project of Bob = %+v, %v; want it unchanged", got, err)
	}
}
