package servicetest

import (
	"encoding/json"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/project"
	"github.com/AlexGalhardo/stuarty/service"
)

// Every answer about a recording says what its project is, so the page never guesses where a take goes (SDD-025
// section 21.7). The tests read the JSON, which is what HTTP, the CLI, MCP and the remote client carry.

// projectOf is the member "project" of a recording; nil when it is absent.
func projectOf(t *testing.T, rec any) map[string]any {
	t.Helper()

	b, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}

	var out struct {
		Project map[string]any `json:"project"`
	}

	if err = json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}

	return out.Project
}

func wantProject(t *testing.T, what string, rec any, name string, standalone bool) {
	t.Helper()

	got := projectOf(t, rec)
	if got == nil || got["standalone"] != standalone || (name != "" && got["name"] != name) {
		t.Errorf("%s: project = %v; want %q, standalone %v", what, got, name, standalone)
	}
}

func TestEveryAnswerAboutARecordingSaysWhatItsProjectIs(t *testing.T) {
	r := newRecEnv(t)
	target := r.newProject("Launch video")

	plan, err := r.svc.RecordingPrepare(personCtx(), prepareReq(target))
	if err != nil {
		t.Fatal(err)
	}

	wantProject(t, "prepare", plan, "Launch video", false)

	up, err := r.svc.RecordingUploadBegin(personCtx(), service.RecordingUploadBeginRequest{Container: "webm"})
	if err != nil {
		t.Fatal(err)
	}

	wantProject(t, "upload", up, "", true)

	up, err = r.svc.RecordingCancel(personCtx(), service.RecordingRef{ID: up.ID})
	if err != nil {
		t.Fatal(err)
	}

	wantProject(t, "discard", up, "", true)

	take := r.start(t, "")
	wantProject(t, "start", take, "", true)

	stopped, err := r.svc.RecordingStop(personCtx(), service.RecordingRef{ID: take.ID})
	if err != nil {
		t.Fatal(err)
	}

	wantProject(t, "stop", stopped, "", true)
	wantProject(t, "get", r.waitState(t, take.ID, "ready"), "", true)

	kept, err := r.svc.RecordingDismiss(personCtx(), service.RecordingRef{ID: take.ID})
	if err != nil {
		t.Fatal(err)
	}

	wantProject(t, "dismiss", kept, "", true)

	// the confirm answers the project the take went to
	added, err := r.svc.RecordingConfirm(
		personCtx(), service.RecordingConfirmRequest{ID: take.ID, ProjectID: target})
	if err != nil {
		t.Fatal(err)
	}

	wantProject(t, "confirm", added, "Launch video", false)

	// a real project in the trash is in no list of projects, and is still not a session
	if _, err = r.svc.ProjectTrash(personCtx(), service.ProjectTrashRequest{ProjectID: target}); err != nil {
		t.Fatal(err)
	}

	list, err := r.svc.RecordingList(personCtx(), service.RecordingListRequest{})
	if err != nil {
		t.Fatal(err)
	}

	for i := range list.Recordings {
		if list.Recordings[i].ProjectID == target {
			wantProject(t, "list", list.Recordings[i], "Launch video", false)
		}
	}
}

// The person confirms with the id of the project on the screen, which can be the one the take is already in.
func TestAConfirmThatNamesTheProjectOfTheTakeAddsItThere(t *testing.T) {
	r := newRecEnv(t)

	for what, id := range map[string]string{"project": r.newProject("p"), "session": r.emptySession(t)} {
		take := r.readyIn(t, id)

		got, err := r.svc.RecordingConfirm(
			personCtx(), service.RecordingConfirmRequest{ID: take, ProjectID: id})
		if err != nil || got.ProjectID != id || got.Review != "added" {
			t.Errorf("%s: confirm = %+v, %v", what, got, err)
		}

		wantProject(t, what, got, "", what == "session")
	}
}

// What the project is follows the stored mark and never its name: a promoted session is a project.
func TestAPromotedSessionIsNoLongerAStandaloneOne(t *testing.T) {
	r := newRecEnv(t)
	session := r.emptySession(t)
	take := r.readyIn(t, session)

	if _, err := r.svc.StandalonePromote(personCtx(), service.StandalonePromoteRequest{
		ProjectID: session, Name: project.DefaultStandaloneName,
		Description: "A short vertical video made for the tests: it has a script, some footage and captions.",
		Goal: service.ProjectGoal{
			Specific:   "Publish one short video that explains the idea",
			Measurable: "At least one hundred views in the first week",
			Achievable: "The footage and the script already exist",
			Relevant:   "It brings the first audience to the channel",
			TimeBound:  "Edit on Monday and publish on Tuesday",
			Due:        "2999-12-31",
		},
	}); err != nil {
		t.Fatal(err)
	}

	got, err := r.svc.RecordingGet(personCtx(), service.RecordingRef{ID: take})
	if err != nil {
		t.Fatal(err)
	}

	wantProject(t, "promoted", got, project.DefaultStandaloneName, false)
}

// The name of a project needs the read scope, as in every other operation. Stopping a capture needs media alone.
func TestTheNameOfTheProjectOfARecordingNeedsTheReadScope(t *testing.T) {
	r := newRecEnv(t)
	take := r.start(t, r.newProject("Launch video"))

	got, err := r.svc.RecordingStop(
		service.WithCaller(t.Context(), service.Caller{Actor: agent, Scopes: []string{service.ScopeMedia}}),
		service.RecordingRef{ID: take.ID},
	)
	if err != nil {
		t.Fatal(err)
	}

	p := projectOf(t, got)
	if _, named := p["name"]; named || p["standalone"] != false {
		t.Errorf("project = %v; want standalone false and no name", p)
	}
}
