package main

import (
	"crypto/ed25519"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/AlexGalhardo/stuarty/desktop/update"
)

const maxVerifyFeedFileBytes = 1 << 20

// runUpdateVerify is the offline Ed25519 verifier invoked by the GPUI desktop updater
// (SDD-007 T-35, SDD-009 section 10.5, Plan 013 Option 1). It opens no network connection
// and trusts only the build-embedded Ed25519 public key in desktop/update.PublicKeyHex.
func runUpdateVerify(args []string, stdout, stderr io.Writer) int {
	return runUpdateVerifyWith(args, nil, time.Now, stdout, stderr)
}

func runUpdateVerifyWith(
	args []string,
	pubKey ed25519.PublicKey,
	now func() time.Time,
	stdout, stderr io.Writer,
) int {
	fs := flag.NewFlagSet("update:verify", flag.ContinueOnError)
	fs.SetOutput(stderr)

	feedPath := fs.String("feed", "", "path to signed feed.json")
	version := fs.String("version", "", "expected MAJOR.MINOR.PATCH version")
	platform := fs.String("platform", "", "GOOS-GOARCH platform (defaults to current)")
	asset := fs.String("asset", "", "optional release asset filename")
	sha256Hex := fs.String("sha256", "", "64-character hex SHA-256 of the downloaded artifact")
	size := fs.Int64("size", 0, "optional expected byte size of the artifact")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	if fs.NArg() != 0 || *feedPath == "" || *version == "" || *sha256Hex == "" {
		_, _ = fmt.Fprintln(
			stderr,
			"usage: stuarty update:verify --feed <path> --version <X.Y.Z> --sha256 <hex> [--platform <os-arch>] [--asset <name>] [--size <bytes>]",
		)

		return 2
	}

	raw, err := readBoundedFeed(*feedPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "stuarty update:verify: %v\n", err)

		return 1
	}

	offer, err := update.VerifyFeedArtifact(update.VerifyRequest{
		Feed:      raw,
		PublicKey: pubKey,
		Version:   *version,
		Platform:  *platform,
		AssetName: *asset,
		SHA256:    *sha256Hex,
		Size:      *size,
		Now:       now(),
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "stuarty update:verify: %v\n", err)

		return 1
	}

	out := struct {
		OK       bool   `json:"ok"`
		Version  string `json:"version"`
		Platform string `json:"platform"`
		SHA256   string `json:"sha256"`
	}{
		OK:       true,
		Version:  offer.Version,
		Platform: offer.Platform,
		SHA256:   offer.SHA256,
	}

	if err := json.NewEncoder(stdout).Encode(out); err != nil {
		_, _ = fmt.Fprintf(stderr, "stuarty update:verify: %v\n", err)

		return 1
	}

	return 0
}

func readBoundedFeed(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	defer func() { _ = f.Close() }()

	raw, err := io.ReadAll(io.LimitReader(f, maxVerifyFeedFileBytes+1))
	if err != nil {
		return nil, err
	}

	if len(raw) > maxVerifyFeedFileBytes {
		return nil, fmt.Errorf("%w: larger than %d bytes", update.ErrBadFeed, maxVerifyFeedFileBytes)
	}

	return raw, nil
}
