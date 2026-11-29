package openai

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/wire"
)

// The tool-calling step of OpenAI by API key, on the Responses API (the page recommends it:
// https://developers.openai.com/api/docs/guides/function-calling, read on 2026-11-28, SDD-016 section 13.5):
// `tools` with `type` function, `name`, `description` and `parameters`; an answer whose `output` has items of
// `type` function_call (call_id, name, arguments as a JSON string); results sent back in the next `input` as
// items of `type` function_call_output (call_id, output); and the output items of the model kept in the
// `input` unchanged, which the page asks for (reasoning items travel with their tool calls). The usage names
// `input_tokens` and `output_tokens` are those the adapter already reads for a sign-in; that page does not name
// them. A connection made by a sign-in is refused by the service before a step is made (D-164).

var _ providers.ChatProvider = (*Adapter)(nil)

type respTool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
}

type respRequest struct {
	Model           string            `json:"model"`
	Instructions    string            `json:"instructions,omitempty"`
	Input           []json.RawMessage `json:"input"`
	Tools           []respTool        `json:"tools,omitempty"`
	MaxOutputTokens int               `json:"max_output_tokens"`
	Store           bool              `json:"store"`
}

type respAnswer struct {
	Status            string            `json:"status"`
	Output            []json.RawMessage `json:"output"`
	IncompleteDetails *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Usage *struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

type respItem struct {
	Type      string `json:"type"`
	Role      string `json:"role,omitempty"`
	Content   string `json:"content,omitempty"`
	CallID    string `json:"call_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
	Output    string `json:"output,omitempty"`
}

type outItem struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Content   []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

func raw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}

	return b
}

// buildResponses is the request of a step.
func buildResponses(req providers.ChatStepRequest) respRequest {
	body := respRequest{Model: req.Model, Instructions: req.System, MaxOutputTokens: req.MaxTokens}

	for _, m := range req.History {
		switch m.Role {
		case providers.RoleUser:
			body.Input = append(body.Input, raw(respItem{Type: "message", Role: "user", Content: m.Text}))
		case providers.RoleAssistant:
			if len(m.Raw) > 0 {
				var items []json.RawMessage
				if json.Unmarshal(m.Raw, &items) == nil {
					body.Input = append(body.Input, items...)

					continue
				}
			}

			if m.Text != "" {
				body.Input = append(body.Input, raw(respItem{Type: "message", Role: "assistant", Content: m.Text}))
			}

			for _, tc := range m.ToolCalls {
				body.Input = append(body.Input,
					raw(respItem{Type: "function_call", CallID: tc.ID, Name: tc.Name, Arguments: string(tc.Arguments)}))
			}
		case providers.RoleTool:
			body.Input = append(body.Input,
				raw(respItem{Type: "function_call_output", CallID: m.ToolCallID, Output: m.Text}))
		}
	}

	for _, t := range req.Tools {
		schema := t.Schema
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object","properties":{}}`)
		}

		body.Tools = append(body.Tools, respTool{
			Type: "function", Name: t.Name, Description: t.Description, Parameters: schema,
		})
	}

	return body
}

// ChatStep implements providers.ChatProvider.
func (*Adapter) ChatStep(
	ctx context.Context, c connections.Credential, req providers.ChatStepRequest,
) (providers.ChatStepResult, error) {
	var ans respAnswer

	err := wire.JSON(ctx, c, wire.Call{
		Method: http.MethodPost, Path: "/responses", Header: headers(c), Body: buildResponses(req),
	}, &ans)
	if err != nil {
		return providers.ChatStepResult{}, err
	}

	if ans.Usage == nil {
		return providers.ChatStepResult{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	out := providers.ChatStepResult{
		Usage:  provider.Usage{InputTokens: ans.Usage.InputTokens, OutputTokens: ans.Usage.OutputTokens},
		Finish: providers.ChatFinishStop,
		Raw:    raw(ans.Output),
	}

	if ans.Status == "incomplete" && ans.IncompleteDetails != nil &&
		ans.IncompleteDetails.Reason == "max_output_tokens" {
		out.Finish = providers.ChatFinishLength
	}

	for _, r := range ans.Output {
		var it outItem
		if err := json.Unmarshal(r, &it); err != nil {
			return providers.ChatStepResult{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
		}

		switch it.Type {
		case "message":
			for _, c := range it.Content {
				if c.Type == "output_text" {
					out.Text += c.Text
				}
			}
		case "function_call":
			if it.CallID == "" || it.Name == "" {
				return providers.ChatStepResult{}, &providers.Error{
					Kind:   providers.KindUnreadable,
					Status: http.StatusOK,
				}
			}

			out.ToolCalls = append(out.ToolCalls, providers.ChatToolCall{
				ID: it.CallID, Name: it.Name, Arguments: providers.CallArguments(it.Arguments),
			})
		}
	}

	if len(out.ToolCalls) > 0 && out.Finish != providers.ChatFinishLength {
		out.Finish = providers.ChatFinishToolCalls
	}

	return out, nil
}
