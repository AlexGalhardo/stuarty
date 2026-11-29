package figma

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
)

// The fake servers speak Figma's documented formats (the pages of SDD-014 section 14.3, read
// 2026-11-28). Their answers are built from those pages: they are not recordings of real calls. The
// bytes of an image are the signature of a PNG and filler.

const (
	canaryToken  = "CANARY-FIGMA-TOKEN"
	canarySecret = "CANARY-FIGMA-CLIENT-SECRET"
	canaryRefr   = "CANARY-FIGMA-REFRESH"
)

var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), []byte("filler")...)

type record struct {
	method, path, rawQuery string
	header                 http.Header
	form                   url.Values
}

type fakeFigma struct {
	srv *httptest.Server

	mu   sync.Mutex
	reqs []record

	fileJSON   string
	imagesJSON string
	status     int // answered to /v1/me, files and images when not zero
}

func newFigma(t *testing.T) *fakeFigma {
	t.Helper()

	f := &fakeFigma{}
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)

	return f
}

func (f *fakeFigma) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	_ = r.ParseForm()
	f.reqs = append(f.reqs, record{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone(), r.PostForm})

	if f.status != 0 && !strings.HasPrefix(r.URL.Path, "/v1/oauth") && !strings.HasPrefix(r.URL.Path, "/img") {
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(`{"status":` + strconv.Itoa(f.status) + `,"err":"` + canaryToken + `"}`))

		return
	}

	switch {
	case r.URL.Path == "/v1/me":
		_, _ = w.Write([]byte(`{"id":"1","handle":"someone"}`))
	case strings.HasPrefix(r.URL.Path, "/v1/files/"):
		_, _ = w.Write([]byte(f.fileJSON))
	case strings.HasPrefix(r.URL.Path, "/v1/images/"):
		_, _ = w.Write([]byte(f.imagesJSON))
	case r.URL.Path == "/v1/oauth/token":
		_, _ = w.Write(
			[]byte(`{"access_token":"at-new","refresh_token":"rt-new","expires_in":7776000,"token_type":"bearer"}`),
		)
	case r.URL.Path == "/v1/oauth/refresh":
		_, _ = w.Write([]byte(`{"access_token":"at-renewed","expires_in":7776000,"token_type":"bearer"}`))
	case r.URL.Path == "/img/ok.png":
		_, _ = w.Write(pngBytes)
	case r.URL.Path == "/img/html":
		_, _ = w.Write([]byte("<html>not an image</html>"))
	case r.URL.Path == "/img/big.png":
		_, _ = w.Write(append(pngBytes, make([]byte, 1000)...))
	case r.URL.Path == "/img/redirect.png":
		http.Redirect(w, r, f.srv.URL+"/img/ok.png", http.StatusFound)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeFigma) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()

	n := 0

	for _, r := range f.reqs {
		if strings.HasPrefix(r.path, prefix) {
			n++
		}
	}

	return n
}

func (f *fakeFigma) last(prefix string) record {
	f.mu.Lock()
	defer f.mu.Unlock()

	var out record

	for _, r := range f.reqs {
		if strings.HasPrefix(r.path, prefix) {
			out = r
		}
	}

	return out
}

func (f *fakeFigma) client(cfg Config) *Client {
	cfg.APIBase = f.srv.URL

	return New(cfg)
}

// cred makes a credential whose connection lists the hosts given (the fake runs on 127.0.0.1).
func (f *fakeFigma) cred(secret string, hosts ...string) connections.Credential {
	return connections.Credential{
		Secret: []byte(secret), Client: f.srv.Client(), Connection: connections.Connection{Hosts: hosts},
	}
}

func tokenSecret() string {
	return `{"format":"stuarty-figma","auth":"token","token":"` + canaryToken + `"}`
}

func oauthSecret(access, refresh, expires string) string {
	return fmt.Sprintf(
		`{"format":"stuarty-figma","auth":"oauth","client_id":"cid","client_secret":%q,"access_token":%q,"refresh_token":%q,"expires_at":%q}`,
		canarySecret,
		access,
		refresh,
		expires,
	)
}

const fileJSON = `{
 "name": "Launch kit",
 "document": {"id": "0:0", "name": "Document", "type": "DOCUMENT", "children": [
  {"id": "0:1", "name": "Page 1", "type": "CANVAS", "children": [
   {"id": "1:2", "name": "Cover", "type": "FRAME", "absoluteBoundingBox": {"x": 0, "y": 0, "width": 1080, "height": 1920}},
   {"id": "1:3", "name": "Note", "type": "TEXT"},
   {"id": "1:4", "name": "Brand", "type": "SECTION"},
   {"id": "1:5", "name": "Button", "type": "COMPONENT", "absoluteBoundingBox": {"width": 10, "height": 20}}
  ]},
  {"id": "0:2", "name": "Empty", "type": "CANVAS", "children": []},
  {"id": "0:3", "name": "Stray", "type": "FRAME"}
 ]}
}`

func TestListFramesReadsPagesAndTopLevelFrames(t *testing.T) {
	t.Parallel()

	f := newFigma(t)
	f.fileJSON = fileJSON

	got, err := f.client(Config{}).ListFrames(context.Background(), f.cred(tokenSecret(), "127.0.0.1"), "AbC123")
	if err != nil {
		t.Fatal(err)
	}

	if got.Name != "Launch kit" || len(got.Pages) != 2 {
		t.Fatalf("file %+v", got)
	}

	var names []string
	for _, fr := range got.Pages[0].Frames {
		names = append(names, fr.ID+":"+fr.Type)
	}

	if strings.Join(names, ",") != "1:2:FRAME,1:4:SECTION,1:5:COMPONENT" {
		t.Errorf("frames %v", names)
	}

	if got.Pages[0].Frames[0].Width != 1080 || got.Pages[0].Frames[0].Height != 1920 {
		t.Errorf("size %+v", got.Pages[0].Frames[0])
	}

	req := f.last("/v1/files/")
	if req.path != "/v1/files/AbC123" || req.rawQuery != "depth=2" {
		t.Errorf("request %s?%s", req.path, req.rawQuery)
	}

	if req.header.Get("X-Figma-Token") != canaryToken || req.header.Get("Authorization") != "" {
		t.Errorf("a personal token goes in X-Figma-Token only: %v", req.header)
	}
}

func TestBadKeysAndIDsMakeNoRequest(t *testing.T) {
	t.Parallel()

	f := newFigma(t)
	c := f.client(Config{})
	cred := f.cred(tokenSecret(), "127.0.0.1")
	ctx := context.Background()

	if _, err := c.ListFrames(ctx, cred, "../me"); err == nil {
		t.Error("a path in the file key was accepted")
	}

	for name, call := range map[string]func() error{
		"comma id": func() error { _, err := c.Render(ctx, cred, "k", []string{"1:2,3:4"}, "png", 1); return err },
		"svg":      func() error { _, err := c.Render(ctx, cred, "k", []string{"1:2"}, "svg", 1); return err },
		"scale 0":  func() error { _, err := c.Render(ctx, cred, "k", []string{"1:2"}, "png", 0); return err },
		"scale 5":  func() error { _, err := c.Render(ctx, cred, "k", []string{"1:2"}, "png", 5); return err },
		"no ids":   func() error { _, err := c.Render(ctx, cred, "k", nil, "png", 1); return err },
	} {
		if call() == nil {
			t.Errorf("%s accepted", name)
		}
	}

	if len(f.reqs) != 0 {
		t.Errorf("%d requests for bad input", len(f.reqs))
	}
}

func TestRenderQueryAndNullNodes(t *testing.T) {
	t.Parallel()

	f := newFigma(t)
	f.imagesJSON = `{"err": null, "images": {"1:2": "https://example.com/a.png", "1:3": null}}`

	urls, err := f.client(Config{}).
		Render(context.Background(), f.cred(tokenSecret(), "127.0.0.1"), "K1", []string{"1:2", "1:3"}, "png", 2)
	if err != nil {
		t.Fatal(err)
	}

	if len(urls) != 1 || urls["1:2"] != "https://example.com/a.png" {
		t.Errorf("urls %v", urls)
	}

	q, _ := url.ParseQuery(f.last("/v1/images/").rawQuery)
	if q.Get("ids") != "1:2,1:3" || q.Get("format") != "png" || q.Get("scale") != "2" {
		t.Errorf("query %v", q)
	}

	f.imagesJSON = `{"err": "Invalid node id", "images": {}}`

	if _, err := f.client(Config{}).
		Render(context.Background(), f.cred(tokenSecret(), "127.0.0.1"), "K1", []string{"1:2"}, "png", 1); err == nil ||
		strings.Contains(err.Error(), "Invalid node id") {
		t.Errorf("a render error must be a fixed reason: %v", err)
	}
}

func TestFetchSendsNoCredentialAndChecksTheImage(t *testing.T) {
	t.Parallel()

	f := newFigma(t)
	c := f.client(Config{MaxImage: int64(len(pngBytes)) + 100})
	cred := f.cred(tokenSecret(), "127.0.0.1")

	img, err := c.Fetch(context.Background(), cred, f.srv.URL+"/img/ok.png")
	if err != nil || img.Mime != "image/png" || !bytes.Equal(img.Data, pngBytes) {
		t.Fatalf("fetch: %v %+v", err, img)
	}

	h := f.last("/img/ok.png").header
	if h.Get("Authorization") != "" || h.Get("X-Figma-Token") != "" {
		t.Errorf("the image host was sent a credential: %v", h)
	}

	for path, reason := range map[string]string{"/img/html": "not_an_image", "/img/big.png": "size"} {
		_, err := c.Fetch(context.Background(), cred, f.srv.URL+path)

		if e, ok := errors.AsType[*Error](err); !ok || e.Reason != reason {
			t.Errorf("%s: %v, want reason %s", path, err, reason)
		}
	}
}

// The gated client returns a redirect instead of following it, so an image host cannot send the
// connector to another host.
func TestSecurity_T224_ARedirectFromTheImageHostIsNotFollowed(t *testing.T) {
	t.Parallel()

	f := newFigma(t)
	h := connectionstest.New(t, "figma", f.srv.URL, tokenSecret())

	h.Do(t, func(ctx context.Context, cred connections.Credential) {
		_, err := f.client(Config{}).Fetch(ctx, cred, f.srv.URL+"/img/redirect.png")
		if e, ok := errors.AsType[*Error](err); !ok || e.Status != http.StatusFound {
			t.Errorf("a redirect: %v", err)
		}
	})

	if f.count("/img/ok.png") != 0 {
		t.Error("the redirect was followed")
	}
}

func TestSecurity_T224_AnImageIsFetchedOnlyFromAListedHostAndWithoutTheCredential(t *testing.T) {
	t.Parallel()

	f := newFigma(t)
	c := f.client(Config{})
	cred := f.cred(tokenSecret(), "127.0.0.1")

	// The render host Figma named in the answer is another name for the same fake server: it is not in
	// the list of the connection, so nothing is sent to it, and the person is told its (cleaned) name.
	other := strings.Replace(f.srv.URL, "127.0.0.1", "localhost", 1)

	_, err := c.Fetch(context.Background(), cred, other+"/img/ok.png")

	e, ok := errors.AsType[*Error](err)
	if !ok || e.Reason != ReasonImageHostNotListed || e.Host != "" {
		t.Fatalf("an unlisted host: %v", err)
	}

	if f.count("/img/") != 0 {
		t.Fatal("a request reached an unlisted image host")
	}

	for _, bad := range []string{
		"ftp://127.0.0.1/a.png", "file:///etc/passwd", "http://user:pw@127.0.0.1/a.png", "//127.0.0.1/a.png", "https:///a.png",
		"https://10.0.0.5/a.png", "http://example.com/a.png", "javascript:alert(1)",
	} {
		if _, err := c.Fetch(context.Background(), cred, bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}

	if f.count("/") != 0 {
		t.Error("a bad address made a request")
	}

	// A DNS name is shown to the person, cleaned, so that they can look it up; an odd one is not.
	cred.Connection.Hosts = []string{"api.figma.com"}

	_, err = c.Fetch(context.Background(), cred, "https://Images.Example.com/x.png")
	if e, ok := errors.AsType[*Error](err); !ok || e.Host != "images.example.com" {
		t.Errorf("the host to add: %v", err)
	}

	_, err = c.Fetch(context.Background(), cred, "https://exa mple.com/x.png")
	if err == nil {
		t.Error("a host with a space was accepted")
	}

	// A listed host gets the request without the token, also when the sign-in is OAuth.
	for _, secret := range []string{tokenSecret(), oauthSecret("at-canary", "rt", "")} {
		if _, err := c.Fetch(context.Background(), f.cred(secret, "127.0.0.1"), f.srv.URL+"/img/ok.png"); err != nil {
			t.Fatal(err)
		}

		if h := f.last("/img/ok.png").header; h.Get("Authorization") != "" || h.Get("X-Figma-Token") != "" {
			t.Errorf("the image host was sent a credential: %v", h)
		}
	}
}

func TestTheGateRefusesTheAPIHostTheConnectionDoesNotList(t *testing.T) {
	t.Parallel()

	f := newFigma(t)
	f.fileJSON = fileJSON

	h := connectionstest.New(t, "figma", f.srv.URL, tokenSecret())
	other := strings.Replace(f.srv.URL, "127.0.0.1", "localhost", 1)

	h.Do(t, func(ctx context.Context, cred connections.Credential) {
		_, err := New(Config{APIBase: other}).ListFrames(ctx, cred, "K1")
		if !errors.Is(err, outbound.ErrDestination) {
			t.Errorf("an unlisted API host: %v", err)
		}

		if _, err := New(Config{APIBase: f.srv.URL}).ListFrames(ctx, cred, "K1"); err != nil {
			t.Errorf("the listed host: %v", err)
		}
	})
}

func TestImportRendersFetchesAndReportsFailedNodes(t *testing.T) {
	t.Parallel()

	f := newFigma(t)
	f.imagesJSON = fmt.Sprintf(
		`{"err":null,"images":{"1:2":"%s/img/ok.png","1:3":null,"1:4":"%s/img/ok.png"}}`,
		f.srv.URL,
		f.srv.URL,
	)

	cred := f.cred(tokenSecret(), "127.0.0.1")
	req := ImportRequest{FileKey: "K1", NodeIDs: []string{"1:2", "1:3", "1:4"}, Format: "png", Scale: 1}

	res, err := f.client(Config{}).Import(context.Background(), cred, req)
	if err != nil {
		t.Fatal(err)
	}

	if len(res.Images) != 2 || res.Images[0].NodeID != "1:2" || res.Images[1].NodeID != "1:4" ||
		len(res.Failed) != 1 || res.Failed[0] != "1:3" {
		t.Errorf("result %+v", res)
	}

	// The import as a whole is bounded.
	_, err = f.client(Config{MaxImport: int64(len(pngBytes)) + 1}).Import(context.Background(), cred, req)
	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindTooLarge {
		t.Errorf("the import cap: %v", err)
	}
}

func TestOAuthRefreshesAnExpiringTokenWithBasicAuthAndKeepsIt(t *testing.T) {
	t.Parallel()

	f := newFigma(t)
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	c := f.client(Config{Now: func() time.Time { return now }})

	var stored []byte

	cred := f.cred(oauthSecret("at-old", "rt-1", now.Add(30*time.Second).Format(time.RFC3339)), "127.0.0.1")
	cred.Rotate = func(update func([]byte) ([]byte, error)) error {
		var err error

		stored, err = update(cred.Secret)

		return err
	}

	if _, err := c.Test(context.Background(), cred); err != nil {
		t.Fatal(err)
	}

	rf := f.last("/v1/oauth/refresh")
	wantBasic := "Basic " + base64.StdEncoding.EncodeToString([]byte("cid:"+canarySecret))

	if rf.header.Get("Authorization") != wantBasic || rf.form.Get("refresh_token") != "rt-1" {
		t.Errorf("refresh request: %v %v", rf.header, rf.form)
	}

	if me := f.last("/v1/me"); me.header.Get("Authorization") != "Bearer at-renewed" {
		t.Errorf("the API was called with %q", me.header.Get("Authorization"))
	}

	if !strings.Contains(string(stored), "at-renewed") || !strings.Contains(string(stored), "rt-1") {
		t.Errorf("the vault document was not updated and kept: %s", stored)
	}

	// A token that is not about to expire is used as it is.
	f2 := newFigma(t)
	c2 := f2.client(Config{Now: func() time.Time { return now }})

	if _, err := c2.Test(
		context.Background(),
		f2.cred(oauthSecret("at-ok", "rt-1", now.Add(time.Hour).Format(time.RFC3339)), "127.0.0.1"),
	); err != nil {
		t.Fatal(err)
	}

	if f2.count("/v1/oauth") != 0 {
		t.Error("a valid token was refreshed")
	}
}

func TestExchangeSendsTheCodeVerifierWithBasicAuth(t *testing.T) {
	t.Parallel()

	f := newFigma(t)
	c := f.client(Config{Now: func() time.Time { return time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC) }})

	doc, err := c.Exchange(
		context.Background(),
		f.cred(oauthSecret("", "", ""), "127.0.0.1"),
		"the-code",
		"the-verifier",
		"http://127.0.0.1:7942/cb",
	)
	if err != nil {
		t.Fatal(err)
	}

	req := f.last("/v1/oauth/token")
	if req.form.Get("code") != "the-code" || req.form.Get("code_verifier") != "the-verifier" ||
		req.form.Get(
			"grant_type",
		) != "authorization_code" || req.form.Get("redirect_uri") != "http://127.0.0.1:7942/cb" {
		t.Errorf("form %v", req.form)
	}

	if !strings.HasPrefix(req.header.Get("Authorization"), "Basic ") {
		t.Error("the client must authenticate with Basic")
	}

	if !strings.Contains(string(doc), `"refresh_token":"rt-new"`) || !strings.Contains(string(doc), "2027-") {
		// 7776000 seconds is 90 days after 2026-11-28, which is in 2027.
		t.Errorf("document %s", doc)
	}

	if _, err := c.Exchange(
		context.Background(),
		f.cred(tokenSecret(), "127.0.0.1"),
		"c",
		"v",
		"http://127.0.0.1/cb",
	); err == nil {
		t.Error("a personal token has no code exchange")
	}
}

func TestSecurity_T225_NoCredentialInTheErrorsOfFigma(t *testing.T) {
	t.Parallel()

	f := newFigma(t)
	f.status = http.StatusForbidden
	c := f.client(Config{})
	cred := f.cred(tokenSecret(), "127.0.0.1")

	_, lerr := c.ListFrames(context.Background(), cred, "K1")
	_, rerr := c.Render(context.Background(), cred, "K1", []string{"1:2"}, "png", 1)

	res, terr := c.Test(context.Background(), cred)
	if terr != nil {
		t.Fatal(terr)
	}

	if res.OK || res.Status != http.StatusForbidden {
		t.Errorf("test result %+v", res)
	}

	for _, s := range []string{fmt.Sprint(lerr), fmt.Sprint(rerr), res.Message} {
		if strings.Contains(s, canaryToken) {
			t.Errorf("%q holds the token or the body of the answer", s)
		}
	}

	if e, ok := errors.AsType[*Error](lerr); !ok || e.Kind != KindAuth {
		t.Errorf("a 403 is an auth failure: %v", lerr)
	}

	// The OAuth refresh refuses and echoes the secret: the error is a kind and a short code.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","message":"` + canarySecret + canaryRefr + `"}`))
	}))
	t.Cleanup(srv.Close)

	oc := connections.Credential{
		Secret: []byte(
			oauthSecret("", canaryRefr, ""),
		),
		Client:     srv.Client(),
		Connection: connections.Connection{Hosts: []string{"127.0.0.1"}},
	}

	_, err := New(Config{APIBase: srv.URL}).ListFrames(context.Background(), oc, "K1")
	if err == nil || strings.Contains(err.Error(), canarySecret) || strings.Contains(err.Error(), canaryRefr) {
		t.Errorf("refresh error: %v", err)
	}
}

func TestPersonalTokenFailureAndStatuses(t *testing.T) {
	t.Parallel()

	for status, kind := range map[int]string{
		http.StatusNotFound: KindNotFound, http.StatusTooManyRequests: KindQuota,
		http.StatusBadRequest: KindInvalid, http.StatusInternalServerError: KindUnavailable,
	} {
		f := newFigma(t)
		f.status = status

		_, err := f.client(Config{}).ListFrames(context.Background(), f.cred(tokenSecret(), "127.0.0.1"), "K1")
		if e, ok := errors.AsType[*Error](err); !ok || e.Kind != kind {
			t.Errorf("status %d: %v, want %s", status, err, kind)
		}
	}

	f := newFigma(t)

	if _, err := f.client(Config{}).ListFrames(context.Background(), f.cred(`{"x":1}`, "127.0.0.1"), "K1"); err == nil {
		t.Error("a bad document was used")
	}

	if _, err := f.client(Config{}).
		ListFrames(context.Background(), f.cred(oauthSecret("", "", ""), "127.0.0.1"), "K1"); err == nil {
		t.Error("an unfinished sign-in was used")
	}

	if len(f.reqs) != 0 {
		t.Error("requests were made without a usable credential")
	}
}

func TestTestReportsTheStatusOnly(t *testing.T) {
	t.Parallel()

	f := newFigma(t)

	res, err := f.client(Config{}).Test(context.Background(), f.cred(tokenSecret(), "127.0.0.1"))
	if err != nil || !res.OK || res.Status != http.StatusOK {
		t.Fatalf("test: %v %+v", err, res)
	}

	if strings.Contains(res.Message, "someone") {
		t.Error("the body of /v1/me was shown")
	}
}
