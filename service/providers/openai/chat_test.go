package openai_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/openai"
	"github.com/AlexGalhardo/stuarty/service/providers/providertest"
)

// BUILT FROM THE DOCUMENTED FORMAT, not recorded: https://developers.openai.com/api/docs/guides/function-calling,
// read on 2026-11-28. That page does not name the usage fields; input_tokens and output_tokens are those the adapter
// already reads for a sign-in. Nothing was sent to OpenAI (SDD-016 section 13.5).
const (
	toolDef = `{"type":"function","name":"project_get","description":"Read a project",` +
		`"parameters":{"type":"object","properties":{"project_id":{"type":"string"}}}}`
	reqOne = `{"model":"m","instructions":"S","max_output_tokens":300,"store":false,"tools":[` + toolDef + `],` +
		`"input":[{"type":"message","role":"user","content":"Read the project."}]}`
	ansOne = `{"status":"completed","output":[{"type":"reasoning","id":"rs_1","summary":[]},` +
		`{"type":"function_call","call_id":"call_1","name":"project_get","arguments":"{\"project_id\":\"prj_a\"}"}],` +
		`"usage":{"input_tokens":40,"output_tokens":9}}`
	// The output items of the model go back unchanged, then the function_call_output.
	reqTwo = `{"model":"m","instructions":"S","max_output_tokens":300,"store":false,"tools":[` + toolDef + `],"input":[` +
		`{"type":"message","role":"user","content":"Read the project."},` +
		`{"type":"reasoning","id":"rs_1","summary":[]},` +
		`{"type":"function_call","call_id":"call_1","name":"project_get","arguments":"{\"project_id\":\"prj_a\"}"},` +
		`{"type":"function_call_output","call_id":"call_1","output":"name: Demo"}]}`
	ansTwo = `{"status":"completed","output":[{"type":"message","role":"assistant","content":` +
		`[{"type":"output_text","text":"It is Demo."}]}],"usage":{"input_tokens":70,"output_tokens":4}}`
)

func TestChatStepCallsAToolAndReadsItsResult(t *testing.T) {
	t.Parallel()

	dir := providertest.Inline(t, map[string]string{"req1": reqOne, "ans1": ansOne, "req2": reqTwo, "ans2": ansTwo})
	rec := providertest.Serve(t, dir,
		providertest.Exchange{Method: "POST", Path: "/v1/responses", Header: auth, WantBody: "req1", Response: "ans1"},
		providertest.Exchange{Method: "POST", Path: "/v1/responses", Header: auth, WantBody: "req2", Response: "ans2"},
	)

	tools := []providers.ChatTool{{
		Name: "project_get", Description: "Read a project",
		Schema: json.RawMessage(`{"type":"object","properties":{"project_id":{"type":"string"}}}`),
	}}
	history := []providers.ChatMessage{{Role: providers.RoleUser, Text: "Read the project."}}

	connectionstest.New(t, openai.ID, rec.Endpoint("/v1"), secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			a := openai.New()

			one, err := a.ChatStep(ctx, c, providers.ChatStepRequest{
				Model: "m", System: "S", History: history, Tools: tools, MaxTokens: 300,
			})
			if err != nil {
				t.Fatal(err)
			}

			if one.Finish != providers.ChatFinishToolCalls || len(one.ToolCalls) != 1 ||
				one.ToolCalls[0].ID != "call_1" ||
				one.Usage.InputTokens != 40 ||
				len(one.Raw) == 0 {
				t.Fatalf("step one: %+v", one)
			}

			history = append(history,
				providers.ChatMessage{Role: providers.RoleAssistant, ToolCalls: one.ToolCalls, Raw: one.Raw},
				providers.ChatMessage{Role: providers.RoleTool, ToolCallID: "call_1", Text: "name: Demo"})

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
