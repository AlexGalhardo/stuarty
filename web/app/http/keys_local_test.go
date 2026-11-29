package httpapi_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/agenthost"
	"github.com/AlexGalhardo/stuarty/web/app/auth"
	"github.com/AlexGalhardo/stuarty/web/app/events"
	httpapi "github.com/AlexGalhardo/stuarty/web/app/http"

	vauth "github.com/AlexGalhardo/vukem/auth"
)

// The API keys of local mode (SDD-007 section 3.11, threats T-300 to T-309).

// authTokens is the token store of the keys, as the key store builds it.
func authTokens(h *harness) *vauth.Tokens {
	tokens := vauth.NewTokens(h.store.DB())
	tokens.Prefix = auth.KeyPrefix
	tokens.Now = h.skew.now

	return tokens
}

// asPerson is a request of a browser that holds the cookie, from its own origin.
func (h *harness) asPerson(method, path, body, cookie string) resp {
	h.t.Helper()

	return h.do(req{method: method, path: path, body: body, noAuth: true, headers: map[string]string{
		"Cookie": cookie, "Origin": h.srv.URL, "Sec-Fetch-Site": "same-origin", "Content-Type": "application/json",
	}})
}

// asLocalKey is a request that carries a key and nothing else.
func (h *harness) asLocalKey(secret, method, path, body string) resp {
	h.t.Helper()

	return h.do(req{method: method, path: path, body: body, noAuth: true, headers: bearer(secret)})
}

// createKey is what a person does: a key made from a privileged session.
func (h *harness) createKey(cookie, body string) keyBody {
	h.t.Helper()

	res := h.asPerson(http.MethodPost, "/api/v1/keys", body, cookie)
	if res.status != http.StatusCreated {
		h.t.Fatalf("KeyCreate(%s) = %d %s", body, res.status, res.body)
	}

	var out keyBody
	if err := json.Unmarshal(res.body, &out); err != nil {
		h.t.Fatal(err)
	}

	return out
}

var keyCounter atomic.Int64

// mintKey makes a key in the store, outside the limits of creation, for the tests that need many.
func (h *harness) mintKey(scopes []string, project string, ttl time.Duration) (secret, id string) {
	h.t.Helper()

	id = fmt.Sprintf("key_%010d", keyCounter.Add(1))

	secret, _, err := h.keys.CreateKey(context.Background(), service.NewKey{
		KeyID: id, UserID: service.InstallationKeyOwner, Name: "script", Scopes: scopes, ProjectID: project, TTL: ttl,
		Now: h.skew.now(), MaxActive: 1000, MaxRecent: 1000, Window: time.Hour,
	})
	if err != nil {
		h.t.Fatal(err)
	}

	return secret, id
}

const keyTTL = 30 * 24 * time.Hour

func codeOf(r resp) string {
	var p struct {
		Code string `json:"code"`
	}

	_ = json.Unmarshal(r.body, &p)

	return p.Code
}

func errCode(err error) string {
	if se, ok := errors.AsType[*service.Error](err); ok {
		return se.Code
	}

	return "<" + fmt.Sprint(err) + ">"
}

// A person in a privileged session makes, lists and revokes keys; the same person in a session that is not
// privileged (a launch with no launcher secret) does not (3.11 item 1).
func TestSecurity_T300_OnlyAPersonInAPrivilegedSessionManagesKeys(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	person := h.session(t)

	created := h.asPerson(http.MethodPost, "/api/v1/keys",
		`{"name":"script","scopes":["read","edit"],"expires_in_days":30}`, person)
	if created.status != http.StatusCreated || created.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("create = %d %s (%v)", created.status, created.body, created.header)
	}

	var key keyBody
	if err := json.Unmarshal(created.body, &key); err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(key.Secret, auth.KeyPrefix) || !strings.HasPrefix(key.Key.KeyID, "key_") {
		t.Fatalf("the key = %+v", key)
	}

	list := h.asPerson(http.MethodGet, "/api/v1/keys", "", person)
	if list.status != http.StatusOK || !strings.Contains(string(list.body), key.Key.KeyID) ||
		strings.Contains(string(list.body), key.Secret) {
		t.Fatalf("list = %d %s", list.status, list.body)
	}

	if res := h.asPerson(http.MethodDelete, "/api/v1/keys/"+key.Key.KeyID, "", person); res.status != http.StatusOK ||
		!strings.Contains(string(res.body), `"revoked_at":"`) {
		t.Fatalf("revoke = %d %s", res.status, res.body)
	}

	plain := h.sessionWith(t, "")

	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/keys", `{"name":"x","scopes":["read"]}`},
		{http.MethodGet, "/api/v1/keys", ""},
		{http.MethodDelete, "/api/v1/keys/" + key.Key.KeyID, ""},
	} {
		res := h.asPerson(c.method, c.path, c.body, plain)
		if res.status != http.StatusForbidden || codeOf(res) != service.CodePrivilegedSession {
			t.Errorf("a session that is not privileged: %s %s = %d %s", c.method, c.path, res.status, res.body)
		}
	}
}

// Nobody else manages keys: not the local token, a key, the CLI, an MCP client, the remote client, a hosted
// agent, a page of another origin or a request to another host, and a refused call changes nothing (3.11 item 1).
func TestSecurity_T300_NoOtherCallerManagesKeys(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	person := h.session(t)
	mine := h.createKey(person, `{"name":"mine","scopes":["read","edit","media","render"]}`)

	calls := []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/keys", `{"name":"new","scopes":["read"]}`},
		{http.MethodGet, "/api/v1/keys", ""},
		{http.MethodDelete, "/api/v1/keys/" + mine.Key.KeyID, ""},
	}

	callers := map[string]map[string]string{
		"the local token":        bearer(canary),
		"the token with a name":  {"Authorization": "Bearer " + canary, auth.ClientHeader: "claude-code"},
		"a key with every scope": bearer(mine.Secret),
	}

	for name, headers := range callers {
		for _, c := range calls {
			res := h.do(req{method: c.method, path: c.path, body: c.body, noAuth: true, headers: headers})
			if res.status != http.StatusForbidden || codeOf(res) != service.CodePrivilegedSession {
				t.Errorf("%s: %s %s = %d %s", name, c.method, c.path, res.status, res.body)
			}
		}
	}

	// The cookie of the person on a request that is not the person's: another origin and another host.
	for name, extra := range map[string]map[string]string{
		"another origin":    {"Origin": "http://evil.example"},
		"a null origin":     {"Origin": "null"},
		"a cross-site page": {"Sec-Fetch-Site": "cross-site"},
	} {
		headers := map[string]string{"Cookie": person, "Origin": h.srv.URL, "Sec-Fetch-Site": "same-origin"}
		maps.Copy(headers, extra)

		for _, c := range calls {
			if res := h.do(
				req{method: c.method, path: c.path, body: c.body, noAuth: true, headers: headers},
			); res.status != http.StatusForbidden ||
				codeOf(res) != service.CodeForbidden {
				t.Errorf("%s: %s %s = %d %s", name, c.method, c.path, res.status, res.body)
			}
		}
	}

	if res := h.do(req{
		method: http.MethodPost, path: "/api/v1/keys", body: calls[0].body, noAuth: true, host: "evil.example",
		headers: map[string]string{"Cookie": person, "Origin": h.srv.URL},
	}); res.status != http.StatusForbidden {
		t.Errorf("another host = %d %s", res.status, res.body)
	}

	// The callers that reach the Service without HTTP: the CLI in process, the stdio and HTTP MCP server, the
	// remote client of the CLI, a key, and the session token of a hosted agent. Whatever scopes they hold.
	agent := auth.AgentCaller(
		agenthost.Grant{SessionID: "cht_1", ProjectID: "prj_1", Scopes: agenthost.GrantScopes()},
		false,
	)

	for name, c := range map[string]service.Caller{
		"the CLI":          {Actor: "local:cli", Scopes: service.AllScopes},
		"the MCP server":   {Actor: "local:mcp", Scopes: service.AllScopes},
		"the remote CLI":   {Actor: "local:remote", Scopes: service.AllScopes},
		"a key":            {Actor: "key:key_0000000001", Scopes: []string{"read", "edit", "media", "render"}},
		"a caller of none": {Actor: "local:api"},
		"a hosted agent":   agent,
	} {
		ctx := service.WithCaller(t.Context(), c)

		if _, err := h.svc.KeyCreate(
			ctx,
			service.KeyCreateRequest{Name: "x", Scopes: []string{"read"}},
		); errCode(
			err,
		) != service.CodePrivilegedSession {
			t.Errorf("%s: KeyCreate = %v", name, err)
		}

		if _, err := h.svc.KeyList(ctx, service.KeyListRequest{}); errCode(err) != service.CodePrivilegedSession {
			t.Errorf("%s: KeyList = %v", name, err)
		}

		if _, err := h.svc.KeyRevoke(
			ctx,
			service.KeyRevokeRequest{KeyID: mine.Key.KeyID},
		); errCode(
			err,
		) != service.CodePrivilegedSession {
			t.Errorf("%s: KeyRevoke = %v", name, err)
		}
	}

	// A call with no caller at all is unauthorized, not a person.
	if _, err := h.svc.KeyList(t.Context(), service.KeyListRequest{}); errCode(err) != service.CodeUnauthorized {
		t.Errorf("no caller: KeyList = %v", err)
	}

	// Nothing changed: the one key is still the one key, and it still works.
	list := h.asPerson(http.MethodGet, "/api/v1/keys", "", person)
	if strings.Count(string(list.body), `"key_id"`) != 1 || strings.Contains(string(list.body), `"revoked_at":"`) {
		t.Errorf("the keys changed: %s", list.body)
	}

	if res := h.asLocalKey(mine.Secret, http.MethodGet, "/api/v1/projects", ""); res.status != http.StatusOK {
		t.Errorf("the key stopped working: %d %s", res.status, res.body)
	}
}

// A key is accepted in the Authorization header only (3.11 item 7).
func TestSecurity_T303_AKeyIsAcceptedOnlyInTheAuthorizationHeader(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	k := h.createKey(h.session(t), `{"name":"script","scopes":["read","edit"]}`)

	if res := h.asLocalKey(k.Secret, http.MethodGet, "/api/v1/projects", ""); res.status != http.StatusOK {
		t.Fatalf("the key in the header = %d %s", res.status, res.body)
	}

	// A key in a query string is refused before it is looked at, whatever the parameter is called.
	for _, name := range []string{"token", "key", "access_token", "api_key"} {
		res := h.do(req{path: "/api/v1/projects?" + name + "=" + k.Secret, noAuth: true})
		if res.status != http.StatusBadRequest || codeOf(res) != "E_VALIDATION" {
			t.Errorf("?%s= = %d %s", name, res.status, res.body)
		}

		both := h.asLocalKey(k.Secret, http.MethodGet, "/api/v1/projects?"+name+"="+k.Secret, "")
		if both.status != http.StatusBadRequest || strings.Contains(string(both.body), k.Secret) {
			t.Errorf("?%s= with the header = %d %s", name, both.status, both.body)
		}
	}

	// A parameter of another name, a cookie, a body and the launch code are no credential.
	for name, r := range map[string]req{
		"a query parameter": {path: "/api/v1/projects?other=" + k.Secret},
		"a cookie":          {path: "/api/v1/projects", headers: map[string]string{"Cookie": auth.LocalCookieName(h.port) + "=" + k.Secret}},
		"another cookie":    {path: "/api/v1/projects", headers: map[string]string{"Cookie": "token=" + k.Secret}},
		"a body": {
			method: http.MethodPost, path: "/api/v1/projects", body: `{"key":"` + k.Secret + `","name":"x"}`,
		},
		"a header of another name": {path: "/api/v1/projects", headers: map[string]string{"X-Api-Key": k.Secret}},
		"the basic scheme": {
			path: "/api/v1/projects", headers: map[string]string{"Authorization": "Basic " + k.Secret},
		},
	} {
		r.noAuth = true

		if res := h.do(r); res.status != http.StatusUnauthorized {
			t.Errorf("%s = %d %s", name, res.status, res.body)
		}
	}

	launch := h.do(req{
		path: "/auth/launch?code=" + k.Secret, noAuth: true, headers: map[string]string{"Sec-Fetch-Site": "none"},
	})
	if launch.status == http.StatusSeeOther || launch.header.Get("Set-Cookie") != "" {
		t.Errorf("a key as the launch code = %d, set-cookie %q", launch.status, launch.header.Get("Set-Cookie"))
	}

	// A wrong key is not rescued by a valid cookie: there is no fall back (3.7 item 1).
	person := h.session(t)
	wrong := k.Secret[:len(k.Secret)-1] + "0"

	if wrong == k.Secret {
		wrong = k.Secret[:len(k.Secret)-1] + "1"
	}

	res := h.do(req{path: "/api/v1/projects", noAuth: true, headers: map[string]string{
		"Authorization": "Bearer " + wrong, "Cookie": person,
	}})
	if res.status != http.StatusUnauthorized {
		t.Errorf("a wrong key with a valid cookie = %d %s", res.status, res.body)
	}
}

// A key reaches the API and the MCP endpoint only: not a page, a static file, the docs or the account routes
// (3.11 item 7).
func TestSecurity_T303_AKeyReachesTheAPIAndMCPOnly(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	k := h.createKey(h.session(t), `{"name":"script","scopes":["read","edit","media","render"]}`)

	for _, path := range []string{
		"/api/v1/projects", "/openapi.json",
	} {
		if res := h.asLocalKey(k.Secret, http.MethodGet, path, ""); res.status != http.StatusOK {
			t.Errorf("GET %s = %d %s", path, res.status, res.body)
		}
	}

	mcpCall := h.do(req{
		method: http.MethodPost, path: "/mcp", noAuth: true,
		body: `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26",` +
			`"capabilities":{},"clientInfo":{"name":"script","version":"1"}}}`,
		headers: map[string]string{
			"Authorization": "Bearer " + k.Secret, "Accept": "application/json, text/event-stream",
		},
	})
	if mcpCall.status != http.StatusOK {
		t.Errorf("POST /mcp = %d %s", mcpCall.status, mcpCall.body)
	}

	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/"},
		{http.MethodGet, "/projects"},
		{http.MethodGet, "/settings"},
		{http.MethodGet, "/api/docs"},
		{http.MethodGet, "/auth/account"},
		{http.MethodGet, "/assets/x.js"},
		{http.MethodGet, "/api/v1/../projects"},
		{http.MethodGet, "/api/v1/./projects"},
		{http.MethodPost, "/auth/account/login"},
	} {
		res := h.do(req{method: c.method, path: c.path, noAuth: true, headers: map[string]string{
			"Authorization": "Bearer " + k.Secret, "Accept": "text/html",
		}})
		if res.status == http.StatusOK || res.status == http.StatusCreated {
			t.Errorf("a key on %s %s = %d", c.method, c.path, res.status)
		}

		if strings.Contains(string(res.body), "<html") && res.status < 300 {
			t.Errorf("a key was served the page %s", c.path)
		}
	}

	// The page is refused with the answer of a real credential that is not for the route, so the local token
	// is the one that opens it.
	if res := h.do(req{
		path: "/api/docs", noAuth: true,
		headers: map[string]string{"Authorization": "Bearer " + k.Secret},
	}); res.status != http.StatusForbidden {
		t.Errorf("the docs for a key = %d %.100s", res.status, res.body)
	}

	if res := h.do(req{path: "/api/docs"}); res.status != http.StatusOK {
		t.Errorf("the docs for the token = %d", res.status)
	}
}

// Every key that is refused gets the same answer, whatever the reason: the answer is an oracle for nothing
// (3.11 item 7).
func TestSecurity_T303_EveryRefusedKeyGetsTheSameAnswer(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	ctx := t.Context()

	good, _ := h.mintKey([]string{"read"}, "", keyTTL)
	revoked, revokedID := h.mintKey([]string{"read"}, "", keyTTL)
	expired, _ := h.mintKey([]string{"read"}, "", time.Hour)
	otherMode := h.mintKeyOfAUser(t)
	deleted := h.mintKeyOfADeletedProject(t)

	if _, err := h.keys.RevokeKey(ctx, revokedID, service.InstallationKeyOwner); err != nil {
		t.Fatal(err)
	}

	h.skew.advance(2 * time.Hour)

	if res := h.asLocalKey(good, http.MethodGet, "/api/v1/projects", ""); res.status != http.StatusOK {
		t.Fatalf("the good key = %d %s", res.status, res.body)
	}

	id, _, _ := strings.Cut(strings.TrimPrefix(good, auth.KeyPrefix), ".")

	wrongSecret := auth.KeyPrefix + id + "." + strings.Repeat("0", 26)
	unknown := auth.KeyPrefix + strings.Repeat("0", len(id)) + "." + strings.Repeat("0", 26)

	var first resp

	for name, secret := range map[string]string{
		"a wrong secret": wrongSecret, "an unknown id": unknown, "a revoked key": revoked, "an expired key": expired,
		"a key of the other mode": otherMode, "a key of a deleted project": deleted,
		"no id": auth.KeyPrefix, "no secret": auth.KeyPrefix + id + ".", "no dot": auth.KeyPrefix + id,
		"another prefix": "vvx_" + id + "." + strings.Repeat("0", 26),
	} {
		res := h.asLocalKey(secret, http.MethodGet, "/api/v1/projects", "")
		if res.status != http.StatusUnauthorized || res.header.Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("%s = %d %s", name, res.status, res.body)
		}

		if first.body == nil {
			first = res

			continue
		}

		if withoutRequestID(res.body) != withoutRequestID(first.body) {
			t.Errorf("%s answers %s, another refusal answered %s", name, res.body, first.body)
		}
	}
}

// withoutRequestID is an answer with the one member that is different for every request left out.
func withoutRequestID(body []byte) string {
	var m map[string]any
	if json.Unmarshal(body, &m) != nil {
		return string(body)
	}

	delete(m, "request_id")

	out, err := json.Marshal(m)
	if err != nil {
		return string(body)
	}

	return string(out)
}

// mintKeyOfAUser makes a key the way network mode does: a token of a user and the row of that user.
func (h *harness) mintKeyOfAUser(t *testing.T) string {
	t.Helper()

	return h.mintRawKey(t, "usr_0000000001", "", "key_userkey001")
}

// mintKeyOfADeletedProject makes a key limited to a project and then deletes the project for good.
func (h *harness) mintKeyOfADeletedProject(t *testing.T) string {
	t.Helper()

	project := h.newProject("to be deleted")
	secret, _ := h.mintKey([]string{"read"}, project, keyTTL)
	person := h.session(t)

	if res := h.asPerson(
		http.MethodPost,
		"/api/v1/projects/"+project+"/trash",
		`{}`,
		person,
	); res.status != http.StatusOK {
		t.Fatalf("trash = %d %s", res.status, res.body)
	}

	if res := h.asPerson(
		http.MethodPost,
		"/api/v1/trash/empty",
		`{"project_id":"`+project+`"}`,
		person,
	); res.status != http.StatusOK {
		t.Fatalf("empty = %d %s", res.status, res.body)
	}

	return secret
}

// mintRawKey writes a token and a key row with the owner given, as another mode's store would.
func (h *harness) mintRawKey(t *testing.T, owner, project, keyID string) string {
	t.Helper()

	tokens := authTokens(h)
	secret, tok, err := tokens.Create(t.Context(), owner, "raw", []string{"read", "edit"}, keyTTL)
	if err != nil {
		t.Fatal(err)
	}

	var projectArg any
	if project != "" {
		projectArg = project
	}

	if _, err := h.store.DB().ExecContext(t.Context(),
		`INSERT INTO api_keys (id, token_id, user_id, project_id, name, created_ms) VALUES (?, ?, ?, ?, 'raw', 0)`,
		keyID, tok.ID, owner, projectArg); err != nil {
		t.Fatal(err)
	}

	return secret
}

// Only the hash of a key is stored, and its value is shown once (3.11 item 2).
func TestSecurity_T307_OnlyTheHashOfAKeyIsStoredAndTheValueIsShownOnce(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	person := h.session(t)
	k := h.createKey(person, `{"name":"script","scopes":["read"]}`)
	_, secretPart, _ := strings.Cut(k.Secret, ".")

	for _, needle := range []string{k.Secret, secretPart} {
		if where := h.databaseHolds(t, needle); where != "" {
			t.Errorf("the value of the key is stored in %s", where)
		}
	}

	var hash string
	if err := h.store.DB().QueryRowContext(t.Context(), `SELECT hash FROM access_tokens WHERE user_id = ?`,
		service.InstallationKeyOwner).Scan(&hash); err != nil || len(hash) != 64 {
		t.Errorf("the hash = %q, %v", hash, err)
	}

	// Never again: not in the list, not in the answer of a revoke, not in a read of the project.
	for _, res := range []resp{
		h.asPerson(http.MethodGet, "/api/v1/keys", "", person),
		h.asPerson(http.MethodDelete, "/api/v1/keys/"+k.Key.KeyID, "", person),
		h.asPerson(http.MethodGet, "/api/v1/keys", "", person),
	} {
		body := string(res.body)
		if strings.Contains(body, secretPart) || strings.Contains(body, hash) || strings.Contains(body, `"hash"`) ||
			strings.Contains(body, `"secret"`) {
			t.Errorf("a read of the keys shows the value or the hash: %s", body)
		}
	}
}

// databaseHolds names the table and the column where the needle is stored in clear, or "".
func (h *harness) databaseHolds(t *testing.T, needle string) string {
	t.Helper()

	for _, name := range h.tableNames(t) {
		if column := h.columnHolding(t, name, needle); column != "" {
			return name + "." + column
		}
	}

	return ""
}

func (h *harness) tableNames(t *testing.T) []string {
	t.Helper()

	rows, err := h.store.DB().QueryContext(
		t.Context(), `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}

	defer rows.Close()

	var names []string

	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}

		names = append(names, n)
	}

	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	return names
}

// columnHolding is the column of a table that holds the needle in a row, or "".
func (h *harness) columnHolding(t *testing.T, table, needle string) string {
	t.Helper()

	rows, err := h.store.DB().QueryContext(t.Context(), `SELECT * FROM "`+table+`"`)
	if err != nil {
		return "" // a virtual table that the plain query cannot read holds no key
	}

	defer rows.Close()

	cols, _ := rows.Columns()

	for rows.Next() {
		values := make([]any, len(cols))
		for i := range values {
			values[i] = new(sql.RawBytes)
		}

		if err := rows.Scan(values...); err != nil {
			return ""
		}

		for i, v := range values {
			if raw, ok := v.(*sql.RawBytes); ok && strings.Contains(string(*raw), needle) {
				return cols[i]
			}
		}
	}

	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	return ""
}

// The value of a key is in no log, error, history, audit, event, list, document or URL, however the key was
// used or misused (3.11 item 15).
func TestSecurity_T307_NoCanaryKeyAppearsAnywhere(t *testing.T) {
	t.Parallel()

	h := newHarnessWith(t, events.Options{})
	person := h.session(t)
	k := h.createKey(person, `{"name":"script","scopes":["read","edit","media","render"]}`)
	_, secretPart, _ := strings.Cut(k.Secret, ".")
	wrong := k.Secret[:len(k.Secret)-2] + "zz"

	seen := []resp{}

	use := func(secret string) {
		for _, c := range []struct{ method, path, body string }{
			{http.MethodGet, "/api/v1/projects", ""},
			{http.MethodPost, "/api/v1/projects", projectJSON("by a key")},
			{http.MethodGet, "/api/v1/projects?cursor=" + secretPart[:6], ""},
			{http.MethodPost, "/api/v1/projects", `{"name":`},
			{http.MethodGet, "/api/v1/keys", ""},
			{http.MethodGet, "/api/v1/history", ""},
			{http.MethodGet, "/api/v1/audit", ""},
			{http.MethodGet, "/api/v1/system", ""},
			{http.MethodGet, "/openapi.json", ""},
			{http.MethodGet, "/api/v1/projects/prj_aaaaaaaaaa", ""},
		} {
			seen = append(seen, h.asLocalKey(secret, c.method, c.path, c.body))
		}
	}

	use(k.Secret)
	use(wrong)

	// What the person sees afterwards: the keys, the history, the audit and the system report.
	for _, path := range []string{"/api/v1/keys", "/api/v1/history", "/api/v1/audit", "/api/v1/system"} {
		seen = append(seen, h.get(path))
	}

	for i, res := range seen {
		for _, s := range []string{k.Secret, secretPart, wrong} {
			if strings.Contains(string(res.body), s) {
				t.Errorf("answer %d holds the value of a key: %.200s", i, res.body)
			}

			for name, values := range res.header {
				if strings.Contains(strings.Join(values, ","), s) {
					t.Errorf("answer %d holds the value of a key in %s", i, name)
				}
			}
		}
	}

	logs := h.app.Logs()
	for _, s := range []string{k.Secret, secretPart, wrong} {
		if strings.Contains(logs, s) {
			t.Errorf("the log holds the value of a key")
		}
	}
}

// At most 25 keys are live and at most 10 are made in an hour, and the count and the insert are one step
// (3.11 item 4).
func TestSecurity_T308_KeysAreLimitedInNumberAndInRate(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	person := h.session(t)

	create := func() resp {
		return h.asPerson(http.MethodPost, "/api/v1/keys", `{"name":"k","scopes":["read"]}`, person)
	}

	for range 10 {
		if res := create(); res.status != http.StatusCreated {
			t.Fatalf("create = %d %s", res.status, res.body)
		}
	}

	over := create()

	var detail struct {
		Details map[string]any `json:"details"`
	}

	_ = json.Unmarshal(over.body, &detail)

	if over.status != http.StatusTooManyRequests || codeOf(over) != service.CodeRateLimited ||
		detail.Details["limit"] != "keys_created_per_hour" || detail.Details["retry_after"] == nil {
		t.Fatalf("the eleventh in an hour = %d %s", over.status, over.body)
	}

	for batch := range 2 {
		h.skew.advance(61 * time.Minute)

		n := 10
		if batch == 1 {
			n = 5
		}

		for range n {
			if res := create(); res.status != http.StatusCreated {
				t.Fatalf("create = %d %s", res.status, res.body)
			}
		}
	}

	h.skew.advance(61 * time.Minute)

	full := create()
	_ = json.Unmarshal(full.body, &detail)

	if full.status != http.StatusUnprocessableEntity || codeOf(full) != "E_LIMIT_EXCEEDED" ||
		detail.Details["limit"] != "keys" || fmt.Sprint(detail.Details["ceiling"]) != "25" {
		t.Fatalf("the twenty-sixth = %d %s", full.status, full.body)
	}

	// Revoking one makes room for one.
	list := h.asPerson(http.MethodGet, "/api/v1/keys", "", person)

	var all struct {
		Keys []struct {
			KeyID string `json:"key_id"`
		} `json:"keys"`
	}

	if err := json.Unmarshal(list.body, &all); err != nil || len(all.Keys) != 25 {
		t.Fatalf("list = %s, %v", list.body, err)
	}

	if res := h.asPerson(
		http.MethodDelete,
		"/api/v1/keys/"+all.Keys[0].KeyID,
		"",
		person,
	); res.status != http.StatusOK {
		t.Fatalf("revoke = %d %s", res.status, res.body)
	}

	if res := create(); res.status != http.StatusCreated {
		t.Fatalf("after a revoke = %d %s", res.status, res.body)
	}
}

// Concurrent creations all pass the limit together unless the count and the insert are one step.
func TestSecurity_T308_ConcurrentCreationsStayWithinTheLimits(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	person := h.session(t)

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		statuses = map[int]int{}
	)

	for range 40 {
		wg.Go(func() {
			res := h.asPerson(http.MethodPost, "/api/v1/keys", `{"name":"k","scopes":["read"]}`, person)

			mu.Lock()
			statuses[res.status]++
			mu.Unlock()
		})
	}

	wg.Wait()

	if statuses[http.StatusCreated] != 10 || statuses[http.StatusTooManyRequests] != 30 {
		t.Errorf("statuses of 40 concurrent creations: %v, want 10 created and 30 refused", statuses)
	}
}

// Each key has its own buckets: a script that floods spends its own, never the browser's, the token's or
// another key's (3.11 item 9).
func TestSecurity_T308_EachKeyHasItsOwnBuckets(t *testing.T) {
	t.Parallel()

	h := newHarnessLimited(t, events.Options{}, nil, httpapi.RateLimits{PerCredential: 5})
	person := h.session(t)
	flood, _ := h.mintKey([]string{"read"}, "", keyTTL)
	quiet, _ := h.mintKey([]string{"read"}, "", keyTTL)

	var refused int

	for range 70 {
		if h.asLocalKey(flood, http.MethodGet, "/api/v1/projects", "").status == http.StatusTooManyRequests {
			refused++
		}
	}

	if refused == 0 {
		t.Fatal("a key that floods was never refused")
	}

	for name, res := range map[string]resp{
		"another key":   h.asLocalKey(quiet, http.MethodGet, "/api/v1/projects", ""),
		"the token":     h.get("/api/v1/projects"),
		"the person":    h.asPerson(http.MethodGet, "/api/v1/projects", "", person),
		"the same key":  h.asLocalKey(flood, http.MethodGet, "/api/v1/projects", ""),
		"the key again": h.asLocalKey(flood, http.MethodGet, "/api/v1/projects", ""),
	} {
		want := http.StatusOK
		if strings.HasPrefix(name, "the same") || name == "the key again" {
			want = http.StatusTooManyRequests
		}

		if res.status != want {
			t.Errorf("%s = %d %s, want %d", name, res.status, res.body, want)
		}
	}
}
