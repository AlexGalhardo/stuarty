package anthropic

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/wire"
)

// The tool-calling step of Anthropic: the Messages API with `tools` (name, description, input_schema), an answer
// whose `content` has `tool_use` blocks (id, name, input) and `stop_reason` `tool_use`, results returned in the
// next `user` message as `tool_result` blocks (tool_use_id, content, is_error) that come first, and the whole
// assistant `content` added back unchanged, as documented at
// https://platform.claude.com/docs/en/agents-and-tools/tool-use/define-tools and
// https://platform.claude.com/docs/en/agents-and-tools/tool-use/handle-tool-calls (read on 2026-11-28,
// SDD-016 section 13.5). The headers are those of the adapter (x-api-key, anthropic-version).

var _ providers.ChatProvider = (*Adapter)(nil)

type chatToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type chatMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type chatRequest struct {
	Model     string        `json:"model"`
	MaxTokens int           `json:"max_tokens"`
	System    string        `json:"system,omitempty"`
	Messages  []chatMessage `json:"messages"`
	Tools     []chatToolDef `json:"tools,omitempty"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
}

type chatAnswer struct {
	Content    []json.RawMessage `json:"content"`
	StopReason string            `json:"stop_reason"`
	Usage      *struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

func mustJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		// Only strings, bools and raw messages that were valid JSON go in: a failure is a bug.
		return json.RawMessage(`[]`)
	}

	return raw
}

// buildChat is the request of a step. The tool results that follow one assistant turn are one user message, and
// its tool_result blocks come first, as the page requires.
func buildChat(req providers.ChatStepRequest) chatRequest {
	body := chatRequest{Model: req.Model, MaxTokens: req.MaxTokens, System: req.System}

	var results []block

	flush := func() {
		if len(results) > 0 {
			body.Messages = append(body.Messages, chatMessage{Role: "user", Content: mustJSON(results)})
			results = nil
		}
	}

	for _, m := range req.History {
		if m.Role != providers.RoleTool {
			flush()
		}

		switch m.Role {
		case providers.RoleUser:
			body.Messages = append(body.Messages, chatMessage{Role: "user", Content: mustJSON(m.Text)})
		case providers.RoleAssistant:
			content := m.Raw
			if len(content) == 0 {
				var blocks []block
				if m.Text != "" {
					blocks = append(blocks, block{Type: "text", Text: m.Text})
				}

				for _, tc := range m.ToolCalls {
					blocks = append(blocks, block{Type: "tool_use", ID: tc.ID, Name: tc.Name, Input: tc.Arguments})
				}

				content = mustJSON(blocks)
			}

			body.Messages = append(body.Messages, chatMessage{Role: "assistant", Content: content})
		case providers.RoleTool:
			results = append(results, block{
				Type: "tool_result", ToolUseID: m.ToolCallID, Content: m.Text, IsError: m.IsError,
			})
		}
	}

	flush()

	for _, t := range req.Tools {
		schema := t.Schema
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object"}`)
		}

		body.Tools = append(body.Tools, chatToolDef{Name: t.Name, Description: t.Description, InputSchema: schema})
	}

	return body
}

// ChatStep implements providers.ChatProvider.
func (*Adapter) ChatStep(
	ctx context.Context, c connections.Credential, req providers.ChatStepRequest,
) (providers.ChatStepResult, error) {
	var ans chatAnswer

	err := wire.JSON(ctx, c, wire.Call{
		Method: http.MethodPost, Path: "/messages", Header: headers(c), Body: buildChat(req),
	}, &ans)
	if err != nil {
		return providers.ChatStepResult{}, err
	}

	if ans.Usage == nil {
		return providers.ChatStepResult{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	out := providers.ChatStepResult{
		Usage:  provider.Usage{InputTokens: ans.Usage.InputTokens, OutputTokens: ans.Usage.OutputTokens},
		Finish: chatFinish(ans.StopReason),
		Raw:    mustJSON(ans.Content),
	}

	for _, raw := range ans.Content {
		var b block
		if err := json.Unmarshal(raw, &b); err != nil {
			return providers.ChatStepResult{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
		}

		switch b.Type {
		case "text":
			out.Text += b.Text
		case "tool_use":
			if b.ID == "" || b.Name == "" || !json.Valid(b.Input) {
				return providers.ChatStepResult{}, &providers.Error{
					Kind:   providers.KindUnreadable,
					Status: http.StatusOK,
				}
			}

			out.ToolCalls = append(out.ToolCalls, providers.ChatToolCall{ID: b.ID, Name: b.Name, Arguments: b.Input})
		}
	}

	if len(out.ToolCalls) > 0 && out.Finish != providers.ChatFinishLength {
		out.Finish = providers.ChatFinishToolCalls
	}

	return out, nil
}

func chatFinish(reason string) string {
	switch reason {
	case "end_turn", "stop_sequence":
		return providers.ChatFinishStop
	case "max_tokens":
		return providers.ChatFinishLength
	case "tool_use":
		return providers.ChatFinishToolCalls
	}

	return providers.ChatFinishOther
}
