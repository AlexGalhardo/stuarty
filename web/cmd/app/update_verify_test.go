package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/desktop/update"
)

func writeTestSignedFeed(
	t *testing.T,
	feedKey, artifactKey ed25519.PrivateKey,
	version, platform, asset string,
	body []byte,
	omitArtifactSig bool,
	now time.Time,
) (string, string) {
	t.Helper()

	sum := sha256.Sum256(body)
	digest := hex.EncodeToString(sum[:])

	artSig := ""
	if !omitArtifactSig {
		artSig = base64.StdEncoding.EncodeToString(
			ed25519.Sign(artifactKey, update.ArtifactMessage(version, platform, digest)),
		)
	}

	payloadBytes, err := json.Marshal(map[string]any{
		"schema":       1,
		"version":      version,
		"published_at": now.Add(-time.Hour).UTC().Format(time.RFC3339),
		"expires":      now.Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339),
		"platforms": map[string]any{
			platform: map[string]any{
				"url":       "https://stuarty.com/updates/" + asset,
				"sha256":    digest,
				"size":      len(body),
				"signature": artSig,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	envBytes, err := json.Marshal(map[string]string{
		"payload":   base64.StdEncoding.EncodeToString(payloadBytes),
		"signature": base64.StdEncoding.EncodeToString(ed25519.Sign(feedKey, update.FeedMessage(payloadBytes))),
	})
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "feed.json")
	if err := os.WriteFile(path, envBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	return path, digest
}

// TestSecurity_T35_VerifyCLIRefusesValidSHA256WithWrongOrMissingSignature verifies the
// `stuarty update:verify` command used by the desktop updater (Plan 013 Option 1, SDD-007 T-35).
func TestSecurity_T35_VerifyCLIRefusesValidSHA256WithWrongOrMissingSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	_, attacker, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	payload := []byte("installer bytes")
	asset := "stuarty-desktop-0-68-0.exe"

	t.Run("accepts matching SHA-256 with valid Ed25519 signature", func(t *testing.T) {
		feedPath, digest := writeTestSignedFeed(
			t, priv, priv, "0.68.0", "windows-amd64", asset, payload, false, now,
		)

		var out, errOut bytes.Buffer

		code := runUpdateVerifyWith(
			[]string{
				"--feed", feedPath,
				"--version", "0.68.0",
				"--platform", "windows-amd64",
				"--asset", asset,
				"--sha256", digest,
				"--size", "15",
			},
			pub, clock, &out, &errOut,
		)
		if code != 0 {
			t.Fatalf("exit %d, stderr=%q", code, errOut.String())
		}

		if !strings.Contains(out.String(), `"ok":true`) {
			t.Fatalf("unexpected stdout: %q", out.String())
		}
	})

	t.Run("refuses matching SHA-256 with wrong Ed25519 signature", func(t *testing.T) {
		feedPath, digest := writeTestSignedFeed(
			t, priv, attacker, "0.68.0", "windows-amd64", asset, payload, false, now,
		)

		var out, errOut bytes.Buffer

		code := runUpdateVerifyWith(
			[]string{
				"--feed", feedPath,
				"--version", "0.68.0",
				"--platform", "windows-amd64",
				"--asset", asset,
				"--sha256", digest,
				"--size", "15",
			},
			pub, clock, &out, &errOut,
		)
		if code != 1 {
			t.Fatalf("exit %d, want 1 (stdout=%q, stderr=%q)", code, out.String(), errOut.String())
		}

		if !strings.Contains(errOut.String(), "signature") {
			t.Fatalf("stderr = %q, want signature error", errOut.String())
		}
	})

	t.Run("refuses matching SHA-256 with missing Ed25519 signature", func(t *testing.T) {
		feedPath, digest := writeTestSignedFeed(
			t, priv, priv, "0.68.0", "windows-amd64", asset, payload, true, now,
		)

		var out, errOut bytes.Buffer

		code := runUpdateVerifyWith(
			[]string{
				"--feed", feedPath,
				"--version", "0.68.0",
				"--platform", "windows-amd64",
				"--asset", asset,
				"--sha256", digest,
				"--size", "15",
			},
			pub, clock, &out, &errOut,
		)
		if code != 1 {
			t.Fatalf("exit %d, want 1 (stdout=%q, stderr=%q)", code, out.String(), errOut.String())
		}
	})

	t.Run("refuses feed signed by wrong key even with matching SHA-256", func(t *testing.T) {
		feedPath, digest := writeTestSignedFeed(
			t, attacker, attacker, "0.68.0", "windows-amd64", asset, payload, false, now,
		)

		var out, errOut bytes.Buffer

		code := runUpdateVerifyWith(
			[]string{
				"--feed", feedPath,
				"--version", "0.68.0",
				"--platform", "windows-amd64",
				"--asset", asset,
				"--sha256", digest,
				"--size", "15",
			},
			pub, clock, &out, &errOut,
		)
		if code != 1 {
			t.Fatalf("exit %d, want 1 (stdout=%q, stderr=%q)", code, out.String(), errOut.String())
		}
	})

	t.Run("refuses version mismatch even with valid signatures", func(t *testing.T) {
		feedPath, digest := writeTestSignedFeed(
			t, priv, priv, "0.69.0", "darwin-arm64", asset, payload, false, now,
		)

		var out, errOut bytes.Buffer

		code := runUpdateVerifyWith(
			[]string{
				"--feed", feedPath,
				"--version", "0.68.0",
				"--platform", "darwin-arm64",
				"--asset", asset,
				"--sha256", digest,
				"--size", "15",
			},
			pub, clock, &out, &errOut,
		)
		if code != 1 {
			t.Fatalf("exit %d, want 1 (stdout=%q, stderr=%q)", code, out.String(), errOut.String())
		}
	})

	t.Run("missing flags returns exit 2", func(t *testing.T) {
		var out, errOut bytes.Buffer

		if code := runUpdateVerifyWith(nil, pub, clock, &out, &errOut); code != 2 {
			t.Fatalf("exit %d, want 2", code)
		}
	})
}
