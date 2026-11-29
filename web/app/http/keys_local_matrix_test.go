package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
	httpapi "github.com/AlexGalhardo/stuarty/web/app/http"
)

// personOnly are the operations a key never does, whatever scopes it holds: the operations for a person
// (SDD-007 section 3.11 item 5, SDD-000 section 1). A new operation that is for a person must be added here, and
// the test below fails until it is: the answer of the code and this list must agree.
var personOnly = []string{
	"KeyCreate", "KeyList", "KeyRevoke",
	"ApprovalDecide", "ApprovalRuleSet", "ApprovalRuleRemove", "CostCeilingSet",
	"AssetReveal",
	"AgentProfileSet", "AgentProfileRemove", "ChatSessionStart", "ChatSend", "ChatCancel", "ChatAnswerPermission",
	"ChatSessionDelete",
	"RecordingStart", "RecordingResume", "RecordingConfirm", "RecordingDismiss",
	"RecordingProposalDecide", "RecordingUploadBegin", "RecordingUploadChunk", "RecordingUploadFinish",
	"ProviderSignInBegin", "ProviderSignInComplete", "ProviderPriceSet",
	"SocialConnectComplete", "SocialAccountSelect", "SocialPriceSet", "ConnectionRemove",
	"CalendarQuietSet",
}

// keyScopes are the scopes a key of local mode may hold.
var keyScopes = [][]string{
	{"read"}, {"edit"}, {"media"}, {"render"}, {"read", "edit", "media", "render"},
}

// concretePath fills the parameters of a route: the project in a route of projects, a well-formed id in the others.
func concretePath(path, project string) string {
	if strings.Contains(path, "/projects/{id}") {
		path = strings.ReplaceAll(path, "{id}", project)
	}

	for p, v := range map[string]string{
		"{id}": "aaaaaaaaaa", "{job_id}": "job_aaaaaaaaaa", "{asset_id}": "ast_aaaaaaaaaa", "{item_id}": "itm_aaaaaaaaaa",
		"{hash}": "sha256:" + strings.Repeat("0", 64), "{key_id}": "key_0000000001", "{date}": "2026-11-29",
		"{template_id}": "tpl_aaaaaaaaaa", "{request_id}": "apr_aaaaaaaaaa", "{proposal_id}": "prp_aaaaaaaaaa",
		"{delivery_id}": "dlv_aaaaaaaaaa", "{user_id}": "usr_aaaaaaaaaa", "{index}": "1", "{step}": "1", "{track}": "1",
		"{name}": "x", "{slug}": "x", "{key}": "x",
	} {
		path = strings.ReplaceAll(path, p, v)
	}

	return path
}

// keyClass says what an answer tells a key: it was not let in (401), it is not a person (person), it lacks the
// scope (scope), it is held to another project (project), or it went through the authorization (through).
func keyClass(status int, body []byte) string {
	var p struct {
		Code    string         `json:"code"`
		Message string         `json:"message"`
		Details map[string]any `json:"details"`
	}

	_ = json.Unmarshal(body, &p)

	switch {
	case status == http.StatusUnauthorized:
		return "unauthorized"
	case status == http.StatusForbidden && p.Code == service.CodePrivilegedSession:
		return "person"
	case status == http.StatusForbidden && p.Code == service.CodeForbidden &&
		(p.Details["scope"] != nil || strings.Contains(p.Message, " lacks the ")):
		return "scope"
	case status == http.StatusForbidden && p.Code == service.CodeForbidden:
		return "project"
	case status == http.StatusTooManyRequests:
		return "rate"
	}

	return "through"
}

// keyCall sends one request with a key, and reads only as much of the answer as a stream gives.
func (h *harness) keyCall(secret, method, path string) (int, []byte) {
	h.t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var body io.Reader
	if method != http.MethodGet && method != http.MethodDelete {
		body = strings.NewReader(`{}`)
	}

	hr, err := http.NewRequestWithContext(ctx, method, h.srv.URL+path, body)
	if err != nil {
		h.t.Fatal(err)
	}

	hr.Header.Set("Authorization", "Bearer "+secret)

	if body != nil {
		hr.Header.Set("Content-Type", "application/json")
	}

	res, err := h.srv.Client().Do(hr)
	if err != nil {
		return 0, []byte(err.Error())
	}

	defer res.Body.Close()

	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		return res.StatusCode, nil
	}

	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))

	return res.StatusCode, b
}

// What a key may do is decided by its scopes and by the operation, for every operation of the registry and
// every combination of scopes and project limit (SDD-007 section 3.11 item 5). The routes are the rows of
// httpapi.Endpoints and the person-only list: an operation that is in neither is a failure of this test.
func TestSecurity_T301_EveryOperationAgainstEveryKeyOverHTTP(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	mine, other := h.newProject("mine"), h.newProject("other")

	type combo struct {
		scopes  []string
		project string // "none", "own" (the project of the requests) or "other"
		secret  string
	}

	var combos []combo

	for _, scopes := range keyScopes {
		for _, limit := range []string{"none", "own", "other"} {
			project := map[string]string{"none": "", "own": mine, "other": other}[limit]
			secret, _ := h.mintKey(scopes, project, keyTTL)
			combos = append(combos, combo{scopes: scopes, project: limit, secret: secret})
		}
	}

	checked := 0
	failures := map[string]string{}

	defer func() {
		for k, v := range failures {
			t.Errorf("%s (%s)", k, v)
		}
	}()

	for _, ep := range httpapi.Endpoints {
		if ep.Scope == "" || strings.HasPrefix(ep.ID, "docs.") || ep.ID == "mcp.post" || ep.ID == "openapi.get" {
			continue
		}

		if _, ok := service.Scopes[ep.Service]; !ok && ep.Service != "" {
			t.Errorf("%s (%s) has no scope in service.Scopes: it has no rule for a key", ep.ID, ep.Service)

			continue
		}

		person := slices.Contains(personOnly, ep.Service)

		for _, c := range combos {
			has := slices.Contains(c.scopes, ep.Scope) ||
				(ep.AlsoScope != "" && slices.Contains(c.scopes, ep.AlsoScope))
			path := concretePath(ep.FullPath(), mine)

			status, body := h.keyCall(c.secret, ep.Method, path)
			got := keyClass(status, body)
			checked++

			// The binder of the framework checks the body before the handler runs, so a request that is not valid
			// is a 400 before the scope is looked at: what matters over HTTP is that no operation that the key
			// may not do ever runs. The exact class of every operation is TestSecurity_T301_EveryService...
			ran := status >= 200 && status < 400

			var ok bool

			switch {
			case person || !has:
				ok = !ran && got != "unauthorized"
			case c.project == "none":
				ok = got != "unauthorized" && got != "person" && got != "project"
			default:
				ok = got != "unauthorized" && got != "person"
			}

			if !ok {
				failures[ep.Method+" "+ep.FullPath()+": "+got+" for "+strings.Join(c.scopes, "+")+" "+c.project] = string(
					body[:min(len(body), 110)],
				)
			}

			// A key held to another project never succeeds on a route of a project.
			if c.project == "other" && strings.Contains(ep.Path, "/projects/{id}") && status >= 200 && status < 300 {
				t.Errorf("%s %s: a key of another project got %d", ep.Method, ep.FullPath(), status)
			}
		}
	}

	if checked < 1000 {
		t.Errorf("only %d requests were checked", checked)
	}
}

var allFour = []string{"read", "edit", "media", "render"}

// A key limited to a project reaches that project and no other, whatever the way in: a path, a timeline, a
// job, a file, an event stream and a search (SDD-007 section 3.11 item 6, T-302).
func TestSecurity_T302_ALimitedKeyReachesItsProjectAndNoOther(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	a, b := h.newProject("a"), h.newProject("b")
	h.exportedJob(a, "job_aaaaaaaaaa", "succeeded", []byte("A-bytes"))
	h.exportedJob(b, "job_bbbbbbbbbb", "succeeded", []byte("B-bytes"))

	key, _ := h.mintKey(allFour, a, keyTTL)
	call := func(method, path, body string) resp { return h.asLocalKey(key, method, path, body) }

	list := call(http.MethodGet, "/api/v1/projects", "")
	if list.status != http.StatusOK || !strings.Contains(string(list.body), a) ||
		strings.Contains(string(list.body), b) {
		t.Errorf("the list of projects = %d %s", list.status, list.body)
	}

	if res := call(http.MethodGet, "/api/v1/projects/"+a, ""); res.status != http.StatusOK {
		t.Errorf("its own project = %d %s", res.status, res.body)
	}

	// Another project and an id that names nothing get the same refusal.
	nothing := call(http.MethodGet, "/api/v1/projects/prj_zzzzzzzzzz", "")
	foreign := call(http.MethodGet, "/api/v1/projects/"+b, "")

	if foreign.status != http.StatusForbidden || nothing.status != foreign.status ||
		codeOf(nothing) != codeOf(foreign) {
		t.Errorf(
			"another project = %d %s, an id of nothing = %d %s",
			foreign.status,
			foreign.body,
			nothing.status,
			nothing.body,
		)
	}

	for name, c := range map[string]struct{ method, path, body string }{
		"an edit":      {http.MethodPost, "/api/v1/projects/" + b + "/edit", `{"base_revision":0,"operations":[]}`},
		"a trash":      {http.MethodPost, "/api/v1/projects/" + b + "/trash", `{}`},
		"its jobs":     {http.MethodGet, "/api/v1/projects/" + b + "/jobs", ""},
		"its history":  {http.MethodGet, "/api/v1/projects/" + b + "/history", ""},
		"its stream":   {http.MethodGet, "/api/v1/projects/" + b + "/events", ""},
		"a job":        {http.MethodGet, "/api/v1/jobs/job_bbbbbbbbbb", ""},
		"a job file":   {http.MethodGet, "/api/v1/jobs/job_bbbbbbbbbb/file", ""},
		"a job cancel": {http.MethodPost, "/api/v1/jobs/job_bbbbbbbbbb/cancel", `{}`},
	} {
		status, body := h.keyCall(key, c.method, c.path)
		if status >= 200 && status < 400 || strings.Contains(string(body), "B-bytes") {
			t.Errorf("%s of another project = %d %.120s", name, status, body)
		}

		if status == http.StatusUnauthorized {
			t.Errorf("%s: the key itself was refused", name)
		}
	}

	if res := call(http.MethodGet, "/api/v1/jobs/job_aaaaaaaaaa/file", ""); res.status != http.StatusOK ||
		string(res.body) != "A-bytes" {
		t.Errorf("the file of its own job = %d %s", res.status, res.body)
	}

	// The search of the library is held to the project in the Service (library.Search takes the project of the
	// caller: TestSearchProjectKeysSeeTheirProjectAndTheWorkspace), and the listing of projects above is the
	// one the harness has; the harness keeps no library.
}

// A key limited to a project that is deleted for good is an unknown key and is no longer listed (3.11 item 12).
func TestSecurity_T302_AKeyOfADeletedProjectIsRefused(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	secret := h.mintKeyOfADeletedProject(t)

	if res := h.asLocalKey(secret, http.MethodGet, "/api/v1/projects", ""); res.status != http.StatusUnauthorized {
		t.Errorf("the key of a deleted project = %d %s", res.status, res.body)
	}

	if list := h.asPerson(
		http.MethodGet,
		"/api/v1/keys",
		"",
		h.session(t),
	); strings.Contains(
		string(list.body),
		`"key_id"`,
	) {
		t.Errorf("the key is still listed: %s", list.body)
	}
}
