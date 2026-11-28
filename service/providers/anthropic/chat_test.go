package anthropic_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/anthropic"
	"github.com/AlexGalhardo/stuarty/service/providers/providertest"
)

// BUILT FROM THE DOCUMENTED FORMAT, not recorded: https://platform.claude.com/docs/en/agents-and-tools/tool-use/
// define-tools and handle-tool-calls, read on 2026-11-28. Nothing was sent to Anthropic (SDD-016 section 13.5).
const (
	toolDef = `{"name":"project_get","description":"Read a project",` +
		`"input_schema":{"type":"object","properties":{"project_id":{"type":"string"}}}}`
	reqOne = `{"model":"m","max_tokens":300,"system":"S","tools":[` + toolDef + `],` +
		`"messages":[{"role":"user","content":"Read the project."}]}`
	ansOne = `{"stop_reason":"tool_use","content":[{"type":"text","text":"I will read it."},` +
		`{"type":"tool_use","id":"toolu_1","name":"project_get","input":{"project_id":"prj_a"}}],` +
		`"usage":{"input_tokens":40,"output_tokens":9}}`
	// The assistant content goes back unchanged, and the tool_result comes first in the user message.
	reqTwo = `{"model":"m","max_tokens":300,"system":"S","tools":[` + toolDef + `],"messages":[` +
		`{"role":"user","content":"Read the project."},` +
		`{"role":"assistant","content":[{"type":"text","text":"I will read it."},` +
		`{"type":"tool_use","id":"toolu_1","name":"project_get","input":{"project_id":"prj_a"}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"name: Demo"}]}]}`
	ansTwo = `{"stop_reason":"end_turn","content":[{"type":"text","text":"It is Demo."}],` +
		`"usage":{"input_tokens":70,"output_tokens":4}}`
)

func TestChatStepCallsAToolAndReadsItsResult(t *testing.T) {
	t.Parallel()

	dir := providertest.Inline(t, map[string]string{"req1": reqOne, "ans1": ansOne, "req2": reqTwo, "ans2": ansTwo})
	rec := providertest.Serve(t, dir,
		providertest.Exchange{Method: "POST", Path: "/v1/messages", Header: auth, WantBody: "req1", Response: "ans1"},
		providertest.Exchange{Method: "POST", Path: "/v1/messages", Header: auth, WantBody: "req2", Response: "ans2"},
	)

	tools := []providers.ChatTool{{
		Name: "project_get", Description: "Read a project",
		Schema: json.RawMessage(`{"type":"object","properties":{"project_id":{"type":"string"}}}`),
	}}
	history := []providers.ChatMessage{{Role: providers.RoleUser, Text: "Read the project."}}

	connectionstest.New(t, anthropic.ID, rec.Endpoint("/v1"), secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			a := anthropic.New()

			one, err := a.ChatStep(ctx, c, providers.ChatStepRequest{
				Model: "m", System: "S", History: history, Tools: tools, MaxTokens: 300,
			})
			if err != nil {
				t.Fatal(err)
			}

			if one.Finish != providers.ChatFinishToolCalls || len(one.ToolCalls) != 1 ||
				one.ToolCalls[0].ID != "toolu_1" ||
				one.Text != "I will read it." ||
				one.Usage.InputTokens != 40 ||
				len(one.Raw) == 0 {
				t.Fatalf("step one: %+v", one)
			}

			history = append(
				history,
				providers.ChatMessage{
					Role:      providers.RoleAssistant,
					Text:      one.Text,
					ToolCalls: one.ToolCalls,
					Raw:       one.Raw,
				},
				providers.ChatMessage{Role: providers.RoleTool, ToolCallID: "toolu_1", Text: "name: Demo"},
			)

			two, err := a.ChatStep(ctx, c, providers.ChatStepRequest{
				Model: "m", System: "S", History: history, Tools: tools, MaxTokens: 300,
			})
			if err != nil {
				t.Fatal(err)
			}

			if two.Text != "It is Demo." || two.Finish != providers.ChatFinishStop || len(two.ToolCalls) != 0 {
				t.Fatalf("step two: %+v", two)
			}
		})
}
