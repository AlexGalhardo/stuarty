package servicetest

import (
	"context"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
)

// A standalone session is never moved to the trash as a side effect of what happens to a recording: nothing records
// which recording made it, and it can be the one a person has open (SDD-025 section 21.6).

// emptySession is a session a person opened in the video editor, with one empty track.
func (r *recEnv) emptySession(t *testing.T) string {
	t.Helper()

	res, err := r.svc.StandaloneVideoCreate(personCtx(), service.StandaloneVideoCreateRequest{Name: "My edit"})
	if err != nil {
		t.Fatal(err)
	}

	return res.ProjectID
}

// readyIn records a ready take into the session.
func (r *recEnv) readyIn(t *testing.T, session string) string {
	t.Helper()

	rec := r.start(t, session)
	r.stopReady(t, rec.ID)

	return rec.ID
}

// sessionIsActive fails when the session is not one a person can open and edit.
func (r *recEnv) sessionIsActive(t *testing.T, session string) {
	t.Helper()

	got, err := r.svc.ProjectGet(personCtx(), service.ProjectGetRequest{ProjectID: session})
	if err != nil || got.State != "active" {
		t.Errorf("the session %s = %+v, %v; want it active", session, got, err)
	}
}

// leaveSession is every way a recording leaves a session without becoming part of it.
func leaveSession(r *recEnv, t *testing.T) map[string]func(session string) {
	t.Helper()

	cancel := func(ctx context.Context, id string) {
		if _, err := r.svc.RecordingCancel(ctx, service.RecordingRef{ID: id}); err != nil {
			t.Fatal(err)
		}
	}

	return map[string]func(string){
		"cancelled": func(session string) { cancel(personCtx(), r.start(t, session).ID) },
		"deleted":   func(session string) { cancel(personCtx(), r.readyIn(t, session)) },
		"plan removed": func(session string) {
			plan, err := r.svc.RecordingPrepare(personCtx(), prepareReq(session))
			if err != nil {
				t.Fatal(err)
			}

			cancel(personCtx(), plan.ID)
		},
		"upload discarded": func(session string) {
			up, err := r.svc.RecordingUploadBegin(personCtx(), service.RecordingUploadBeginRequest{
				ProjectID: session, Container: "webm",
			})
			if err != nil {
				t.Fatal(err)
			}

			cancel(personCtx(), up.ID)
		},
		"attached": func(session string) {
			if _, err := r.svc.RecordingConfirm(personCtx(), service.RecordingConfirmRequest{
				ID: r.readyIn(t, session), ProjectID: r.newProject("target"),
			}); err != nil {
				t.Fatal(err)
			}
		},
	}
}

func TestARecordingThatLeavesAnEmptySessionKeepsIt(t *testing.T) {
	for name := range leaveSession(nil, t) {
		t.Run(name, func(t *testing.T) {
			r := newRecEnv(t)
			session := r.emptySession(t)
			leaveSession(r, t)[name](session)
			r.sessionIsActive(t, session)
		})
	}
}

func TestARecordingThatLeavesASessionWithATextKeepsIt(t *testing.T) {
	for name := range leaveSession(nil, t) {
		t.Run(name, func(t *testing.T) {
			r := newRecEnv(t)
			session := r.emptySession(t)

			if _, err := r.svc.ProjectItemAdd(personCtx(), service.ProjectItemAddRequest{
				ProjectID: session, Kind: "text", Title: "Script", Text: "Hello.", TextKind: "script",
			}); err != nil {
				t.Fatal(err)
			}

			leaveSession(r, t)[name](session)
			r.sessionIsActive(t, session)
		})
	}
}

// Another take of the session still enters it, whatever happens to the first one.
func TestAnotherRecordingOfTheSessionIsStillConfirmed(t *testing.T) {
	for name := range leaveSession(nil, t) {
		for _, review := range []string{"pending", "dismissed"} {
			t.Run(name+" beside a "+review+" take", func(t *testing.T) {
				r := newRecEnv(t)
				session := r.emptySession(t)
				wanted := r.readyIn(t, session)

				if review == "dismissed" {
					if _, err := r.svc.RecordingDismiss(
						personCtx(), service.RecordingRef{ID: wanted},
					); err != nil {
						t.Fatal(err)
					}
				}

				leaveSession(r, t)[name](session)

				got, err := r.svc.RecordingConfirm(personCtx(), service.RecordingConfirmRequest{ID: wanted})
				if err != nil || got.Review != "added" || got.ProjectID != session {
					t.Errorf("the other take = %+v, %v; want it added to its session", got, err)
				}
			})
		}
	}
}

// A browser upload and a plan are recordings that are still to come: the session they go to stays.
func TestARecordingStillToComeKeepsItsSession(t *testing.T) {
	r := newRecEnv(t)

	uploading := r.emptySession(t)
	up, err := r.svc.RecordingUploadBegin(personCtx(), service.RecordingUploadBeginRequest{
		ProjectID: uploading, Container: "webm",
	})
	if err != nil {
		t.Fatal(err)
	}

	planned := r.emptySession(t)
	plan, err := r.svc.RecordingPrepare(personCtx(), prepareReq(planned))
	if err != nil {
		t.Fatal(err)
	}

	running := r.emptySession(t)
	old := r.readyIn(t, running)
	leaveSession(r, t)["deleted"](uploading)
	leaveSession(r, t)["deleted"](planned)

	live := r.start(t, running)
	if _, err = r.svc.RecordingCancel(personCtx(), service.RecordingRef{ID: old}); err != nil {
		t.Fatal(err)
	}

	r.sessionIsActive(t, uploading)
	r.sessionIsActive(t, planned)
	r.sessionIsActive(t, running)

	r.stopReady(t, live.ID)

	if _, err = r.svc.RecordingConfirm(
		personCtx(), service.RecordingConfirmRequest{ID: live.ID},
	); err != nil {
		t.Errorf("the take that was running cannot be added: %v", err)
	}

	for _, id := range []string{up.ID, plan.ID} {
		if _, err = r.svc.RecordingCancel(personCtx(), service.RecordingRef{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
}

// SDD-007 T-250: an agent may stop and discard a capture, which only reduces exposure (ADR-0051 item 3). That never
// takes the session of the person away, with the media scope alone or with edit besides.
func TestSecurity_T250_AnAgentThatCancelsACaptureNeverTrashesItsSession(t *testing.T) {
	for name, scopes := range map[string][]string{
		"media":          {service.ScopeRead, service.ScopeMedia},
		"media and edit": {service.ScopeRead, service.ScopeMedia, service.ScopeEdit},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRecEnv(t)
			byAgent := service.WithCaller(t.Context(), service.Caller{Actor: agent, Scopes: scopes})
			session := r.emptySession(t)
			made := r.start(t, "")

			if _, err := r.svc.RecordingCancel(byAgent, service.RecordingRef{ID: made.ID}); err != nil {
				t.Fatal(err)
			}

			r.waitState(t, made.ID, "cancelled")

			into := r.start(t, session)
			if _, err := r.svc.RecordingCancel(byAgent, service.RecordingRef{ID: into.ID}); err != nil {
				t.Fatal(err)
			}

			r.sessionIsActive(t, made.ProjectID)
			r.sessionIsActive(t, session)
		})
	}
}
