package agenthost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/providers"
)

// mcpClient is the client of Stuarty's own MCP endpoint that the runner of a provider session uses (ADR-0054
// item 2): the same endpoint, the same guard and the same session token as a hosted ACP agent, so a rule is
// enforced by the one place that enforces it. It is not a way out of the machine: it refuses any address that is
// not a loopback one, since a provider session exists only in local mode (D-164).
type mcpClient struct {
	url    string
	secret string
	hc     *http.Client //nolint:forbidigo // loopback only: the runner talks to the own server (SDD-007 section 10.1)
	id     atomic.Int64
}

// maxMCPAnswer is the most read of one answer of the server.
const maxMCPAnswer = 8 << 20

var errNotLoopback = errors.New("agenthost: the MCP address of a provider session must be a loopback address")

func newMCPClient(rawURL, secret string) (*mcpClient, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "http" || u.Host == "" {
		return nil, errNotLoopback
	}

	host := u.Hostname()
	if host != "localhost" {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return nil, errNotLoopback
		}
	}

	return &mcpClient{url: rawURL, secret: secret, hc: outbound.LocalServer(5 * time.Minute)}, nil
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResponse struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *RPCError       `json:"error"`
}

// call makes one JSON-RPC request over stateless Streamable HTTP and returns its result.
func (c *mcpClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.id.Add(1)

	body, err := json.Marshal(rpcRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+c.secret)

	res, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("agenthost: the MCP endpoint did not answer: %w", scrubError(err, c.secret))
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("agenthost: the MCP endpoint answered status %d", res.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(res.Body, maxMCPAnswer+1))
	if err != nil || len(raw) > maxMCPAnswer {
		return nil, errors.New("agenthost: the MCP answer could not be read within its limit")
	}

	payload := raw

	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		payload = sseAnswer(raw, id)
	}

	var ans rpcResponse
	if err := json.Unmarshal(payload, &ans); err != nil {
		return nil, errors.New("agenthost: the MCP answer is not JSON-RPC")
	}

	if ans.ID != id {
		return nil, errors.New("agenthost: the MCP answer is for another request")
	}

	if ans.Error != nil {
		return nil, ans.Error
	}

	return ans.Result, nil
}

// sseAnswer returns the message of an event stream that answers the request id. A server may send notifications
// (a progress, a log line) before it, and may write one message over several data lines; a message with a method is
// never an answer. It is nil when the stream has none.
func sseAnswer(raw []byte, id int64) []byte {
	var data []byte

	// The blank line at the end closes a last event that the server did not close.
	for line := range bytes.Lines(append(bytes.Clone(raw), "\n\n"...)) {
		line = bytes.TrimRight(line, "\r\n")

		if text, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			data = append(append(data, bytes.TrimPrefix(text, []byte(" "))...), '\n')

			continue
		}

		if len(line) > 0 {
			continue
		}

		var msg struct {
			ID     *int64 `json:"id"`
			Method string `json:"method"`
		}

		if json.Unmarshal(data, &msg) == nil && msg.ID != nil && *msg.ID == id && msg.Method == "" {
			return data
		}

		data = nil
	}

	return nil
}

// scrubError removes the secret from an error that a transport may have built around the request.
func scrubError(err error, secret string) error {
	if secret == "" || !strings.Contains(err.Error(), secret) {
		return err
	}

	return errors.New(strings.ReplaceAll(err.Error(), secret, "[token]"))
}

type listedTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// listTools is tools/list: the tools the token may use, in the format the providers layer takes.
func (c *mcpClient) listTools(ctx context.Context) ([]providers.ChatTool, error) {
	raw, err := c.call(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}

	var out struct {
		Tools []listedTool `json:"tools"`
	}

	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New("agenthost: the tool list is not readable")
	}

	tools := make([]providers.ChatTool, 0, len(out.Tools))
	for _, t := range out.Tools {
		tools = append(tools, providers.ChatTool{Name: t.Name, Description: t.Description, Schema: t.InputSchema})
	}

	return tools, nil
}

// callTool is tools/call: it returns the text of the result and whether the tool reported an error. The text is
// untrusted, delimited by the server (SDD-007 section 8) and passed on as a tool result, never as an instruction.
func (c *mcpClient) callTool(ctx context.Context, name string, args json.RawMessage) (string, bool, error) {
	var arguments any = map[string]any{}
	if len(args) > 0 {
		arguments = args
	}

	raw, err := c.call(ctx, "tools/call", map[string]any{"name": name, "arguments": arguments})
	if err != nil {
		if rpc, ok := errors.AsType[*RPCError](err); ok {
			return rpc.Message, true, nil
		}

		return "", false, err
	}

	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}

	if err := json.Unmarshal(raw, &out); err != nil {
		return "", false, errors.New("agenthost: the tool result is not readable")
	}

	var sb strings.Builder

	for _, b := range out.Content {
		if b.Type == "text" {
			sb.WriteString(b.Text)
		}
	}

	return sb.String(), out.IsError, nil
}
