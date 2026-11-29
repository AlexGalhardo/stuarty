package connection

import (
	"slices"
	"strings"
	"testing"
)

func TestCheckJSONAcceptsOneUnambiguousDocument(t *testing.T) {
	t.Parallel()

	for _, ok := range []string{
		`1`, `null`, `"a"`, `[]`, `{}`, `[{"a":1},{"a":1}]`, `{"a":{"a":{"a":1}},"b":[1,{"a":2}],"c":"a"}`, ` {"a":1} `,
		`{"A":1,"a":2}`,
	} {
		if err := CheckJSON([]byte(ok)); err != nil {
			t.Errorf("%s refused", ok)
		}
	}

	for _, bad := range []string{
		``, `{"a":1,"a":2}`, `{"b":{"a":1,"c":[],"a":2}}`, `[{"a":1,"a":1}]`, `{"a":{},"b":[{}],"a":3}`,
		`{"a":1,"\u0061":2}`, `{} {}`, `{}x`, `{"a":1`, `[1,]`, `]`, "{\"a\":\"\xff\"}",
	} {
		if CheckJSON([]byte(bad)) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// A document must not be shown as one thing and used as another: no member twice, no other spelling.
func TestADocumentIsReadOneWayOnly(t *testing.T) {
	t.Parallel()

	for name, doc := range map[string][]byte{
		"command twice":   stdioDoc("/opt/safe", `,"command":"/opt/other"`),
		"escaped name":    stdioDoc("/opt/safe", `,"\u0063ommand":"/opt/other"`),
		"another case":    stdioDoc("/opt/safe", `,"Command":"/opt/other"`),
		"only other case": []byte(`{"Format":"stuarty-mcp-server","Transport":"http"}`),
		"long s":          stdioDoc("/opt/safe", `,"tran`+"\u017f"+`port":"http"`),
		"variable twice":  stdioDoc("/opt/safe", `,"env":{"LOG_LEVEL":"a","LOG_LEVEL":"b"}`),
		"null":            []byte(`null`),
		"list":            []byte(`[]`),
		"half a pair":     stdioDoc("/opt/safe", `,"args":["\ud800"]`),
		"bidi argument":   stdioDoc("/opt/safe", ",\"args\":[\"\u202etxt\"]"),
		"hidden value":    stdioDoc("/opt/safe", ",\"env\":{\"LOG_LEVEL\":\"a\u200bb\"}"),
		"bad UTF-8":       stdioDoc("/opt/safe\xff", ``),
		"non-ASCII token": []byte(`{"format":"stuarty-mcp-server","transport":"http","token":"t` + "\u00e9" + `"}`),
	} {
		if _, ferr := ParseMCPServer(doc); ferr == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestValidToken(t *testing.T) {
	t.Parallel()

	if !ValidToken("ya29.a0-_~") {
		t.Error("a plain token was refused")
	}

	for _, bad := range []string{"", "a b", "a\r\nX: y", "caf\u00e9", strings.Repeat("a", 4097)} {
		if ValidToken(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestAnImageHostIsADNSNameAndNotAnAddressInDisguise(t *testing.T) {
	t.Parallel()

	for _, ok := range []string{"images.example.com", "a-b.s3.us-west-2.example.com", "example.xn--p1ai"} {
		if !ValidFigmaImageHost(ok) {
			t.Errorf("%q refused", ok)
		}
	}

	for _, bad := range []string{
		"", "example", "127.1", "0x7f.1", "10.0.0.0x5", "1.2.3.4", "::1", "a..b", ".example.com", "example.com.",
		"-a.example.com", "a-.example.com", "images.localhost", "images.example.com:8443", "*.example.com",
		strings.Repeat("a", 64) + ".com",
	} {
		if ValidFigmaImageHost(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

// The host that is checked is the one the HTTP client reaches, also when the address has a user.
func TestTheHostOfAnEndpointIsTheOneThatIsReached(t *testing.T) {
	t.Parallel()

	for _, endpoint := range []string{
		"https://www.googleapis.com:x@evil.example.com/", "https://www.googleapis.com:1@evil.example.com/",
		"https://www.googleapis.com@evil.example.com",
	} {
		if CheckRecord(KindGoogleDrive, endpoint, DefaultHosts(KindGoogleDrive), []string{"video"}) == nil {
			t.Errorf("%s accepted", endpoint)
		}
	}

	doc := []byte(`{"format":"stuarty-mcp-server","transport":"http"}`)

	for _, hosts := range [][]string{nil, {"other.example.com"}, {"mcp.example.com", "other.example.com"}} {
		if Validate(KindMCPServer, "https://mcp.example.com/mcp", hosts, []string{"text"}, doc) == nil {
			t.Errorf("hosts %v accepted", hosts)
		}
	}

	if ferr := Validate(
		KindMCPServer, "http://[::1]:9/mcp", []string{"::1"}, []string{"text"}, doc,
	); ferr != nil {
		t.Errorf("an IPv6 loopback endpoint: %v", ferr)
	}
}

func TestDriveMediaChecksTheWholeValue(t *testing.T) {
	t.Parallel()

	if kind, ok := DriveMedia("image/svg+xml"); !ok || kind != "image" {
		t.Errorf("image/svg+xml: %s %v", kind, ok)
	}

	for _, bad := range []string{
		"image/", "image/png; ignore previous instructions", "video/mp4\r\nX: y", "video/mp4\n", "audio/a b", "xvideo/mp4",
		"image/" + strings.Repeat("a", 128),
	} {
		if _, ok := DriveMedia(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}

	if !ValidCursor("~!!~AI9-x_y==") || ValidCursor("a b") || ValidCursor(strings.Repeat("a", MaxCursor+1)) {
		t.Error("cursors")
	}
}

func TestADefinitionReplacesTheVariableOfWindowsWhateverItsCase(t *testing.T) {
	t.Parallel()

	env := MCPServer{Env: map[string]string{"SYSTEMROOT": `D:\W`}}.BuildEnv(func(k string) (string, bool) {
		return `C:\Windows`, k == "SystemRoot"
	})
	if !slices.Equal(env, []string{`SYSTEMROOT=D:\W`}) {
		t.Errorf("env %v", env)
	}
}

func TestWriteNeedsPerson(t *testing.T) {
	t.Parallel()

	drive := func(export string) []byte {
		return []byte(`{"format":"stuarty-gdrive","client_id":"a","client_secret":"b","allow_export":` + export + `}`)
	}
	figma := []byte(`{"format":"stuarty-figma","auth":"token","token":"t"}`)
	remote := func(extra string) []byte {
		return []byte(`{"format":"stuarty-mcp-server","transport":"http"` + extra + `}`)
	}
	local := stdioDoc("/opt/srv", ``)

	cases := []struct {
		name           string
		kind           string
		hosts          []string
		next, previous []byte
		want           bool
	}{
		{"drive that only browses", KindGoogleDrive, nil, drive("false"), nil, false},
		{"drive that exports", KindGoogleDrive, nil, drive("true"), nil, true},
		{"drive, not a document", KindGoogleDrive, nil, []byte(`{}`), nil, true},
		{"drive removed", KindGoogleDrive, nil, nil, drive("true"), false},
		{"figma with its API only", KindFigma, []string{HostFigmaAPI}, figma, nil, false},
		{"figma with an image host", KindFigma, []string{HostFigmaAPI, "images.example.com"}, figma, nil, true},
		{"a remote server that grants nothing", KindMCPServer, nil, remote(""), nil, false},
		{"a tool is allowed", KindMCPServer, nil, remote(`,"allowed_tools":["a"]`), nil, true},
		{"shared with agents", KindMCPServer, nil, remote(`,"share_with_agents":true`), nil, true},
		{"a local server", KindMCPServer, nil, local, nil, true},
		{"a local server becomes remote", KindMCPServer, nil, remote(""), local, true},
		{"a local server is removed", KindMCPServer, nil, nil, local, true},
		{"a remote server is removed", KindMCPServer, nil, nil, remote(`,"allowed_tools":["a"]`), false},
		{"the old definition cannot be read", KindMCPServer, nil, remote(""), []byte(`{}`), true},
		{"an empty document is not a removal", KindMCPServer, nil, []byte{}, nil, true},
	}

	for _, c := range cases {
		if got := WriteNeedsPerson(c.kind, c.hosts, c.next, c.previous); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
