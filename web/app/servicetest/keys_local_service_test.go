package servicetest

import (
	"context"
	"slices"
	"testing"

	core "github.com/AlexGalhardo/stuarty/core/approval"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/approval"
	"github.com/AlexGalhardo/stuarty/web/app/auth"
)

// keysEnv is a service with the key store of local mode, as the owner wires it.
func keysEnv(t *testing.T) *env {
	t.Helper()

	return newEnvWith(t, func(e *env, o *service.Options) {
		o.Keys = auth.NewLocalKeys(e.store.DB(), e.clock.now, nil).Store()
	})
}

// The Service makes no key with a scope that no key of local mode may hold, and the answer is a validation error
// that names the scope and not the value of anything (SDD-007 section 3.11 item 5).
func TestSecurity_T301_TheServiceMakesNoKeyWithAdminOrPostsRead(t *testing.T) {
	t.Parallel()

	e := keysEnv(t)

	for _, scopes := range [][]string{{"admin"}, {"posts:read"}, {"read", "admin"}, {"read", "posts:read"}, {"*"}, {"root"}} {
		_, err := e.svc.KeyCreate(e.asPerson(), service.KeyCreateRequest{Name: "k", Scopes: scopes})
		if errCode(err) != "E_VALIDATION" {
			t.Errorf("a key with %v: %v", scopes, err)
		}
	}

	list, err := e.svc.KeyList(e.asPerson(), service.KeyListRequest{})
	if err != nil || len(list.Keys) != 0 {
		t.Errorf("keys after the refusals = %v, %v", list, err)
	}

	// A key limited to a project that the person cannot see is refused, as another project and as nothing alike.
	for _, id := range []string{"prj_zzzzzzzzzz", "tml_zzzzzzzzzz", "not an id"} {
		if _, err := e.svc.KeyCreate(e.asPerson(), service.KeyCreateRequest{
			Name: "k", Scopes: []string{"read"}, ProjectID: id,
		}); errCode(err) != "E_NOT_FOUND" {
			t.Errorf("a key limited to %q: %v", id, err)
		}
	}

	// The name is bounded, and a lifetime too: 1 to 365 days, 90 by default, and 30 is no cap for a key that has no admin.
	for name, req := range map[string]service.KeyCreateRequest{
		"no name":      {Scopes: []string{"read"}},
		"a long name":  {Name: string(make([]rune, 61)), Scopes: []string{"read"}},
		"366 days":     {Name: "k", Scopes: []string{"read"}, ExpiresInDays: 366},
		"minus a day":  {Name: "k", Scopes: []string{"read"}, ExpiresInDays: -1},
		"no scope":     {Name: "k"},
		"unknown":      {Name: "k", Scopes: []string{"read", "write"}},
		"no expiry is": {Name: "k", Scopes: []string{"read"}, ExpiresInDays: 400},
	} {
		if _, err := e.svc.KeyCreate(e.asPerson(), req); errCode(err) != "E_VALIDATION" {
			t.Errorf("%s: %v", name, err)
		}
	}

	made, err := e.svc.KeyCreate(
		e.asPerson(),
		service.KeyCreateRequest{Name: "ok", Scopes: []string{"render", "read", "read"}},
	)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(made.Key.Scopes, []string{"read", "render"}) || made.Key.ExpiresAt == nil ||
		made.Key.ExpiresAt.Sub(e.clock.now()).Hours() != 90*24 {
		t.Errorf("the key = %+v", made.Key)
	}
}

// Revoking a key stops the key and nothing it started: its jobs go on, a person can cancel them, and a request
// that waits for approval stays in the queue for a person to decide (SDD-007 section 3.11 item 11).
func TestSecurity_T306_RevokingAKeyKeepsItsJobsAndItsWaitingRequests(t *testing.T) {
	t.Parallel()

	e := keysEnv(t)
	ctx := context.Background()
	project := e.newProject("work")

	made, err := e.svc.KeyCreate(e.asPerson(), service.KeyCreateRequest{
		Name: "script", Scopes: []string{"read", "edit", "render"}, ProjectID: project,
	})
	if err != nil {
		t.Fatal(err)
	}

	actor := "key:" + made.Key.KeyID

	job := service.JobRow{
		ID:        "job_keyedjob01",
		Kind:      "export",
		ProjectID: &project,
		Actor:     actor,
		State:     "queued",
		CreatedMs: 1,
		UpdatedMs: 1,
	}

	if err := e.store.Write(ctx, func(ctx context.Context, tx service.Tx) error {
		return tx.Jobs().CreateLimited(ctx, job, nil)
	}); err != nil {
		t.Fatal(err)
	}

	now := e.clock.now().UnixMilli()
	request := approval.Row{
		ID: e.newID("apr"), Actor: actor, Kind: "publish.post", Summary: "Post the launch video", ProjectID: project,
		PayloadRef: "draft:1", Estimate: core.Money{}, State: approval.StatePending, CreatedMs: now,
		ExpiresMs: now + approval.ExpireAfter.Milliseconds(),
	}

	if err := e.store.Approvals().InsertRequest(ctx, &request); err != nil {
		t.Fatal(err)
	}

	if _, err := e.svc.KeyRevoke(e.asPerson(), service.KeyRevokeRequest{KeyID: made.Key.KeyID}); err != nil {
		t.Fatal(err)
	}

	got, err := e.svc.JobGet(e.asPerson(), service.JobGetRequest{JobID: job.ID})
	if err != nil || got.State != "queued" || got.Actor != actor {
		t.Fatalf("the job after the revoke = %+v, %v", got, err)
	}

	if _, err := e.svc.JobCancel(e.asPerson(), service.JobCancelRequest{JobID: job.ID}); err != nil {
		t.Errorf("a person cannot cancel the job of a revoked key: %v", err)
	}

	waiting, err := e.svc.ApprovalGet(e.asPerson(), service.ApprovalRef{ID: request.ID})
	if err != nil || waiting.State != approval.StatePending {
		t.Fatalf("the request after the revoke = %+v, %v", waiting, err)
	}

	if _, err := e.svc.ApprovalDecide(
		e.asPerson(),
		service.ApprovalDecideRequest{ID: request.ID, Decision: "reject"},
	); err != nil {
		t.Errorf("a person cannot decide the request of a revoked key: %v", err)
	}
}
