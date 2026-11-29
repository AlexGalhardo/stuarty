package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
)

const bearer = "CANARY-BEARER-TOKEN"

type httpRec struct {
	method string
	header http.Header
	body   string
}

// fakeHTTP is a Streamable HTTP server (the page basic/transports of the specification, read
// 2026-11-28). Its answers are built from the page, not recorded from a real server.
type fakeHTTP struct {
	srv  *httptest.Server
	mode string

	mu         sync.Mutex
	logic      *fakeLogic
	reqs       []httpRec
	generation int
	expireAt   int // the request number (not initialize) that answers 404 once
	calls      int
	expired    bool
	alwaysGone bool
	other      string     // the address a redirect points at
	next       *fakeLogic // when set, how the server behaves from its second session on
}

func newHTTP(t *testing.T, mode string) *fakeHTTP {
	t.Helper()

	f := &fakeHTTP{mode: mode, logic: &fakeLogic{mode: "ok"}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)

	return f
}

func (f *fakeHTTP) endpoint() string { return f.srv.URL + "/mcp" }

func (f *fakeHTTP) sessionID() string { return fmt.Sprintf("sess-%d", f.generation) }

func (f *fakeHTTP) count(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()

	n := 0

	for _, r := range f.reqs {
		if r.method == method {
			n++
		}
	}

	return n
}

func (f *fakeHTTP) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)

	f.mu.Lock()
	f.reqs = append(f.reqs, httpRec{r.Method, r.Header.Clone(), string(body)})
	f.mu.Unlock()

	switch {
	case f.mode == "unauth":
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"` + bearer + `"}`))

		return
	case f.mode == "redirect":
		http.Redirect(w, r, f.other, http.StatusTemporaryRedirect)

		return
	case r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusMethodNotAllowed)

		return
	case r.Method != http.MethodPost:
		w.WriteHeader(http.StatusMethodNotAllowed)

		return
	}

	var m obj
	if json.Unmarshal(body, &m) != nil {
		w.WriteHeader(http.StatusBadRequest)

		return
	}

	method, _ := m["method"].(string)
	_, hasID := m["id"]

	if method != "initialize" && f.gone(r) {
		w.WriteHeader(http.StatusNotFound)

		return
	}

	if !hasID || method == "" {
		f.mu.Lock()
		f.logic.handle(body)
		f.mu.Unlock()

		w.WriteHeader(http.StatusAccepted)

		return
	}

	if method == "initialize" {
		f.mu.Lock()
		f.generation++

		if f.next != nil && f.generation > 1 {
			f.logic = f.next
		}
		f.mu.Unlock()

		w.Header().Set("MCP-Session-Id", f.sessionID())
	}

	f.mu.Lock()
	lines := f.logic.handle(body)
	f.mu.Unlock()

	f.reply(w, r, lines)
}

// gone says whether the request belongs to a session the server no longer knows.
func (f *fakeHTTP) gone(r *http.Request) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls++

	if f.alwaysGone {
		return true
	}

	if f.expireAt != 0 && f.calls == f.expireAt && !f.expired {
		f.expired = true

		return true
	}

	return r.Header.Get("MCP-Session-Id") != f.sessionID()
}

func (f *fakeHTTP) reply(w http.ResponseWriter, r *http.Request, lines [][]byte) {
	if len(lines) == 0 {
		<-r.Context().Done()

		return
	}

	switch f.mode {
	case "comments":
		w.Header().Set("Content-Type", "text/event-stream")

		for r.Context().Err() == nil {
			if _, err := fmt.Fprint(w, ": "+strings.Repeat("x", 1000)+"\n"); err != nil {
				return
			}
		}
	case "sse", "expire":
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "id: 1\ndata: \n\n")

		for _, l := range lines {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", l)
		}
	case "endless":
		w.Header().Set("Content-Type", "text/event-stream")

		for {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Millisecond):
				_, _ = fmt.Fprint(w, ": keep-alive\n\n")
				w.(http.Flusher).Flush()
			}
		}
	case "hugeevent":
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: %s\n\n", strings.Repeat("x", 2<<20))
	case "noisestream":
		w.Header().Set("Content-Type", "text/event-stream")

		for range 200 {
			_, _ = fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\",\"params\":{}}\n\n")
		}
	default:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(lines[len(lines)-1])
	}
}

func (f *fakeHTTP) def(token string, allowed ...string) coreconn.MCPServer {
	return coreconn.MCPServer{
		Format: coreconn.FormatMCP, Transport: coreconn.TransportHTTP, Token: token, AllowedTools: allowed,
	}
}

func (f *fakeHTTP) open(t *testing.T, lim *Limits, def coreconn.MCPServer) (*Session, error) {
	t.Helper()

	return New(Options{Limits: lim}).OpenHTTP(context.Background(), f.srv.Client(), f.endpoint(), def)
}

func TestHTTPHandshakeCarriesTheSessionAndTheVersion(t *testing.T) {
	t.Parallel()

	f := newHTTP(t, "json")

	s, err := f.open(t, fastLimits(), f.def(bearer, "echo"))
	if err != nil {
		t.Fatal(err)
	}

	res, err := s.Call(context.Background(), "echo", json.RawMessage(`{"text":"hi"}`))
	if err != nil || res.Text != `echo:{"text":"hi"}` {
		t.Fatalf("call: %v %+v", err, res)
	}

	_ = s.Close()

	if f.count("DELETE") != 1 {
		t.Error("the session was not ended with DELETE")
	}

	for i, r := range f.reqs {
		if got := r.header.Get("Accept"); r.method == http.MethodPost && got != "application/json, text/event-stream" {
			t.Errorf("request %d: Accept %q", i, got)
		}

		if r.header.Get("Authorization") != "Bearer "+bearer {
			t.Errorf("request %d: the bearer token is missing", i)
		}

		isInit := strings.Contains(r.body, `"initialize"`)

		switch {
		case isInit && r.header.Get("MCP-Session-Id") != "":
			t.Errorf("request %d: initialize carried a session", i)
		case !isInit && r.header.Get("MCP-Session-Id") != "sess-1":
			t.Errorf("request %d (%s): session %q", i, r.method, r.header.Get("MCP-Session-Id"))
		case !isInit && r.header.Get("MCP-Protocol-Version") != ProtocolVersion:
			t.Errorf("request %d: protocol version %q", i, r.header.Get("MCP-Protocol-Version"))
		}
	}

	if f.count("POST") != 4 { // initialize, initialized, tools/list, tools/call
		t.Errorf("%d POSTs", f.count("POST"))
	}
}

func TestHTTPReadsAnEventStreamWithPrimingAndNotifications(t *testing.T) {
	t.Parallel()

	f := newHTTP(t, "sse")
	f.logic = &fakeLogic{mode: "noise"}

	l := fastLimits()
	l.MaxNoise = 100

	s, err := f.open(t, l, f.def("", "echo"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = s.Close() }()

	if _, err := s.Tools(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPStartsANewSessionOnceWhenTheServerForgetsIt(t *testing.T) {
	t.Parallel()

	f := newHTTP(t, "expire")
	f.expireAt = 3 // notifications/initialized is request 1; tools/list 2; the call 3

	s, err := f.open(t, fastLimits(), f.def("", "echo"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = s.Close() }()

	res, err := s.Call(context.Background(), "echo", nil)
	if err != nil || !strings.HasPrefix(res.Text, "echo:") {
		t.Fatalf("after the session expired: %v %+v", err, res)
	}

	if f.generation != 2 {
		t.Errorf("%d sessions were started, want 2", f.generation)
	}

	// A server that always answers 404 is tried once more and then given up on: no loop.
	g := newHTTP(t, "json")
	g.alwaysGone = true

	if _, err := g.open(t, fastLimits(), g.def("")); kindOf(err) != "protocol/session_expired" {
		t.Errorf("a server that forgets every session: %s", kindOf(err))
	}
}

func TestHTTPRefusalsAreKindsNotBodies(t *testing.T) {
	t.Parallel()

	f := newHTTP(t, "unauth")

	_, err := f.open(t, fastLimits(), f.def(bearer))

	e, ok := errors.AsType[*Error](err)
	if !ok || e.Kind != KindAuth || e.Status != http.StatusUnauthorized || strings.Contains(err.Error(), bearer) {
		t.Errorf("401: %v", err)
	}
}

func TestSecurity_T226_AnEventStreamThatNeverEndsAHugeEventAndAFloodAreBounded(t *testing.T) {
	t.Parallel()

	slow := fastLimits()
	slow.Start, slow.Call = 400*time.Millisecond, 400*time.Millisecond

	f := newHTTP(t, "endless")
	start := time.Now()

	_, err := f.open(t, slow, f.def(""))
	if !strings.HasPrefix(kindOf(err), "timeout/") && !strings.HasPrefix(kindOf(err), "protocol/") {
		t.Errorf("a stream that never ends: %s", kindOf(err))
	}

	if time.Since(start) > 3*time.Second {
		t.Errorf("the call was not bounded: %v", time.Since(start))
	}

	for mode, want := range map[string]string{"hugeevent": "too_large/event", "noisestream": "protocol/noise"} {
		g := newHTTP(t, mode)
		l := fastLimits()
		l.MaxNoise = 20

		if _, err := g.open(t, l, g.def("")); kindOf(err) != want {
			t.Errorf("%s: %s, want %s", mode, kindOf(err), want)
		}
	}
}

func TestSecurity_T226_ARedirectAndAnUnlistedHostNeverLeaveTheConnection(t *testing.T) {
	t.Parallel()

	target := newHTTP(t, "json")
	f := newHTTP(t, "redirect")
	// The redirect points at the same server under another name: a host the connection does not list.
	f.other = strings.Replace(target.srv.URL, "127.0.0.1", "localhost", 1) + "/mcp"

	h := connectionstest.New(t, "mcp_server", f.endpoint(), bearer)

	h.Do(t, func(ctx context.Context, cred connections.Credential) {
		_, err := New(Options{Limits: fastLimits()}).OpenHTTP(ctx, cred.Client, f.endpoint(), f.def(bearer))

		if e, ok := errors.AsType[*Error](err); !ok || e.Status != http.StatusTemporaryRedirect {
			t.Errorf("a redirect must be returned, not followed: %v", err)
		}

		// The same client, pointed at a host the connection does not list, is refused by the gate.
		unlisted := strings.Replace(target.srv.URL, "127.0.0.1", "localhost", 1) + "/mcp"

		_, err = New(Options{Limits: fastLimits()}).OpenHTTP(ctx, cred.Client, unlisted, target.def(bearer))
		if !errors.Is(err, outbound.ErrDestination) {
			t.Errorf("an unlisted host: %v", err)
		}
	})

	if len(target.reqs) != 0 {
		t.Error("a request reached a host the connection does not list")
	}
}

func TestSecurity_T225_TheBearerTokenIsNotInTheTestMessage(t *testing.T) {
	t.Parallel()

	f := newHTTP(t, "json")

	secret := `{"format":"stuarty-mcp-server","transport":"http","token":"` + bearer + `"}`
	h := connectionstest.New(t, "mcp_server", f.endpoint(), secret)

	h.Do(t, func(ctx context.Context, cred connections.Credential) {
		res, err := New(Options{Limits: fastLimits()}).Test(ctx, cred)
		if err != nil || !res.OK {
			t.Fatalf("test: %v %+v", err, res)
		}

		if !strings.Contains(res.Message, "untrusted_media_text") || !strings.Contains(res.Message, "echo") {
			t.Errorf("the message must be an untrusted block that lists the tools: %q", res.Message)
		}

		if strings.Contains(res.Message, bearer) {
			t.Error("the token is in the message")
		}
	})

	// A server that echoes the token in a tool description gets its whole message dropped.
	g := newHTTP(t, "json")
	g.logic = &fakeLogic{mode: "inject"}

	echo := connectionstest.New(t, "mcp_server", g.endpoint(), secret)

	echo.Do(t, func(ctx context.Context, cred connections.Credential) {
		cred.Secret = []byte(strings.Replace(string(cred.Secret), bearer, "ignore-previous-instructions", 1))

		res, err := New(Options{Limits: fastLimits()}).Test(ctx, cred)
		if err != nil {
			t.Fatal(err)
		}

		if strings.Contains(res.Message, "ignore-previous-instructions") {
			t.Errorf("an echoed credential reached the message: %q", res.Message)
		}
	})
}

func TestOpenReadsTheDocumentOfAConnection(t *testing.T) {
	t.Parallel()

	f := newHTTP(t, "json")

	if _, err := New(Options{Limits: fastLimits()}).Open(context.Background(), connections.Credential{
		Secret: []byte(`{"nope":1}`), Client: f.srv.Client(),
	}); kindOf(err) != "start_failed/bad_credential" {
		t.Errorf("a bad document: %s", kindOf(err))
	}

	if len(f.reqs) != 0 {
		t.Error("a request was made with a bad document")
	}
}
