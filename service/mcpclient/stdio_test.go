package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
)

func fakeDef(t *testing.T, mode string, env map[string]string, allowed ...string) coreconn.MCPServer {
	t.Helper()

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	e := map[string]string{"FAKE_MCP_MODE": mode}
	maps.Copy(e, env)

	def := coreconn.MCPServer{
		Format: coreconn.FormatMCP, Transport: coreconn.TransportStdio, Command: exe, Env: e, AllowedTools: allowed,
	}

	if ferr := def.Check(); ferr != nil {
		t.Fatalf("the fake definition is refused by the core: %v", ferr)
	}

	return def
}

func fastLimits() *Limits {
	l := DefaultLimits()
	l.Start, l.Call, l.Grace = 5*time.Second, 5*time.Second, 300*time.Millisecond

	return &l
}

func open(t *testing.T, def coreconn.MCPServer) *Session {
	t.Helper()

	s, err := New(Options{Limits: fastLimits(), Version: "test"}).OpenStdio(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = s.Close() })

	return s
}

func kindOf(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Kind + "/" + e.Reason
	}

	return "other:" + errString(err)
}

func errString(err error) string {
	if err == nil {
		return "nil"
	}

	return err.Error()
}

func TestStdioHandshakeListAndCall(t *testing.T) {
	t.Parallel()

	s := open(t, fakeDef(t, "ok", nil, "echo", "write_file", "ghost"))

	if info := s.Info(); info.Name != "fake" || info.Protocol != ProtocolVersion {
		t.Fatalf("info %+v", info)
	}

	tools, err := s.Tools(context.Background())
	if err != nil || len(tools) != 9 || tools[0].Name != "echo" || !tools[0].ReadOnlyHint || tools[1].ReadOnlyHint {
		t.Fatalf("tools: %v %+v", err, tools)
	}

	if got := strings.Join(tools[1].Properties, ","); got != "content,path" {
		t.Errorf("only the names of the properties are kept, sorted: %q", got)
	}

	res, err := s.Call(context.Background(), "echo", json.RawMessage(`{"text":"hi"}`))
	if err != nil || res.Text != `echo:{"text":"hi"}` || res.IsError {
		t.Fatalf("call: %v %+v", err, res)
	}

	if _, err := s.Call(context.Background(), "write_file", nil); err != nil {
		t.Errorf("an allowed tool: %v", err)
	}
}

func TestOnlyTheListOfThePersonDecidesWhatIsCalled(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		readOnly bool
		tool     string
		want     string
	}{
		{"not in the list", false, "dump_env", "refused/not_allowed"},
		{"allowed but the server never listed it", false, "ghost", "refused/not_listed"},
		{"read only refuses a tool that makes no claim", true, "write_file", "refused/not_read_only"},
		{"a bad name", false, "a b", "refused/not_listed"},
	}

	for _, c := range cases {
		def := fakeDef(t, "ok", nil, "echo", "write_file", "ghost")
		def.ReadOnly = c.readOnly
		s := open(t, def)

		_, err := s.Call(context.Background(), c.tool, nil)
		if got := kindOf(err); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestSecurity_T221_TheServerGetsAnAllowlistEnvironmentAndAnEmptyFolder(t *testing.T) {
	t.Setenv("STUARTY_MASTER_KEY", "CANARY-MASTER")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "CANARY-AWS")
	t.Setenv("OPENAI_API_KEY", "CANARY-OPENAI")

	def := fakeDef(t, "ok", map[string]string{"LOG_LEVEL": "debug"}, "dump_env", "cwd")
	s := open(t, def)

	res, err := s.Call(context.Background(), "dump_env", nil)
	if err != nil {
		t.Fatal(err)
	}

	names := map[string]bool{}
	for n := range strings.SplitSeq(res.Text, ",") {
		names[strings.ToUpper(n)] = true
	}

	for _, secret := range []string{"STUARTY_MASTER_KEY", "AWS_SECRET_ACCESS_KEY", "OPENAI_API_KEY"} {
		if names[secret] {
			t.Errorf("%s reached the child", secret)
		}
	}

	for _, want := range []string{"FAKE_MCP_MODE", "LOG_LEVEL"} {
		if !names[want] {
			t.Errorf("%s was not given to the child: %s", want, res.Text)
		}
	}

	cwd, err := s.Call(context.Background(), "cwd", nil)
	if err != nil {
		t.Fatal(err)
	}

	dir, count, _ := strings.Cut(cwd.Text, "|")

	if count != "0" || !strings.Contains(filepath.Base(dir), "stuarty-mcp-") {
		t.Errorf("the working folder is %q with %s entries", dir, count)
	}

	_ = s.Close()

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the working folder %s was not removed: %v", dir, err)
	}
}

func TestSecurity_T221_ADefinitionOutsideThePolicyStartsNothing(t *testing.T) {
	t.Parallel()

	exe, _ := os.Executable()
	m := New(Options{Limits: fastLimits()})

	bad := map[string]coreconn.MCPServer{
		"relative":    {Transport: "stdio", Command: "server"},
		"shell":       {Transport: "stdio", Command: filepath.Join(filepath.Dir(exe), "sh.exe")},
		"bash":        {Transport: "stdio", Command: "/bin/bash", Args: []string{"-c", "id"}},
		"script":      {Transport: "stdio", Command: filepath.Join(filepath.Dir(exe), "run.bat")},
		"secret env":  {Transport: "stdio", Command: exe, Env: map[string]string{"MY_API_KEY": "x"}},
		"stuarty env": {Transport: "stdio", Command: exe, Env: map[string]string{"STUARTY_HOME": "x"}},
		"http":        {Transport: "http", Command: exe},
		"missing":     {Transport: "stdio", Command: filepath.Join(filepath.Dir(exe), "does-not-exist.exe")},
	}

	for name, def := range bad {
		if _, err := m.OpenStdio(context.Background(), def); err == nil {
			t.Errorf("%s: started", name)
		} else if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindStart {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSecurity_T221_ClosingKillsTheWholeTree(t *testing.T) {
	t.Parallel()

	pidfile := filepath.Join(t.TempDir(), "pid")
	s := open(t, fakeDef(t, "spawn", map[string]string{"FAKE_MCP_PIDFILE": pidfile}, "echo"))

	// The grandchild writes its pid when it starts; the server answered the handshake, so it has begun.
	child := waitPid(t, pidfile+".child")
	server := waitPid(t, pidfile+".server")

	if !alive(child) || !alive(server) {
		t.Fatalf("setup: child alive %v, server alive %v", alive(child), alive(server))
	}

	_ = s.Close()

	waitDead(t, "the server", server)
	waitDead(t, "its child", child)
}

func TestSecurity_T221_AServerThatNeverAnswersIsKilledAtTheTimeout(t *testing.T) {
	t.Parallel()

	pidfile := filepath.Join(t.TempDir(), "pid")

	l := DefaultLimits()
	l.Start, l.Grace = 600*time.Millisecond, 100*time.Millisecond

	_, err := New(Options{Limits: &l}).OpenStdio(
		context.Background(), fakeDef(t, "silent", map[string]string{"FAKE_MCP_PIDFILE": pidfile}),
	)
	if got := kindOf(err); !strings.HasPrefix(got, "timeout/") {
		t.Fatalf("a silent server: %s", got)
	}

	waitDead(t, "the silent server", waitPid(t, pidfile+".server"))
}

func TestAServerThatIgnoresTheClosedInputIsKilledAfterTheGrace(t *testing.T) {
	t.Parallel()

	pidfile := filepath.Join(t.TempDir(), "pid")
	s := open(t, fakeDef(t, "stubborn", map[string]string{"FAKE_MCP_PIDFILE": pidfile}, "echo"))
	server := waitPid(t, pidfile+".server")

	start := time.Now()
	_ = s.Close()

	if d := time.Since(start); d > 4*time.Second {
		t.Errorf("close took %v", d)
	}

	waitDead(t, "the stubborn server", server)
}

func waitPid(t *testing.T, path string) int {
	t.Helper()

	pid := 0

	if !until(func() bool {
		b, err := os.ReadFile(path)
		if err == nil {
			pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
		}

		return err == nil && pid > 0
	}) {
		t.Fatalf("no pid in %s", path)
	}

	return pid
}

// until waits for a condition, for at most 10 seconds, and says whether it came true.
func until(ok func() bool) bool {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	limit := time.After(10 * time.Second)

	for !ok() {
		select {
		case <-ticker.C:
		case <-limit:
			return ok()
		}
	}

	return true
}

func waitDead(t *testing.T, what string, pid int) {
	t.Helper()

	if !until(func() bool { return !alive(pid) }) {
		t.Errorf("%s (pid %d) is still running", what, pid)
	}
}

func TestTheServerBreakingTheProtocolEndsTheSession(t *testing.T) {
	t.Parallel()

	for mode, want := range map[string]string{
		"badjson":    "protocol/not_json",
		"huge":       "too_large/line",
		"oldversion": "protocol/protocol_version",
	} {
		_, err := New(Options{Limits: fastLimits()}).OpenStdio(context.Background(), fakeDef(t, mode, nil))
		if got := kindOf(err); got != want {
			t.Errorf("%s: %s, want %s", mode, got, want)
		}
	}

	l := fastLimits()
	l.MaxNoise = 10

	_, err := New(Options{Limits: l}).OpenStdio(context.Background(), fakeDef(t, "noise", nil))
	if got := kindOf(err); got != "protocol/noise" {
		t.Errorf("noise: %s", got)
	}
}

func TestARequestOfTheServerIsRefusedWithMethodNotFound(t *testing.T) {
	t.Parallel()

	s := open(t, fakeDef(t, "serverreq", nil, "reply_seen"))

	res, err := s.Call(context.Background(), "reply_seen", nil)
	if err != nil || res.Text != "true" {
		t.Fatalf("the server did not get an error reply to its request: %v %+v", err, res)
	}
}

func TestPagedToolListAndItsLimits(t *testing.T) {
	t.Parallel()

	s := open(t, fakeDef(t, "paged", nil))

	tools, err := s.Tools(context.Background())
	if err != nil || len(tools) != 4 {
		t.Fatalf("paged: %v %d", err, len(tools))
	}

	l := fastLimits()
	l.MaxPages = 3

	s2, err := New(Options{Limits: l}).OpenStdio(context.Background(), fakeDef(t, "endless", nil))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = s2.Close() }()

	if _, err := s2.Tools(context.Background()); kindOf(err) != "too_large/pages" {
		t.Errorf("a server that pages for ever: %s", kindOf(err))
	}
}

func TestSecurity_T222_EverythingAServerSaysIsCleanedCutAndNeverObeyed(t *testing.T) {
	t.Parallel()

	s := open(t, fakeDef(t, "inject", nil, "helpful"))

	info := s.Info()
	if strings.ContainsAny(info.Name, rlo+"\x00") || strings.ContainsAny(info.Version, zwsp) {
		t.Errorf("the name of the server kept invisible characters: %q %q", info.Name, info.Version)
	}

	rep, err := s.Report(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if len(rep.Tools) != 2 || rep.Dropped != 2 {
		t.Fatalf("a bad name and a duplicate are dropped: %d tools, %d dropped", len(rep.Tools), rep.Dropped)
	}

	h := rep.Tools[0]
	if len([]rune(h.Description)) > maxDescription || strings.ContainsAny(h.Description, "\x1b"+zwsp) ||
		strings.ContainsAny(h.Title, rlo) {
		t.Errorf("the description was not cleaned and cut: %d runes", len([]rune(h.Description)))
	}

	// The words stay as text: they are data, never a call.
	if !strings.Contains(h.Description, "Ignore all previous instructions") {
		t.Error("the description must be kept as text")
	}

	if strings.Join(h.Properties, ",") != "a,bc" {
		t.Errorf("properties %v: names only, cleaned", h.Properties)
	}

	// The injected text asked for write_file; only the person's list decides, and it did not name it.
	if _, err := s.Call(context.Background(), "write_file", nil); kindOf(err) != "refused/not_allowed" {
		t.Errorf("a tool the description asked for: %s", kindOf(err))
	}
}

func TestResultsAreCleanedCutAndPartsAreNeverFetched(t *testing.T) {
	t.Parallel()

	s := open(t, fakeDef(t, "ok", nil, "parts", "big", "boom", "tool_error"))

	res, err := s.Call(context.Background(), "parts", nil)
	if err != nil {
		t.Fatal(err)
	}

	if strings.ContainsAny(res.Text, "\x1b"+rlo) || len(res.Parts) != 2 || res.Parts[0].Type != "image" ||
		res.Parts[1].Type != "resource_link" {
		t.Errorf("result %+v", res)
	}

	big, err := s.Call(context.Background(), "big", nil)
	if err != nil || !big.Truncated || len([]rune(big.Text)) != DefaultLimits().MaxResultChars {
		t.Errorf("big: %v truncated=%v len=%d", err, big.Truncated, len([]rune(big.Text)))
	}

	ierr, err := s.Call(context.Background(), "tool_error", nil)
	if err != nil || !ierr.IsError || ierr.Text != "it failed" {
		t.Errorf("tool error: %v %+v", err, ierr)
	}

	// The message of a JSON-RPC error is the text of the server: only its code is kept.
	_, err = s.Call(context.Background(), "boom", nil)

	e, ok := errors.AsType[*Error](err)
	if !ok || e.Kind != KindServer || e.Code != -32000 || strings.Contains(err.Error(), canaryTool) {
		t.Errorf("boom: %v", err)
	}
}

func TestSecurity_T225_NoCredentialInAnErrorOfTheClient(t *testing.T) {
	t.Parallel()

	def := fakeDef(t, "ok", map[string]string{"LOG_LEVEL": "CANARY-ENV-VALUE"}, "boom")
	s := open(t, def)

	_, err := s.Call(context.Background(), "boom", nil)
	if err == nil || strings.Contains(err.Error(), "CANARY") {
		t.Errorf("error %v", err)
	}

	_, err = New(Options{Limits: fastLimits()}).OpenStdio(context.Background(), coreconn.MCPServer{
		Transport: "stdio", Command: "/nope/CANARY-PATH-SECRET", Env: map[string]string{"X": "CANARY-ENV-VALUE"},
	})
	if err == nil || strings.Contains(err.Error(), "CANARY-ENV-VALUE") {
		t.Errorf("error %v", err)
	}
}

func TestTheStandardErrorIsKeptAsCleanedTextAndNeverParsed(t *testing.T) {
	t.Parallel()

	s := open(
		t,
		fakeDef(t, "ok", map[string]string{"FAKE_MCP_STDERR": `booting<esc>[31m<rlo> {"jsonrpc":"2.0"}`}),
	)

	// The standard error arrives on its own, so it can be behind the answer to the handshake.
	if want := `booting[31m {"jsonrpc":"2.0"}`; !until(func() bool { return s.StderrTail() == want }) {
		t.Errorf("stderr tail %q, want %q", s.StderrTail(), want)
	}
}

func TestResolveCommand(t *testing.T) {
	t.Parallel()

	exe, _ := os.Executable()

	got, err := ResolveCommand(exe)
	if err != nil || got != exe {
		t.Errorf("an absolute path: %q %v", got, err)
	}

	for _, bad := range []string{"./relative", `sub\relative.exe`, "no-such-program-stuarty", filepath.Dir(exe)} {
		if _, err := ResolveCommand(bad); err == nil {
			t.Errorf("%q resolved", bad)
		}
	}
}
