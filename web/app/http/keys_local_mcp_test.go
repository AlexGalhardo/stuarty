package httpapi_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AlexGalhardo/stuarty/service"
)

// keyTransport sends a key the way an MCP client with a fixed header does.
type keyTransport struct {
	secret string
	next   http.RoundTripper
}

func (b keyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.secret)

	return b.next.RoundTrip(r)
}

// mcpAs connects an MCP client over HTTP at /mcp with a key.
func (h *harness) mcpAs(secret string) (*sdk.ClientSession, error) {
	h.t.Helper()

	own := *h.srv.Client()
	own.Transport = keyTransport{secret: secret, next: h.srv.Client().Transport}

	client := sdk.NewClient(&sdk.Implementation{Name: "script", Version: "1"}, nil)

	return client.Connect(h.t.Context(),
		&sdk.StreamableClientTransport{Endpoint: h.srv.URL + "/mcp", HTTPClient: &own}, nil)
}

// mcpRule is the rule of one tool for a key: the scope its call needs, and a call that is complete enough to
// reach the Service. A tool that is not here, in the list of tools of the server, fails the test below.
type mcpRule struct {
	scope string
	args  func(project string) map[string]any
}

var mcpRules = map[string]mcpRule{
	"project_list":   {"read", func(string) map[string]any { return map[string]any{} }},
	"project_create": {"edit", func(string) map[string]any { return map[string]any{"name": "from a key"} }},
	"project_get":    {"read", func(p string) map[string]any { return map[string]any{"project_id": p} }},
	"project_trash":  {"edit", func(p string) map[string]any { return map[string]any{"project_id": p} }},
	"edit": {"edit", func(p string) map[string]any {
		return map[string]any{"project_id": p, "base_revision": 0, "operations": []any{}}
	}},
	"command_help": {"read", func(string) map[string]any { return map[string]any{} }},
	"history":      {"read", func(p string) map[string]any { return map[string]any{"project_id": p} }},
	"media_import": {"media", func(p string) map[string]any {
		return map[string]any{"project_id": p, "files": []any{map[string]any{"path": "x.mp4"}}}
	}},
	"media_inspect": {"read", func(p string) map[string]any { return map[string]any{"project_id": p} }},
	"view":          {"read", func(p string) map[string]any { return map[string]any{"project_id": p} }},
	"lint":          {"read", func(p string) map[string]any { return map[string]any{"project_id": p} }},
	"job_start": {"render", func(p string) map[string]any {
		return map[string]any{"kind": "export", "project_id": p}
	}},
	"job_get":      {"read", func(string) map[string]any { return map[string]any{} }},
	"job_cancel":   {"render", func(string) map[string]any { return map[string]any{"job_id": "job_aaaaaaaaaa"} }},
	"template":     {"read", func(string) map[string]any { return map[string]any{} }},
	"font_import":  {"media", func(string) map[string]any { return map[string]any{"path": "relative.ttf"} }},
	"connection":   {"read", func(string) map[string]any { return map[string]any{} }},
	"image":        {"read", func(string) map[string]any { return map[string]any{} }},
	"project_item": {"read", func(p string) map[string]any { return map[string]any{"project_id": p} }},
	"library":      {"read", func(string) map[string]any { return map[string]any{} }},
	"publication":  {"read", func(string) map[string]any { return map[string]any{} }},
}

func toolText(res *sdk.CallToolResult) string {
	var b strings.Builder

	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}

	return b.String()
}

// Every tool of the MCP server against every key: a key that lacks the scope of a tool never gets a result from
// it, a key of another project never gets the project, no tool answers a key as a person, and a tool of the
// server that has no rule here fails the test (SDD-007 section 3.11 item 5, T-301).
func TestSecurity_T301_EveryMCPToolAgainstEveryKey(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	mine, other := h.newProject("mine"), h.newProject("other")

	probe, _ := h.mintKey(allFour, "", keyTTL)

	session, err := h.mcpAs(probe)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = session.Close() })

	var tools []string

	for tool, err := range session.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}

		tools = append(tools, tool.Name)

		if _, ok := mcpRules[tool.Name]; !ok {
			t.Errorf("the tool %s has no rule for a key: add it to mcpRules", tool.Name)
		}
	}

	for name := range mcpRules {
		if !slices.Contains(tools, name) {
			t.Errorf("mcpRules names %s, which the server does not offer", name)
		}
	}

	calls := 0

	for _, scopes := range keyScopes {
		for _, limit := range []string{"none", "other"} {
			project := ""
			if limit == "other" {
				project = other
			}

			secret, _ := h.mintKey(scopes, project, keyTTL)

			// The endpoint needs the scope read, as its row of the registry says: a key without it is refused
			// before any tool is offered.
			cs, err := h.mcpAs(secret)
			if !slices.Contains(scopes, "read") {
				if err == nil {
					t.Errorf("a key with %v got a session on /mcp", scopes)

					_ = cs.Close()
				}

				continue
			}

			if err != nil {
				t.Fatalf("a key with %v cannot connect: %v", scopes, err)
			}

			for _, name := range tools {
				rule, ok := mcpRules[name]
				if !ok {
					continue
				}

				res, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name: name, Arguments: rule.args(mine)})
				if err != nil {
					t.Errorf("%s with %v: %v", name, scopes, err)

					continue
				}

				calls++
				text := toolText(res)

				switch {
				case strings.Contains(text, service.CodePrivilegedSession):
					// The tool offers an action for a person, and the key was told so: the right answer.
				case !slices.Contains(scopes, rule.scope) && !res.IsError:
					t.Errorf("%s with %v lacks %s and got a result: %.160s", name, scopes, rule.scope, text)
				case limit == "other" && args(rule, mine)["project_id"] != nil && !res.IsError:
					t.Errorf("%s with %v and another project got a result: %.160s", name, scopes, text)
				}
			}

			_ = cs.Close()
		}
	}

	if calls < 80 {
		t.Errorf("only %d tool calls were checked", calls)
	}
}

func args(r mcpRule, project string) map[string]any { return r.args(project) }
