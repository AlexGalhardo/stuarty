package connection

import "slices"

// Validate checks a connection of one of the kinds of this package as a whole: the record that
// service/connections has normalized, and its credential document. A nil result means both are good.
// The paths are those of the request of ConnectionCreate (endpoint, hosts[i], accepts[i], secret.x).
func Validate(kind, endpoint string, hosts, accepts []string, secret []byte) *FieldError {
	if ferr := CheckRecord(kind, endpoint, hosts, accepts); ferr != nil {
		return ferr
	}

	switch kind {
	case KindGoogleDrive:
		_, ferr := ParseDriveSecret(secret)

		return ferr
	case KindFigma:
		_, ferr := ParseFigmaSecret(secret)

		return ferr
	default:
		def, ferr := ParseMCPServer(secret)
		if ferr != nil {
			return ferr
		}

		return checkMCPRecord(def, endpoint, hosts)
	}
}

// WriteNeedsPerson says whether only a person in a browser session may write a connection of one of the
// kinds of this package (SDD-014 section 14.6). secret is the new document, nil when the connection is
// removed, and previous the one it replaces, nil when there is none. The connection needs a person when the
// write gives something only a person gives, which is the export to Drive, a host of rendered images, a tool
// that may be called or the sharing with agents, and whenever a local MCP server is added, changed or
// removed. A document that does not parse needs a person too.
func WriteNeedsPerson(kind string, hosts []string, secret, previous []byte) bool {
	switch kind {
	case KindGoogleDrive:
		if secret == nil {
			return false
		}

		s, ferr := ParseDriveSecret(secret)

		return ferr != nil || s.AllowExport
	case KindFigma:
		return secret != nil && slices.ContainsFunc(hosts, func(h string) bool { return h != HostFigmaAPI })
	default:
		next, ferr := ParseMCPServer(secret)
		if secret != nil && (ferr != nil || next.Transport == TransportStdio || len(next.AllowedTools) > 0 ||
			next.ShareWithAgents) {
			return true
		}

		prev, ferr := ParseMCPServer(previous)

		return previous != nil && (ferr != nil || prev.Transport == TransportStdio)
	}
}

// checkMCPRecord ties the record to the transport: a stdio server has the placeholder endpoint and the
// host localhost, so that no destination of the network is ever listed for a process, and an http server
// has the one host of its URL.
func checkMCPRecord(def MCPServer, endpoint string, hosts []string) *FieldError {
	if def.Transport != TransportStdio {
		if h := endpointHost(endpoint); h == "" || len(hosts) != 1 || hosts[0] != h {
			return bad("hosts", "an http server has the one host of its endpoint")
		}

		return nil
	}

	if endpoint != MCPPlaceholderEndpoint {
		return bad("endpoint", "a stdio server has the endpoint %s", MCPPlaceholderEndpoint)
	}

	if len(hosts) != 1 || hosts[0] != "localhost" {
		return bad("hosts", "a stdio server has the one host localhost")
	}

	return nil
}
