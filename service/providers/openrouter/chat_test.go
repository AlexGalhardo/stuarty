package openrouter_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/openrouter"
	"github.com/AlexGalhardo/stuarty/service/providers/providertest"
)

// The fixtures below are BUILT FROM THE DOCUMENTED FORMAT (https://openrouter.ai/docs/guides/features/tool-calling
// and https://openrouter.ai/docs/api-reference/overview, read on 2026-11-28), not recorded from a real call:
// nothing was sent to OpenRouter (SDD-016 section 13.5).
const (
	toolDef = `{"type":"function","function":{"name":"project_get","description":"Read a project",` +
		`"parameters":{"type":"object","properties":{"project_id":{"type":"string"}}}}}`
	reqOne = `{"model":"m/x","max_tokens":300,"tools":[` + toolDef + `],"messages":[` +
		`{"role":"system","content":"S"},{"role":"user","content":"Read the project."}]}`
	ansOne = `{"model":"m/x","choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":null,` +
		`"tool_calls":[{"id":"call_1","type":"function","function":{"name":"project_get",` +
		`"arguments":"{\"project_id\":\"prj_a\"}"}}]}}],"usage":{"prompt_tokens":50,"completion_tokens":12}}`
	reqTwo = `{"model":"m/x","max_tokens":300,"tools":[` + toolDef + `],"messages":[` +
		`{"role":"system","content":"S"},{"role":"user","content":"Read the project."},` +
		`{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":` +
		`{"name":"project_get","arguments":"{\"project_id\":\"prj_a\"}"}}]},` +
		`{"role":"tool","tool_call_id":"call_1","content":"name: Demo"}]}`
	ansTwo = `{"model":"m/x","choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"It is Demo."}}],` +
		`"usage":{"prompt_tokens":80,"completion_tokens":5}}`
)

func TestChatStepCallsAToolAndReadsItsResult(t *testing.T) {
	t.Parallel()

	dir := providertest.Inline(t, map[string]string{"req1": reqOne, "ans1": ansOne, "req2": reqTwo, "ans2": ansTwo})
	rec := providertest.Serve(
		t,
		dir,
		providertest.Exchange{
			Method:   "POST",
			Path:     "/api/v1/chat/completions",
			Header:   auth,
			WantBody: "req1",
			Response: "ans1",
		},
		providertest.Exchange{
			Method:   "POST",
			Path:     "/api/v1/chat/completions",
			Header:   auth,
			WantBody: "req2",
			Response: "ans2",
		},
	)

	tools := []providers.ChatTool{{
		Name: "project_get", Description: "Read a project",
		Schema: json.RawMessage(`{"type":"object","properties":{"project_id":{"type":"string"}}}`),
	}}
	history := []providers.ChatMessage{{Role: providers.RoleUser, Text: "Read the project."}}

	connectionstest.New(t, openrouter.ID, rec.Endpoint("/api/v1"), secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			a := openrouter.New()

			one, err := a.ChatStep(ctx, c, providers.ChatStepRequest{
				Model: "m/x", System: "S", History: history, Tools: tools, MaxTokens: 300,
			})
			if err != nil {
				t.Fatal(err)
			}

			if one.Finish != providers.ChatFinishToolCalls || len(one.ToolCalls) != 1 ||
				one.ToolCalls[0].ID != "call_1" ||
				one.ToolCalls[0].Name != "project_get" ||
				string(one.ToolCalls[0].Arguments) != `{"project_id":"prj_a"}` ||
				one.Usage.InputTokens != 50 ||
				one.Usage.OutputTokens != 12 {
				t.Fatalf("step one: %+v", one)
			}

			history = append(
				history,
				providers.ChatMessage{Role: providers.RoleAssistant, ToolCalls: one.ToolCalls},
				providers.ChatMessage{
					Role:       providers.RoleTool,
					ToolCallID: "call_1",
					ToolName:   "project_get",
					Text:       "name: Demo",
				},
			)

			two, err := a.ChatStep(ctx, c, providers.ChatStepRequest{
				Model: "m/x", System: "S", History: history, Tools: tools, MaxTokens: 300,
			})
			if err != nil {
				t.Fatal(err)
			}

			if two.Text != "It is Demo." || two.Finish != providers.ChatFinishStop || len(two.ToolCalls) != 0 ||
				two.Usage.InputTokens != 80 {
				t.Fatalf("step two: %+v", two)
			}
		})
}

// A call whose arguments are not JSON is handed to the runner, which does not run it and tells the model; a call
// with no arguments is an empty object; and an answer cut at its limit stays cut though it has calls.
func TestChatStepKeepsACallItCannotReadAndACutAnswer(t *testing.T) {
	t.Parallel()

	ans := `{"model":"m/x","choices":[{"finish_reason":"length","message":{"content":null,"tool_calls":[` +
		`{"id":"a","type":"function","function":{"name":"x","arguments":""}},` +
		`{"id":"b","type":"function","function":{"name":"x","arguments":"{\"half"}}]}}],` +
		`"usage":{"prompt_tokens":1,"completion_tokens":1}}`
	// Sent back, the call that could not be read has an empty object, which every provider can parse.
	back := `{"model":"m/x","max_tokens":10,"messages":[{"role":"assistant","content":null,"tool_calls":[` +
		`{"id":"b","type":"function","function":{"name":"x","arguments":"{}"}}]}]}`
	dir := providertest.Inline(t, map[string]string{"ans": ans, "back": back})
	rec := providertest.Serve(t, dir,
		providertest.Exchange{Method: "POST", Path: "/api/v1/chat/completions", AnyBody: true, Response: "ans"},
		providertest.Exchange{Method: "POST", Path: "/api/v1/chat/completions", WantBody: "back", Response: "ans"})

	connectionstest.New(t, openrouter.ID, rec.Endpoint("/api/v1"), secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			out, err := openrouter.New().ChatStep(ctx, c, providers.ChatStepRequest{
				Model: "m/x", History: []providers.ChatMessage{{Role: providers.RoleUser, Text: "x"}}, MaxTokens: 10,
			})
			if err != nil || out.Finish != providers.ChatFinishLength || len(out.ToolCalls) != 2 ||
				string(out.ToolCalls[0].Arguments) != "{}" || string(out.ToolCalls[1].Arguments) != `{"half` {
				t.Fatalf("step = %+v, %v", out, err)
			}

			if _, err := openrouter.New().ChatStep(ctx, c, providers.ChatStepRequest{
				Model: "m/x", MaxTokens: 10,
				History: []providers.ChatMessage{{Role: providers.RoleAssistant, ToolCalls: out.ToolCalls[1:]}},
			}); err != nil {
				t.Fatal(err)
			}
		})
}

func TestChatStepRefusesAnAnswerItCannotRead(t *testing.T) {
	t.Parallel()

	bad := `{"model":"m/x","choices":[{"finish_reason":"tool_calls","message":{"content":null,"tool_calls":` +
		`[{"id":"","type":"function","function":{"name":"x","arguments":"{}"}}]}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`
	dir := providertest.Inline(t, map[string]string{"ans": bad})
	rec := providertest.Serve(t, dir,
		providertest.Exchange{Method: "POST", Path: "/api/v1/chat/completions", AnyBody: true, Response: "ans"})

	connectionstest.New(t, openrouter.ID, rec.Endpoint("/api/v1"), secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			_, err := openrouter.New().ChatStep(ctx, c, providers.ChatStepRequest{
				Model: "m/x", History: []providers.ChatMessage{{Role: providers.RoleUser, Text: "x"}}, MaxTokens: 10,
			})

			pe, ok := providers.AsError(err)
			if !ok || pe.Kind != providers.KindUnreadable {
				t.Fatalf("a call with no id must be unreadable: %v", err)
			}
		})
}
