package service

import (
	"context"
	"errors"
	"testing"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
	"github.com/AlexGalhardo/stuarty/service/connections"
)

func stdioDefinition() []byte {
	return []byte(`{"format":"stuarty-mcp-server","transport":"stdio","command":"/opt/mcp/server"}`)
}

func httpDefinition() []byte { return []byte(`{"format":"stuarty-mcp-server","transport":"http"}`) }

// The way around the guard of a new local server: an admin key that replaces or removes the one a person
// wrote, that lets a remote server be called or shared, or that gives a Drive or Figma connection what only
// a person gives.
func TestSecurity_T220_AKeyCannotChangeWhatAPersonDecided(t *testing.T) {
	t.Parallel()

	s := &svc{}
	key := Caller{Actor: "key:key_1", Scopes: []string{ScopeRead, ScopeAdmin}}
	person := Caller{Actor: "local:ui", Scopes: key.Scopes, Browser: true}

	cases := []struct {
		name             string
		kind             string
		hosts            []string
		secret, previous []byte
	}{
		{"replaces a local server", coreconn.KindMCPServer, nil, httpDefinition(), stdioDefinition()},
		{"removes a local server", coreconn.KindMCPServer, nil, nil, stdioDefinition()},
		{
			"allows a tool", coreconn.KindMCPServer, nil,
			[]byte(`{"format":"stuarty-mcp-server","transport":"http","allowed_tools":["write_file"]}`), nil,
		},
		{
			"shares a server with agents", coreconn.KindMCPServer, nil,
			[]byte(`{"format":"stuarty-mcp-server","transport":"http","share_with_agents":true}`), nil,
		},
		{
			"allows exports to Drive", coreconn.KindGoogleDrive, nil,
			[]byte(`{"format":"stuarty-gdrive","client_id":"a","client_secret":"b","allow_export":true}`), nil,
		},
		{
			"adds an image host", coreconn.KindFigma,
			[]string{coreconn.HostFigmaAPI, "images.example.com"},
			[]byte(`{"format":"stuarty-figma","auth":"token","token":"t"}`), nil,
		},
	}

	for _, c := range cases {
		_, err := s.externalConnectionWriter(
			WithCaller(context.Background(), key),
			c.kind,
			c.hosts,
			c.secret,
			c.previous,
		)
		if got := codeOf(err); got != CodePrivilegedSession {
			t.Errorf("a key that %s: code %q, want %q", c.name, got, CodePrivilegedSession)
		}

		// The caller is what the write is recorded under.
		who, err := s.externalConnectionWriter(
			WithCaller(context.Background(), person), c.kind, c.hosts, c.secret, c.previous,
		)
		if err != nil || who.Actor != person.Actor {
			t.Errorf("a person who %s: %v, recorded as %q", c.name, err, who.Actor)
		}
	}
}

func TestSecurity_T220_ALocalMCPServerIsWrittenByAPersonOnly(t *testing.T) {
	t.Parallel()

	s := &svc{}
	admin := []string{ScopeRead, ScopeEdit, ScopeMedia, ScopeRender, ScopeAdmin}

	cases := []struct {
		name   string
		caller *Caller
		def    []byte
		want   string
	}{
		{
			"a person in the app writes a local server",
			&Caller{Actor: "local:ui", Scopes: admin, Browser: true},
			stdioDefinition(),
			"",
		},
		{
			"the local token is not a person",
			&Caller{Actor: "local:cli", Scopes: admin},
			stdioDefinition(),
			CodePrivilegedSession,
		},
		{
			"an agent over MCP is not a person",
			&Caller{Actor: "local:mcp", Scopes: admin},
			stdioDefinition(),
			CodePrivilegedSession,
		},
		{
			"an admin key is not a person",
			&Caller{Actor: "key:key_1", Scopes: admin},
			stdioDefinition(),
			CodePrivilegedSession,
		},
		{
			"the token of a hosted chat is not a person",
			&Caller{Actor: "local:chat-abc", Scopes: []string{ScopeRead, ScopeEdit}, ChatSessionID: "cht_1"},
			stdioDefinition(),
			CodeForbidden,
		},
		{
			"a key without admin",
			&Caller{Actor: "key:key_2", Scopes: []string{ScopeRead, ScopeEdit}, Browser: true},
			stdioDefinition(),
			CodeForbidden,
		},
		{
			"a key limited to a project",
			&Caller{Actor: "key:key_3", Scopes: admin, ProjectID: "prj_1", Browser: true},
			stdioDefinition(),
			CodeForbidden,
		},
		{"an admin key may write a remote server", &Caller{Actor: "key:key_1", Scopes: admin}, httpDefinition(), ""},
		{"no caller", nil, stdioDefinition(), CodeUnauthorized},
	}

	for _, c := range cases {
		ctx := context.Background()
		if c.caller != nil {
			ctx = WithCaller(ctx, *c.caller)
		}

		_, err := s.externalConnectionWriter(ctx, coreconn.KindMCPServer, nil, c.def, nil)
		if got := codeOf(err); got != c.want {
			t.Errorf("%s: code %q, want %q", c.name, got, c.want)
		}
	}
}

func TestValidateExternalConnectionChecksTheThreeKindsAndLeavesTheRest(t *testing.T) {
	t.Parallel()

	if err := validateExternalConnection(
		connections.Spec{Kind: "test", Endpoint: "https://x.example.com"},
		[]byte("anything"),
	); err != nil {
		t.Errorf("a kind of another epic: %v", err)
	}

	good := connections.Spec{
		Kind:     coreconn.KindFigma,
		Endpoint: "https://api.figma.com",
		Hosts:    []string{"api.figma.com"},
		Accepts:  []string{"image"},
	}

	if err := validateExternalConnection(
		good,
		[]byte(`{"format":"stuarty-figma","auth":"token","token":"t"}`),
	); err != nil {
		t.Errorf("a good figma connection: %v", err)
	}

	err := validateExternalConnection(good, []byte(`{"format":"stuarty-figma","auth":"token","token":"CANARY SPACE"}`))

	e, ok := errors.AsType[*Error](err)
	if !ok || e.Code != "E_VALIDATION" || e.Path != "secret.token" {
		t.Fatalf("a bad token: %v", err)
	}

	bad := good
	bad.Hosts = []string{"api.figma.com", "10.0.0.5"}

	if err := validateExternalConnection(
		bad,
		[]byte(`{"format":"stuarty-figma","auth":"token","token":"t"}`),
	); err == nil {
		t.Error("an image host that is an address was accepted")
	}
}

func TestRegisterExternalKindsAddsTheThreeConnectors(t *testing.T) {
	t.Parallel()

	m := connections.NewManager(connections.Options{})

	if servers := registerExternalKinds(m, "test"); servers == nil {
		t.Error("the service has nothing to stop the MCP servers with")
	}

	for _, k := range coreconn.Kinds() {
		found := false

		for _, have := range m.Kinds() {
			found = found || have == k
		}

		if !found {
			t.Errorf("kind %s is not registered", k)
		}
	}
}
