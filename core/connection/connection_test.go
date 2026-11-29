package connection

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func stdioDoc(cmd string, extra string) []byte {
	return []byte(`{"format":"stuarty-mcp-server","transport":"stdio","command":` + quote(cmd) + extra + `}`)
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func TestCheckRecordDrive(t *testing.T) {
	t.Parallel()

	good := DefaultHosts(KindGoogleDrive)
	if ferr := CheckRecord(KindGoogleDrive, "https://www.googleapis.com", good, []string{"video"}); ferr != nil {
		t.Fatalf("default drive record refused: %v", ferr)
	}

	cases := []struct {
		name     string
		endpoint string
		hosts    []string
		accepts  []string
		path     string
	}{
		{
			"other host",
			"https://www.googleapis.com",
			[]string{"www.googleapis.com", "evil.example.com"},
			[]string{"video"},
			"hosts[1]",
		},
		{"other endpoint", "https://drive.example.com", good, []string{"video"}, "endpoint"},
		{"text accepted", "https://www.googleapis.com", good, []string{"text"}, "accepts[0]"},
	}

	for _, c := range cases {
		ferr := CheckRecord(KindGoogleDrive, c.endpoint, c.hosts, c.accepts)
		if ferr == nil || ferr.Path != c.path {
			t.Errorf("%s: got %v, want path %s", c.name, ferr, c.path)
		}
	}

	if ferr := CheckRecord(
		KindGoogleDrive,
		"http://127.0.0.1:9",
		[]string{"127.0.0.1"},
		[]string{"image"},
	); ferr != nil {
		t.Errorf("a loopback fake server must be allowed: %v", ferr)
	}
}

func TestCheckRecordFigmaImageHost(t *testing.T) {
	t.Parallel()

	ok := []string{HostFigmaAPI, "images.example.com"}
	if ferr := CheckRecord(KindFigma, "https://api.figma.com", ok, []string{"image"}); ferr != nil {
		t.Fatalf("figma with an image host refused: %v", ferr)
	}

	for _, h := range []string{"10.0.0.5", "intranet", "*.example.com"} {
		if ferr := CheckRecord(
			KindFigma,
			"https://api.figma.com",
			[]string{HostFigmaAPI, h},
			[]string{"image"},
		); ferr == nil {
			t.Errorf("image host %q was accepted", h)
		}
	}

	if CheckRecord(KindFigma, "https://example.com", ok, []string{"image"}) == nil {
		t.Error("a figma endpoint on another host was accepted")
	}
}

func TestDefaultsAreValid(t *testing.T) {
	t.Parallel()

	for _, k := range []string{KindGoogleDrive, KindFigma} {
		if ferr := CheckRecord(k, DefaultEndpoint(k), DefaultHosts(k), DefaultAccepts(k)); ferr != nil {
			t.Errorf("%s defaults: %v", k, ferr)
		}
	}

	if ferr := CheckRecord("youtube", "", nil, nil); ferr == nil || ferr.Path != "kind" {
		t.Errorf("foreign kind: %v", ferr)
	}
}

func TestDriveSecret(t *testing.T) {
	t.Parallel()

	raw := `{"format":"stuarty-gdrive","client_id":"id.apps","client_secret":"s3cret","refresh_token":"","allow_export":false,"account":""}`

	s, ferr := ParseDriveSecret([]byte(raw))
	if ferr != nil {
		t.Fatal(ferr)
	}

	if got := s.Scopes(); !slices.Equal(got, []string{ScopeDriveReadonly}) {
		t.Errorf("default scopes %v", got)
	}

	s.AllowExport = true
	if got := s.Scopes(); !slices.Equal(got, []string{ScopeDriveReadonly, ScopeDriveFile}) {
		t.Errorf("export scopes %v", got)
	}

	out, err := s.Marshal()
	if err != nil {
		t.Fatal(err)
	}

	if _, ferr := ParseDriveSecret(out); ferr != nil {
		t.Errorf("round trip: %v", ferr)
	}

	for name, bad := range map[string]string{
		"unknown member": `{"format":"stuarty-gdrive","client_id":"a","client_secret":"b","extra":1}`,
		"wrong format":   `{"format":"stuarty-figma","client_id":"a","client_secret":"b"}`,
		"no client":      `{"format":"stuarty-gdrive","client_id":"","client_secret":"b"}`,
		"space in token": `{"format":"stuarty-gdrive","client_id":"a b","client_secret":"b"}`,
		"trailing":       raw + ` {}`,
		"not json":       `nope`,
	} {
		if _, ferr := ParseDriveSecret([]byte(bad)); ferr == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestDecodeErrorNeverQuotesTheSecret(t *testing.T) {
	t.Parallel()

	_, ferr := ParseDriveSecret([]byte(`{"format":"stuarty-gdrive","client_id":"CANARY-ID","client_secret":123}`))
	if ferr == nil || strings.Contains(ferr.Error(), "CANARY") {
		t.Fatalf("error %v", ferr)
	}
}

func TestFigmaSecret(t *testing.T) {
	t.Parallel()

	if _, ferr := ParseFigmaSecret(
		[]byte(`{"format":"stuarty-figma","auth":"token","token":"figd_abc"}`),
	); ferr != nil {
		t.Errorf("token mode: %v", ferr)
	}

	oauth := `{"format":"stuarty-figma","auth":"oauth","client_id":"a","client_secret":"b","expires_at":"2026-11-28T10:00:00Z"}`
	if _, ferr := ParseFigmaSecret([]byte(oauth)); ferr != nil {
		t.Errorf("oauth mode: %v", ferr)
	}

	for name, bad := range map[string]string{
		"token with oauth member": `{"format":"stuarty-figma","auth":"token","token":"t","client_id":"a"}`,
		"oauth with token":        `{"format":"stuarty-figma","auth":"oauth","token":"t","client_id":"a","client_secret":"b"}`,
		"no mode":                 `{"format":"stuarty-figma","token":"t"}`,
		"bad expiry":              `{"format":"stuarty-figma","auth":"oauth","client_id":"a","client_secret":"b","expires_at":"soon"}`,
		"newline in token":        `{"format":"stuarty-figma","auth":"token","token":"a\nb"}`,
	} {
		if _, ferr := ParseFigmaSecret([]byte(bad)); ferr == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestCheckCommand(t *testing.T) {
	t.Parallel()

	for _, ok := range []string{`/usr/local/bin/op-mcp`, `C:\Tools\server.exe`, `C:/Tools/server.EXE`} {
		if ferr := CheckCommand(ok); ferr != nil {
			t.Errorf("%q refused: %v", ok, ferr)
		}
	}

	for _, bad := range []string{
		"", "npx", "./server", `bin\server.exe`, "/usr/bin/../bin/x", "/bin/sh", "/bin/bash", `C:\Windows\System32\cmd.exe`,
		`C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`, "/usr/bin/env", `C:\x\run.bat`, `C:\x\run.CMD`, "/a/b\nc", "/",
		// A network or device path: opening it connects to another machine.
		`\\host\share\srv.exe`, `//host/share/srv.exe`, `/\host\share\srv.exe`, `\\?\C:\Tools\server.exe`,
		// What Windows would start under another name than the one that was checked.
		`C:\x\server`, `C:\x\cmd.exe.`, `C:\x\cmd.exe `, `C:\x\run.bat.`, `C:\x\notes.txt:server.exe`, `C:\x\wscript.exe`,
		// A command that does not look like what it runs.
		"/opt/\u202eexe.srv", "/opt/srv\u200b", "/opt/srv\u2028", "/opt/\ufffd",
	} {
		if ferr := CheckCommand(bad); ferr == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestParseMCPServer(t *testing.T) {
	t.Parallel()

	s, ferr := ParseMCPServer(
		stdioDoc("/opt/srv", `,"args":["--mcp"],"env":{"LOG_LEVEL":"debug"},"allowed_tools":["a.b","c"]`),
	)
	if ferr != nil {
		t.Fatal(ferr)
	}

	if s.ShareWithAgents || s.ReadOnly {
		t.Error("sharing with agents must default to off")
	}

	httpDoc := `{"format":"stuarty-mcp-server","transport":"http","preset":"openpencil","token":"abc"}`
	if _, ferr := ParseMCPServer([]byte(httpDoc)); ferr != nil {
		t.Errorf("http: %v", ferr)
	}

	bad := map[string][]byte{
		"relative command":  stdioDoc("srv", ``),
		"secret env":        stdioDoc("/opt/srv", `,"env":{"OPENAI_API_KEY":"x"}`),
		"token env":         stdioDoc("/opt/srv", `,"env":{"MY_TOKEN":"x"}`),
		"stuarty env":       stdioDoc("/opt/srv", `,"env":{"STUARTY_HOME":"x"}`),
		"auth env":          stdioDoc("/opt/srv", `,"env":{"OAUTH_X":"x"}`),
		"lower env":         stdioDoc("/opt/srv", `,"env":{"path":"x"}`),
		"nul in env":        stdioDoc("/opt/srv", `,"env":{"A":"x\u0000"}`),
		"newline arg":       stdioDoc("/opt/srv", `,"args":["a\nb"]`),
		"too many args":     stdioDoc("/opt/srv", `,"args":[`+strings.TrimSuffix(strings.Repeat(`"a",`, 33), ",")+`]`),
		"bad tool":          stdioDoc("/opt/srv", `,"allowed_tools":["a b"]`),
		"dup tool":          stdioDoc("/opt/srv", `,"allowed_tools":["a","a"]`),
		"token on stdio":    stdioDoc("/opt/srv", `,"token":"t"`),
		"command on http":   []byte(`{"format":"stuarty-mcp-server","transport":"http","command":"/opt/srv"}`),
		"unknown preset":    []byte(`{"format":"stuarty-mcp-server","transport":"http","preset":"nope"}`),
		"unknown transport": []byte(`{"format":"stuarty-mcp-server","transport":"ws"}`),
		"ws in http token":  []byte(`{"format":"stuarty-mcp-server","transport":"http","token":"a b"}`),
	}

	for name, doc := range bad {
		if _, ferr := ParseMCPServer(doc); ferr == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestBuildEnvInheritsOnlyTheAllowlist(t *testing.T) {
	t.Parallel()

	parent := map[string]string{
		"PATH":                  "/bin",
		"HOME":                  "/home/u",
		"STUARTY_MASTER_KEY":    "CANARY",
		"AWS_SECRET_ACCESS_KEY": "CANARY",
		"LANG":                  "C",
	}

	s := MCPServer{Env: map[string]string{"LOG_LEVEL": "debug", "LANG": "pt_BR"}}

	env := s.BuildEnv(func(k string) (string, bool) { v, ok := parent[k]; return v, ok })
	joined := strings.Join(env, "\n")

	if strings.Contains(joined, "CANARY") {
		t.Fatalf("a secret of the parent reached the child: %v", env)
	}

	want := []string{"HOME=/home/u", "LANG=pt_BR", "LOG_LEVEL=debug", "PATH=/bin"}
	if !slices.Equal(env, want) {
		t.Errorf("env %v, want %v", env, want)
	}
}

func TestCanCall(t *testing.T) {
	t.Parallel()

	s := MCPServer{AllowedTools: []string{"read", "write"}, ReadOnly: true}

	cases := []struct {
		name         string
		listed, hint bool
		want         error
	}{
		{"read", true, true, nil},
		{"write", true, false, ErrToolNotReadOnly},
		{"other", true, true, ErrToolNotAllowed},
		{"read", false, true, ErrToolNotListed},
		{"bad name!", true, true, ErrToolNotListed},
	}

	for _, c := range cases {
		if err := s.CanCall(c.name, c.listed, c.hint); !errors.Is(err, c.want) {
			t.Errorf("%s listed=%v hint=%v: got %v want %v", c.name, c.listed, c.hint, err, c.want)
		}
	}

	// A claim of read-only never widens: a tool outside the list stays refused.
	if err := (MCPServer{}).CanCall("read", true, true); !errors.Is(err, ErrToolNotAllowed) {
		t.Errorf("empty list must allow nothing: %v", err)
	}
}

func TestValidateMCPRecord(t *testing.T) {
	t.Parallel()

	doc := stdioDoc("/opt/srv", ``)
	if ferr := Validate(
		KindMCPServer,
		MCPPlaceholderEndpoint,
		[]string{"localhost"},
		[]string{"text"},
		doc,
	); ferr != nil {
		t.Fatalf("stdio record: %v", ferr)
	}

	if ferr := Validate(
		KindMCPServer,
		"https://example.com",
		[]string{"example.com"},
		[]string{"text"},
		doc,
	); ferr == nil {
		t.Error("a stdio server with a network endpoint was accepted")
	}

	httpDoc := []byte(`{"format":"stuarty-mcp-server","transport":"http"}`)
	if ferr := Validate(
		KindMCPServer,
		"http://127.0.0.1:9/mcp",
		[]string{"127.0.0.1"},
		[]string{"text"},
		httpDoc,
	); ferr != nil {
		t.Errorf("http record: %v", ferr)
	}

	if ferr := Validate(
		KindFigma,
		"https://api.figma.com",
		[]string{HostFigmaAPI},
		[]string{"image"},
		doc,
	); ferr == nil {
		t.Error("a figma record with an MCP document was accepted")
	}
}

func TestDriveQuery(t *testing.T) {
	t.Parallel()

	q, err := DriveQuery("abc_123-X", `it's a \ test`)
	if err != nil {
		t.Fatal(err)
	}

	want := `'abc_123-X' in parents and trashed = false and name contains 'it\'s a \\ test'`
	if q != want {
		t.Errorf("q = %s\nwant %s", q, want)
	}

	for _, folder := range []string{"a' or '1'='1", "a b", strings.Repeat("a", 129)} {
		if _, err := DriveQuery(folder, ""); err == nil {
			t.Errorf("folder %q accepted", folder)
		}
	}

	if _, err := DriveQuery("", "a\nb"); err == nil {
		t.Error("control character in the text accepted")
	}

	if q, _ := DriveQuery("", ""); q != "trashed = false" {
		t.Errorf("empty query %q", q)
	}
}

func TestFigmaAndDriveInputs(t *testing.T) {
	t.Parallel()

	if err := ValidFigmaNodeIDs([]string{"1:2", "3:4;5:6"}); err != nil {
		t.Error(err)
	}

	for _, bad := range [][]string{nil, {"1:2,3:4"}, {"1 2"}, {"1:2", "1:2"}, {"a&b=c"}} {
		if ValidFigmaNodeIDs(bad) == nil {
			t.Errorf("%v accepted", bad)
		}
	}

	if !ValidFigmaScale(0.01) || !ValidFigmaScale(4) || ValidFigmaScale(0) || ValidFigmaScale(4.1) {
		t.Error("scale range")
	}

	if !FigmaImageFormat("png") || FigmaImageFormat("svg") || FigmaImageFormat("pdf") {
		t.Error("formats")
	}

	if !ValidFigmaKey("AbC123") || ValidFigmaKey("a/b") || ValidFigmaKey("../x") {
		t.Error("figma key")
	}

	if n, err := DrivePageSize(0); n != 50 || err != nil {
		t.Error("default page size")
	}

	if _, err := DrivePageSize(101); err == nil {
		t.Error("page size above 100")
	}

	for mime, want := range map[string]string{"video/mp4": "video", "IMAGE/PNG": "image", "audio/wav": "audio"} {
		if got, ok := DriveMedia(mime); !ok || got != want {
			t.Errorf("%s: %s %v", mime, got, ok)
		}
	}

	for _, mime := range []string{"application/vnd.google-apps.document", DriveFolderMime, "text/plain", ""} {
		if _, ok := DriveMedia(mime); ok {
			t.Errorf("%q is not media", mime)
		}
	}
}

func TestPresets(t *testing.T) {
	t.Parallel()

	art, ok := PresetByID("artcraft")
	if !ok || art.Confirmed || len(art.Transports) != 0 {
		t.Errorf("artcraft must be an unconfirmed entry with no transport: %+v", art)
	}

	op, _ := PresetByID("openpencil")
	if !slices.Contains(op.Transports, TransportHTTP) || !strings.Contains(op.HTTPShape, "127.0.0.1") {
		t.Errorf("openpencil: %+v", op)
	}

	if _, ok := PresetByID("nope"); ok {
		t.Error("unknown preset")
	}

	for _, p := range Presets() {
		if p.Source == "" || p.Read == "" {
			t.Errorf("%s has no source or read date", p.ID)
		}
	}
}
