package service

import (
	"context"

	"github.com/AlexGalhardo/stuarty/core/command"
	coreconn "github.com/AlexGalhardo/stuarty/core/connection"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connectors/figma"
	"github.com/AlexGalhardo/stuarty/service/connectors/gdrive"
	"github.com/AlexGalhardo/stuarty/service/mcpclient"
)

// Internal code of the Drive, Figma and external MCP connections (SDD-014 section 14, epic 110). It is
// not on a surface yet: no method of the Service interface, no route, command or tool uses it. The surfaces
// task of the epic connects it: the three kinds (registerExternalKinds), the check ConnectionCreate must
// apply to them (validateExternalConnection) and the guard that ConnectionCreate, ConnectionRemove,
// McpExtSet, McpExtRemove and every change of a credential document must all apply
// (externalConnectionWriter).

// registerExternalKinds adds the connectors of the three kinds to the manager, so that a connection of
// the kind can be created, listed and tested like any other. Nothing calls it yet: until the surfaces
// task, Manager.Kinds does not list them. The client of the MCP servers is returned because the service
// must stop the servers of a connection that is removed (Stop), and all of them at shutdown (Close).
func registerExternalKinds(m *connections.Manager, version string) *mcpclient.Manager {
	servers := mcpclient.New(mcpclient.Options{Version: version})

	m.Register(coreconn.KindGoogleDrive, gdrive.New(gdrive.Default()))
	m.Register(coreconn.KindFigma, figma.New(figma.Default()))
	m.Register(coreconn.KindMCPServer, servers)

	return servers
}

// validateExternalConnection is the check ConnectionCreate applies to a connection of one of the three
// kinds, after connections.Normalize: the record against the rules of the kind and the credential
// document against its format (core/connection). Any other kind passes.
func validateExternalConnection(spec connections.Spec, secret []byte) error {
	if !coreconn.Is(spec.Kind) {
		return nil
	}

	if ferr := coreconn.Validate(spec.Kind, spec.Endpoint, spec.Hosts, spec.Accepts, secret); ferr != nil {
		return newError(command.CodeValidation, "%s.", ferr.Message).withPath(ferr.Path)
	}

	return nil
}

// externalConnectionWriter authorizes a write of a connection of one of the three kinds. secret is the new
// credential document, nil when the connection is removed, and previous is the one it replaces, nil when
// there is none. The scope is admin and no project-limited key may. What only a person gives (core/connection
// WriteNeedsPerson: above all a local MCP server, which is a command that will run on the machine) is for a
// person in a browser session: every other caller, the local token, a key and an agent surface included,
// gets E_PRIVILEGED_SESSION (SDD-014 section 14.6, T-220).
func (s *svc) externalConnectionWriter(
	ctx context.Context, kind string, hosts []string, secret, previous []byte,
) (Caller, error) {
	c, err := s.authorizeScope(ctx, ScopeAdmin, "")
	if err != nil {
		return Caller{}, err
	}

	if c.ProjectID != "" {
		return Caller{}, newError(CodeForbidden, "the key is limited to one project and cannot use connections.").
			withHint("use a key without a project limit")
	}

	if !c.Browser && coreconn.WriteNeedsPerson(kind, hosts, secret, previous) {
		return Caller{}, newError(CodePrivilegedSession, "only a person in the app can make this change.").
			withHint("use the Connections page of the Stuarty app: a person adds, changes or removes a local MCP " +
				"server, and allows the tools, the sharing with agents, the image hosts and the exports")
	}

	return c, nil
}
