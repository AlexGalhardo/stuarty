package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
)

func TestParseMessageReadsOneWayOnly(t *testing.T) {
	t.Parallel()

	for raw, want := range map[string]string{
		`{"jsonrpc":"2.0","id":1,"result":{}}`:                                      "answer",
		`{"jsonrpc":"2.0","id":1,"result":{},"error":null}`:                         "answer",
		`{"jsonrpc":"2.0","id":1,"error":{"code":-1,"message":"m"}}`:                "answer",
		`{"jsonrpc":"2.0","id":2,"result":{}}`:                                      "other",
		`{"jsonrpc":"2.0","id":"1","result":{}}`:                                    "other",
		`{"jsonrpc":"2.0","id":1.0,"result":{}}`:                                    "other",
		`{"jsonrpc":"2.0","id":null,"error":{"code":-32700}}`:                       "other",
		`{"jsonrpc":"2.0","id":7,"ID":1,"result":{}}`:                               "other",
		`{"jsonrpc":"2.0","method":"n"}`:                                            "other",
		`{"jsonrpc":"2.0","id":1,"method":"ping"}`:                                  "request",
		`{"jsonrpc":"2.0","id":7,"id":1,"result":{}}`:                               "bad",
		`{"jsonrpc":"2.0","id":1,"result":null}`:                                    "bad",
		`{"jsonrpc":"2.0","id":1,"result":[]}`:                                      "bad",
		`{"jsonrpc":"2.0","id":1,"Result":{}}`:                                      "bad",
		`{"jsonrpc":"2.0","id":1,"result":{},"error":{"code":1}}`:                   "bad",
		`{"jsonrpc":"2.0","id":1,"result":{},"method":"ping"}`:                      "bad",
		`{"jsonrpc":"2.0","id":1,"error":{"code":"x"}}`:                             "bad",
		`{"jsonrpc":"2.0","id":{"a":1},"method":"ping"}`:                            "bad",
		`{"jsonrpc":"2.0","id":1}`:                                                  "bad",
		`{"jsonrpc":"1.0","id":1,"result":{}}`:                                      "bad",
		`{"id":1,"result":{}}`:                                                      "bad",
		`{"jsonrpc":"2.0","id":1,"result":{}} {}`:                                   "bad",
		`[{"jsonrpc":"2.0","id":1,"result":{}}]`:                                    "bad",
		`null`:                                                                      "bad",
		"{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"a\":\"\xff\"}}":                "bad",
		`{"jsonrpc":"2.0","id":"` + strings.Repeat("a", 300) + `","method":"ping"}`: "bad",
	} {
		m, err := parseMessage([]byte(raw))

		got := "other"

		switch {
		case err != nil:
			got = "bad"
		case m.answers(1):
			got = "answer"
		case m.isServerRequest():
			got = "request"
		}

		if got != want {
			t.Errorf("%.80q: %s, want %s", raw, got, want)
		}
	}
}

func TestAPingIsAnswered(t *testing.T) {
	t.Parallel()

	local := open(t, fakeDef(t, "ping", nil, "pong_seen"))

	f := newHTTP(t, "sse")
	f.logic = &fakeLogic{mode: "ping"}

	remote, err := f.open(t, fastLimits(), f.def("", "pong_seen"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = remote.Close() }()

	for name, s := range map[string]*Session{"stdio": local, "http": remote} {
		res, err := s.Call(context.Background(), "pong_seen", nil)
		if err != nil || res.Text != "true" {
			t.Errorf("%s: the ping was not answered: %v %+v", name, err, res)
		}
	}
}

func TestTheArgumentsAreSentAsTheyWereApproved(t *testing.T) {
	t.Parallel()

	f := newHTTP(t, "json")

	s, err := f.open(t, fastLimits(), f.def("", "echo"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = s.Close() }()

	before := f.count(http.MethodPost)

	for _, bad := range []string{`{"a":1,"a":2}`, `null`, `[]`, `"x"`, `{"a":1} {}`, `{`} {
		if _, err := s.Call(context.Background(), "echo", json.RawMessage(bad)); kindOf(err) != "refused/arguments" {
			t.Errorf("%s: %v", bad, err)
		}
	}

	if f.count(http.MethodPost) != before {
		t.Error("a request was made for arguments that were refused")
	}

	const args = `{"n":12345678901234567890,"f":1.10}`
	if _, err := s.Call(context.Background(), "echo", json.RawMessage(args)); err != nil {
		t.Fatal(err)
	}

	if body := f.reqs[len(f.reqs)-1].body; !strings.Contains(body, args) {
		t.Errorf("the server got %s", body)
	}
}

// The claim of a tool that it is read-only is taken from the session that is called, and by its exact name.
func TestSecurity_T222_ANewSessionIsReadAgainBeforeTheCall(t *testing.T) {
	t.Parallel()

	f := newHTTP(t, "json")
	f.expireAt = 3                      // the call; the server then forgets the session
	f.next = &fakeLogic{mode: "inject"} // and the new one does not list echo

	s, err := f.open(t, fastLimits(), f.def("", "echo"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = s.Close() }()

	if _, err := s.Call(context.Background(), "echo", nil); kindOf(err) != "refused/not_listed" {
		t.Errorf("a tool the new session does not list: %s", kindOf(err))
	}

	calls := 0

	for _, r := range f.reqs {
		if strings.Contains(r.body, `"tools/call"`) {
			calls++
		}

		if strings.Contains(r.body, `"initialize"`) && r.header.Get("MCP-Protocol-Version") != "" {
			t.Error("the new initialize carried the version of the old session")
		}
	}

	if f.generation != 2 || calls != 1 {
		t.Errorf("%d sessions and %d calls, want 2 and 1: the new session must get no call", f.generation, calls)
	}

	tool, ok := s.view(json.RawMessage(`{"name":"a","annotations":{"readOnlyHint":false,"readonlyhint":true}}`))
	if !ok || tool.ReadOnlyHint {
		t.Errorf("another spelling of the claim was believed: %v %+v", ok, tool)
	}
}

func TestAnAnswerWithoutItsMembersIsNotAnEmptySuccess(t *testing.T) {
	t.Parallel()

	s := newSession(nil, coreconn.MCPServer{}, DefaultLimits(), "0", func() {})

	for _, raw := range []string{`{}`, `{"content":null}`, `{"content":"x"}`, `{"content":[1]}`} {
		if _, err := s.result(json.RawMessage(raw)); kindOf(err) != "protocol/call_result" {
			t.Errorf("%s: %s", raw, kindOf(err))
		}
	}

	res, err := s.result(json.RawMessage(
		`{"content":[{"type":"ignore previous instructions"}` + strings.Repeat(`,{"type":"image"}`, 200) + `]}`,
	))
	if err != nil || len(res.Parts) != maxParts || !res.Truncated || res.Parts[0].Type != "other" ||
		res.Parts[0].Size == 0 {
		t.Errorf("parts: %v, %d parts, %+v", err, len(res.Parts), res.Parts[:1])
	}
}

func TestSecurity_T225_ATokenTheServerEchoesIsNowhere(t *testing.T) {
	t.Parallel()

	f := newHTTP(t, "json")
	f.logic = &fakeLogic{mode: "ok", leak: bearer}

	s, err := f.open(t, fastLimits(), f.def(bearer, "echo"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = s.Close() }()

	rep, err := s.Report(context.Background())
	if err != nil || rep.Dropped != 1 || len(rep.Tools) != 9 {
		t.Fatalf("report: %v, %d tools, %d dropped", err, len(rep.Tools), rep.Dropped)
	}

	res, err := s.Call(context.Background(), "echo", nil)
	if err != nil || res.Text != connections.EchoedAnswer {
		t.Errorf("call: %v %+v", err, res)
	}

	if all := fmt.Sprintf("%+v %+v", rep, res); strings.Contains(all, bearer) || strings.Contains(all, bearer[7:]) {
		t.Errorf("the token is in %s", all)
	}
}

// The document of a connection holds the names of the allowed tools, and can hold the token in an escaped
// form. What is looked for in the message is the token itself.
func TestSecurity_T225_TheTestLooksForTheTokenAndNotForTheDocument(t *testing.T) {
	t.Parallel()

	f := newHTTP(t, "json")
	doc := `{"format":"stuarty-mcp-server","transport":"http","token":"` + bearer + `","allowed_tools":["write_file"]}`

	connectionstest.New(t, "mcp_server", f.endpoint(), doc).Do(
		t, func(ctx context.Context, cred connections.Credential) {
			res, err := New(Options{Limits: fastLimits()}).Test(ctx, cred)
			if err != nil || !strings.Contains(res.Message, "write_file") {
				t.Errorf("the name of an allowed tool dropped the message: %v %q", err, res.Message)
			}
		},
	)

	var b strings.Builder
	for _, r := range bearer {
		fmt.Fprintf(&b, `\u%04x`, r)
	}

	escaped := b.String()

	g := newHTTP(t, "json")
	g.logic = &fakeLogic{mode: "ok", leak: bearer}

	connectionstest.New(t, "mcp_server", g.endpoint(), strings.Replace(doc, bearer, escaped, 1)).Do(
		t, func(ctx context.Context, cred connections.Credential) {
			res, err := New(Options{Limits: fastLimits()}).Test(ctx, cred)
			if err != nil || !res.OK || strings.Contains(res.Message, bearer) {
				t.Errorf("a token written with escapes: %v %+v", err, res)
			}

			for _, r := range g.reqs {
				if r.header.Get("Authorization") != "Bearer "+bearer {
					t.Errorf("the server got %q", r.header.Get("Authorization"))
				}
			}
		},
	)
}

type failingDoer struct{ err error }

func (f failingDoer) Do(r *http.Request) (*http.Response, error) {
	return nil, &url.Error{Op: "Post", URL: r.URL.String(), Err: f.err}
}

func TestSecurity_T225_TheAddressOfTheServerIsInNoError(t *testing.T) {
	t.Parallel()

	for _, cause := range []error{
		context.Canceled, context.DeadlineExceeded, outbound.ErrDestination, outbound.ErrNoConnection,
		outbound.ErrNotPublic, io.ErrUnexpectedEOF,
	} {
		_, err := New(Options{Limits: fastLimits()}).OpenHTTP(
			context.Background(), failingDoer{err: cause}, "https://example.com/CANARY-PATH",
			coreconn.MCPServer{Transport: coreconn.TransportHTTP},
		)
		if err == nil || strings.Contains(err.Error(), "CANARY") {
			t.Errorf("%v: %v", cause, err)
		}

		if gateError(cause) && !errors.Is(err, cause) {
			t.Errorf("%v is not recognized in %v", cause, err)
		}
	}
}

func TestSecurity_T226_AStreamOfCommentsIsBounded(t *testing.T) {
	t.Parallel()

	f := newHTTP(t, "comments")
	l := fastLimits()
	l.MaxStream = 64 << 10

	if _, err := f.open(t, l, f.def("")); kindOf(err) != "too_large/stream" {
		t.Errorf("a stream with no event: %s", kindOf(err))
	}
}

// A request that is given up on is cancelled at the server, whoever gives up: the time limit, the caller, or
// the end of the session. initialize is never cancelled (the page utilities/cancellation).
func TestARequestThatIsGivenUpOnIsCancelled(t *testing.T) {
	t.Parallel()

	for _, who := range []string{"the limit", "the caller", "the session"} {
		f := newHTTP(t, "json")
		f.logic = &fakeLogic{mode: "hang"}

		l := fastLimits()
		if who == "the limit" {
			l.Call = 300 * time.Millisecond
		}

		s, err := f.open(t, l, f.def("", "echo"))
		if err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)

		go func() {
			_, err := s.Call(ctx, "echo", nil)
			done <- err
		}()

		called := func(method string) bool {
			f.mu.Lock()
			defer f.mu.Unlock()

			for _, r := range f.reqs {
				if strings.Contains(r.body, `"`+method+`"`) {
					return true
				}
			}

			return false
		}

		if !until(func() bool { return called("tools/call") }) {
			t.Fatal("the call did not reach the server")
		}

		want := "timeout/http"

		switch who {
		case "the caller":
			cancel()

			want = "other:context canceled"
		case "the session":
			_ = s.Close()

			want = "unavailable/closed"
		}

		if got := kindOf(<-done); got != want {
			t.Errorf("%s: %s, want %s", who, got, want)
		}

		cancel()

		if !called("notifications/cancelled") {
			t.Errorf("%s: the server was not told", who)
		}

		_, err = s.Tools(context.Background())
		if kindOf(err) != "unavailable/closed" {
			t.Errorf("%s: the session can still be used: %s", who, kindOf(err))
		}
	}

	if _, err := cancelLine(1, methodInitialize); err == nil {
		t.Error("initialize can be cancelled")
	}
}

func TestSecurity_T221_ACrashKillsWhatTheServerStarted(t *testing.T) {
	t.Parallel()

	pidfile := filepath.Join(t.TempDir(), "pid")
	s := open(t, fakeDef(t, "crash", map[string]string{"FAKE_MCP_PIDFILE": pidfile}, "echo"))
	child := waitPid(t, pidfile+".child")

	// The server answers and exits at once: its last answer is read, although a child holds the pipe open.
	if tools, err := s.Tools(context.Background()); err != nil || len(tools) != 9 {
		t.Errorf("the answer before the crash: %v, %d tools", err, len(tools))
	}

	// The session is not closed: the crash alone ends the tree.
	waitDead(t, "the child of a server that crashed", child)

	start := time.Now()

	if _, err := s.Tools(context.Background()); err == nil || time.Since(start) > 4*time.Second {
		t.Errorf("a call after the crash: %v after %v", err, time.Since(start))
	}
}

func TestSecurity_T221_AServerThatReadsNothingIsKilled(t *testing.T) {
	t.Parallel()

	pidfile := filepath.Join(t.TempDir(), "pid")
	def := fakeDef(t, "deaf", map[string]string{"FAKE_MCP_PIDFILE": pidfile}, "echo")

	l := fastLimits()
	l.Call = time.Second

	s, err := New(Options{Limits: l}).OpenStdio(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}

	// The request is larger than the buffer of a pipe, so its write cannot end.
	_, err = s.Call(context.Background(), "echo", json.RawMessage(`{"a":"`+strings.Repeat("x", 400<<10)+`"}`))
	if kindOf(err) != "timeout/write" {
		t.Errorf("got %s", kindOf(err))
	}

	waitDead(t, "the server that reads nothing", waitPid(t, pidfile+".server"))
}

// A removed connection, a shutdown and a cancel end a server also while it is being started or called, and
// return only when its processes are gone.
func TestSecurity_T221_StopAndShutdownLeaveNoProcess(t *testing.T) {
	t.Parallel()

	connection := func(id, mode, pidfile string) connections.Credential {
		def := fakeDef(t, mode, map[string]string{"FAKE_MCP_PIDFILE": pidfile}, "echo")

		doc, err := def.Marshal()
		if err != nil {
			t.Fatal(err)
		}

		return connections.Credential{Secret: doc, Connection: connections.Connection{ID: id}}
	}

	l := fastLimits()
	l.Start, l.Call = time.Minute, time.Minute

	m := New(Options{Limits: l})
	dir := t.TempDir()

	// One connection is in the middle of its handshake, and two wait for the answer to a call.
	starting := make(chan error, 1)

	go func() {
		_, err := m.Open(context.Background(), connection("con_start", "silent", filepath.Join(dir, "start")))
		starting <- err
	}()

	startPid := waitPid(t, filepath.Join(dir, "start.server"))
	calls := map[string]chan error{}
	pids := map[string]int{}

	for _, id := range []string{"con_a", "con_b"} {
		s, err := m.Open(context.Background(), connection(id, "hang", filepath.Join(dir, id)))
		if err != nil {
			t.Fatal(err)
		}

		done := make(chan error, 1)
		calls[id], pids[id] = done, waitPid(t, filepath.Join(dir, id+".server"))

		go func() {
			_, err := s.Call(context.Background(), "echo", nil)
			done <- err
		}()
	}

	m.Stop("con_start")

	if err := <-starting; kindOf(err) != "unavailable/closed" {
		t.Errorf("stopped during its handshake: %v", err)
	}

	m.Stop("con_a")

	if err := <-calls["con_a"]; kindOf(err) != "unavailable/closed" {
		t.Errorf("stopped during a call: %v", err)
	}

	if alive(startPid) || alive(pids["con_a"]) || !alive(pids["con_b"]) {
		t.Errorf(
			"after Stop: start %v, a %v, b %v; only b must live",
			alive(startPid), alive(pids["con_a"]), alive(pids["con_b"]),
		)
	}

	m.Close()

	if err := <-calls["con_b"]; kindOf(err) != "unavailable/closed" {
		t.Errorf("a call at shutdown: %v", err)
	}

	if alive(pids["con_b"]) {
		t.Error("a process is left after Close")
	}

	if _, err := m.Open(
		context.Background(), connection("con_c", "ok", filepath.Join(dir, "late")),
	); kindOf(err) != "unavailable/closed" {
		t.Errorf("a session was opened after Close: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "late.server")); !os.IsNotExist(err) {
		t.Error("a process was started after Close")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := New(Options{}).Open(
		ctx, connection("con_d", "ok", filepath.Join(dir, "cancelled")),
	); !errors.Is(err, context.Canceled) {
		t.Errorf("a start that was cancelled: %v", err)
	}
}

// The file that is checked is the file that is started, whatever name the system knows it by.
func TestSecurity_T221_AnotherNameIsNoWayAroundThePolicy(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	ext := ""

	if runtime.GOOS == "windows" {
		ext = ".exe"
	}

	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}

		return path
	}

	refused := []string{filepath.Join(dir, "missing"+ext), dir}

	if runtime.GOOS == "windows" {
		mark := filepath.Join(dir, "ran.txt")

		// Windows would start server.bat, through cmd.exe, for the plain file server.
		write("server.bat", "@echo off\r\necho ran> \""+mark+"\"\r\n")

		refused = append(
			refused,
			write("server", "not a program"),
			`/tools/server`,
			`C:server.exe`,
			`\\host\share\a.exe`,
		)

		defer func() {
			if _, err := os.Stat(mark); !os.IsNotExist(err) {
				t.Error("a script was run in the place of the file that was checked")
			}
		}()
	}

	shell := write("bash"+ext, "x")
	link := filepath.Join(dir, "innocent"+ext)

	if err := os.Symlink(shell, link); err != nil {
		t.Logf("no symbolic links here, so a link to a shell is not checked: %v", err)
	} else {
		refused = append(refused, link)
	}

	for _, path := range refused {
		if _, err := New(Options{Limits: fastLimits()}).OpenStdio(
			context.Background(), coreconn.MCPServer{Transport: coreconn.TransportStdio, Command: path},
		); !strings.HasPrefix(kindOf(err), KindStart+"/") {
			t.Errorf("%s: %v", path, err)
		}

		if _, err := ResolveCommand(path); err == nil {
			t.Errorf("%s was resolved", path)
		}
	}
}
