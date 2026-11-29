package httpapi_test

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/web/app/events"
	httpapi "github.com/AlexGalhardo/stuarty/web/app/http"
)

// mcpActionRule is the rule of one action of a tool for a key: the scope it needs and arguments that reach the
// Service. The project of the call is added to the tools that need one.
type mcpActionRule struct {
	scope string
	args  map[string]any
}

const (
	noImage = "img_aaaaaaaaaa"
	noItem  = "pit_aaaaaaaaaa"
	noPub   = "pub_aaaaaaaaaa"
)

// mcpActionRules are the rules of the members that choose what a tool does: its action, the kind of a job, and
// the mode, the detail and the domain of a read. The schemas of the server are the list they must match: a new
// tool with such a member, or a new value of one, fails the test below until it has its rule.
var mcpActionRules = map[string]map[string]mcpActionRule{
	"history.action": {
		"list":              {"read", nil},
		"activity":          {"read", nil},
		"undo":              {"edit", nil},
		"redo":              {"edit", nil},
		"revert":            {"edit", map[string]any{"revision": 1}},
		"diff":              {"read", map[string]any{"revision": 1}},
		"checkpoints":       {"read", nil},
		"checkpoint":        {"edit", map[string]any{"name": "x"}},
		"rename_checkpoint": {"edit", map[string]any{"name": "x", "new_name": "y"}},
		"remove_checkpoint": {"edit", map[string]any{"name": "x"}},
	},
	"image.action": {
		"create":  {"edit", map[string]any{"width": 100, "height": 100, "name": "x"}},
		"list":    {"read", nil},
		"show":    {"read", map[string]any{"image_id": noImage}},
		"edit":    {"edit", map[string]any{"image_id": noImage, "base_revision": 1, "operations": []any{}}},
		"undo":    {"edit", map[string]any{"image_id": noImage}},
		"redo":    {"edit", map[string]any{"image_id": noImage}},
		"export":  {"edit", map[string]any{"image_id": noImage}},
		"import":  {"edit", map[string]any{"path": "x.svg"}},
		"analyze": {"read", map[string]any{"domain": "audio", "image_id": "aud_aaaaaaaaaa"}},
	},
	"library.action": {
		"search": {"read", map[string]any{"query": "x"}},
		"list":   {"read", map[string]any{"kind": "prompt"}},
		"get":    {"read", map[string]any{"kind": "prompt", "name": "x"}},
		"write":  {"edit", map[string]any{"kind": "prompt", "name": "x", "description": "x", "body": "x"}},
		"render": {"read", map[string]any{"name": "x"}},
		"lint":   {"read", map[string]any{"name": "x"}},
	},
	"project_item.action": {
		"add":       {"edit", map[string]any{"kind": "text", "title": "x"}},
		"move":      {"edit", map[string]any{"item_id": noItem, "position": 0}},
		"rename":    {"edit", map[string]any{"item_id": noItem, "title": "x"}},
		"trash":     {"edit", map[string]any{"item_id": noItem}},
		"restore":   {"edit", map[string]any{"item_id": noItem}},
		"brief":     {"edit", map[string]any{"text": "x"}},
		"briefing":  {"edit", map[string]any{"production_kind": "short", "answers": map[string]any{"x": "y"}}},
		"text":      {"edit", map[string]any{"item_id": noItem, "text": "x", "revision": 1}},
		"revisions": {"read", map[string]any{"item_id": noItem}},
		"revert":    {"edit", map[string]any{"item_id": noItem, "revision": 1}},
		"check":     {"read", map[string]any{"network": "youtube", "text": "x"}},
		"update":    {"edit", map[string]any{"title": "x"}},
		"promote":   {"edit", map[string]any{"title": "x"}},
		"skip":      {"edit", map[string]any{"title": "script"}},
		"unskip":    {"edit", map[string]any{"title": "script"}},
	},
	"publication.action": {
		"create":    {"edit", map[string]any{"title": "x", "targets": []any{}}},
		"schedule":  {"render", map[string]any{"id": noPub, "at": "2027-01-01T10:00"}},
		"show":      {"read", map[string]any{"id": noPub}},
		"list":      {"read", nil},
		"duplicate": {"edit", map[string]any{"id": noPub, "at": "2027-01-01T10:00"}},
		"plan":      {"read", map[string]any{"from": "2027-01-01", "until": "2027-01-02"}},
		"day":       {"edit", map[string]any{"date": "2027-01-01", "note": "x"}},
		"slot":      {"edit", map[string]any{"network": "youtube", "weekday": "monday", "time": "10:00"}},
	},
	"template.action": {
		"list":   {"read", nil},
		"save":   {"edit", map[string]any{"name": "x"}},
		"new":    {"edit", map[string]any{"template_id": "tpl_aaaaaaaaaa", "name": "x"}},
		"export": {"read", map[string]any{"template_id": "tpl_aaaaaaaaaa"}},
		"import": {"edit", map[string]any{"path": "x.zip"}},
	},
	"job_start.kind": {
		"export":         {"render", nil},
		"export_batch":   {"render", map[string]any{"args": map[string]any{"items": []any{}}}},
		"transcribe":     {"media", nil},
		"text.generate":  {"edit", nil},
		"image.generate": {"edit", nil},
		"voice.generate": {"edit", nil},
		"text.draft": {"edit", map[string]any{"args": map[string]any{
			"item_id": noItem, "connection_id": "con_aaaaaaaaaa", "model": "x", "instruction": "x",
		}}},
		"image.edit":     {"edit", nil},
		"video.generate": {"edit", nil},
		"publish.upload": {"render", nil},
	},
	"view.mode": {
		"frame":  {"read", map[string]any{"at": "0s"}},
		"sheet":  {"read", nil},
		"motion": {"read", nil},
		"audio":  {"read", nil},
	},
	"project_get.detail": {
		"concise": {"read", nil}, "full": {"read", nil}, "document": {"read", nil}, "overview": {"read", nil},
	},
	"edit.domain": {
		"video": {"edit", editCall("project_id", "")},
		"image": {"edit", editCall("image_id", noImage)},
		"audio": {"edit", editCall("image_id", "aud_aaaaaaaaaa")},
	},
	"job_get.approvals": {
		"pending": {"read", nil}, "approved": {"read", nil}, "rejected": {"read", nil}, "expired": {"read", nil},
		"all": {"read", nil},
	},
}

func editCall(member, id string) map[string]any {
	out := map[string]any{
		"base_revision": 1,
		"operations":    []any{map[string]any{"op": "marker.add", "args": map[string]any{}}},
	}

	if id != "" {
		out[member] = id
	}

	return out
}

// choosers are the members that choose what a tool does. The other members with a fixed list of values only
// filter or shape the answer of one operation.
var choosers = []string{"action", "kind", "mode", "detail", "approvals", "domain"}

// notChoosers are members with the name of a chooser that chooses no operation.
var notChoosers = []string{
	"library.kind", "project_item.kind", "project_create.kind", "command_help.domain", "image.domain",
	"history.domain",
}

// Every action of every MCP tool, and every other choice between operations, against a key with every scope
// but the one it needs, a key with every scope, and a key of another project (SDD-007 section 3.11 items 5 and 6,
// T-301). The choices are read from the schemas that the server offers.
func TestSecurity_T301_EveryMCPActionAgainstEveryKey(t *testing.T) {
	t.Parallel()

	h := newHarnessLimited(t, events.Options{}, nil, httpapi.RateLimits{PerCredential: 100000})
	mine, other := h.newProject("mine"), h.newProject("other")

	connect := func(scopes []string, project string) *sdk.ClientSession {
		t.Helper()

		secret, _ := h.mintKey(scopes, project, keyTTL)

		cs, err := h.mcpAs(secret)
		if err != nil {
			t.Fatalf("a key with %v cannot connect: %v", scopes, err)
		}

		t.Cleanup(func() { _ = cs.Close() })

		return cs
	}

	all := connect(allFour, "")
	foreign := connect(allFour, other)
	without := map[string]*sdk.ClientSession{}

	for _, scope := range []string{"edit", "media", "render"} {
		without[scope] = connect(
			slices.DeleteFunc(slices.Clone(allFour), func(s string) bool { return s == scope }),
			"",
		)
	}

	offered := map[string]bool{}

	for tool, err := range all.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}

		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}

		var schema struct {
			Required   []string `json:"required"`
			Properties map[string]struct {
				Enum []string `json:"enum"`
			} `json:"properties"`
		}

		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatalf("%s: %v", tool.Name, err)
		}

		for _, member := range choosers {
			name := tool.Name + "." + member
			values := schema.Properties[member].Enum

			if len(values) == 0 || slices.Contains(notChoosers, name) {
				continue
			}

			for _, value := range values {
				offered[name+"="+value] = true

				rule, ok := mcpActionRules[name][value]
				if !ok {
					t.Errorf("%s=%s has no rule for a key: add it to mcpActionRules", name, value)

					continue
				}

				args := maps.Clone(rule.args)
				if args == nil {
					args = map[string]any{}
				}

				args[member] = value

				named := slices.Contains(schema.Required, "project_id") || name == "history.action" ||
					name+"="+value == "template.action=save" || name+"="+value == "publication.action=create" ||
					name+"="+value == "edit.domain=video"
				if named {
					args["project_id"] = mine
				}

				call := func(cs *sdk.ClientSession) (string, bool) {
					t.Helper()

					res, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name: tool.Name, Arguments: args})
					if err != nil {
						t.Fatalf("%s=%s: %v", name, value, err)
					}

					return toolText(res), res.IsError
				}

				// The refusals first: a call that runs may change what the next one finds.
				if cs, ok := without[rule.scope]; ok {
					if text, failed := call(cs); !failed || !strings.Contains(text, service.CodeForbidden) ||
						!strings.Contains(text, rule.scope) {
						t.Errorf("%s=%s without the scope %s: %.200s", name, value, rule.scope, text)
					}
				}

				if text, failed := call(foreign); named && (!failed ||
					!strings.Contains(text, service.CodeForbidden) && !strings.Contains(text, command.CodeNotFound)) {
					t.Errorf("%s=%s with a key of another project: %.200s", name, value, text)
				}

				text, _ := call(all)
				for _, refused := range []string{
					service.CodeForbidden, service.CodeUnauthorized, service.CodePrivilegedSession,
				} {
					if strings.Contains(text, refused) {
						t.Errorf("%s=%s with every scope: %.200s", name, value, text)
					}
				}
			}
		}
	}

	for name, rules := range mcpActionRules {
		for value := range rules {
			if !offered[name+"="+value] {
				t.Errorf("mcpActionRules names %s=%s, which the server does not offer", name, value)
			}
		}
	}
}
