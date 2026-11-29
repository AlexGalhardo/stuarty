// Package mcpclient is the client of the external MCP servers a person connected (SDD-014 section
// 14.4, epic 110): JSON-RPC 2.0 over a local process (stdio) or over Streamable HTTP, with the
// initialize handshake, tools/list and tools/call. A server is not trusted: every name, description
// and result it returns is untrusted text, cleaned and cut to a budget; what may be called is decided
// by the list the person wrote (core/connection), never by the server; a local server runs under the
// process policy of SDD-007 section 6.13; a remote one is reached only through the gated client of its
// connection. The package makes no network connection of its own and starts no process but the one a
// definition names.
package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
	"github.com/AlexGalhardo/stuarty/service/untrusted"
)

// ProtocolVersion is the version of the MCP specification the client asks for.
const ProtocolVersion = "2025-11-25"

// supportedVersions are the versions the client accepts in the answer to initialize.
var supportedVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// Budgets of the text of a server (SDD-014 section 14.4).
const (
	maxName        = 128
	maxTitle       = 200
	maxDescription = 1000
	maxProperty    = 64
	maxProperties  = 50
	maxInstruct    = 1000
)

// Limits of a session (SDD-014 section 14.4). A test lowers them; a product session uses DefaultLimits.
type Limits struct {
	// Start bounds the start of a process and the initialize handshake; Call bounds one request.
	Start time.Duration
	Call  time.Duration
	// Grace is how long a server has to exit after its standard input is closed, before its tree is killed.
	Grace time.Duration
	// MaxLine is the largest line, message or event.
	MaxLine int
	// MaxTools and MaxPages bound tools/list.
	MaxTools int
	MaxPages int
	// MaxResultChars bounds the text of a tool result kept for the caller.
	MaxResultChars int
	// MaxNoise is how many messages that are not the answer a call tolerates.
	MaxNoise int
	// MaxStream is the most an HTTP event stream may carry for one request.
	MaxStream int64
	// StderrTail is how much of the standard error of a process is kept.
	StderrTail int
}

// DefaultLimits are the limits of SDD-014 section 14.4.
func DefaultLimits() Limits {
	return Limits{
		Start: 30 * time.Second, Call: 60 * time.Second, Grace: 2 * time.Second, MaxLine: 1 << 20, MaxTools: 200,
		MaxPages: 10, MaxResultChars: 256 << 10, MaxNoise: 1000, MaxStream: 4 << 20, StderrTail: 4 << 10,
	}
}

// The kinds of a failure. The text of a server is never in an error: only a kind, a short code and a
// status or JSON-RPC code.
const (
	KindProtocol    = "protocol"
	KindTimeout     = "timeout"
	KindUnavailable = "unavailable"
	KindAuth        = "auth"
	KindStart       = "start_failed"
	KindTooLarge    = "too_large"
	KindRefused     = "refused"
	KindServer      = "server_error"
)

// Error is a failure of a session.
type Error struct {
	Kind   string
	Reason string
	// Status is the HTTP status, and Code the JSON-RPC error code of the server; zero when none.
	Status int
	Code   int
}

func (e *Error) Error() string {
	s := "mcpclient: " + e.Kind
	if e.Reason != "" {
		s += " (" + e.Reason + ")"
	}

	if e.Status != 0 {
		s += " status " + strconv.Itoa(e.Status)
	}

	if e.Code != 0 {
		s += " code " + strconv.Itoa(e.Code)
	}

	return s
}

func fail(kind, reason string) *Error { return &Error{Kind: kind, Reason: reason} }

// errSessionExpired is the answer 404 to a request that carried a session id: the session is started
// again once (the transports of the specification).
var errSessionExpired = errors.New("mcpclient: the session expired")

// transport is one way to reach a server. A session makes one request at a time.
type transport interface {
	// request sends a request and returns its result, or the error the server answered.
	request(ctx context.Context, id int64, method string, params any) (json.RawMessage, error)
	notify(ctx context.Context, method string, params any) error
	// negotiated is told the protocol version the server chose.
	negotiated(version string)
	// reset forgets the session of the server, so that the next request starts a new one.
	reset()
	// close ends the connection, and a process with its whole tree.
	close()
}

// Info is what a server says about itself. Every member is the text of the server: cleaned, cut and
// untrusted (SDD-007 section 8).
type Info struct {
	Name         string `json:"name"         untrusted:"true"`
	Version      string `json:"version"      untrusted:"true"`
	Instructions string `json:"instructions" untrusted:"true"`
	// Protocol is the version negotiated; it is one of ours, so it is not untrusted.
	Protocol string `json:"protocol"`
}

// Tool is a tool a server lists. The text is untrusted. ReadOnlyHint is the claim of the server, which
// can only narrow what may be called.
type Tool struct {
	Name         string   `json:"name"           untrusted:"true"`
	Title        string   `json:"title"          untrusted:"true"`
	Description  string   `json:"description"    untrusted:"true"`
	Properties   []string `json:"properties"     untrusted:"true"`
	ReadOnlyHint bool     `json:"read_only_hint"`
}

// Part is a part of a result that is not text, reported by its type and size and never fetched.
type Part struct {
	Type string `json:"type"`
	Size int    `json:"size"`
}

// Result is the result of a tool call. Text is untrusted.
type Result struct {
	Text      string `json:"text"            untrusted:"true"`
	IsError   bool   `json:"is_error"`
	Parts     []Part `json:"parts,omitempty"`
	Truncated bool   `json:"truncated"`
}

// Report is what a health check found.
type Report struct {
	Info    Info   `json:"info"`
	Tools   []Tool `json:"tools"`
	Dropped int    `json:"dropped"`
}

// Session is an open connection to one server.
type Session struct {
	t   transport
	def coreconn.MCPServer
	lim Limits
	ver string

	mu      sync.Mutex
	nextID  int64
	info    Info
	tools   map[string]Tool
	order   []string
	dropped int
	listed  bool
	closed  bool
}

// clean makes the text of a server safe to hold: invalid UTF-8, control, bidirectional and invisible
// characters removed, then cut to n characters. It is not escaped: the surface that delimits it does that.
func clean(s string, n int) string {
	kept, _ := untrusted.Cut(untrusted.Clean(s), n)

	return kept
}

func newSession(
	ctx context.Context,
	t transport,
	def coreconn.MCPServer,
	lim Limits,
	clientVersion string,
) (*Session, error) {
	s := &Session{t: t, def: def, lim: lim, ver: clientVersion}

	ctx, cancel := context.WithTimeout(ctx, lim.Start)
	defer cancel()

	if err := s.initialize(ctx); err != nil {
		t.close()

		return nil, expired(err)
	}

	return s, nil
}

func (s *Session) id() int64 {
	s.nextID++

	return s.nextID
}

// initialize runs the handshake: initialize, then the notification initialized.
func (s *Session) initialize(ctx context.Context) error {
	params := map[string]any{
		"protocolVersion": ProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]string{"name": "stuarty", "version": s.ver},
	}

	raw, err := s.t.request(ctx, s.id(), "initialize", params)
	if err != nil {
		return err
	}

	var res struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
		Instructions string `json:"instructions"`
	}

	if json.Unmarshal(raw, &res) != nil {
		return fail(KindProtocol, "initialize_result")
	}

	if !slices.Contains(supportedVersions, res.ProtocolVersion) {
		return fail(KindProtocol, "protocol_version")
	}

	s.info = Info{
		Name: clean(res.ServerInfo.Name, maxName), Version: clean(res.ServerInfo.Version, maxName),
		Instructions: clean(res.Instructions, maxInstruct), Protocol: res.ProtocolVersion,
	}

	s.t.negotiated(res.ProtocolVersion)

	return s.t.notify(ctx, "notifications/initialized", nil)
}

// rpc is one request after the handshake, with the timeout of a call. A session that the server expired
// is started again once; a request that timed out leaves the connection closed.
func (s *Session) rpc(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if s.closed {
		return nil, fail(KindUnavailable, "closed")
	}

	ctx, cancel := context.WithTimeout(ctx, s.lim.Call)
	defer cancel()

	raw, err := s.t.request(ctx, s.id(), method, params)

	if errors.Is(err, errSessionExpired) {
		s.t.reset()

		if err = s.initialize(ctx); err == nil {
			raw, err = s.t.request(ctx, s.id(), method, params)
		}
	}

	if e, ok := errors.AsType[*Error](err); ok && (e.Kind == KindTimeout || e.Kind == KindProtocol) {
		s.shutdown()
	}

	return raw, expired(err)
}

// expired turns the internal sign of a session the server forgot, which survived its one new start, into
// an error of the package.
func expired(err error) error {
	if errors.Is(err, errSessionExpired) {
		return fail(KindProtocol, "session_expired")
	}

	return err
}

func (s *Session) shutdown() {
	if !s.closed {
		s.closed = true
		s.t.close()
	}
}

// StderrTail is the last of what a local server wrote to its standard error, for the person who has to
// find out why it failed. It is the text of the server: cleaned, cut and untrusted, and never parsed.
func (s *Session) StderrTail() string {
	if t, ok := s.t.(interface{ stderrTail() string }); ok {
		return clean(t.stderrTail(), s.lim.StderrTail)
	}

	return ""
}

// Info returns what the server said about itself in the handshake.
func (s *Session) Info() Info { return s.info }

// Close ends the session and, for a local server, its whole process tree. It is safe to call twice.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.shutdown()

	return nil
}

// Tools lists the tools of the server (tools/list, followed through nextCursor).
func (s *Session) Tools(ctx context.Context) ([]Tool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.list(ctx)
}

func (s *Session) list(ctx context.Context) ([]Tool, error) {
	tools := map[string]Tool{}

	var order []string

	dropped := 0
	cursor := ""

	for page := 0; ; page++ {
		if page >= s.lim.MaxPages {
			return nil, fail(KindTooLarge, "pages")
		}

		var params any
		if cursor != "" {
			params = map[string]string{"cursor": cursor}
		}

		raw, err := s.rpc(ctx, "tools/list", params)
		if err != nil {
			return nil, err
		}

		var res struct {
			Tools      []rawTool `json:"tools"`
			NextCursor string    `json:"nextCursor"`
		}

		if json.Unmarshal(raw, &res) != nil {
			return nil, fail(KindProtocol, "tools_result")
		}

		for i := range res.Tools {
			t, ok := res.Tools[i].view()
			if _, dup := tools[t.Name]; !ok || dup {
				dropped++

				continue
			}

			if len(order) >= s.lim.MaxTools {
				return nil, fail(KindTooLarge, "tools")
			}

			tools[t.Name] = t

			order = append(order, t.Name)
		}

		if res.NextCursor == "" {
			break
		}

		if len(res.NextCursor) > 4096 {
			return nil, fail(KindProtocol, "cursor")
		}

		cursor = res.NextCursor
	}

	s.tools, s.order, s.dropped, s.listed = tools, order, dropped, true

	out := make([]Tool, 0, len(order))
	for _, n := range order {
		out = append(out, tools[n])
	}

	return out, nil
}

type rawTool struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	InputSchema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	} `json:"inputSchema"`
	Annotations struct {
		ReadOnlyHint bool `json:"readOnlyHint"`
	} `json:"annotations"`
}

// view makes a tool the client may hold: a name the specification allows, text cleaned and cut, the
// names of the properties of the schema (never the schema), the claim of the server about reading only.
func (r *rawTool) view() (Tool, bool) {
	if !coreconn.ValidToolName(r.Name) {
		return Tool{}, false
	}

	t := Tool{
		Name: r.Name, Title: clean(r.Title, maxTitle), Description: clean(r.Description, maxDescription),
		ReadOnlyHint: r.Annotations.ReadOnlyHint,
	}

	names := make([]string, 0, len(r.InputSchema.Properties))
	for n := range r.InputSchema.Properties {
		names = append(names, n)
	}

	slices.Sort(names)

	for _, n := range names {
		if len(t.Properties) == maxProperties {
			break
		}

		if c := clean(n, maxProperty); c != "" {
			t.Properties = append(t.Properties, c)
		}
	}

	return t, true
}

// Report lists the tools and returns them with the information of the server: the health check.
func (s *Session) Report(ctx context.Context) (Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tools, err := s.list(ctx)
	if err != nil {
		return Report{}, err
	}

	return Report{Info: s.info, Tools: tools, Dropped: s.dropped}, nil
}

// Call calls one tool. The tool must be in the list the server returned in this session and in the
// list of allowed tools of the definition (and read-only when the definition says so); otherwise
// nothing is sent. The arguments are a JSON object.
func (s *Session) Call(ctx context.Context, name string, args map[string]any) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.listed {
		if _, err := s.list(ctx); err != nil {
			return Result{}, err
		}
	}

	tool, listed := s.tools[name]

	if err := s.def.CanCall(name, listed, tool.ReadOnlyHint); err != nil {
		return Result{}, refusal(err)
	}

	if args == nil {
		args = map[string]any{}
	}

	if b, err := json.Marshal(args); err != nil || len(b) > s.lim.MaxLine/2 {
		return Result{}, fail(KindTooLarge, "arguments")
	}

	raw, err := s.rpc(ctx, "tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return Result{}, err
	}

	return s.result(raw)
}

func refusal(err error) *Error {
	switch {
	case errors.Is(err, coreconn.ErrToolNotAllowed):
		return fail(KindRefused, "not_allowed")
	case errors.Is(err, coreconn.ErrToolNotReadOnly):
		return fail(KindRefused, "not_read_only")
	default:
		return fail(KindRefused, "not_listed")
	}
}

// result reads the answer to tools/call. Text parts are joined, cleaned and cut; any other part is
// reported by its type and size and never fetched, a resource_link included.
func (s *Session) result(raw json.RawMessage) (Result, error) {
	var res struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Data string `json:"data"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}

	if json.Unmarshal(raw, &res) != nil {
		return Result{}, fail(KindProtocol, "call_result")
	}

	out := Result{IsError: res.IsError}

	var text string

	for _, c := range res.Content {
		if c.Type == "text" {
			if text != "" {
				text += "\n"
			}

			text += c.Text

			continue
		}

		out.Parts = append(out.Parts, Part{Type: clean(c.Type, 32), Size: len(c.Data)})
	}

	kept, more := untrusted.Cut(untrusted.Clean(text), s.lim.MaxResultChars)
	out.Text, out.Truncated = kept, more > 0

	return out, nil
}
