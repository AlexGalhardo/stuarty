package update

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"runtime"
	"strings"
	"time"
)

// BuildPublicKey decodes the Ed25519 public key embedded in the binary at build time.
// When unset or malformed (local development builds), it returns ErrNotConfigured.
func BuildPublicKey() (ed25519.PublicKey, error) {
	key, err := hex.DecodeString(PublicKeyHex)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, ErrNotConfigured
	}

	return ed25519.PublicKey(key), nil
}

// VerifyRequest holds the offline inputs for verifying a signed feed.json document
// and an artifact's SHA-256 digest and Ed25519 signature.
type VerifyRequest struct {
	// Feed is the raw bytes of feed.json (capped at maxFeedBytes).
	Feed []byte
	// PublicKey overrides the build-embedded PublicKeyHex when non-nil (for tests).
	PublicKey ed25519.PublicKey
	// Version is the expected MAJOR.MINOR.PATCH release version.
	Version string
	// Platform is <GOOS>-<GOARCH>; empty defaults to runtime.GOOS + "-" + runtime.GOARCH.
	Platform string
	// AssetName optionally selects the exact entry (platforms vs launchers) matching this filename.
	AssetName string
	// SHA256 is the 64-character hex digest of the downloaded artifact.
	SHA256 string
	// Size, when positive, must equal the byte size declared in the signed feed.
	Size int64
	// Now is the clock used to check feed freshness; zero defaults to time.Now().
	Now time.Time
}

// VerifyFeedArtifact verifies a signed feed.json offline against the embedded Ed25519 key
// (or req.PublicKey when supplied by tests), checks feed freshness and version match, confirms
// the artifact SHA-256 and size, and verifies the Ed25519 artifact signature bound to the
// version and platform (SDD-007 T-35, SDD-009 section 10.5).
func VerifyFeedArtifact(req VerifyRequest) (*Offer, error) {
	key := req.PublicKey
	if len(key) == 0 {
		var err error

		key, err = BuildPublicKey()
		if err != nil {
			return nil, err
		}
	} else if len(key) != ed25519.PublicKeySize {
		return nil, ErrNotConfigured
	}

	if len(req.Feed) == 0 || len(req.Feed) > maxFeedBytes {
		return nil, fmt.Errorf("%w: feed size %d", ErrBadFeed, len(req.Feed))
	}

	if _, err := parseVersion(req.Version); err != nil {
		return nil, fmt.Errorf("%w: expected version %q", ErrBadFeed, req.Version)
	}

	wantDigest := strings.ToLower(strings.TrimSpace(req.SHA256))
	if d, err := hex.DecodeString(wantDigest); err != nil || len(d) != 32 {
		return nil, fmt.Errorf("%w: expected sha256", ErrDigestMismatch)
	}

	platform := req.Platform
	if platform == "" {
		platform = runtime.GOOS + "-" + runtime.GOARCH
	}

	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}

	var env envelope
	if err := json.Unmarshal(req.Feed, &env); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadFeed, err)
	}

	body, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil {
		return nil, fmt.Errorf("%w: payload is not base64", ErrBadFeed)
	}

	sig, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(key, FeedMessage(body), sig) {
		return nil, ErrBadFeedSignature
	}

	var p payload
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadFeed, err)
	}

	if p.Schema != feedSchema {
		return nil, fmt.Errorf("%w: schema %d", ErrBadFeed, p.Schema)
	}

	if _, err := parseVersion(p.Version); err != nil {
		return nil, fmt.Errorf("%w: version %q", ErrBadFeed, p.Version)
	}

	if p.Version != req.Version {
		return nil, fmt.Errorf("%w: feed is for %s, expected %s", ErrBadFeed, p.Version, req.Version)
	}

	if err := checkFreshness(p.PublishedAt, p.Expires, now); err != nil {
		return nil, err
	}

	e, signed, ok := pickEntryForAsset(&p, platform, req.AssetName)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNoPlatform, platform)
	}

	offer, err := offerOf(p.Version, platform, e)
	if err != nil {
		return nil, err
	}

	offer.signedPlatform = signed
	offer.Notes = cutNotes(p.Notes)

	if req.Size > 0 && offer.Size != req.Size {
		return nil, fmt.Errorf("%w: got %d bytes, feed declares %d", ErrIncompleteDownload, req.Size, offer.Size)
	}

	if offer.SHA256 != wantDigest {
		return nil, ErrDigestMismatch
	}

	if err := verifyArtifact(key, offer); err != nil {
		return nil, err
	}

	return offer, nil
}

// pickEntryForAsset selects the feed entry matching platform and (when given) assetName,
// returning the platform label used in the artifact signature so installer and launcher
// signatures remain domain-separated.
func pickEntryForAsset(p *payload, platform, assetName string) (entry, string, bool) {
	if assetName == "" {
		return pickEntry(p, platform)
	}

	if e, ok := p.Platforms[platform]; ok && path.Base(offerPath(e.URL)) == assetName {
		return e, platform, true
	}

	if e, ok := p.Launchers[platform]; ok && path.Base(offerPath(e.URL)) == assetName {
		return e, launcherLabel + platform, true
	}

	return entry{}, "", false
}
