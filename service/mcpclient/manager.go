package mcpclient

import (
	"context"
	"errors"
	"strconv"
	"strings"

	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
	"github.com/AlexGalhardo/stuarty/service/connections"
)

// Manager opens sessions to external MCP servers. It holds no connection and no process between calls:
// a session belongs to the caller, who closes it.
type Manager struct {
	lim     Limits
	version string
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

	return &Manager{lim: lim, version: v}
}

var _ connections.Connector = (*Manager)(nil)

// OpenStdio starts the local server of a definition and runs the handshake. The definition is checked
// again here, so that no caller can start what core/connection would refuse: the command must be an
// absolute path of a regular file, the environment is built from the allowlist, and the working folder
// is a new empty one.
func (m *Manager) OpenStdio(ctx context.Context, def coreconn.MCPServer) (*Session, error) {
	t, err := startStdio(def, m.lim)
	if err != nil {
		return nil, err
	}

	return newSession(ctx, t, def, m.lim, m.version)
}

// OpenHTTP opens a session to the server at the endpoint of a connection, through the gated client of
// that connection. The token of the definition is sent as a bearer token to that endpoint only.
func (m *Manager) OpenHTTP(
	ctx context.Context, cl connections.Doer, endpoint string, def coreconn.MCPServer,
) (*Session, error) {
	if ferr := def.Check(); ferr != nil || def.Transport != coreconn.TransportHTTP {
		return nil, fail(KindStart, "definition")
	}

	t := &httpTransport{cl: cl, endpoint: endpoint, token: def.Token, lim: m.lim}

	return newSession(ctx, t, def, m.lim, m.version)
}

// Open opens the session a credential describes: the definition is read from the document of the
// connection, and the transport chosen by it.
func (m *Manager) Open(ctx context.Context, cred connections.Credential) (*Session, error) {
	def, ferr := coreconn.ParseMCPServer(cred.Secret)
	if ferr != nil {
		return nil, fail(KindStart, "bad_credential")
	}

	if def.Transport == coreconn.TransportStdio {
		return m.OpenStdio(ctx, def)
	}

	return m.OpenHTTP(ctx, cred.Client, cred.Connection.Endpoint, def)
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
// with SafeMessage: delimited as untrusted text, cut, and dropped whole if it echoes the credential.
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

	return connections.TestResult{OK: true, Message: connections.SafeMessage(cred, []byte(b.String()))}, nil
}
