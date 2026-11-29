package servicetest

import (
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/testproject"
)

// The take of a standalone session goes to a project when the person chooses one (SDD-025 section 21.6).

// standaloneTake is a ready take of a session of its own, with every track and the pointer events.
func (r *recEnv) standaloneTake(t *testing.T) *service.Recording {
	t.Helper()

	r.cap.finish = allTracksFinish()
	rec := r.startAll(t, "")
	r.stopReady(t, rec.ID)

	return r.waitState(t, rec.ID, "ready")
}

// placeTake waits for the assets of the take and places it.
func (r *recEnv) placeTake(t *testing.T, id string) {
	t.Helper()

	var err error

	pollUntil(10*time.Second, func() bool {
		_, err = r.svc.RecordingPlace(personCtx(), service.RecordingPlaceRequest{ID: id})

		return err == nil || code(err) != "E_ASSET_NOT_READY"
	})

	if err != nil {
		t.Fatalf("RecordingPlace: %v", err)
	}
}

// screenClip is the clip of the screen of the take on a timeline.
func (r *recEnv) screenClip(t *testing.T, timelineID, assetID string) string {
	t.Helper()

	items := r.document2(t, timelineID).Items
	for id := range items {
		if items[id].Type == timeline.ItemClip && items[id].Asset == assetID {
			return id
		}
	}

	t.Fatalf("the screen is not on the timeline %s", timelineID)

	return ""
}

func (r *recEnv) sessions(t *testing.T) []service.ProjectSummary {
	t.Helper()

	res, err := r.svc.StandaloneVideoList(personCtx(), service.StandaloneVideoListRequest{})
	if err != nil {
		t.Fatal(err)
	}

	return res.Projects
}

func TestRecordingConfirmTakesAStandaloneTakeToAProject(t *testing.T) {
	r := newRecEnv(t)
	target := r.newProject("target")
	take := r.standaloneTake(t)

	if len(r.sessions(t)) != 1 {
		t.Fatal("the take has no session of its own")
	}

	added, err := r.svc.RecordingConfirm(
		personCtx(), service.RecordingConfirmRequest{ID: take.ID, ProjectID: target})
	if err != nil {
		t.Fatal(err)
	}

	if added.ProjectID != target || added.TimelineID != target || added.Review != "added" || added.AssetID == "" {
		t.Fatalf("added = %+v", added)
	}

	if left := r.sessions(t); len(left) != 0 {
		t.Errorf("the empty session stays in the list: %+v", left)
	}

	r.placeTake(t, take.ID)
	clip := r.screenClip(t, target, added.AssetID)
	// the pointer events went with the take
	r.mustEdit(agent, target, r.revision(t, target), op("recording.auto_zoom", `{"item_id":"`+clip+`"}`))
}

func TestRecordingConfirmTakesAnAddedTakeToAProjectAndKeepsTheSession(t *testing.T) {
	r := newRecEnv(t)
	take := r.standaloneTake(t)

	if _, err := r.svc.RecordingConfirm(personCtx(), service.RecordingConfirmRequest{ID: take.ID}); err != nil {
		t.Fatal(err)
	}

	r.placeTake(t, take.ID)

	// a project that holds only a text gets its first timeline from the take
	text, err := testproject.Create(personCtx(), r.svc, "Only words")
	if err != nil {
		t.Fatal(err)
	}

	moved, err := r.svc.RecordingConfirm(
		personCtx(), service.RecordingConfirmRequest{ID: take.ID, ProjectID: text.ProjectID})
	if err != nil {
		t.Fatal(err)
	}

	if moved.ProjectID != text.ProjectID || moved.TimelineID == "" || len(moved.Tracks) != len(take.Tracks) {
		t.Fatalf("moved = %+v", moved)
	}

	for _, track := range moved.Tracks {
		if track.AssetID == "" {
			t.Errorf("the track %s has no asset in the project", track.Kind)
		}
	}

	if left := r.sessions(t); len(left) != 1 || len(r.document2(t, take.ProjectID).Items) == 0 {
		t.Errorf("the edit of the session is gone: %+v", left)
	}

	r.placeTake(t, take.ID)
	clip := r.screenClip(t, moved.TimelineID, moved.AssetID)
	r.mustEdit(agent, moved.TimelineID, r.revision(t, moved.TimelineID),
		op("recording.auto_zoom", `{"item_id":"`+clip+`"}`))

	// the take is of a project now and stays there
	_, err = r.svc.RecordingConfirm(
		personCtx(), service.RecordingConfirmRequest{ID: take.ID, ProjectID: r.newProject("another")})
	if code(err) != "E_INVALID_STATE" {
		t.Errorf("a take left a project: %v", err)
	}
}

func TestRecordingGoesOnTheFirstTimelineOfAProjectWithSeveral(t *testing.T) {
	r := newRecEnv(t)
	project := r.newProject("several")

	item, err := r.svc.ProjectItemAdd(personCtx(), service.ProjectItemAddRequest{
		ProjectID: project, Kind: "timeline", Title: "Short", Preset: "9:16", Position: new(int),
	})
	if err != nil {
		t.Fatal(err)
	}

	r.cap.finish = allTracksFinish()
	rec := r.startAll(t, project)
	r.stopReady(t, rec.ID)

	added, err := r.svc.RecordingConfirm(personCtx(), service.RecordingConfirmRequest{ID: rec.ID})
	if err != nil {
		t.Fatal(err)
	}

	first := item.Item.TimelineID
	if added.TimelineID != first || first == project {
		t.Fatalf("timeline = %s, want the first one, %s", added.TimelineID, first)
	}

	r.placeTake(t, rec.ID)
	clip := r.screenClip(t, first, added.AssetID)
	r.mustEdit(agent, first, r.revision(t, first), op("recording.auto_zoom", `{"item_id":"`+clip+`"}`))
}

func TestDiscardingAStandaloneTakeTakesItsEmptySessionAway(t *testing.T) {
	r := newRecEnv(t)
	take := r.standaloneTake(t)

	if _, err := r.svc.RecordingCancel(personCtx(), service.RecordingRef{ID: take.ID}); err != nil {
		t.Fatal(err)
	}

	if left := r.sessions(t); len(left) != 0 {
		t.Errorf("the empty session stays in the list: %+v", left)
	}
}

// SDD-007 T-250: a take reaches another project only when a person sends it there, and only a project of theirs.
func TestSecurity_T250_OnlyAPersonSendsATakeToAProjectOfTheirs(t *testing.T) {
	r := newRecEnv(t)
	take := r.standaloneTake(t)
	owned := func(user string) service.Caller {
		return service.Caller{Actor: user, OwnerUserID: user, Browser: true, Scopes: service.AllScopes}
	}
	alice := service.WithCaller(t.Context(), owned("alice"))
	bob := service.WithCaller(t.Context(), owned("bob"))

	bobs, err := testproject.Create(bob, r.svc, "Private of Bob")
	if err != nil {
		t.Fatal(err)
	}

	before := len(r.document2(t, take.ProjectID).Assets)
	confirm := service.RecordingConfirmRequest{ID: take.ID, ProjectID: bobs.ProjectID}

	if _, aerr := r.svc.RecordingConfirm(r.as(agent), confirm); code(aerr) != "E_PRIVILEGED_SESSION" {
		t.Errorf("an agent sent a take to a project: %v", aerr)
	}

	// the take is not of Bob, so he cannot pull it into his project
	if _, berr := r.svc.RecordingConfirm(bob, confirm); code(berr) != "E_RECORDING_NOT_FOUND" {
		t.Errorf("another user took the take: %v", berr)
	}

	// Alice has a take of her own and cannot put it in the project of Bob, which answers as one that is not there
	r.cap.finish = nil

	hers, err := r.svc.RecordingStart(alice, service.RecordingStartRequest{
		Source: service.RecordingSource{Kind: "display", ID: "d1"}, FPS: 30,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err = r.svc.RecordingStop(alice, service.RecordingRef{ID: hers.ID}); err != nil {
		t.Fatal(err)
	}

	r.waitState(t, hers.ID, "ready")

	_, foreign := r.svc.RecordingConfirm(
		alice, service.RecordingConfirmRequest{ID: hers.ID, ProjectID: bobs.ProjectID})
	_, absent := r.svc.RecordingConfirm(
		alice, service.RecordingConfirmRequest{ID: hers.ID, ProjectID: "prj_0000000000"})

	if code(foreign) != "E_NOT_FOUND" || code(absent) != code(foreign) {
		t.Errorf("a project of another user: %v; one that does not exist: %v", foreign, absent)
	}

	// added to her session first, it still goes to a project of hers
	if _, err = r.svc.RecordingConfirm(alice, service.RecordingConfirmRequest{ID: hers.ID}); err != nil {
		t.Fatal(err)
	}

	own, err := testproject.Create(alice, r.svc, "Project of Alice")
	if err != nil {
		t.Fatal(err)
	}

	if moved, merr := r.svc.RecordingConfirm(
		alice, service.RecordingConfirmRequest{ID: hers.ID, ProjectID: own.ProjectID},
	); merr != nil || moved.ProjectID != own.ProjectID {
		t.Errorf("a take to a project of its owner: %+v, %v", moved, merr)
	}

	// a session is not a destination
	session, err := r.svc.StandaloneVideoCreate(personCtx(), service.StandaloneVideoCreateRequest{Name: "Session"})
	if err != nil {
		t.Fatal(err)
	}

	_, err = r.svc.RecordingConfirm(
		personCtx(), service.RecordingConfirmRequest{ID: take.ID, ProjectID: session.ProjectID})
	if code(err) != "E_INVALID_STATE" {
		t.Errorf("a take went to another session: %v", err)
	}

	if got, gerr := r.svc.RecordingGet(personCtx(), service.RecordingRef{ID: take.ID}); gerr != nil ||
		got.ProjectID != take.ProjectID || got.Review != "pending" ||
		len(r.document2(t, take.ProjectID).Assets) != before {
		t.Errorf("a refused call changed the take: %+v, %v", got, gerr)
	}
}
