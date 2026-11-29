package providers

import (
	"bytes"
	"net/netip"
	"strings"

	"github.com/AlexGalhardo/stuarty/internal/outbound"
	"github.com/AlexGalhardo/stuarty/service/connections"
)

// MediaHostError is a generated file at a host the connection does not list (SDD-016 section 2.5 rule 4). It is
// outbound.ErrDestination with the host, so the person knows which one to check and add.
type MediaHostError struct {
	// Host is the host, or empty when the one the answer names cannot be shown safely.
	Host string
}

func (e *MediaHostError) Error() string {
	if e.Host == "" {
		return outbound.ErrDestination.Error()
	}

	return outbound.ErrDestination.Error() + ": " + e.Host
}

func (e *MediaHostError) Unwrap() error { return outbound.ErrDestination }

// NewMediaHostError keeps the host only when it is a plain DNS name a person could add and it does not repeat the
// key of the connection: the address is text the provider wrote.
func NewMediaHostError(c connections.Credential, host string) *MediaHostError {
	lower := outbound.NormalizeHost(host)
	_, notIP := netip.ParseAddr(lower)

	if notIP == nil || !strings.Contains(lower, ".") || !plainDNS(lower) {
		return &MediaHostError{}
	}

	// A host name is compared in lower case, so the key is looked for in lower case too.
	lowered := connections.Credential{Secret: bytes.ToLower(c.Secret)}
	if c.Echoes(host) || lowered.Echoes(lower) {
		return &MediaHostError{}
	}

	return &MediaHostError{Host: lower}
}

func plainDNS(host string) bool {
	if len(host) > 253 {
		return false
	}

	for label := range strings.SplitSeq(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' ||
			strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
			return false
		}
	}

	return true
}
