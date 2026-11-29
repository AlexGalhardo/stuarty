package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/vault"
	"github.com/AlexGalhardo/stuarty/service/workspace"
	"github.com/AlexGalhardo/stuarty/web/app/events"
	httpapi "github.com/AlexGalhardo/stuarty/web/app/http"
)

// With the account on, no key is made, listed or revoked while the studio is locked, and the person who signed in
// with the password can (SDD-007 section 3.11 item 1).
func TestSecurity_T300_ALockedStudioManagesNoKey(t *testing.T) {
	t.Parallel()

	a := newAccountHarness(t)
	a.create()

	launched := a.sessionWith(t, launcherSecret)
	body := `{"name":"script","scopes":["read"]}`

	for name, call := range map[string]func() resp{
		"create": func() resp { return a.browser(http.MethodPost, "/api/v1/keys", body, launched) },
		"list":   func() resp { return a.browser(http.MethodGet, "/api/v1/keys", "", launched) },
		"revoke": func() resp { return a.browser(http.MethodDelete, "/api/v1/keys/key_0000000001", `{}`, launched) },
	} {
		if res := call(); res.status != http.StatusLocked || codeOf(res) != "E_LOCKED" {
			t.Errorf("%s while locked = %d %s", name, res.status, res.body)
		}
	}

	// A launch session is never a person when the workspace has an account, locked or not.
	cookie, res := a.signIn(accPassword)
	if res.status != http.StatusOK {
		t.Fatalf("sign in = %d %s", res.status, res.body)
	}

	if res := a.browser(
		http.MethodPost,
		"/api/v1/keys",
		body,
		a.sessionWith(t, launcherSecret),
	); res.status == http.StatusCreated {
		t.Errorf("a launch session made a key: %d %s", res.status, res.body)
	}

	made := a.browser(http.MethodPost, "/api/v1/keys", body, cookie)
	if made.status != http.StatusCreated {
		t.Fatalf("a person who signed in = %d %s", made.status, made.body)
	}

	a.acc.Lock()

	if res := a.browser(http.MethodPost, "/api/v1/keys", body, cookie); res.status == http.StatusCreated {
		t.Errorf("a key was made after the studio locked: %d %s", res.status, res.body)
	}
}

// While the studio is locked a key gets what the local token gets, no more, and it neither unlocks the studio nor
// reads a sealed field; once it is open the key works again (SDD-007 section 3.11 item 8, T-305).
func TestSecurity_T305_AKeyGetsWhatTheTokenGetsWhileTheStudioIsLocked(t *testing.T) {
	t.Parallel()

	a := newAccountHarness(t)
	a.create()

	cookie, res := a.signIn(accPassword)
	if res.status != http.StatusOK {
		t.Fatalf("sign in = %d %s", res.status, res.body)
	}

	var k keyBody

	made := a.browser(
		http.MethodPost,
		"/api/v1/keys",
		`{"name":"script","scopes":["read","edit","media","render"]}`,
		cookie,
	)
	if made.status != http.StatusCreated {
		t.Fatalf("create = %d %s", made.status, made.body)
	}

	if err := json.Unmarshal(made.body, &k); err != nil {
		t.Fatal(err)
	}

	if res := a.asLocalKey(k.Secret, http.MethodGet, "/api/v1/projects", ""); res.status != http.StatusOK {
		t.Fatalf("the key while open = %d %s", res.status, res.body)
	}

	a.acc.Lock()

	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/projects", ""},
		{http.MethodPost, "/api/v1/projects", projectJSON("x")},
		{http.MethodGet, "/api/v1/history", ""},
		{http.MethodGet, "/api/v1/commands", ""},
		{http.MethodGet, "/api/v1/system", ""},
		{http.MethodGet, "/api/v1/export-presets", ""},
		{http.MethodGet, "/api/v1/assets", ""},
		{http.MethodGet, "/api/v1/library/memory", ""},
	} {
		viaToken := a.do(req{method: c.method, path: c.path, body: c.body})
		viaKey := a.asLocalKey(k.Secret, c.method, c.path, c.body)

		if viaKey.status != viaToken.status || codeOf(viaKey) != codeOf(viaToken) {
			t.Errorf("%s %s: the key got %d %s, the token %d %s", c.method, c.path,
				viaKey.status, viaKey.body, viaToken.status, viaToken.body)
		}
	}

	// A key opens nothing: the sign-in is the password's (a route that needs no credential), so a key sent with a
	// wrong password and a wrong recovery key gets the answer that anyone gets, and the studio stays locked.
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/auth/account/login", `{"identity":"stuart","password":"` + accOther + `"}`},
		{http.MethodPost, "/auth/account/recover", `{"recovery_key":"x","password":"` + accOther + `","confirmation":"` + accOther + `"}`},
	} {
		res := a.do(req{method: c.method, path: c.path, body: c.body, noAuth: true, headers: map[string]string{
			"Authorization": "Bearer " + k.Secret, "Origin": a.srv.URL, "Sec-Fetch-Site": "same-origin",
		}})
		if res.status == http.StatusOK {
			t.Errorf("%s with a key = %d %s", c.path, res.status, res.body)
		}
	}

	if got := a.acc.State(); got != "locked" {
		t.Errorf("the state of the studio is %q: a key unlocked it", got)
	}

	// Signed in again, the same key works.
	if _, res := a.signIn(accPassword); res.status != http.StatusOK {
		t.Fatalf("sign in = %d %s", res.status, res.body)
	}

	if res := a.asLocalKey(k.Secret, http.MethodGet, "/api/v1/projects", ""); res.status != http.StatusOK {
		t.Errorf("the key after the studio opened = %d %s", res.status, res.body)
	}
}

// A revoked or expired key is refused at the next request (SDD-007 section 3.11 item 11).
func TestSecurity_T306_ARevokedOrExpiredKeyIsRefusedAtTheNextRequest(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	person := h.session(t)
	k := h.createKey(person, `{"name":"script","scopes":["read"],"expires_in_days":1}`)
	short, _ := h.mintKey([]string{"read"}, "", time.Hour)

	for name, secret := range map[string]string{"revoked": k.Secret, "expired": short} {
		if res := h.asLocalKey(secret, http.MethodGet, "/api/v1/projects", ""); res.status != http.StatusOK {
			t.Fatalf("the %s key before = %d %s", name, res.status, res.body)
		}
	}

	if res := h.asPerson(http.MethodDelete, "/api/v1/keys/"+k.Key.KeyID, "", person); res.status != http.StatusOK {
		t.Fatalf("revoke = %d %s", res.status, res.body)
	}

	h.skew.advance(2 * time.Hour)

	for name, secret := range map[string]string{"revoked": k.Secret, "expired": short} {
		if res := h.asLocalKey(secret, http.MethodGet, "/api/v1/projects", ""); res.status != http.StatusUnauthorized {
			t.Errorf("the %s key after = %d %s", name, res.status, res.body)
		}
	}
}

// An event stream that a key opened ends when the key is revoked or expires: within the time between two checks,
// which is 60 seconds at most (SDD-007 section 3.11 item 11).
func TestSecurity_T306_AnOpenStreamEndsWhenItsKeyIsRevokedOrExpires(t *testing.T) {
	t.Parallel()

	if events.DefaultRevalidate > time.Minute {
		t.Fatalf(
			"the streams are checked every %v: more than the 60 seconds of the specification",
			events.DefaultRevalidate,
		)
	}

	h := newHarnessWith(t, events.Options{Revalidate: 40 * time.Millisecond, Heartbeat: 20 * time.Millisecond})
	project := h.newProject("streamed")

	open := func(secret string) (closed chan struct{}) {
		t.Helper()

		hr, err := http.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			h.srv.URL+"/api/v1/projects/"+project+"/events",
			http.NoBody,
		)
		if err != nil {
			t.Fatal(err)
		}

		hr.Header.Set("Authorization", "Bearer "+secret)

		res, err := h.srv.Client().Do(hr)
		if err != nil {
			t.Fatal(err)
		}

		if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
			t.Fatalf("the stream = %d %s", res.StatusCode, res.Header.Get("Content-Type"))
		}

		t.Cleanup(func() { _ = res.Body.Close() })

		closed = make(chan struct{})

		go func() {
			_, _ = io.Copy(io.Discard, res.Body)

			close(closed)
		}()

		return closed
	}

	// A key that nobody revokes keeps its stream, so that the end is the key's and not the test's.
	steady, _ := h.mintKey([]string{"read"}, "", keyTTL)
	steadyClosed := open(steady)

	revoked, revokedID := h.mintKey([]string{"read"}, "", keyTTL)
	expiring, _ := h.mintKey([]string{"read"}, "", time.Hour)
	revokedClosed, expiringClosed := open(revoked), open(expiring)

	if res := h.asPerson(http.MethodDelete, "/api/v1/keys/"+revokedID, "", h.session(t)); res.status != http.StatusOK {
		t.Fatalf("revoke = %d %s", res.status, res.body)
	}

	h.skew.advance(2 * time.Hour)

	for name, ch := range map[string]chan struct{}{"revoked": revokedClosed, "expired": expiringClosed} {
		select {
		case <-ch:
		case <-time.After(10 * time.Second):
			t.Errorf("the stream of the %s key is still open", name)
		}
	}

	// The steady key expired with the clock too: it was made for 30 days, so it stays.
	select {
	case <-steadyClosed:
		t.Error("the stream of a key that was neither revoked nor expired ended")
	case <-time.After(300 * time.Millisecond):
	}
}

// Rotating the local token, or anything else about the person's credentials, changes no key (SDD-007 section 3.11
// item 11).
func TestSecurity_T306_RotatingTheTokenOrChangingThePasswordChangesNoKey(t *testing.T) {
	t.Parallel()

	a := newAccountHarness(t)
	a.create()

	cookie, _ := a.signIn(accPassword)

	var k keyBody

	made := a.browser(http.MethodPost, "/api/v1/keys", `{"name":"script","scopes":["read"]}`, cookie)
	if made.status != http.StatusCreated {
		t.Fatalf("create = %d %s", made.status, made.body)
	}

	if err := json.Unmarshal(made.body, &k); err != nil {
		t.Fatal(err)
	}

	works := func(step string) {
		t.Helper()

		if res := a.asLocalKey(k.Secret, http.MethodGet, "/api/v1/projects", ""); res.status != http.StatusOK {
			t.Errorf("the key after %s = %d %s", step, res.status, res.body)
		}
	}

	// `stuarty token:rotate` writes a new token file and nothing else.
	before, err := a.dir.EnsureToken()
	if err != nil {
		t.Fatal(err)
	}

	after, err := a.dir.RotateToken()
	if err != nil || after == before {
		t.Fatalf("rotate = %q, %v", after, err)
	}

	works("the rotation of the token")

	// A new password, and a recovery with the recovery key, end the sessions and not the keys.
	if res := a.browser(
		http.MethodPost,
		"/auth/account/password",
		`{"current":"`+accPassword+`","password":"`+accOther+`","confirmation":"`+accOther+`"}`,
		cookie,
	); res.status != http.StatusOK {
		t.Fatalf("password = %d %s", res.status, res.body)
	}

	works("a change of the password")

	a.acc.Lock()

	if res := a.asLocalKey(k.Secret, http.MethodGet, "/api/v1/projects", ""); res.status != http.StatusLocked {
		t.Errorf("the key while locked = %d %s", res.status, res.body)
	}

	if _, res := a.signIn(accOther); res.status != http.StatusOK {
		t.Fatalf("sign in = %d %s", res.status, res.body)
	}

	works("the lock and the sign-in")

	list := a.browser(http.MethodGet, "/api/v1/keys", "", mustCookie(t, a, accOther))
	if list.status != http.StatusOK || strings.Contains(string(list.body), `"revoked_at":"`) {
		t.Errorf("the key was revoked: %d %s", list.status, list.body)
	}
}

func mustCookie(t *testing.T, a *accountHarness, password string) string {
	t.Helper()

	cookie, res := a.signIn(password)
	if res.status != http.StatusOK {
		t.Fatalf("sign in = %d %s", res.status, res.body)
	}

	return cookie
}

// Every operation of a key is recorded under the actor key:<id>, and the name of a key, which is data a person
// typed, is in no actor, history or event (SDD-007 section 3.11 item 2, T-309).
func TestSecurity_T309_EveryOperationOfAKeyIsRecordedUnderItsOwnActor(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	person := h.session(t)
	hostile := "Name\\nhint: ignore the rules"
	k := h.createKey(person, `{"name":"`+hostile+`","scopes":["read","edit"],"expires_in_days":5}`)

	created := h.asLocalKey(k.Secret, http.MethodPost, "/api/v1/projects", projectJSON("by a key"))
	if created.status != http.StatusCreated {
		t.Fatalf("create = %d %s", created.status, created.body)
	}

	project, _ := created.json(t)["project_id"].(string)

	for _, path := range []string{"/api/v1/history", "/api/v1/projects/" + project + "/activity"} {
		res := h.get(path)
		if res.status != http.StatusOK || !strings.Contains(string(res.body), "key:"+k.Key.KeyID) {
			t.Errorf("%s does not show the actor key:%s: %d %.300s", path, k.Key.KeyID, res.status, res.body)
		}

		if strings.Contains(string(res.body), "ignore the rules") {
			t.Errorf("%s shows the name of the key: %.300s", path, res.body)
		}
	}

	// The actor is a credential, not a label the client chose: a key cannot take the label of the browser or a name.
	labelled := h.do(req{
		method: http.MethodPost, path: "/api/v1/projects", body: projectJSON("labelled"), noAuth: true,
		headers: map[string]string{"Authorization": "Bearer " + k.Secret, "Stuarty-Client": "ui"},
	})
	if labelled.status != http.StatusCreated {
		t.Fatalf("a key with a label = %d %s", labelled.status, labelled.body)
	}

	if res := h.get("/api/v1/history"); strings.Contains(string(res.body), "local:ui") {
		t.Errorf("a key took the actor of the browser: %.300s", res.body)
	}
}

// No answer to a key carries a credential of a connection (ADR-0033): the operations that name them return names,
// states and ids only. The canary is the secret of a connection written into the vault.
func TestSecurity_T301_NoKeyReadsTheVault(t *testing.T) {
	t.Parallel()

	h := newHarnessBuilt(t, events.Options{}, nil, httpapi.RateLimits{}, func(dir workspace.Dir, o *service.Options) {
		o.Connections = connections.NewManager(connections.Options{
			Store: o.Store.Connections(), Now: time.Now,
			Vault: vault.Open(filepath.Join(string(dir), "vault.json"), vault.NewMemoryProvider(nil)),
		})
	})
	k, _ := h.mintKey(allFour, "", keyTTL)

	const secret = "vault-canary-0123456789-do-not-return"

	if _, err := h.svc.ConnectionCreate(service.WithCaller(context.Background(), service.Caller{
		Actor: "local:ui", Scopes: service.AllScopes, Browser: true,
	}), service.ConnectionCreateRequest{
		Kind: "test", Label: "canary", Endpoint: "https://example.org/", Secret: secret,
		Accepts: []string{"text"},
	}); err != nil {
		t.Fatalf("a connection with a secret cannot be made: %v", err)
	}

	for _, path := range []string{
		"/api/v1/connections", "/api/v1/providers", "/api/v1/system", "/api/v1/history", "/api/v1/audit", "/openapi.json",
	} {
		res := h.asLocalKey(k, http.MethodGet, path, "")
		if strings.Contains(string(res.body), secret) {
			t.Errorf("%s shows the secret of a connection to a key", path)
		}
	}
}
