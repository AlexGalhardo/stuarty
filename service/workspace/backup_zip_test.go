package workspace

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupZipAndPendingRestoreRoundTrip(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	srcDir := Dir(t.TempDir())
	if err := srcDir.EnsureLayout(); err != nil {
		t.Fatal(err)
	}

	// Populate workspace files: db.sqlite, vault.json, store media, library asset, font.
	mustWrite := func(rel, content string) {
		t.Helper()
		p := srcDir.Path(filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("db.sqlite", "sqlite-snapshot-v1")
	mustWrite("vault.json", `{"sealed":"ciphertext"}`)
	mustWrite("store/ab/clip.mp4", "video-bytes-12345")
	mustWrite("fonts/Inter.ttf", "font-bytes")

	zipPath := filepath.Join(t.TempDir(), "stuarty-backup.zip")
	summary, err := BackupZip(ctx, BackupOptions{
		Dir:     srcDir,
		Out:     zipPath,
		Version: "0.67.0",
		Snapshot: func(_ context.Context, dbPath, dest string) error {
			raw, err := os.ReadFile(dbPath)
			if err != nil {
				return err
			}
			return os.WriteFile(dest, raw, 0o600)
		},
	})
	if err != nil {
		t.Fatalf("BackupZip failed: %v", err)
	}
	if summary.Files != 4 || summary.Bytes <= 0 {
		t.Fatalf("unexpected summary: %+v", summary)
	}

	// Simulate a fresh reinstall workspace with existing empty/new data.
	dstDir := Dir(t.TempDir())
	if err := dstDir.EnsureLayout(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dstDir.Path("db.sqlite"), []byte("fresh-empty-db"), 0o600); err != nil {
		t.Fatal(err)
	}

	manifest, err := StageRestoreZip(ctx, dstDir, zipPath)
	if err != nil {
		t.Fatalf("StageRestoreZip failed: %v", err)
	}
	if len(manifest.Files) != 4 {
		t.Fatalf("expected 4 manifest files, got %d", len(manifest.Files))
	}

	res, err := ApplyPendingRestore(ctx, dstDir)
	if err != nil {
		t.Fatalf("ApplyPendingRestore failed: %v", err)
	}
	if res == nil || res.ReplacedTo == "" {
		t.Fatalf("expected replaced workspace backup, got %+v", res)
	}

	gotDB, err := os.ReadFile(dstDir.Path("db.sqlite"))
	if err != nil || string(gotDB) != "sqlite-snapshot-v1" {
		t.Fatalf("db.sqlite mismatch: %q, err=%v", string(gotDB), err)
	}
	gotMedia, err := os.ReadFile(dstDir.Path("store", "ab", "clip.mp4"))
	if err != nil || string(gotMedia) != "video-bytes-12345" {
		t.Fatalf("store media mismatch: %q, err=%v", string(gotMedia), err)
	}

	// Second call is a no-op once applied.
	if again, err := ApplyPendingRestore(ctx, dstDir); err != nil || again != nil {
		t.Fatalf("expected no-op on second ApplyPendingRestore, got (%+v, %v)", again, err)
	}
}

func TestStageRestoreZipRejectsPathTraversal(t *testing.T) {
	t.Parallel()

	zipPath := filepath.Join(t.TempDir(), "evil.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../escape.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("pwned"))
	_ = zw.Close()
	_ = f.Close()

	dstDir := Dir(t.TempDir())
	if err := dstDir.EnsureLayout(); err != nil {
		t.Fatal(err)
	}

	_, err = StageRestoreZip(context.Background(), dstDir, zipPath)
	if !errors.Is(err, ErrBackupInvalid) {
		t.Fatalf("expected ErrBackupInvalid for path traversal, got %v", err)
	}

	logBytes, readErr := os.ReadFile(dstDir.Path("logs", "backup-errors.log"))
	if readErr != nil || len(logBytes) == 0 {
		t.Fatalf("expected backup-errors.log to record restore error, got err=%v, bytes=%d", readErr, len(logBytes))
	}
}
