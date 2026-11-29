package connection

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

// checkMCPRecord ties the record to the transport: a stdio server has the placeholder endpoint and the
// host localhost, so that no destination of the network is ever listed for a process.
func checkMCPRecord(def MCPServer, endpoint string, hosts []string) *FieldError {
	if def.Transport != TransportStdio {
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
