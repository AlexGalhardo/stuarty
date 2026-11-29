package openrouter

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/wire"
)

// The tool-calling step of OpenRouter: Chat Completions with `tools`, `tool_calls` on the assistant message,
// `role: tool` results with `tool_call_id`, `finish_reason` `tool_calls` and `usage.prompt_tokens` and
// `completion_tokens`, as documented at https://openrouter.ai/docs/guides/features/tool-calling and
// https://openrouter.ai/docs/api-reference/overview (read on 2026-11-28, SDD-016 section 13.5). The `tools`
// array is sent on every request of the loop, as the page asks.

var _ providers.ChatProvider = (*Adapter)(nil)

type chatFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type chatToolDef struct {
	Type     string       `json:"type"`
	Function chatFunction `json:"function"`
}

type chatCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type chatCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function chatCallFunction `json:"function"`
}

type chatMessage struct {
	Role       string     `json:"role"`
	Content    *string    `json:"content"`
	ToolCalls  []chatCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type chatStepRequest struct {
	Model     string        `json:"model"`
	Messages  []chatMessage `json:"messages"`
	Tools     []chatToolDef `json:"tools,omitempty"`
	MaxTokens int           `json:"max_tokens"`
}

type chatStepAnswer struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content   *string    `json:"content"`
			ToolCalls []chatCall `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// buildChat is the request of a step; it is a function of its arguments so a test reads it without a network.
func buildChat(req providers.ChatStepRequest) chatStepRequest {
	body := chatStepRequest{Model: req.Model, MaxTokens: req.MaxTokens}

	if req.System != "" {
		body.Messages = append(body.Messages, chatMessage{Role: "system", Content: new(req.System)})
	}

	for _, m := range req.History {
		switch m.Role {
		case providers.RoleUser:
			body.Messages = append(body.Messages, chatMessage{Role: "user", Content: new(m.Text)})
		case providers.RoleAssistant:
			am := chatMessage{Role: "assistant"}
			if m.Text != "" {
				am.Content = new(m.Text)
			}

			for _, tc := range m.ToolCalls {
				// A provider behind OpenRouter may parse the arguments of the history: a call that could not be
				// read, and did not run, goes back with none, beside the result that says so.
				args := string(tc.Arguments)
				if !json.Valid(tc.Arguments) {
					args = "{}"
				}

				am.ToolCalls = append(am.ToolCalls, chatCall{
					ID: tc.ID, Type: "function", Function: chatCallFunction{Name: tc.Name, Arguments: args},
				})
			}

			body.Messages = append(body.Messages, am)
		case providers.RoleTool:
			body.Messages = append(
				body.Messages,
				chatMessage{Role: "tool", ToolCallID: m.ToolCallID, Content: new(m.Text)},
			)
		}
	}

	for _, t := range req.Tools {
		body.Tools = append(body.Tools, chatToolDef{
			Type: "function", Function: chatFunction{Name: t.Name, Description: t.Description, Parameters: t.Schema},
		})
	}

	return body
}

// ChatStep implements providers.ChatProvider.
func (*Adapter) ChatStep(
	ctx context.Context, c connections.Credential, req providers.ChatStepRequest,
) (providers.ChatStepResult, error) {
	var ans chatStepAnswer

	err := wire.JSON(ctx, c, wire.Call{
		Method: http.MethodPost, Path: "/chat/completions", Header: headers(c), Body: buildChat(req),
	}, &ans)
	if err != nil {
		return providers.ChatStepResult{}, err
	}

	if len(ans.Choices) == 0 || ans.Usage == nil {
		return providers.ChatStepResult{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	ch := ans.Choices[0]
	out := providers.ChatStepResult{
		Usage:  provider.Usage{InputTokens: ans.Usage.PromptTokens, OutputTokens: ans.Usage.CompletionTokens},
		Finish: chatFinish(ch.FinishReason),
	}

	if ch.Message.Content != nil {
		out.Text = *ch.Message.Content
	}

	for _, tc := range ch.Message.ToolCalls {
		if tc.ID == "" || tc.Function.Name == "" {
			return providers.ChatStepResult{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
		}

		out.ToolCalls = append(out.ToolCalls, providers.ChatToolCall{
			ID: tc.ID, Name: tc.Function.Name, Arguments: providers.CallArguments(tc.Function.Arguments),
		})
	}

	if len(out.ToolCalls) > 0 && out.Finish != providers.ChatFinishLength {
		out.Finish = providers.ChatFinishToolCalls
	}

	return out, nil
}

func chatFinish(reason string) string {
	switch reason {
	case "stop":
		return providers.ChatFinishStop
	case "length":
		return providers.ChatFinishLength
	case "tool_calls":
		return providers.ChatFinishToolCalls
	}

	return providers.ChatFinishOther
}
