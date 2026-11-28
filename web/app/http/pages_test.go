package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/web/app/events"

	vukem "github.com/AlexGalhardo/vukem"
)

// manifest stands in for the output of `vite build`, which the Go tests do not run.
const manifest = `{
	"resources/js/app.tsx": {"file": "assets/app.js", "src": "resources/js/app.tsx", "isEntry": true, "css": ["assets/app.css"]},
	"resources/js/editor.tsx": {"file": "assets/editor.js", "src": "resources/js/editor.tsx", "isEntry": true},
	"resources/css/app.css": {"file": "assets/app.css", "src": "resources/css/app.css", "isEntry": true}
}`

func pagesHarness(t *testing.T) *harness {
	t.Helper()

	built := fstest.MapFS{"build/.vite/manifest.json": {Data: []byte(manifest)}}

	return newHarnessWith(t, events.Options{}, vukem.WithVite(built))
}

// cookie logs in the way the browser does: a launch code redeemed at /auth/launch.
func cookie(h *harness) string {
	h.t.Helper()

	code := h.do(req{method: http.MethodPost, path: "/api/v1/system/launch", headers: launcherHeaders(launcherSecret)})
	if code.status != http.StatusOK {
		h.t.Fatalf("launch = %d %s", code.status, code.body)
	}

	u, err := url.Parse(code.json(h.t)["url"].(string))
	if err != nil {
		h.t.Fatal(err)
	}

	res := h.do(req{path: "/auth/launch?" + u.RawQuery, noAuth: true})
	if res.status != http.StatusSeeOther {
		h.t.Fatalf("redeem = %d %s", res.status, res.body)
	}

	for _, c := range (&http.Response{Header: res.header}).Cookies() {
		return c.Name + "=" + c.Value
	}

	h.t.Fatal("no session cookie")

	return ""
}

func TestPages(t *testing.T) {
	h := pagesHarness(t)
	ck := cookie(h)
	page := func(path string) resp {
		return h.do(req{path: path, noAuth: true, headers: map[string]string{"Cookie": ck}})
	}

	robots := h.do(req{path: "/robots.txt", noAuth: true})
	if robots.status != http.StatusOK || !strings.Contains(string(robots.body), "User-agent") {
		t.Errorf("robots.txt = %d %s", robots.status, robots.body)
	}

	// The application opens on the dashboard (RF-310).
	home := page("/")
	if home.status != http.StatusOK || !strings.Contains(string(home.body), `Dashboard\/Home`) {
		t.Errorf("/ = %d, want the dashboard home", home.status)
	}

	// The standalone video editor (epic 105), the sound editor (epic 118) and the recording studio (epic 117)
	// have their own pages, not the empty state of a section.
	for path, component := range map[string]string{
		"/edit-video": `EditVideo\/Index`,
		"/edit-sound": `EditSound\/Index`,
		"/record":     `Record\/Index`,
	} {
		res := page(path)
		if res.status != http.StatusOK || !strings.Contains(string(res.body), component) ||
			strings.Contains(string(res.body), `Dashboard\/Section`) {
			t.Errorf("%s = %d, want the page %s", path, res.status, component)
		}
	}

	// The publishing calendar has its own page (epic 20).
	if res := page("/publish"); res.status != http.StatusOK || !strings.Contains(string(res.body), `Publish\/Index`) ||
		strings.Contains(string(res.body), `Dashboard\/Section`) {
		t.Errorf("/publish = %d, want the calendar page", res.status)
	}

	// Write has its own page (epic 17).
	if res := page("/write"); res.status != http.StatusOK || !strings.Contains(string(res.body), `Write\/Index`) {
		t.Errorf("/write = %d, want the writing page", res.status)
	}

	// The Connections section has its own page (epic 04).
	if res := page(
		"/connections",
	); res.status != http.StatusOK ||
		!strings.Contains(string(res.body), `Connections\/Index`) {
		t.Errorf("/connections = %d, want the connections page", res.status)
	}

	// The redirect address of the sign-in to a social network is a page (epic 18).
	if res := page("/social/callback"); res.status != http.StatusOK ||
		!strings.Contains(string(res.body), `Social\/Callback`) {
		t.Errorf("/social/callback = %d, want the callback page", res.status)
	}

	// Edit Image has its own pages (epic 28): the list, and the editor of a document whose id has the shape of one.
	if res := page("/edit-image"); res.status != http.StatusOK ||
		!strings.Contains(string(res.body), `EditImage\/Index`) {
		t.Errorf("/edit-image = %d, want the image list page", res.status)
	}

	if res := page("/edit-image/img_0123456789"); res.status != http.StatusOK ||
		!strings.Contains(string(res.body), `EditImage\/Show`) ||
		!strings.Contains(string(res.body), `"imageId":"img_0123456789"`) {
		t.Errorf("/edit-image/img_0123456789 = %d, want the editor page", res.status)
	}

	for _, p := range []string{"/edit-image/not-an-id", "/edit-image/img_0123", "/edit-image/IMG_0123456789"} {
		if res := page(p); res.status != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", p, res.status)
		}
	}

	// Edit Sound has its own pages (epic 118): the list, and the editor of a document whose id has the shape of one.
	if res := page("/edit-sound"); res.status != http.StatusOK ||
		!strings.Contains(string(res.body), `EditSound\/Index`) {
		t.Errorf("/edit-sound = %d, want the sound list page", res.status)
	}

	if res := page("/edit-sound/aud_0123456789"); res.status != http.StatusOK ||
		!strings.Contains(string(res.body), `EditSound\/Show`) ||
		!strings.Contains(string(res.body), `"audioId":"aud_0123456789"`) {
		t.Errorf("/edit-sound/aud_0123456789 = %d, want the editor page", res.status)
	}

	for _, p := range []string{"/edit-sound/not-an-id", "/edit-sound/aud_0123", "/edit-sound/AUD_0123456789"} {
		if res := page(p); res.status != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", p, res.status)
		}
	}

	// The teleprompter of a project has its own page (epic 66): the id has the shape of a project's.
	if res := page("/projects/prj_7k2m9x4q1b/teleprompter"); res.status != http.StatusOK ||
		!strings.Contains(string(res.body), `Teleprompter\/Show`) ||
		!strings.Contains(string(res.body), `"projectId":"prj_7k2m9x4q1b"`) {
		t.Errorf("/projects/prj_7k2m9x4q1b/teleprompter = %d, want the teleprompter page", res.status)
	}

	for _, p := range []string{
		"/projects/not-an-id/teleprompter", "/projects/prj_0123/teleprompter", "/projects/PRJ_7K2M9X4Q1B/teleprompter",
	} {
		if res := page(p); res.status != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", p, res.status)
		}
	}

	// The approval queue has its own page (epic 05).
	if res := page("/approvals"); res.status != http.StatusOK ||
		!strings.Contains(string(res.body), `Approvals\/Index`) {
		t.Errorf("/approvals = %d, want the approvals page", res.status)
	}

	if res := h.do(req{path: "/projects", noAuth: true}); res.status != http.StatusUnauthorized {
		t.Errorf("/projects without a session = %d", res.status)
	}

	id := h.newProject("Launch video")

	list := page("/projects")
	if list.status != http.StatusOK || !strings.Contains(string(list.body), `data-page="app"`) ||
		!strings.Contains(string(list.body), `Projects\/Index`) || !strings.Contains(string(list.body), id) {
		t.Errorf("/projects = %d", list.status)
	}

	ed := page("/editor/" + id)
	if ed.status != http.StatusOK || !strings.Contains(string(ed.body), `id="vv-bootstrap"`) ||
		!strings.Contains(
			string(ed.body),
			`"project_id":"`+id+`"`,
		) || !strings.Contains(string(ed.body), `"api_base":"/api/v1"`) ||
		!strings.Contains(
			string(ed.body),
			`"mode":"local"`,
		) || !strings.Contains(string(ed.body), "assets/editor.js") ||
		!strings.Contains(string(ed.body), `id="editor"`) {
		t.Errorf("/editor = %d\n%s", ed.status, ed.body)
	}

	if strings.Contains(string(ed.body), canary) {
		t.Error("the editor page carries the local token")
	}

	// Visiting the standalone editor document via an Inertia XHR visit returns 409 X-Inertia-Location so
	// Inertia performs a full browser navigation instead of showing raw HTML in its white overlay (epic 102).
	edInertia := h.do(req{
		path: "/editor/" + id, noAuth: true,
		headers: map[string]string{"Cookie": ck, "X-Inertia": "true"},
	})
	loc := edInertia.header.Get("X-Inertia-Location")
	if edInertia.status != http.StatusConflict ||
		(loc != "/editor/"+id && loc != h.srv.URL+"/editor/"+id) {
		t.Errorf("inertia /editor = %d, location %q\n%s",
			edInertia.status, loc, edInertia.body)
	}

	for _, p := range []string{"/editor/prj_0000000000", "/editor/not-an-id"} {
		if res := page(p); res.status != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", p, res.status)
		}
	}

	create := h.do(req{
		method: http.MethodPost, path: "/projects", body: projectJSON("From the form"), noAuth: true,
		headers: map[string]string{"Cookie": ck, "X-Inertia": "true", "Origin": h.srv.URL},
	})
	if create.status != http.StatusConflict ||
		!strings.HasPrefix(create.header.Get("X-Inertia-Location"), "/projects/prj_") {
		t.Errorf("create = %d, location %q\n%s", create.status, create.header.Get("X-Inertia-Location"), create.body)
	}
}

// The page of a project carries the text facts and the next post of the service (SDD-005 section 5.12.4), so the
// browser asks the API nothing more to draw the head of the page.
func TestProjectPageCarriesTheFlowFacts(t *testing.T) {
	h := pagesHarness(t)
	ck := cookie(h)
	id := h.newProject("A post")

	if res := h.post(
		"/api/v1/projects/"+id+"/texts",
		`{"title":"Post","text_kind":"post","text":"one two three four five"}`,
	); res.status != http.StatusCreated {
		t.Fatalf("text create = %d %s", res.status, res.body)
	}

	res := h.do(req{path: "/projects/" + id, noAuth: true, headers: map[string]string{"Cookie": ck}})
	body := string(res.body)

	if res.status != http.StatusOK || !strings.Contains(body, `Projects\/Show`) {
		t.Fatalf("/projects/%s = %d", id, res.status)
	}

	for _, want := range []string{`"text_summary":{`, `"words":5`, `"reading_minutes":`, `"next_post_at":null`} {
		if !strings.Contains(body, want) {
			t.Errorf("the page props lack %s", want)
		}
	}
}

// The consent screen of a social network sends the browser back by a cross-site navigation, which carries
// no SameSite=Strict session cookie: the sign-in page is drawn all the same, with nothing of the workspace
// in it, and the call it makes, POST /api/v1/social/complete, still needs the session. Every other page
// and the API still answer 401 without one (SDD-020 section 6).
func TestSignInPageIsDrawnWithoutTheSessionCookie(t *testing.T) {
	t.Parallel()

	h := pagesHarness(t)

	navigation := map[string]string{
		"Accept":         "text/html",
		"Sec-Fetch-Site": "cross-site",
		"Sec-Fetch-Mode": "navigate",
		"Sec-Fetch-Dest": "document",
	}

	res := h.do(req{path: "/social/callback?state=s&code=c", noAuth: true, headers: navigation})
	if res.status != http.StatusOK || !strings.Contains(string(res.body), `Social\/Callback`) {
		t.Fatalf("the sign-in page without a session = %d, want the page", res.status)
	}

	if strings.Contains(string(res.body), `"auth"`) || strings.Contains(string(res.body), "prj_") {
		t.Errorf("the sign-in page carries data of the workspace: %.400s", res.body)
	}

	for name, r := range map[string]req{
		"another page": {path: "/connections", noAuth: true, headers: map[string]string{"Accept": "text/html"}},
		"the completion": {
			method: http.MethodPost, path: "/api/v1/social/complete", body: `{"state":"s","code":"c"}`,
			noAuth: true, headers: map[string]string{"Sec-Fetch-Site": "same-origin"},
		},
	} {
		if got := h.do(r); got.status != http.StatusUnauthorized {
			t.Errorf("%s without a session = %d, want 401", name, got.status)
		}
	}

	// The exemption is the GET of the page: the path takes no other method.
	if got := h.do(req{
		method: http.MethodPost, path: "/social/callback", body: `{}`, noAuth: true,
		headers: map[string]string{"Sec-Fetch-Site": "same-origin"},
	}); got.status != http.StatusUnauthorized && got.status != http.StatusMethodNotAllowed {
		t.Errorf("a POST of the page without a session = %d, want 401 or 405", got.status)
	}
}

// A project that the editor cannot open answers with the Inertia error page carrying the code, the
// message and the hint of the service, never a bare "500 Internal Server Error".
func TestEditorPageShowsWhyAProjectCannotOpen(t *testing.T) {
	h := pagesHarness(t)
	ck := cookie(h)
	id := h.newProject("From the future")

	_, err := h.store.DB().ExecContext(
		context.Background(),
		"UPDATE timelines SET document = replace(document, ?, ?) WHERE id = ?",
		fmt.Sprintf(`"schema_version":%d`, timeline.CurrentSchemaVersion),
		fmt.Sprintf(`"schema_version":%d`, timeline.CurrentSchemaVersion+1),
		id,
	)
	if err != nil {
		t.Fatal(err)
	}

	res := h.do(req{path: "/editor/" + id, noAuth: true, headers: map[string]string{"Cookie": ck}})

	body := string(res.body)
	if res.status == http.StatusInternalServerError || res.status < 400 {
		t.Errorf("status = %d, want a client error", res.status)
	}

	for _, want := range []string{`data-page="app"`, `Error`, "V_SCHEMA_VERSION", "update stuarty"} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q\n%s", want, body)
		}
	}
}

// The language is a preference of each browser (SDD-012 section 16.3): the
// Stuarty-Lang header decides, the shared lang cookie is neither read nor
// written, and the old POST /locale is gone.
func TestPagesLanguageIsPerBrowser(t *testing.T) {
	h := pagesHarness(t)
	ck := cookie(h)
	page := func(headers map[string]string, query string) resp {
		headers["Cookie"] = ck + "; " + headers["Cookie"]

		return h.do(req{path: "/projects" + query, noAuth: true, headers: headers})
	}

	if got := page(map[string]string{"Stuarty-Lang": "pt-BR"}, "").header.Get("Content-Language"); got != "pt-BR" {
		t.Errorf("the language header = %q, want pt-BR", got)
	}

	if got := page(map[string]string{"Cookie": "lang=pt-BR"}, "").header.Get("Content-Language"); got == "pt-BR" {
		t.Errorf("the lang cookie of another browser was read: %q", got)
	}

	if got := page(map[string]string{"Accept-Language": "pt-BR"}, "").header.Get("Content-Language"); got != "pt-BR" {
		t.Errorf("Accept-Language = %q, want pt-BR as the fallback", got)
	}

	if got := page(map[string]string{}, "?lang=pt-BR").header.Get("Content-Language"); got != "pt-BR" {
		t.Errorf("?lang= = %q, want pt-BR", got)
	}

	res := h.do(req{
		method: http.MethodPost, path: "/locale", body: `{"locale":"pt-BR"}`, noAuth: true,
		headers: map[string]string{"Cookie": ck, "Content-Type": "application/json"},
	})
	if res.status != http.StatusNotFound && res.status != http.StatusMethodNotAllowed {
		t.Errorf("POST /locale = %d, want it gone", res.status)
	}

	if len((&http.Response{Header: res.header}).Cookies()) != 0 {
		t.Error("a response set a cookie for the language")
	}
}

// VV-314: the API speaks English whatever language the client asks for, so it never says another language in
// Content-Language over an English body.
func TestAPIAnswersInEnglishWhateverTheClientAsks(t *testing.T) {
	h := pagesHarness(t)

	for name, r := range map[string]req{
		"accept-language": {path: "/api/v1/projects/prj_0000000000", headers: map[string]string{"Accept-Language": "pt-BR"}},
		"stuarty-lang":    {path: "/api/v1/projects/prj_0000000000", headers: map[string]string{"Stuarty-Lang": "pt-BR"}},
		"query":           {path: "/api/v1/projects/prj_0000000000?lang=pt-BR"},
	} {
		if got := h.do(r).header.Get("Content-Language"); got != "en" {
			t.Errorf("%s: Content-Language = %q, want en", name, got)
		}
	}
}
