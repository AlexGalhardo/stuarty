package httpapi_test

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/web/app/auth"
	"github.com/AlexGalhardo/stuarty/web/app/events"
	httpapi "github.com/AlexGalhardo/stuarty/web/app/http"
)

// sendRaw sends a request whose Authorization headers are exactly the ones given, in that order.
func (h *harness) sendRaw(method, path, cookie string, authorization ...string) resp {
	h.t.Helper()

	hr, err := http.NewRequestWithContext(h.t.Context(), method, h.srv.URL+path, http.NoBody)
	if err != nil {
		h.t.Fatal(err)
	}

	hr.Header["Authorization"] = authorization

	if cookie != "" {
		hr.Header.Set("Cookie", cookie)
	}

	client := *h.srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	res, err := client.Do(hr)
	if err != nil {
		h.t.Fatal(err)
	}

	defer res.Body.Close()

	body, err := io.ReadAll(res.Body)
	if err != nil {
		h.t.Fatal(err)
	}

	return resp{status: res.StatusCode, header: res.Header, body: body}
}

// Nobody but a person is told anything about a request to manage keys: whatever the body is, the answer is the
// one about the caller, and nothing changes (SDD-007 section 3.11 item 1, T-300).
func TestSecurity_T300_TheCallerIsCheckedBeforeTheBody(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	person, plain := h.session(t), h.sessionWith(t, "")
	mine := h.createKey(person, `{"name":"mine","scopes":["read","edit","media","render"]}`)
	edit, _ := h.mintKey([]string{"edit"}, "", keyTTL) // with no read, the scope of the three routes

	bodies := map[string]string{
		"empty": "", "an empty object": "{}", "not JSON": `{"name":`, "a wrong type": `{"name":1,"scopes":"read"}`,
		"an unknown member": `{"nome":"x"}`, "a list": `[]`, "a valid one": `{"name":"new","scopes":["read"]}`,
		"a very large one": `{"name":"` + strings.Repeat("a", 3<<20) + `"}`,
	}

	callers := map[string]func(method, path, body string) resp{
		"the local token": func(method, path, body string) resp {
			return h.do(req{method: method, path: path, body: body})
		},
		"a key":                  func(method, path, body string) resp { return h.asLocalKey(mine.Secret, method, path, body) },
		"a key with no read":     func(method, path, body string) resp { return h.asLocalKey(edit, method, path, body) },
		"a session with no rank": func(method, path, body string) resp { return h.asPerson(method, path, body, plain) },
	}

	for name, call := range callers {
		for kind, body := range bodies {
			for _, c := range []struct{ method, path string }{
				{http.MethodPost, "/api/v1/keys"},
				{http.MethodPost, "/api/v1/keys?limit=0"},
				{http.MethodGet, "/api/v1/keys?limit=0"},
				{http.MethodDelete, "/api/v1/keys/" + mine.Key.KeyID},
				{http.MethodDelete, "/api/v1/keys/nothing"},
			} {
				sent := body
				if c.method == http.MethodGet {
					sent = ""
				}

				res := call(c.method, c.path, sent)
				if res.status != http.StatusForbidden || codeOf(res) != service.CodePrivilegedSession {
					t.Errorf("%s with %s: %s %s = %d %.200s", name, kind, c.method, c.path, res.status, res.body)
				}
			}
		}
	}

	if res := h.asPerson(http.MethodPost, "/api/v1/keys", `{"name":`, person); res.status != http.StatusBadRequest {
		t.Errorf("a person with a body that is not JSON = %d %s", res.status, res.body)
	}

	keys, err := h.keys.ListKeys(t.Context(), service.InstallationKeyOwner)
	if err != nil || len(keys) != 2 ||
		slices.ContainsFunc(keys, func(k service.Key) bool { return k.RevokedAt != nil }) {
		t.Errorf("the keys changed: %+v, %v", keys, err)
	}
}

// A key is read from one Authorization header: it never hides behind another credential, and an empty header
// before it does not give way to the cookie (SDD-007 section 3.11 item 7, T-303).
func TestSecurity_T303_AKeyInARepeatedHeaderIsRefused(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	person := h.session(t)
	secret, _ := h.mintKey(allFour, "", keyTTL)
	key, token := "Bearer "+secret, "Bearer "+canary
	wrong := "Bearer " + auth.KeyPrefix + "aaaa.bbbb"

	for name, headers := range map[string][]string{
		"an empty header and a key": {"", key}, "an empty header and a wrong key": {"", wrong},
		"the token and a key": {token, key}, "a key and the token": {key, token},
		"a key twice": {key, key}, "a key and a wrong one": {key, wrong}, "a key and an empty header": {key, ""},
		"two credentials in one header":     {key + ", " + token},
		"a key of another scheme":           {"Basic " + secret},
		"a key with no scheme":              {secret},
		"a key with a tab after its scheme": {"Bearer\t" + secret},
		"a key with a second part":          {key + " x"},
		"the scheme twice":                  {"Bearer " + key},
	} {
		if res := h.sendRaw(
			http.MethodGet,
			"/api/v1/projects",
			person,
			headers...); res.status != http.StatusUnauthorized {
			t.Errorf("%s = %d %.120s", name, res.status, res.body)
		}
	}

	for _, header := range []string{key, "bearer " + secret, "BEARER   " + secret + "  "} {
		if res := h.sendRaw(http.MethodGet, "/api/v1/projects", "", header); res.status != http.StatusOK {
			t.Errorf("%q = %d %.120s", header[:8], res.status, res.body)
		}
	}
}

// Every spelling of a path and every route that is not the API, MCP or the OpenAPI document refuses a key, for
// every method (SDD-007 section 3.11 item 7, T-303).
func TestSecurity_T303_NoOtherRouteTakesAKey(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	secret, _ := h.mintKey(allFour, "", keyTTL)
	key := "Bearer " + secret

	for _, p := range []string{
		"/api%2fv1/projects", "/api/v1%2fprojects", "/%61pi/v1/projects", "//api/v1/projects", "/api//v1/projects",
		"/api/v1/projects/", "/api/v1/projects//", "/api/v1/../v1/projects", "/api/v1/%2e%2e/%2e%2e/settings",
		"/api/v1/..%2f..%2fsettings", "/API/v1/projects", "/api/v1", "/mcp/", "/openapi.json/", "/%6dcp",
		"/openapi%2ejson/", "/api/v2/projects", "/public/app.js", "/favicon.ico",
	} {
		res := h.sendRaw(http.MethodGet, p, "", key)
		if res.status < 300 || strings.Contains(string(res.body), `"projects"`) {
			t.Errorf("GET %s = %d %.120s", p, res.status, res.body)
		}
	}

	// The routes that need no credential do not look at one.
	open := []string{"/up", "/auth/launch"}
	checked := 0

	for _, route := range h.vapp.Router.Routes() {
		if strings.HasPrefix(route.Path, "/api/v1/") || route.Path == "/mcp" || route.Path == "/openapi.json" ||
			slices.Contains(open, route.Path) {
			continue
		}

		for _, method := range []string{route.Method, http.MethodHead, http.MethodOptions} {
			res := h.sendRaw(method, concretePath(strings.TrimSuffix(route.Path, "{$}"), "prj_aaaaaaaaaa"), "", key)
			checked++

			// The router refuses a method that has no route before any credential is read.
			noRoute := method != route.Method && res.status == http.StatusMethodNotAllowed

			if res.status != http.StatusForbidden && !noRoute {
				t.Errorf("%s %s = %d %.120s", method, route.Path, res.status, res.body)
			}
		}
	}

	// After retiring the legacy browser HTML page routes, 15 non-API routes remain (45 requests across 3 methods).
	if checked < 40 {
		t.Errorf("only %d requests were checked", checked)
	}
}

// The OpenAPI document needs the scope of its row, read, like the other two surfaces a key reaches.
func TestSecurity_T301_TheOpenAPIDocumentNeedsTheScopeRead(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	for _, scopes := range keyScopes {
		secret, _ := h.mintKey(scopes, "", keyTTL)

		want := http.StatusForbidden
		if slices.Contains(scopes, "read") {
			want = http.StatusOK
		}

		for _, method := range []string{http.MethodGet, http.MethodHead} {
			if res := h.sendRaw(method, "/openapi.json", "", "Bearer "+secret); res.status != want {
				t.Errorf("%s with %v = %d, want %d", method, scopes, res.status, want)
			}
		}
	}
}

// While the studio is locked, a key gets on every route the answer that the local token gets, for a program and
// for a page navigation. The exceptions give a key less: an account route is never for a key, and a launch code
// needs the scope admin (SDD-007 section 3.11 item 8, T-305).
func TestSecurity_T305_EveryRouteAnswersAKeyAsTheTokenWhileLocked(t *testing.T) {
	t.Parallel()

	a := newAccountHarness(t)
	a.create()

	if _, res := a.signIn(accPassword); res.status != http.StatusOK {
		t.Fatalf("sign in = %d %s", res.status, res.body)
	}

	secret, _, err := auth.NewLocalKeys(a.store.DB(), nil, nil).Store().CreateKey(t.Context(), service.NewKey{
		KeyID: "key_locked0001", UserID: service.InstallationKeyOwner, Name: "k", Scopes: allFour, TTL: keyTTL,
		Now: time.Now(), MaxActive: 1, MaxRecent: 1, Window: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}

	a.acc.Lock()

	checked := 0

	for _, route := range a.vapp.Router.Routes() {
		path := concretePath(strings.TrimSuffix(route.Path, "{$}"), "prj_aaaaaaaaaa")

		for _, accept := range []string{"application/json", "text/html"} {
			call := func(credential string) resp {
				return a.do(req{method: route.Method, path: path, noAuth: true, headers: map[string]string{
					"Authorization": "Bearer " + credential, "Accept": accept,
				}})
			}

			viaKey, viaToken := call(secret), call(canary)
			checked++

			same := viaKey.status == viaToken.status && codeOf(viaKey) == codeOf(viaToken) &&
				viaKey.header.Get("Location") == viaToken.header.Get("Location")
			less := viaKey.status == http.StatusForbidden && codeOf(viaKey) == service.CodeForbidden &&
				(strings.HasPrefix(route.Path, "/auth/account") || route.Path == "/api/v1/system/launch")

			if !same && !less {
				t.Errorf("%s %s (%s): the key got %d %.100s, the token %d %.100s", route.Method, route.Path, accept,
					viaKey.status, viaKey.body, viaToken.status, viaToken.body)
			}
		}
	}

	if checked < 500 || a.acc.State() != "locked" {
		t.Errorf("%d requests were checked and the studio is %s", checked, a.acc.State())
	}
}

// A lock ends the open stream of a key at once, as it ends the local token's (SDD-007 section 3.11 item 8, T-305).
func TestSecurity_T305_ALockEndsTheOpenStreamOfAKey(t *testing.T) {
	t.Parallel()

	a := newAccountHarness(t)
	a.create()

	cookie, res := a.signIn(accPassword)
	if res.status != http.StatusOK {
		t.Fatalf("sign in = %d %s", res.status, res.body)
	}

	k := a.createKey(cookie, `{"name":"script","scopes":["read"]}`)
	ended := a.openStream("/api/v1/approvals/events", k.Secret)

	a.acc.Lock()

	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Error("the stream of a key is open on a locked studio")
	}
}

// openStream opens an event stream with a key and returns a channel that closes when the server ends it.
func (h *harness) openStream(path, secret string) chan struct{} {
	h.t.Helper()

	ctx, cancel := context.WithCancel(h.t.Context())
	h.t.Cleanup(cancel)

	hr, err := http.NewRequestWithContext(ctx, http.MethodGet, h.srv.URL+path, http.NoBody)
	if err != nil {
		h.t.Fatal(err)
	}

	hr.Header.Set("Authorization", "Bearer "+secret)

	res, err := h.srv.Client().Do(hr)
	if err != nil {
		h.t.Fatal(err)
	}

	h.t.Cleanup(func() { _ = res.Body.Close() })

	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		h.t.Fatalf("the stream %s = %d %s", path, res.StatusCode, res.Header.Get("Content-Type"))
	}

	ended := make(chan struct{})

	go func() {
		_, _ = io.Copy(io.Discard, res.Body)

		close(ended)
	}()

	return ended
}

// Every event stream of the registry ends when its key is revoked; a new stream with no rule here fails. A
// recording's events are a file and not a stream (SDD-007 section 3.11 item 11, T-306).
func TestSecurity_T306_EveryEventStreamEndsWhenItsKeyIsRevoked(t *testing.T) {
	t.Parallel()

	h := newHarnessWith(t, events.Options{Revalidate: 40 * time.Millisecond, Heartbeat: 20 * time.Millisecond})
	project := h.newProject("streamed")

	image := h.post("/api/v1/images", `{"name":"streamed","width":100,"height":100}`)
	if image.status != http.StatusOK {
		t.Fatalf("image = %d %s", image.status, image.body)
	}

	imageID, _ := image.json(t)["image_id"].(string)

	// The stream of a chat needs a live session: TestSecurity_T306_TheStreamOfALiveChatEndsWhenItsKeyIsRevoked.
	paths := map[string]string{
		"events.stream":        "/api/v1/projects/" + project + "/events",
		"images.events":        "/api/v1/images/" + imageID + "/events",
		"approvals.events":     "/api/v1/approvals/events",
		"publications.events":  "/api/v1/publications/events",
		"inbox.events":         "/api/v1/inbox/events",
		"recordings.events":    "",
		"chat.sessions.events": "",
	}

	for _, ep := range httpapi.Endpoints {
		if !strings.HasSuffix(ep.Path, "/events") {
			continue
		}

		path, ok := paths[ep.ID]
		if !ok {
			t.Errorf("the stream %s has no rule here", ep.ID)
		}

		if path == "" {
			continue
		}

		secret, id := h.mintKey(allFour, "", keyTTL)
		ended := h.openStream(path, secret)

		if _, err := h.keys.RevokeKey(t.Context(), id, service.InstallationKeyOwner); err != nil {
			t.Fatal(err)
		}

		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			t.Errorf("%s is open after its key was revoked", ep.ID)
		}
	}
}

// The stream of a live chat ends when its key is revoked, like the others, and the session goes on. A key
// limited to another project never opens it (SDD-007 section 3.11 items 5 and 11, T-306).
func TestSecurity_T306_TheStreamOfALiveChatEndsWhenItsKeyIsRevoked(t *testing.T) {
	t.Parallel()

	c := newChatHarnessEvents(t, events.Options{Revalidate: 40 * time.Millisecond, Heartbeat: 20 * time.Millisecond})
	person := c.asPerson(t)
	mine, other := c.createProject(t, "mine"), c.createProject(t, "other")

	profile := `{"command":` + jsonString(fakeAgentBinary(t)) + `,"args":["--mode=mcp"]}`
	if res := c.person(
		t,
		person,
		http.MethodPut,
		"/api/v1/agents/profiles/fake",
		profile,
	); res.status != http.StatusOK {
		t.Fatalf("profile = %d %s", res.status, res.body)
	}

	started := c.person(t, person, http.MethodPost, "/api/v1/projects/"+mine+"/chat/sessions", `{"profile":"fake"}`)
	if started.status != http.StatusCreated {
		t.Fatalf("start = %d %s", started.status, started.body)
	}

	session, _ := started.json(t)["id"].(string)
	path := "/api/v1/chat/sessions/" + session

	foreign, _ := c.mintKey(allFour, other, keyTTL)
	if res := c.asLocalKey(foreign, http.MethodGet, path+"/events", ""); res.status < 400 {
		t.Errorf("a key of another project on the stream = %d", res.status)
	}

	secret, id := c.mintKey(allFour, mine, keyTTL)
	ended := c.openStream(path+"/events", secret)

	if _, err := c.keys.RevokeKey(t.Context(), id, service.InstallationKeyOwner); err != nil {
		t.Fatal(err)
	}

	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Error("the stream of the chat is open after its key was revoked")
	}

	if res := c.get(path); res.status != http.StatusOK || res.json(t)["live"] != true {
		t.Errorf("the session after the revoke = %d %.300s", res.status, res.body)
	}
}

// The value of a key is in no file of the workspace, whatever the key did: not in the database, in its
// write-ahead log or free pages, nor in any other file (SDD-007 section 3.11 item 15, T-307).
func TestSecurity_T307_NoFileOfTheWorkspaceHoldsTheValueOfAKey(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	person := h.session(t)
	k := h.createKey(person, `{"name":"script","scopes":["read","edit","media","render"]}`)
	_, value, _ := strings.Cut(k.Secret, ".")

	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/projects", projectJSON("by a key")},
		{http.MethodPost, "/api/v1/projects", `{"name":`},
		{http.MethodGet, "/api/v1/system", ""},
		{http.MethodGet, "/api/v1/keys", ""},
	} {
		h.asLocalKey(k.Secret, c.method, c.path, c.body)
	}

	h.sendRaw(http.MethodGet, "/auth/launch?code="+k.Secret, "")
	h.sendRaw(http.MethodGet, "/api/v1/projects?token="+k.Secret, "")

	files := 0

	if err := filepath.WalkDir(string(h.dir), func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		files++

		if bytes.Contains(raw, []byte(value)) {
			t.Errorf("%s holds the value of a key", filepath.Base(path))
		}

		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if files < 2 {
		t.Errorf("only %d files were read", files)
	}

	if strings.Contains(h.app.Logs(), value) {
		t.Error("the log holds the value of a key")
	}
}
