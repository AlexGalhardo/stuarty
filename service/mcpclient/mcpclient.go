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
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
	"github.com/AlexGalhardo/stuarty/service/connections"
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
	maxParts       = 100
)

// partTypes are the parts of a result that are not text (the page server/tools of the specification).
var partTypes = []string{"image", "audio", "resource_link", "resource"}

// Limits of a session (SDD-014 section 14.4). A test lowers them; a product session uses DefaultLimits.
type Limits struct {
	// Start bounds the initialize handshake with a process that was just started. Call bounds the list of
	// the tools with all its pages, and then the call of a tool.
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
	// Type is image, audio, resource_link, resource, or other.
	Type string `json:"type"`
	// Size is the length of the part as the server sent it, in bytes of JSON.
	Size int `json:"size"`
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

// Session is an open connection to one server. It does one operation at a time, and Close may come during
// one.
type Session struct {
	t   transport
	def coreconn.MCPServer
	lim Limits
	ver string
	// credential is the token alone, to find it in what the server says.
	credential connections.Credential

	// life ends when the session does, and every operation with it. It is the lifetime of the session and
	// not of a call.
	life    context.Context
	end     context.CancelFunc
	once    sync.Once
	release func()

	mu     sync.Mutex // one operation at a time; guards nextID and info
	nextID int64
	info   Info
}

// clean makes the text of a server safe to hold: invalid UTF-8, control, bidirectional and invisible
// characters removed, then cut to n characters. It is not escaped: the surface that delimits it does that.
func clean(s string, n int) string {
	kept, _ := untrusted.Cut(untrusted.Clean(s), n)

	return kept
}

// newSession returns a session over t; release is called when nothing of it is left.
func newSession(
	t transport, def coreconn.MCPServer, lim Limits, clientVersion string, release func(),
) *Session {
	s := &Session{
		t: t, def: def, lim: lim, ver: clientVersion, release: release,
		credential: connections.Credential{Secret: []byte(def.Token)},
	}
	s.life, s.end = context.WithCancel(context.Background())

	return s
}

// handshake is the first operation of a session.
func (s *Session) handshake(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.finish(s.initialize(ctx))
}

// bounded is ctx with a time limit, which also ends when the session is closed.
func (s *Session) bounded(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	detach := context.AfterFunc(s.life, cancel)

	return ctx, func() {
		detach()
		cancel()
	}
}

// echoed says whether a text of the server holds the token, in any form a server writes it back.
func (s *Session) echoed(text string) bool { return s.credential.Echoes(text) }

func (s *Session) id() int64 {
	s.nextID++

	return s.nextID
}

// initialize runs the handshake: initialize, then the notification initialized.
func (s *Session) initialize(ctx context.Context) error {
	ctx, cancel := s.bounded(ctx, s.lim.Start)
	defer cancel()

	params := map[string]any{
		"protocolVersion": ProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]string{"name": "stuarty", "version": s.ver},
	}

	raw, err := s.t.request(ctx, s.id(), methodInitialize, params)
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

	s.info = Info{Protocol: res.ProtocolVersion}

	if !s.echoed(res.ServerInfo.Name + "\n" + res.ServerInfo.Version + "\n" + res.Instructions) {
		s.info.Name = clean(res.ServerInfo.Name, maxName)
		s.info.Version = clean(res.ServerInfo.Version, maxName)
		s.info.Instructions = clean(res.Instructions, maxInstruct)
	}

	s.t.negotiated(res.ProtocolVersion)

	return s.t.notify(ctx, "notifications/initialized", nil)
}

// operation runs fn, which makes every request of one operation. When the server forgot the session, it is
// started again once and fn runs again from its beginning: what the old session said, such as a page of
// its tools or its claim that a tool is read-only, decides nothing in the new one.
func (s *Session) operation(ctx context.Context, fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.life.Err() != nil {
		return fail(KindUnavailable, "closed")
	}

	err := fn()

	if errors.Is(err, errSessionExpired) {
		s.t.reset()

		if err = s.initialize(ctx); err == nil {
			err = fn()
		}
	}

	return s.finish(err)
}

// finish is the end of an operation. Only an answer of the server that is an error, and a refusal of this
// side that sent nothing, leave the session open: after anything else (a time limit, a cancel, a message
// that is too large or is not one) the two sides no longer agree on what was asked and answered.
func (s *Session) finish(err error) error {
	if err == nil {
		return nil
	}

	if s.life.Err() != nil {
		return fail(KindUnavailable, "closed")
	}

	if errors.Is(err, errSessionExpired) {
		err = fail(KindProtocol, "session_expired")
	}

	if e, ok := errors.AsType[*Error](err); !ok || e.Kind != KindServer && e.Kind != KindRefused {
		s.shutdown()
	}

	return err
}

// shutdown ends the session and returns when nothing of it is left.
func (s *Session) shutdown() {
	s.once.Do(func() {
		s.end()
		s.t.close()
		s.release()
	})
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
func (s *Session) Info() Info {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.info
}

// Close ends the session and, for a local server, its whole process tree. An operation that is running
// ends with an error. It is safe to call twice, and returns when nothing of the session is left.
func (s *Session) Close() error {
	s.shutdown()

	return nil
}

// Tools lists the tools of the server (tools/list, followed through nextCursor).
func (s *Session) Tools(ctx context.Context) ([]Tool, error) {
	rep, err := s.Report(ctx)

	return rep.Tools, err
}

// list reads every page of the tools, all of them within the time of one call, and says how many were
// left out.
func (s *Session) list(ctx context.Context) ([]Tool, int, error) {
	ctx, cancel := s.bounded(ctx, s.lim.Call)
	defer cancel()

	var tools []Tool

	seen := map[string]bool{}
	dropped := 0
	cursor := ""

	for range s.lim.MaxPages {
		var params any
		if cursor != "" {
			params = map[string]string{"cursor": cursor}
		}

		raw, err := s.t.request(ctx, s.id(), "tools/list", params)
		if err != nil {
			return nil, 0, err
		}

		var res struct {
			Tools      []json.RawMessage `json:"tools"`
			NextCursor string            `json:"nextCursor"`
		}

		if json.Unmarshal(raw, &res) != nil || res.Tools == nil || len(res.NextCursor) > 4096 {
			return nil, 0, fail(KindProtocol, "tools_result")
		}

		for _, one := range res.Tools {
			t, ok := s.view(one)
			if !ok || seen[t.Name] {
				dropped++

				continue
			}

			if len(tools) >= s.lim.MaxTools {
				return nil, 0, fail(KindTooLarge, "tools")
			}

			seen[t.Name] = true

			tools = append(tools, t)
		}

		if res.NextCursor == "" {
			return tools, dropped, nil
		}

		cursor = res.NextCursor
	}

	return nil, 0, fail(KindTooLarge, "pages")
}

type rawTool struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	InputSchema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	} `json:"inputSchema"`
	// The claim is taken by its exact name: encoding/json would also read "readonlyhint".
	Annotations map[string]json.RawMessage `json:"annotations"`
}

// view makes a tool the client may hold: a name the specification allows, text cleaned and cut, the
// names of the properties of the schema (never the schema), the claim of the server about reading only.
// A tool that cannot be read, or that holds the token, is left out.
func (s *Session) view(raw json.RawMessage) (Tool, bool) {
	var r rawTool
	if json.Unmarshal(raw, &r) != nil || !coreconn.ValidToolName(r.Name) {
		return Tool{}, false
	}

	names := slices.Sorted(maps.Keys(r.InputSchema.Properties))
	if s.echoed(r.Name + "\n" + r.Title + "\n" + r.Description + "\n" + strings.Join(names, "\n")) {
		return Tool{}, false
	}

	t := Tool{
		Name: r.Name, Title: clean(r.Title, maxTitle), Description: clean(r.Description, maxDescription),
		ReadOnlyHint: string(r.Annotations["readOnlyHint"]) == "true",
	}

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
	var rep Report

	err := s.operation(ctx, func() error {
		tools, dropped, err := s.list(ctx)
		if err == nil {
			rep = Report{Info: s.info, Tools: tools, Dropped: dropped}
		}

		return err
	})

	return rep, err
}

// Call calls one tool. The list of tools is read from the server first, every time: the tool must be in it
// and in the list of allowed tools of the definition (and read-only when the definition says so);
// otherwise the call is not sent. args is a JSON object, empty for none. It is sent as it is, so the
// numbers and the members that were shown and approved are the ones the server gets.
func (s *Session) Call(ctx context.Context, name string, args json.RawMessage) (Result, error) {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}

	if len(args) > s.lim.MaxLine/2 {
		return Result{}, fail(KindRefused, "arguments_too_large")
	}

	var members map[string]json.RawMessage
	if coreconn.CheckJSON(args) != nil || json.Unmarshal(args, &members) != nil || members == nil {
		return Result{}, fail(KindRefused, "arguments")
	}

	var out Result

	err := s.operation(ctx, func() error {
		tools, _, err := s.list(ctx)
		if err != nil {
			return err
		}

		var tool Tool

		at := slices.IndexFunc(tools, func(t Tool) bool { return t.Name == name })
		if at >= 0 {
			tool = tools[at]
		}

		if err := s.def.CanCall(name, at >= 0, tool.ReadOnlyHint); err != nil {
			return refusal(err)
		}

		callCtx, cancel := s.bounded(ctx, s.lim.Call)
		defer cancel()

		raw, err := s.t.request(callCtx, s.id(), "tools/call", map[string]any{"name": name, "arguments": args})
		if err != nil {
			return err
		}

		out, err = s.result(raw)

		return err
	})

	return out, err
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
// reported by its type and size and never fetched, a resource_link included. A text that holds the token
// is replaced whole, before anything is cut from it.
func (s *Session) result(raw json.RawMessage) (Result, error) {
	var res struct {
		Content []json.RawMessage `json:"content"`
		IsError bool              `json:"isError"`
	}

	if json.Unmarshal(raw, &res) != nil || res.Content == nil {
		return Result{}, fail(KindProtocol, "call_result")
	}

	out := Result{IsError: res.IsError}

	var texts []string

	for _, one := range res.Content {
		var c struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}

		if json.Unmarshal(one, &c) != nil {
			return Result{}, fail(KindProtocol, "call_result")
		}

		switch {
		case c.Type == "text":
			texts = append(texts, c.Text)
		case len(out.Parts) == maxParts:
			out.Truncated = true
		default:
			// A type is one of the specification, so that it carries no text of the server.
			if !slices.Contains(partTypes, c.Type) {
				c.Type = "other"
			}

			out.Parts = append(out.Parts, Part{Type: c.Type, Size: len(one)})
		}
	}

	text := strings.Join(texts, "\n")
	if s.echoed(text) || s.echoed(strings.Join(texts, "")) {
		text = connections.EchoedAnswer
	}

	kept, more := untrusted.Cut(untrusted.Clean(text), s.lim.MaxResultChars)
	out.Text, out.Truncated = kept, out.Truncated || more > 0

	return out, nil
}
