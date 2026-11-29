// Package connection holds the pure rules of the connections to Google Drive, Figma and external MCP
// servers (SDD-014 section 14, epic 110): the three kinds, the checks of a record and of its credential
// document, the presets, the query and the identifiers that reach the network, and the decision of
// which tool of an external server may be called. It does no I/O: the service reads the vault and the
// connectors make the requests; every rule about what they may send or run is here.
package connection

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// The connection kinds of this epic (SDD-014 section 14.1, SDD-000 section 23).
const (
	KindGoogleDrive = "google_drive"
	KindFigma       = "figma"
	KindMCPServer   = "mcp_server"
)

// The data a connection may receive (SDD-014 section 2); the same names as service/connections.
const (
	acceptText     = "text"
	acceptImage    = "image"
	acceptVideo    = "video"
	acceptAudio    = "audio"
	acceptMetadata = "metadata"
	acceptDocument = "document"
)

// MaxMCPServers is how many connections of the kind mcp_server a workspace may hold.
const MaxMCPServers = 16

// Hosts Google and Figma document for their APIs (SDD-014 sections 14.2 and 14.3).
const (
	HostGoogleAPI   = "www.googleapis.com"
	HostGoogleToken = "oauth2.googleapis.com" //nolint:gosec // G101: a public host name, no credential
	HostFigmaAPI    = "api.figma.com"
)

// MCPPlaceholderEndpoint is the endpoint of the record of a stdio MCP server: it has no network
// destination, and the client of a stdio server is never given the gated client.
const MCPPlaceholderEndpoint = "http://localhost/"

// FieldError is a validation failure; Path names the member of the request, with the same
// vocabulary as service/connections (endpoint, hosts[1], accepts[0], secret.command).
type FieldError struct {
	Path    string
	Message string
}

func (e *FieldError) Error() string { return e.Path + ": " + e.Message }

func bad(path, format string, args ...any) *FieldError {
	return &FieldError{Path: path, Message: fmt.Sprintf(format, args...)}
}

// Kinds lists the kinds of this package.
func Kinds() []string { return []string{KindGoogleDrive, KindFigma, KindMCPServer} }

// Is says whether kind is one of this package.
func Is(kind string) bool { return slices.Contains(Kinds(), kind) }

// DefaultEndpoint is the endpoint a connection of the kind starts with; empty when the person
// chooses it (an MCP server).
func DefaultEndpoint(kind string) string {
	switch kind {
	case KindGoogleDrive:
		return "https://" + HostGoogleAPI
	case KindFigma:
		return "https://" + HostFigmaAPI
	default:
		return ""
	}
}

// DefaultHosts are the hosts a connection of the kind starts with. A Figma connection has no host for
// the rendered images: the documentation names none (SDD-014 section 14.3).
func DefaultHosts(kind string) []string {
	switch kind {
	case KindGoogleDrive:
		return []string{HostGoogleAPI, HostGoogleToken}
	case KindFigma:
		return []string{HostFigmaAPI}
	default:
		return nil
	}
}

// DefaultAccepts is what a connection of the kind may receive.
func DefaultAccepts(kind string) []string {
	switch kind {
	case KindGoogleDrive:
		return []string{acceptImage, acceptVideo, acceptAudio}
	case KindFigma:
		return []string{acceptImage, acceptDocument}
	case KindMCPServer:
		return []string{acceptText, acceptImage, acceptMetadata, acceptDocument}
	default:
		return nil
	}
}

// CheckRecord checks what is particular to the kind in a record that service/connections has already
// normalized: the endpoint, the hosts (lower case, no port) and the accepts.
func CheckRecord(kind, endpoint string, hosts, accepts []string) *FieldError {
	if !Is(kind) {
		return bad("kind", "must be one of %s", strings.Join(Kinds(), ", "))
	}

	for i, a := range accepts {
		if !slices.Contains(DefaultAccepts(kind), a) {
			return bad(
				fmt.Sprintf("accepts[%d]", i), "a %s connection accepts only %s", kind,
				strings.Join(DefaultAccepts(kind), ", "),
			)
		}
	}

	switch kind {
	case KindGoogleDrive:
		return checkDriveHosts(endpoint, hosts)
	case KindFigma:
		return checkFigmaHosts(endpoint, hosts)
	default:
		return nil
	}
}

func checkDriveHosts(endpoint string, hosts []string) *FieldError {
	allowed := DefaultHosts(KindGoogleDrive)

	for i, h := range hosts {
		if !slices.Contains(allowed, h) && !Loopback(h) {
			return bad(
				fmt.Sprintf("hosts[%d]", i),
				"a Google Drive connection reaches only %s", strings.Join(allowed, " and "),
			)
		}
	}

	if h := endpointHost(endpoint); !slices.Contains(allowed, h) && !Loopback(h) {
		return bad("endpoint", "a Google Drive connection starts at https://%s", HostGoogleAPI)
	}

	return nil
}

func checkFigmaHosts(endpoint string, hosts []string) *FieldError {
	if h := endpointHost(endpoint); h != HostFigmaAPI && !Loopback(h) {
		return bad("endpoint", "a Figma connection starts at https://%s", HostFigmaAPI)
	}

	for i, h := range hosts {
		if h == HostFigmaAPI || Loopback(h) {
			continue
		}

		// The host of the rendered images is added by the person, who checked it: a DNS name, never an
		// address, and never the machine itself.
		if !ValidFigmaImageHost(h) {
			return bad(fmt.Sprintf("hosts[%d]", i), "an image host of Figma is a DNS name such as images.example.com")
		}
	}

	return nil
}

// ValidFigmaImageHost says whether h may be the render host a person adds to a Figma connection: a
// lower-case DNS name with at least two labels, never an address, a wildcard, a port or a path.
func ValidFigmaImageHost(h string) bool {
	if _, err := netip.ParseAddr(h); err == nil {
		return false
	}

	return len(h) <= 253 && strings.Contains(h, ".") && !strings.ContainsFunc(h, notHostChar)
}

// notHostChar is true for a character a lower-case DNS name never has (a wildcard, a port, a path).
func notHostChar(r rune) bool {
	return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '.'
}

// Loopback says whether host is the machine itself, the one place a plain http address is allowed
// (SDD-014 section 2) and the place of the fake servers of the tests.
func Loopback(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "localhost" {
		return true
	}

	ip, err := netip.ParseAddr(strings.Trim(host, "[]"))

	return err == nil && ip.Unmap().IsLoopback()
}

// endpointHost is the lower-case host of an endpoint that service/connections already validated.
func endpointHost(endpoint string) string {
	rest := endpoint
	if _, after, ok := strings.Cut(rest, "://"); ok {
		rest = after
	}

	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		rest = rest[:end]
	}

	if strings.HasPrefix(rest, "[") {
		if end := strings.Index(rest, "]"); end > 0 {
			return strings.ToLower(rest[1:end])
		}
	}

	host, _, _ := strings.Cut(rest, ":")

	return strings.ToLower(host)
}
