package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	coreaccount "github.com/AlexGalhardo/stuarty/core/account"
	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/internal/testfs"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/account"
	"github.com/AlexGalhardo/stuarty/service/workspace"
	"github.com/AlexGalhardo/stuarty/web/app/auth"
	"github.com/AlexGalhardo/stuarty/web/app/events"
	httpapi "github.com/AlexGalhardo/stuarty/web/app/http"
	"github.com/AlexGalhardo/stuarty/web/app/mcp"
	"github.com/AlexGalhardo/stuarty/web/app/store"
	"github.com/AlexGalhardo/stuarty/web/bootstrap"

	vukem "github.com/AlexGalhardo/vukem"
	"github.com/AlexGalhardo/vukem/vukemtest"
)

const (
	accPassword = "Correct-Horse-9"
	accOther    = "Another-Pass-7!"
)

var accountParams = account.Params{Time: 1, MemoryKiB: 64, Threads: 1}

// accountHarness is a local server that has an account manager, as the owner builds it.
type accountHarness struct {
	*harness
	acc *account.Manager
}

func newAccountHarness(tb testing.TB) *accountHarness {
	tb.Helper()

	return newAccountHarnessWith(tb, nil)
}

// newAccountHarnessWith is the harness with the registry of the session tokens of hosted agents.
func newAccountHarnessWith(tb testing.TB, tokens auth.AgentTokens) *accountHarness {
	tb.Helper()

	dir, err := workspace.Resolve(func(string) string { return filepath.Join(testfs.TempDir(tb), "ws") })
	if err != nil {
		tb.Fatal(err)
	}

	if err := dir.EnsureLayout(); err != nil {
		tb.Fatal(err)
	}

	st, err := store.Open(context.Background(), dir, store.Options{SchemaVersion: timeline.CurrentSchemaVersion})
	if err != nil {
		tb.Fatal(err)
	}

	tb.Cleanup(func() { _ = st.Close() })

	clk := &clock{t: time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)}

	acc := account.NewManager(account.Options{Store: st.Accounts(), Now: clk.now, Params: accountParams})
	if err := acc.Load(context.Background()); err != nil {
		tb.Fatal(err)
	}

	hub := events.New(st, events.Options{})
	tb.Cleanup(hub.Close)

	localKeys := auth.NewLocalKeys(st.DB(), nil, nil)

	svc, err := service.New(service.Options{Store: st, Publish: hub.Publish, Gate: acc, Keys: localKeys.Store()})
	if err != nil {
		tb.Fatal(err)
	}

	h := &harness{t: tb, svc: svc, events: hub, dir: dir, store: st, clock: clk}

	mcpHandler, err := mcp.Handler(svc, mcp.Options{Version: "test"})
	if err != nil {
		tb.Fatal(err)
	}

	deps := &httpapi.Deps{
		MCP: mcpHandler, Events: hub, Service: svc, Registry: command.Default(), Workspace: dir, Token: canary,
		Sessions: auth.NewSessions(clk.now), Launch: auth.NewLaunch(clk.now), LauncherSecret: launcherSecret,
		Now: clk.now, Account: acc, AgentTokens: tokens, LocalKeys: localKeys,
		BackupSnapshot: store.SnapshotDatabase,
	}

	h.app = vukemtest.New(tb, func(opts ...vukem.Option) (*vukem.App, error) {
		app, err := bootstrap.NewWith(deps, opts...)
		h.vapp = app

		return app, err
	})

	h.srv = httptest.NewServer(h.app.Handler())
	tb.Cleanup(h.srv.Close)

	addr := h.srv.Listener.Addr().String()
	h.port = addr[strings.LastIndex(addr, ":")+1:]

	return &accountHarness{harness: h, acc: acc}
}

const createBody = `{"username":"stuart","email":"stuart@example.com","password":"` + accPassword +
	`","confirmation":"` + accPassword + `"}`

// create makes the account the way the person does, from the browser that `stuarty open` or the desktop shell
// opened, and returns the first backup code.
func (a *accountHarness) create() string {
	a.t.Helper()

	res := a.createFrom(a.sessionWith(a.t, ""), createBody)
	if res.status != http.StatusOK {
		a.t.Fatalf("create = %d %s", res.status, res.body)
	}

	codes, _ := res.json(a.t)["backup_codes"].([]any)
	if len(codes) != account.BackupCodes {
		a.t.Fatalf("create answered %d backup codes", len(codes))
	}

	code, _ := codes[0].(string)

	return code
}

// createFrom is the create-account call of a browser that holds the given cookie.
func (a *accountHarness) createFrom(cookie, body string) resp {
	a.t.Helper()

	return a.browser(http.MethodPost, "/auth/account/create", body, cookie)
}

// browser is a request from a browser that holds the given cookie.
func (a *accountHarness) browser(method, path, body, cookie string) resp {
	a.t.Helper()

	headers := map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": a.srv.URL}
	if cookie != "" {
		headers["Cookie"] = cookie
	}

	return a.do(req{method: method, path: path, body: body, noAuth: true, headers: headers})
}

// signIn is the password sign-in of a browser; it returns the cookie.
func (a *accountHarness) signIn(password string) (string, resp) {
	a.t.Helper()

	res := a.browser(http.MethodPost, "/auth/account/login", `{"identity":"stuart","password":"`+password+`"}`, "")
	cookie, _, _ := strings.Cut(res.header.Get("Set-Cookie"), ";")

	return cookie, res
}

func TestAccountFirstRunCreateAndSignIn(t *testing.T) {
	t.Parallel()

	a := newAccountHarness(t)

	// Nothing to sign in to yet, and the state needs no credential.
	state := a.do(req{path: "/auth/account", noAuth: true})
	if state.status != http.StatusOK || state.json(t)["state"] != "none" {
		t.Fatalf("state = %d %s", state.status, state.body)
	}

	// A workspace with no account works as before.
	if res := a.get("/api/v1/projects"); res.status != http.StatusOK {
		t.Fatalf("a workspace with no account refused a read: %d %s", res.status, res.body)
	}

	// Creating the account needs a caller: a stranger on the machine with no token and no session cannot.
	if res := a.browser(
		http.MethodPost,
		"/auth/account/create",
		createBody,
		"",
	); res.status != http.StatusUnauthorized {
		t.Fatalf("an anonymous create = %d %s", res.status, res.body)
	}

	// A refused field is E_VALIDATION with the field and the reason, never the value.
	opened := a.sessionWith(t, "")

	bad := a.createFrom(opened, `{"username":"AB","email":"x","password":"abc","confirmation":"abd"}`)
	if bad.status != http.StatusBadRequest || bad.json(t)["code"] != "E_VALIDATION" ||
		!strings.Contains(
			string(bad.body),
			`"reason":"too_short"`,
		) || !strings.Contains(string(bad.body), `"mismatch"`) {
		t.Fatalf("bad create = %d %s", bad.status, bad.body)
	}

	if strings.Contains(string(bad.body), "abc") && strings.Contains(string(bad.body), `"abd"`) {
		t.Fatalf("the refusal echoes a value: %s", bad.body)
	}

	key := a.create()
	if len(strings.Split(key, "-")) != 4 {
		t.Fatalf("backup code %q", key)
	}

	if again := a.createFrom(opened, createBody); again.status != http.StatusConflict ||
		again.json(t)["code"] != "E_INVALID_STATE" {
		t.Fatalf("a second create = %d %s", again.status, again.body)
	}

	if state := a.do(req{path: "/auth/account", noAuth: true}); state.json(t)["state"] != "locked" {
		t.Fatalf("after create: %s", state.body)
	}

	// Locked: the token and a launch session reach nothing; the health check, the handshake and the state stay.
	for _, r := range []req{
		{path: "/api/v1/projects"},
		{method: http.MethodPost, path: "/api/v1/projects", body: `{"name":"x"}`},
		{path: "/api/v1/projects/prj_0000000001/events"},
		{method: http.MethodPost, path: "/mcp", body: `{}`},
	} {
		res := a.do(r)
		if res.status != http.StatusLocked || res.json(t)["code"] != "E_LOCKED" {
			t.Errorf("%s %s while locked = %d %s", r.method, r.path, res.status, res.body)
		}
	}

	if res := a.do(req{path: "/up", noAuth: true}); res.status != http.StatusOK {
		t.Errorf("the health check while locked = %d", res.status)
	}

	// A wrong password and an unknown name are the same answer.
	for _, body := range []string{
		`{"identity":"stuart","password":"` + accOther + `"}`, `{"identity":"nobody","password":"` + accPassword + `"}`,
	} {
		res := a.browser(http.MethodPost, "/auth/account/login", body, "")
		if res.status != http.StatusUnauthorized || res.json(t)["code"] != "E_UNAUTHORIZED" ||
			res.header.Get("Set-Cookie") != "" {
			t.Errorf("a refused sign-in = %d %s", res.status, res.body)
		}
	}

	cookie, res := a.signIn(accPassword)
	if res.status != http.StatusOK || cookie == "" {
		t.Fatalf("sign-in = %d %s", res.status, res.body)
	}

	for _, secret := range []string{accPassword, key} {
		if strings.Contains(string(res.body), secret) || strings.Contains(res.header.Get("Set-Cookie"), secret) {
			t.Fatalf("a sign-in answer holds a secret: %s", res.body)
		}
	}

	if !strings.Contains(res.header.Get("Set-Cookie"), "HttpOnly") ||
		!strings.Contains(res.header.Get("Set-Cookie"), "SameSite=Strict") {
		t.Errorf("cookie flags: %s", res.header.Get("Set-Cookie"))
	}

	if res := a.browser(http.MethodGet, "/api/v1/projects", "", cookie); res.status != http.StatusOK {
		t.Fatalf("a read with the session = %d %s", res.status, res.body)
	}

	// Unlocked, the token works too (an agent works while a person has the studio open).
	if res := a.get("/api/v1/projects"); res.status != http.StatusOK {
		t.Fatalf("the token while unlocked = %d %s", res.status, res.body)
	}
}

func TestAccountLogoutLocksAndEndsEverySession(t *testing.T) {
	t.Parallel()

	a := newAccountHarness(t)
	a.create()

	cookie, _ := a.signIn(accPassword)
	other, _ := a.signIn(accPassword)

	// The token is not a person: it cannot lock the studio.
	if res := a.post("/auth/account/logout", "{}"); res.status != http.StatusForbidden ||
		res.json(t)["code"] != "E_PRIVILEGED_SESSION" {
		t.Fatalf("logout with the token = %d %s", res.status, res.body)
	}

	if res := a.browser(http.MethodPost, "/auth/account/logout", "{}", cookie); res.status != http.StatusOK {
		t.Fatalf("logout = %d %s", res.status, res.body)
	}

	if a.acc.State() != account.StateLocked {
		t.Fatal("the studio is not locked after Logout")
	}

	for _, c := range []string{cookie, other} {
		if res := a.browser(http.MethodGet, "/api/v1/projects", "", c); res.status != http.StatusUnauthorized &&
			res.status != http.StatusLocked {
			t.Errorf("a session survived the logout: %d %s", res.status, res.body)
		}
	}

	if res := a.get("/api/v1/projects"); res.status != http.StatusLocked {
		t.Errorf("the token after the logout = %d", res.status)
	}
}

func TestAccountRecoveryPasswordAndSettings(t *testing.T) {
	t.Parallel()

	a := newAccountHarness(t)
	key := a.create()

	// A wrong backup code.
	res := a.browser(http.MethodPost, "/auth/account/recover",
		`{"backup_code":"AAAA-BBBB","password":"`+accOther+`","confirmation":"`+accOther+`"}`, "")
	if res.status != http.StatusUnauthorized {
		t.Fatalf("a wrong backup code = %d %s", res.status, res.body)
	}

	// A weak new password.
	res = a.browser(http.MethodPost, "/auth/account/recover",
		`{"backup_code":"`+key+`","password":"weak","confirmation":"weak"}`, "")
	if res.status != http.StatusBadRequest || res.json(t)["code"] != "E_VALIDATION" {
		t.Fatalf("a weak password = %d %s", res.status, res.body)
	}

	res = a.browser(http.MethodPost, "/auth/account/recover",
		`{"backup_code":"`+key+`","password":"`+accOther+`","confirmation":"`+accOther+`"}`, "")
	cookie, _, _ := strings.Cut(res.header.Get("Set-Cookie"), ";")

	if res.status != http.StatusOK || cookie == "" || a.acc.State() != account.StateUnlocked {
		t.Fatalf("recover = %d %s", res.status, res.body)
	}

	// Settings and the password need a person; the token is refused.
	if res := a.do(
		req{method: http.MethodPut, path: "/auth/account/settings", body: `{"idle_lock_minutes":5}`},
	); res.status !=
		http.StatusForbidden {
		t.Fatalf("settings with the token = %d %s", res.status, res.body)
	}

	if res := a.browser(http.MethodPut, "/auth/account/settings", `{"idle_lock_minutes":2000}`, cookie); res.status !=
		http.StatusBadRequest {
		t.Fatalf("an idle lock out of range = %d %s", res.status, res.body)
	}

	if res := a.browser(http.MethodPut, "/auth/account/settings", `{"idle_lock_minutes":5}`, cookie); res.status !=
		http.StatusOK || a.acc.IdleLockMinutes() != 5 {
		t.Fatalf("settings = %d %s", res.status, res.body)
	}

	if got := a.browser(http.MethodGet, "/auth/account/settings", "", cookie).json(t)["idle_lock_minutes"]; got != float64(
		5,
	) {
		t.Fatalf("the idle lock reads back as %v", got)
	}

	// The idle lock locks, and the sessions go with the keys.
	a.clock.advance(6 * time.Minute)
	a.acc.Tick()

	if a.acc.State() != account.StateLocked {
		t.Fatal("the idle lock did not lock")
	}

	if res := a.browser(http.MethodGet, "/api/v1/projects", "", cookie); res.status == http.StatusOK {
		t.Fatal("a session read after the idle lock")
	}

	cookie, _ = a.signIn(accOther)

	// The password changes with the current one; the old session ends and a new one is given.
	change := a.browser(http.MethodPost, "/auth/account/password",
		`{"current":"`+accPassword+`","password":"`+accPassword+`x1!","confirmation":"`+accPassword+`x1!"}`, cookie)
	if change.status != http.StatusUnauthorized {
		t.Fatalf("a wrong current password = %d %s", change.status, change.body)
	}

	change = a.browser(http.MethodPost, "/auth/account/password",
		`{"current":"`+accOther+`","password":"`+accPassword+`","confirmation":"`+accPassword+`"}`, cookie)
	renewed, _, _ := strings.Cut(change.header.Get("Set-Cookie"), ";")

	if change.status != http.StatusOK || renewed == "" || renewed == cookie {
		t.Fatalf("change = %d %s", change.status, change.body)
	}

	if res := a.browser(http.MethodGet, "/api/v1/projects", "", cookie); res.status == http.StatusOK {
		t.Error("the old session survived a password change")
	}

	if res := a.browser(http.MethodGet, "/api/v1/projects", "", renewed); res.status != http.StatusOK {
		t.Errorf("the renewed session = %d %s", res.status, res.body)
	}
}

func TestAccountRoutesAreNotInNetworkMode(t *testing.T) {
	t.Parallel()

	h := newHarness(t) // no manager: the routes answer as a route that is not there

	for _, r := range []req{
		{path: "/auth/account", noAuth: true},
		{method: http.MethodPost, path: "/auth/account/create", body: createBody},
	} {
		res := h.do(r)
		if res.status == http.StatusOK {
			t.Errorf("%s %s answered 200 with no manager", r.method, r.path)
		}
	}
}

// TestSecurity_T117_OnlyThePasswordMakesAPerson: a session from a launch code (`stuarty open`, a launch that
// proves the launcher secret, the desktop shell), the local token and an agent are never a person, and the
// operations of a person answer E_PRIVILEGED_SESSION to them; the session of the password is one
// (SDD-007 section 3.9 item 5).
func TestSecurity_T117_OnlyThePasswordMakesAPerson(t *testing.T) {
	t.Parallel()

	a := newAccountHarness(t)
	a.create()

	person, _ := a.signIn(accPassword)

	persons := []req{
		{method: http.MethodPost, path: "/api/v1/approval-rules", body: `{"kind":"publish.scheduled"}`},
		{method: http.MethodPut, path: "/api/v1/cost/ceilings", body: `{"currency":"USD","per_day_micros":1}`},
		{method: http.MethodPost, path: "/auth/account/logout", body: `{}`},
	}

	for name, secret := range map[string]string{"a plain launch": "", "a launch with the launcher secret": launcherSecret} {
		launched := a.sessionWith(t, secret)

		// The launch session works as the editor.
		if res := a.browser(http.MethodGet, "/api/v1/projects", "", launched); res.status != http.StatusOK {
			t.Fatalf("%s: the editor read = %d %s", name, res.status, res.body)
		}

		for _, r := range persons {
			res := a.browser(r.method, r.path, r.body, launched)
			if res.status != http.StatusForbidden || res.json(t)["code"] != "E_PRIVILEGED_SESSION" {
				t.Errorf("%s: %s %s = %d %s, want E_PRIVILEGED_SESSION", name, r.method, r.path, res.status, res.body)
			}
		}
	}

	for _, r := range persons[:2] {
		if res := a.do(req{method: r.method, path: r.path, body: r.body}); res.status != http.StatusForbidden ||
			res.json(t)["code"] != "E_PRIVILEGED_SESSION" {
			t.Errorf("the local token: %s %s = %d %s", r.method, r.path, res.status, res.body)
		}

		if res := a.browser(r.method, r.path, r.body, person); res.status != http.StatusOK {
			t.Errorf("the password session: %s %s = %d %s, want 200", r.method, r.path, res.status, res.body)
		}
	}

	// The studio is still open for the person after the refusals above.
	if a.acc.State() != account.StateUnlocked {
		t.Fatal("a refused logout locked the studio")
	}
}

// VV-382: if the answer of the creation is lost, the person makes another recovery key in Settings with the
// password. Only a person does; the old key stops working; nothing else changes.
func TestAccountNewBackupCodes(t *testing.T) {
	t.Parallel()

	a := newAccountHarness(t)
	first := a.create()
	cookie, _ := a.signIn(accPassword)

	body := `{"password":"` + accPassword + `"}`

	// The token and a launch session are not a person.
	if res := a.do(req{method: http.MethodPost, path: "/auth/account/backup-codes", body: body}); res.status !=
		http.StatusForbidden || res.json(t)["code"] != "E_PRIVILEGED_SESSION" {
		t.Fatalf("with the token = %d %s", res.status, res.body)
	}

	if res := a.browser(http.MethodPost, "/auth/account/backup-codes", body, a.sessionWith(t, "")); res.status !=
		http.StatusForbidden && res.status != http.StatusLocked {
		t.Fatalf("with a launch session = %d %s", res.status, res.body)
	}

	if res := a.browser(
		http.MethodPost,
		"/auth/account/backup-codes",
		`{"password":"`+accOther+`"}`,
		cookie,
	); res.status !=
		http.StatusUnauthorized {
		t.Fatalf("with a wrong password = %d %s", res.status, res.body)
	}

	res := a.browser(http.MethodPost, "/auth/account/backup-codes", body, cookie)
	if res.status != http.StatusOK || res.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("new backup codes = %d %v %s", res.status, res.header, res.body)
	}

	codes, _ := res.json(t)["backup_codes"].([]any)
	if len(codes) != account.BackupCodes || codes[0] == first {
		t.Fatalf("the new codes = %v", codes)
	}

	second, _ := codes[0].(string)

	// The session that asked stays signed in.
	if res := a.browser(http.MethodGet, "/api/v1/projects", "", cookie); res.status != http.StatusOK {
		t.Errorf("the session after the new key = %d", res.status)
	}

	a.acc.Lock()

	recoverWith := func(key string) int {
		return a.browser(http.MethodPost, "/auth/account/recover",
			`{"backup_code":"`+key+`","password":"`+accOther+`","confirmation":"`+accOther+`"}`, "").status
	}

	if got := recoverWith(first); got != http.StatusUnauthorized {
		t.Errorf("recover with the old key = %d, want 401", got)
	}

	if got := recoverWith(second); got != http.StatusOK {
		t.Errorf("recover with the new key = %d, want 200", got)
	}
}

// The path of a backup goes through the path guard: a UNC path would open a connection to another computer
// (ADR-0032), and a file inside the workspace would be a backup of itself, lost with it.
func TestSecurity_AccountBackupPathsAreGuarded(t *testing.T) {
	a := newAccountHarness(t)
	a.create()

	cookie, res := a.signIn(accPassword)
	if res.status != http.StatusOK {
		t.Fatalf("sign in = %d %s", res.status, res.body)
	}

	call := func(action, path string) resp {
		body, err := json.Marshal(map[string]string{"path": path})
		if err != nil {
			t.Fatal(err)
		}

		return a.browser(http.MethodPost, "/auth/account/backup/"+action, string(body), cookie)
	}

	inside := a.dir.Path("exports", "b.zip")
	if err := os.WriteFile(inside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, action := range []string{"export", "restore"} {
		for _, path := range []string{
			`\\server\share\b.zip`, `//server/share/b.zip`, `\\?\C:\b.zip`, "b.zip", "", inside, a.dir.Path("b.txt"),
		} {
			if runtime.GOOS != "windows" && strings.HasPrefix(path, "//") {
				continue // a plain absolute path there
			}

			if res := call(action, path); !strings.Contains(string(res.body), `"code":"E_PATH_NOT_ALLOWED"`) ||
				strings.Contains(string(res.body), "share") {
				t.Errorf("%s %q = %d %s", action, path, res.status, res.body)
			}
		}
	}

	missing := filepath.Join(t.TempDir(), "missing.zip")
	if res := call("restore", missing); !strings.Contains(string(res.body), `"code":"E_FILE_NOT_FOUND"`) {
		t.Errorf("restore of a missing file = %d %s", res.status, res.body)
	}

	// The same person exports outside the workspace, and what was exported can be staged.
	out := filepath.Join(testfs.TempDir(t), "new folder", "b.zip")

	if res := call("export", out); res.status != http.StatusOK || res.json(t)["path"] != out {
		t.Fatalf("export = %d %s", res.status, res.body)
	}

	if res := call("restore", out); res.status != http.StatusOK || res.json(t)["restart_required"] != true {
		t.Fatalf("restore = %d %s", res.status, res.body)
	}
}

func TestAccountLoginRememberMeCookieLifetime(t *testing.T) {
	t.Parallel()

	a := newAccountHarness(t)
	a.create()

	cases := []struct {
		name       string
		body       string
		wantMaxAge int
		wantHeader bool
	}{
		{
			name:       "remember_me false sets session cookie",
			body:       `{"identity":"stuart","password":"` + accPassword + `","remember_me":false}`,
			wantMaxAge: 0,
			wantHeader: false,
		},
		{
			name:       "remember_me true sets 7-day persistent cookie",
			body:       `{"identity":"stuart","password":"` + accPassword + `","remember_me":true}`,
			wantMaxAge: auth.SessionMaxAge,
			wantHeader: true,
		},
		{
			name:       "remember_me omitted defaults to 7-day persistent cookie",
			body:       `{"identity":"stuart","password":"` + accPassword + `"}`,
			wantMaxAge: auth.SessionMaxAge,
			wantHeader: true,
		},
	}

	for _, tc := range cases {
		res := a.browser(http.MethodPost, "/auth/account/login", tc.body, "")
		if res.status != http.StatusOK {
			t.Fatalf("%s: login = %d %s", tc.name, res.status, res.body)
		}

		rawCookie := res.header.Get("Set-Cookie")
		if rawCookie == "" {
			t.Fatalf("%s: missing Set-Cookie header", tc.name)
		}

		parsed, err := http.ParseSetCookie(rawCookie)
		if err != nil {
			t.Fatalf("%s: ParseSetCookie(%q): %v", tc.name, rawCookie, err)
		}

		if parsed.MaxAge != tc.wantMaxAge {
			t.Errorf(
				"%s: cookie MaxAge = %d, want %d (Set-Cookie: %s)",
				tc.name,
				parsed.MaxAge,
				tc.wantMaxAge,
				rawCookie,
			)
		}

		hasMaxAge := strings.Contains(rawCookie, "Max-Age=")
		if hasMaxAge != tc.wantHeader {
			t.Errorf("%s: Set-Cookie has Max-Age=%v, want %v (%s)", tc.name, hasMaxAge, tc.wantHeader, rawCookie)
		}

		cookiePair, _, _ := strings.Cut(rawCookie, ";")
		if proj := a.browser(http.MethodGet, "/api/v1/projects", "", cookiePair); proj.status != http.StatusOK {
			t.Errorf("%s: session rejected on GET /api/v1/projects = %d %s", tc.name, proj.status, proj.body)
		}

		// GET /auth/account is open and never leaks idle_lock_minutes.
		state := a.browser(http.MethodGet, "/auth/account", "", cookiePair)
		if state.status != http.StatusOK || state.json(t)["state"] != "unlocked" {
			t.Fatalf("%s: GET /auth/account = %d %s", tc.name, state.status, state.body)
		}

		if _, exists := state.json(t)["idle_lock_minutes"]; exists {
			t.Errorf("%s: GET /auth/account unexpectedly returned idle_lock_minutes: %s", tc.name, state.body)
		}

		a.acc.Lock()
	}
}

func TestAccountLoginRememberMeServerSideTTL(t *testing.T) {
	t.Parallel()

	a := newAccountHarness(t)
	a.create()

	shortRes := a.browser(
		http.MethodPost,
		"/auth/account/login",
		`{"identity":"stuart","password":"`+accPassword+`","remember_me":false}`,
		"",
	)
	if shortRes.status != http.StatusOK {
		t.Fatalf("short login = %d %s", shortRes.status, shortRes.body)
	}

	shortCookie, _, _ := strings.Cut(shortRes.header.Get("Set-Cookie"), ";")

	longRes := a.browser(
		http.MethodPost,
		"/auth/account/login",
		`{"identity":"stuart","password":"`+accPassword+`","remember_me":true}`,
		"",
	)
	if longRes.status != http.StatusOK {
		t.Fatalf("long login = %d %s", longRes.status, longRes.body)
	}

	longCookie, _, _ := strings.Cut(longRes.header.Get("Set-Cookie"), ";")

	// Before 12 hours, both sessions are valid.
	a.clock.advance(11 * time.Hour)

	if res := a.browser(http.MethodGet, "/api/v1/projects", "", shortCookie); res.status != http.StatusOK {
		t.Fatalf("short session at 11h = %d %s", res.status, res.body)
	}

	if res := a.browser(http.MethodGet, "/api/v1/projects", "", longCookie); res.status != http.StatusOK {
		t.Fatalf("long session at 11h = %d %s", res.status, res.body)
	}

	// Past 12 hours, the non-remembered session expires server-side while the remembered one stays valid.
	a.clock.advance(2 * time.Hour)

	if res := a.browser(http.MethodGet, "/api/v1/projects", "", shortCookie); res.status != http.StatusUnauthorized {
		t.Errorf("short session at 13h = %d %s, want 401", res.status, res.body)
	}

	if res := a.browser(http.MethodGet, "/api/v1/projects", "", longCookie); res.status != http.StatusOK {
		t.Errorf("long session at 13h = %d %s, want 200", res.status, res.body)
	}
}

func TestAccountTOTPHTTPFlow(t *testing.T) {
	t.Parallel()

	a := newAccountHarness(t)
	a.create()

	cookie, res := a.signIn(accPassword)
	if res.status != http.StatusOK {
		t.Fatalf("sign in = %d %s", res.status, res.body)
	}

	setup := a.browser(http.MethodPost, "/auth/account/totp/setup", `{}`, cookie)
	if setup.status != http.StatusOK {
		t.Fatalf("totp setup = %d %s", setup.status, setup.body)
	}

	secret, _ := setup.json(t)["secret"].(string)
	uri, _ := setup.json(t)["uri"].(string)
	if secret == "" || !strings.HasPrefix(uri, "otpauth://totp/") {
		t.Fatalf("unexpected setup payload: %s", setup.body)
	}

	// Wrong code must fail before enabling.
	bad := a.browser(http.MethodPost, "/auth/account/totp/enable", `{"code":"000000"}`, cookie)
	if bad.status == http.StatusOK {
		t.Fatalf("totp enable with wrong code unexpectedly succeeded: %s", bad.body)
	}

	code, err := coreaccount.TOTPCode(secret, a.clock.now())
	if err != nil {
		t.Fatal(err)
	}

	en := a.browser(http.MethodPost, "/auth/account/totp/enable", `{"code":"`+code+`"}`, cookie)
	if en.status != http.StatusOK || en.json(t)["totp_enabled"] != true {
		t.Fatalf("totp enable = %d %s", en.status, en.body)
	}

	// Lock and verify login without code returns two_factor_required.
	a.acc.Lock()

	challenge := a.browser(
		http.MethodPost,
		"/auth/account/login",
		`{"identity":"stuart","password":"`+accPassword+`"}`,
		"",
	)
	if challenge.status != http.StatusOK || challenge.json(t)["two_factor_required"] != true {
		t.Fatalf("login challenge = %d %s", challenge.status, challenge.body)
	}

	// Advance one 30-second window (anti-replay forbids reusing the enrollment step) and complete login.
	a.clock.advance(31 * time.Second)

	nextCode, err := coreaccount.TOTPCode(secret, a.clock.now())
	if err != nil {
		t.Fatal(err)
	}

	login := a.browser(
		http.MethodPost,
		"/auth/account/login",
		`{"identity":"stuart","password":"`+accPassword+`","totp_code":"`+nextCode+`"}`,
		"",
	)
	if login.status != http.StatusOK || login.json(t)["state"] != "unlocked" {
		t.Fatalf("login with totp = %d %s", login.status, login.body)
	}

	newCookie, _, _ := strings.Cut(login.header.Get("Set-Cookie"), ";")

	dis := a.browser(
		http.MethodPost,
		"/auth/account/totp/disable",
		`{"password":"`+accPassword+`"}`,
		newCookie,
	)
	if dis.status != http.StatusOK || dis.json(t)["totp_enabled"] != false {
		t.Fatalf("totp disable = %d %s", dis.status, dis.body)
	}
}

func TestAccountBackupHTTPAuthorizationAndCorruptZip(t *testing.T) {
	t.Parallel()

	// Before any account exists (StateNone), a valid local-UI caller can restore a backup,
	// while an unauthenticated / non-local caller is refused.
	fresh := newAccountHarness(t)
	badZip := filepath.Join(testfs.TempDir(t), "corrupt.zip")
	if err := os.WriteFile(badZip, []byte("not-a-zip"), 0o600); err != nil {
		t.Fatal(err)
	}

	badBody, err := json.Marshal(map[string]string{"path": badZip})
	if err != nil {
		t.Fatal(err)
	}

	// In StateNone, a local API bearer caller (local:api) is refused, while a local UI launch
	// session (local:ui with ScopeAdmin) passes the authorization gate and hits zip validation.
	if res := fresh.do(req{
		method: http.MethodPost,
		path:   "/auth/account/backup/restore",
		body:   string(badBody),
	}); res.status != http.StatusForbidden {
		t.Errorf("local:api StateNone restore = %d %s, want 403", res.status, res.body)
	}

	uiCookie := fresh.sessionWith(t, "")
	uiRes := fresh.browser(http.MethodPost, "/auth/account/backup/restore", string(badBody), uiCookie)
	if uiRes.status != http.StatusBadRequest || !strings.Contains(string(uiRes.body), `"code":"E_VALIDATION"`) {
		t.Errorf("local:ui StateNone corrupt zip restore = %d %s, want 400 E_VALIDATION", uiRes.status, uiRes.body)
	}

	// Authenticated person in StateUnlocked: corrupt zip must map to E_VALIDATION.
	a := newAccountHarness(t)
	a.create()

	cookie, res := a.signIn(accPassword)
	if res.status != http.StatusOK {
		t.Fatalf("sign in = %d %s", res.status, res.body)
	}

	corrupt := a.browser(http.MethodPost, "/auth/account/backup/restore", string(badBody), cookie)
	if corrupt.status != http.StatusBadRequest || !strings.Contains(string(corrupt.body), `"code":"E_VALIDATION"`) {
		t.Errorf("corrupt zip restore = %d %s, want 400 E_VALIDATION", corrupt.status, corrupt.body)
	}

	// Non-person bearer token (local API key) must be rejected on backup export and restore.
	outZip := filepath.Join(testfs.TempDir(t), "out.zip")
	outBody, err := json.Marshal(map[string]string{"path": outZip})
	if err != nil {
		t.Fatal(err)
	}

	for _, action := range []string{"export", "restore"} {
		if r := a.do(req{
			method: http.MethodPost,
			path:   "/auth/account/backup/" + action,
			body:   string(outBody),
		}); r.status != http.StatusForbidden {
			t.Errorf("bearer %s = %d %s, want 403", action, r.status, r.body)
		}
	}
}
