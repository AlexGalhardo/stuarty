package mcpclient

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
	"github.com/AlexGalhardo/stuarty/service/connections"
)

// Manager opens sessions to external MCP servers. A session belongs to the caller, who closes it. The
// manager knows the ones that are open or being opened, so that it can end those of one connection (Stop)
// and all of them when the product shuts down (Close).
type Manager struct {
	lim     Limits
	version string

	mu     sync.Mutex
	closed bool
	open   map[*opening]struct{}
}

// opening is a session from before its process starts until it is closed.
type opening struct {
	connectionID string
	// stopped and session are under the mutex of the manager; session is nil until there is something to
	// close.
	stopped bool
	session *Session
	done    chan struct{} // closed when nothing of the session is left
}

// Options configure New.
type Options struct {
	// Limits default to DefaultLimits.
	Limits *Limits
	// Version is the version of Stuarty, sent in clientInfo.
	Version string
}

// New returns a manager.
func New(o Options) *Manager {
	lim := DefaultLimits()
	if o.Limits != nil {
		lim = *o.Limits
	}

	v := o.Version
	if v == "" {
		v = "0"
	}

	return &Manager{lim: lim, version: v, open: map[*opening]struct{}{}}
}

var _ connections.Connector = (*Manager)(nil)

// Stop ends every session of a connection, also one that is being opened, and returns when their processes
// are gone. The service calls it after a connection was removed or its definition changed, so that a call
// that starts after it reads the new state.
func (m *Manager) Stop(connectionID string) {
	m.end(func(o *opening) bool { return o.connectionID == connectionID })
}

// Close ends every session, refuses new ones and returns when no process is left.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()

	m.end(func(*opening) bool { return true })
}

func (m *Manager) end(which func(*opening) bool) {
	var ending []*opening

	m.mu.Lock()

	for o := range m.open {
		if which(o) {
			o.stopped = true

			ending = append(ending, o)

			// Each server has its grace, so they leave side by side and not one after the other.
			if s := o.session; s != nil {
				go func() { _ = s.Close() }()
			}
		}
	}

	m.mu.Unlock()

	for _, o := range ending {
		<-o.done
	}
}

// start opens a session over the transport that dial makes. The session is known to the manager before
// the process starts, so Stop and Close miss none.
func (m *Manager) start(
	ctx context.Context, connectionID string, def coreconn.MCPServer, dial func() (transport, error),
) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, ended(ctx, "start")
	}

	o := &opening{connectionID: connectionID, done: make(chan struct{})}

	m.mu.Lock()

	if m.closed {
		m.mu.Unlock()

		return nil, fail(KindUnavailable, "closed")
	}

	m.open[o] = struct{}{}
	m.mu.Unlock()

	release := func() {
		m.mu.Lock()
		delete(m.open, o)
		m.mu.Unlock()

		close(o.done)
	}

	t, err := dial()
	if err != nil {
		release()

		return nil, err
	}

	s := newSession(t, def, m.lim, m.version, release)

	m.mu.Lock()
	o.session = s
	stopped := o.stopped
	m.mu.Unlock()

	if stopped {
		_ = s.Close()

		return nil, fail(KindUnavailable, "closed")
	}

	if err := s.handshake(ctx); err != nil {
		_ = s.Close()

		return nil, err
	}

	return s, nil
}

// OpenStdio starts the local server of a definition and runs the handshake. The definition is checked
// again here, so that no caller can start what core/connection would refuse: the command must be an
// absolute path of a regular file, the environment is built from the allowlist, and the working folder
// is a new empty one.
func (m *Manager) OpenStdio(ctx context.Context, def coreconn.MCPServer) (*Session, error) {
	return m.openStdio(ctx, "", def)
}

func (m *Manager) openStdio(ctx context.Context, connectionID string, def coreconn.MCPServer) (*Session, error) {
	return m.start(ctx, connectionID, def, func() (transport, error) {
		t, err := startStdio(def, m.lim)
		if err != nil {
			return nil, err
		}

		return t, nil
	})
}

// OpenHTTP opens a session to the server at the endpoint of a connection, through the gated client of
// that connection. The token of the definition is sent as a bearer token to that endpoint only.
func (m *Manager) OpenHTTP(
	ctx context.Context, cl connections.Doer, endpoint string, def coreconn.MCPServer,
) (*Session, error) {
	return m.openHTTP(ctx, "", cl, endpoint, def)
}

func (m *Manager) openHTTP(
	ctx context.Context, connectionID string, cl connections.Doer, endpoint string, def coreconn.MCPServer,
) (*Session, error) {
	if ferr := def.Check(); ferr != nil || def.Transport != coreconn.TransportHTTP {
		return nil, fail(KindStart, "definition")
	}

	return m.start(ctx, connectionID, def, func() (transport, error) {
		return &httpTransport{cl: cl, endpoint: endpoint, token: def.Token, lim: m.lim}, nil
	})
}

// Open opens the session a credential describes: the definition is read from the document of the
// connection, and the transport chosen by it. The client of the credential must give a request at least
// the time of a call (60 seconds), which is more than the default of connections.Manager.With.
func (m *Manager) Open(ctx context.Context, cred connections.Credential) (*Session, error) {
	def, ferr := coreconn.ParseMCPServer(cred.Secret)
	if ferr != nil {
		return nil, fail(KindStart, "bad_credential")
	}

	if def.Transport == coreconn.TransportStdio {
		return m.openStdio(ctx, cred.Connection.ID, def)
	}

	return m.openHTTP(ctx, cred.Connection.ID, cred.Client, cred.Connection.Endpoint, def)
}

// Inspect opens the session of a credential, runs the health check (initialize and tools/list) and closes
// the session and the process.
func (m *Manager) Inspect(ctx context.Context, cred connections.Credential) (Report, error) {
	s, err := m.Open(ctx, cred)
	if err != nil {
		return Report{}, err
	}

	defer func() { _ = s.Close() }()

	return s.Report(ctx)
}

// Test implements connections.Connector: the health check as the result of a connection test. The
// message holds the name of the server and its tools, which are the text of the server, so it is built
// with SafeMessage: delimited as untrusted text, cut, and dropped whole if it echoes the credential. The
// credential is the token and not the whole document: the document also holds the names of the allowed
// tools, which are in every message, and can hold the token in an escaped form that no echo would match.
func (m *Manager) Test(ctx context.Context, cred connections.Credential) (connections.TestResult, error) {
	rep, err := m.Inspect(ctx, cred)
	if err != nil {
		if gateError(err) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return connections.TestResult{}, err
		}

		if e, ok := errors.AsType[*Error](err); ok {
			return connections.TestResult{
				Status:  e.Status,
				Message: "the MCP server did not answer as expected: " + e.Kind + ".",
			}, nil
		}

		return connections.TestResult{}, err
	}

	var b strings.Builder

	b.WriteString(rep.Info.Name + " " + rep.Info.Version + ": " + strconv.Itoa(len(rep.Tools)) + " tools")

	for i := range rep.Tools {
		b.WriteString("\n- " + rep.Tools[i].Name)

		if d := rep.Tools[i].Description; d != "" {
			b.WriteString(": " + d)
		}
	}

	// Inspect has read the same document, so it parses.
	def, _ := coreconn.ParseMCPServer(cred.Secret)
	token := connections.Credential{Connection: cred.Connection, Secret: []byte(def.Token)}

	return connections.TestResult{OK: true, Message: connections.SafeMessage(token, []byte(b.String()))}, nil
}
