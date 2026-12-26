package update_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/desktop/update"
)

func buildSignedFeed(
	t *testing.T,
	feedKey, artifactKey ed25519.PrivateKey,
	version, plat, assetName string,
	artifact []byte,
	omitArtifactSig bool,
	launcher bool,
	published, expires time.Time,
) ([]byte, string) {
	t.Helper()

	sum := sha256.Sum256(artifact)
	digest := hex.EncodeToString(sum[:])

	sigPlat := plat
	if launcher {
		sigPlat = "launcher:" + plat
	}

	artSig := ""
	if !omitArtifactSig {
		rawSig := ed25519.Sign(artifactKey, update.ArtifactMessage(version, sigPlat, digest))
		artSig = base64.StdEncoding.EncodeToString(rawSig)
	}

	ent := map[string]any{
		"url":       "https://stuarty.com/updates/" + assetName,
		"sha256":    digest,
		"size":      len(artifact),
		"signature": artSig,
	}

	body := map[string]any{
		"schema":       1,
		"version":      version,
		"published_at": published.UTC().Format(time.RFC3339),
		"expires":      expires.UTC().Format(time.RFC3339),
		"platforms":    map[string]any{},
	}

	if launcher {
		body["launchers"] = map[string]any{plat: ent}
	} else {
		body["platforms"] = map[string]any{plat: ent}
	}

	payloadBytes, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	feedSig := ed25519.Sign(feedKey, update.FeedMessage(payloadBytes))

	env, err := json.Marshal(map[string]string{
		"payload":   base64.StdEncoding.EncodeToString(payloadBytes),
		"signature": base64.StdEncoding.EncodeToString(feedSig),
	})
	if err != nil {
		t.Fatal(err)
	}

	return env, digest
}

// TestSecurity_T35_VerifyFeedArtifactRejectsValidSHA256WithWrongOrMissingSignature proves that
// matching SHA-256 alone is never enough: a wrong artifact signature, missing artifact signature,
// forged feed signature, wrong version, or expired feed is always rejected (SDD-007 T-35, Plan 013).
func TestSecurity_T35_VerifyFeedArtifactRejectsValidSHA256WithWrongOrMissingSignature(t *testing.T) {
	key := testKey(t)
	pub := key.Public().(ed25519.PublicKey)

	_, otherKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	artifact := []byte("stuarty-desktop-0-68-0 installer payload")
	asset := "stuarty-desktop-0-68-0.exe"
	pubAt := clock.Add(-time.Hour)
	expAt := clock.Add(30 * 24 * time.Hour)

	t.Run("valid feed and artifact signature passes", func(t *testing.T) {
		feed, digest := buildSignedFeed(
			t, key, key, "0.68.0", platform, asset, artifact, false, false, pubAt, expAt,
		)

		offer, err := update.VerifyFeedArtifact(update.VerifyRequest{
			Feed: feed, PublicKey: pub, Version: "0.68.0", Platform: platform,
			AssetName: asset, SHA256: digest, Size: int64(len(artifact)), Now: clock,
		})
		if err != nil {
			t.Fatalf("expected valid artifact to verify, got %v", err)
		}

		if offer.Version != "0.68.0" || offer.SHA256 != digest {
			t.Fatalf("unexpected offer: %+v", offer)
		}
	})

	t.Run("valid SHA-256 with wrong artifact Ed25519 signature is refused", func(t *testing.T) {
		feed, digest := buildSignedFeed(
			t, key, otherKey, "0.68.0", platform, asset, artifact, false, false, pubAt, expAt,
		)

		_, err := update.VerifyFeedArtifact(update.VerifyRequest{
			Feed: feed, PublicKey: pub, Version: "0.68.0", Platform: platform,
			AssetName: asset, SHA256: digest, Size: int64(len(artifact)), Now: clock,
		})
		if !errors.Is(err, update.ErrBadArtifactSignature) {
			t.Fatalf("err = %v, want %v", err, update.ErrBadArtifactSignature)
		}
	})

	t.Run("valid SHA-256 with missing artifact Ed25519 signature is refused", func(t *testing.T) {
		feed, digest := buildSignedFeed(
			t, key, key, "0.68.0", platform, asset, artifact, true, false, pubAt, expAt,
		)

		_, err := update.VerifyFeedArtifact(update.VerifyRequest{
			Feed: feed, PublicKey: pub, Version: "0.68.0", Platform: platform,
			AssetName: asset, SHA256: digest, Size: int64(len(artifact)), Now: clock,
		})
		if !errors.Is(err, update.ErrBadFeed) {
			t.Fatalf("err = %v, want %v", err, update.ErrBadFeed)
		}
	})

	t.Run("valid SHA-256 in feed signed by attacker key is refused", func(t *testing.T) {
		feed, digest := buildSignedFeed(
			t, otherKey, otherKey, "0.68.0", platform, asset, artifact, false, false, pubAt, expAt,
		)

		_, err := update.VerifyFeedArtifact(update.VerifyRequest{
			Feed: feed, PublicKey: pub, Version: "0.68.0", Platform: platform,
			AssetName: asset, SHA256: digest, Size: int64(len(artifact)), Now: clock,
		})
		if !errors.Is(err, update.ErrBadFeedSignature) {
			t.Fatalf("err = %v, want %v", err, update.ErrBadFeedSignature)
		}
	})

	t.Run("mismatched version is refused even with valid signatures", func(t *testing.T) {
		feed, digest := buildSignedFeed(
			t, key, key, "0.69.0", platform, asset, artifact, false, false, pubAt, expAt,
		)

		_, err := update.VerifyFeedArtifact(update.VerifyRequest{
			Feed: feed, PublicKey: pub, Version: "0.68.0", Platform: platform,
			AssetName: asset, SHA256: digest, Size: int64(len(artifact)), Now: clock,
		})
		if !errors.Is(err, update.ErrBadFeed) {
			t.Fatalf("err = %v, want %v", err, update.ErrBadFeed)
		}
	})

	t.Run("expired feed is refused even with valid signatures", func(t *testing.T) {
		feed, digest := buildSignedFeed(
			t, key, key, "0.68.0", platform, asset, artifact, false, false,
			clock.Add(-48*time.Hour), clock.Add(-time.Hour),
		)

		_, err := update.VerifyFeedArtifact(update.VerifyRequest{
			Feed: feed, PublicKey: pub, Version: "0.68.0", Platform: platform,
			AssetName: asset, SHA256: digest, Size: int64(len(artifact)), Now: clock,
		})
		if !errors.Is(err, update.ErrStaleFeed) {
			t.Fatalf("err = %v, want %v", err, update.ErrStaleFeed)
		}
	})

	t.Run("launcher artifact matches by asset name with domain-separated signature", func(t *testing.T) {
		appImage := "stuarty-desktop-0-68-0.AppImage"
		feed, digest := buildSignedFeed(
			t, key, key, "0.68.0", "linux-amd64", appImage, artifact, false, true, pubAt, expAt,
		)

		if _, err := update.VerifyFeedArtifact(update.VerifyRequest{
			Feed: feed, PublicKey: pub, Version: "0.68.0", Platform: "linux-amd64",
			AssetName: appImage, SHA256: digest, Size: int64(len(artifact)), Now: clock,
		}); err != nil {
			t.Fatalf("expected launcher artifact to verify, got %v", err)
		}
	})

	t.Run("unconfigured build key is refused", func(t *testing.T) {
		feed, digest := buildSignedFeed(
			t, key, key, "0.68.0", platform, asset, artifact, false, false, pubAt, expAt,
		)

		orig := update.PublicKeyHex
		update.PublicKeyHex = ""
		t.Cleanup(func() { update.PublicKeyHex = orig })

		_, err := update.VerifyFeedArtifact(update.VerifyRequest{
			Feed: feed, Version: "0.68.0", Platform: platform,
			AssetName: asset, SHA256: digest, Size: int64(len(artifact)), Now: clock,
		})
		if !errors.Is(err, update.ErrNotConfigured) {
			t.Fatalf("err = %v, want %v", err, update.ErrNotConfigured)
		}
	})
}
