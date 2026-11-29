package providers

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
)

// The capability of a provider that takes the model request of a chat session (SDD-016 section 13, ADR-0054).
// It is declared next to the others in core/provider.

// ChatTool is a tool the model may call: a tool of Stuarty's own MCP server, as tools/list returned it.
type ChatTool struct {
	Name        string
	Description string
	// Schema is the JSON schema of the arguments, as the server published it.
	Schema json.RawMessage
}

// ChatToolCall is one call the model made. Arguments is the JSON object the model wrote: untrusted.
type ChatToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage
}

// CallArguments is the arguments of a call a provider wrote as a string. Some models write nothing for a tool that
// takes none, which is an empty object. Any other text is kept as it is, also when it is not JSON: the runner does
// not run that call and tells the model, instead of losing the whole answer (ADR-0054 item 8).
func CallArguments(text string) json.RawMessage {
	if strings.TrimSpace(text) == "" {
		return json.RawMessage(`{}`)
	}

	return json.RawMessage(text)
}

// The roles of a ChatMessage.
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// ChatMessage is one turn of the history of a chat session.
type ChatMessage struct {
	Role string
	// Text is what the person or the model wrote, or the result of a tool for RoleTool.
	Text      string
	ToolCalls []ChatToolCall
	// ToolCallID, ToolName and IsError describe a RoleTool message: the call it answers.
	ToolCallID string
	ToolName   string
	IsError    bool
	// Raw is the assistant turn exactly as the provider answered, for a provider that wants it back unchanged
	// (OpenAI output items, Anthropic content blocks). It is the provider's own text, never shown.
	Raw json.RawMessage
}

// ChatStepRequest is one model request of a conversation: the history, the tools, the largest answer.
type ChatStepRequest struct {
	Model     string
	System    string
	History   []ChatMessage
	Tools     []ChatTool
	MaxTokens int
}

// The finish values of a ChatStepResult.
const (
	ChatFinishStop      = "stop"
	ChatFinishLength    = "length"
	ChatFinishToolCalls = "tool_calls"
	ChatFinishOther     = "other"
)

// ChatStepResult is the answer to one model request.
type ChatStepResult struct {
	// Text is what the model wrote: untrusted text.
	Text      string
	ToolCalls []ChatToolCall
	Finish    string
	Usage     provider.Usage
	// Raw is the assistant turn as the provider wrote it (see ChatMessage.Raw).
	Raw json.RawMessage
}

// ChatProvider is a provider that takes the model request of a chat session with tools. It reads the answer as
// one answer, not as a stream: the panel gets the text of a step when the step ends (SDD-016 section 13.1).
type ChatProvider interface {
	Provider
	// Framing is the number of input tokens the provider adds for the framing of its messages and tools.
	Framing() int
	// ChatStep makes one request. It reaches the provider only through the gated client of the credential.
	ChatStep(ctx context.Context, c connections.Credential, req ChatStepRequest) (ChatStepResult, error)
}
