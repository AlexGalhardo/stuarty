package workspace

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

	res, err := ApplyPendingRestore(ctx, dstDir, vaultOpens)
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
	if again, err := ApplyPendingRestore(ctx, dstDir, vaultOpens); err != nil || again != nil {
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

func writeArchive(t *testing.T, fill func(zw *zip.Writer)) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "b.zip")

	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}

	zw := zip.NewWriter(f)
	fill(zw)

	if err := errors.Join(zw.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}

	return path
}

func addEntry(t *testing.T, zw *zip.Writer, hdr *zip.FileHeader, content string) {
	t.Helper()

	w, err := zw.CreateHeader(hdr)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(w, content); err != nil {
		t.Fatal(err)
	}
}

// addLiar adds an entry whose directory record declares size bytes for a few compressed ones.
func addLiar(t *testing.T, zw *zip.Writer, name string, size uint64) {
	t.Helper()

	w, err := zw.CreateRaw(&zip.FileHeader{
		Name: name, Method: zip.Deflate, CRC32: crc32.ChecksumIEEE(nil), CompressedSize64: 4, UncompressedSize64: size,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := w.Write([]byte{1, 2, 3, 4}); err != nil {
		t.Fatal(err)
	}
}

func TestSecurity_StageRestoreZipRefusesAHostileArchive(t *testing.T) {
	t.Parallel()

	mode := func(name string, m os.FileMode) *zip.FileHeader {
		h := &zip.FileHeader{Name: name}
		h.SetMode(m)

		return h
	}

	for name, fill := range map[string]func(zw *zip.Writer){
		"a symbolic link":       func(zw *zip.Writer) { addEntry(t, zw, mode("fonts/f", os.ModeSymlink|0o777), "/etc/passwd") },
		"a pipe":                func(zw *zip.Writer) { addEntry(t, zw, mode("fonts/f", os.ModeNamedPipe|0o600), "") },
		"a path out of it":      func(zw *zip.Writer) { addEntry(t, zw, &zip.FileHeader{Name: "store/../../x"}, "x") },
		"an absolute path":      func(zw *zip.Writer) { addEntry(t, zw, &zip.FileHeader{Name: "/etc/x"}, "x") },
		"a drive path":          func(zw *zip.Writer) { addEntry(t, zw, &zip.FileHeader{Name: "C:/x"}, "x") },
		"a file no backup has":  func(zw *zip.Writer) { addEntry(t, zw, &zip.FileHeader{Name: "token"}, "x") },
		"an impossible ratio":   func(zw *zip.Writer) { addLiar(t, zw, "store/aa/bomb", 1<<30) },
		"more than the ceiling": func(zw *zip.Writer) { addLiar(t, zw, "store/aa/bomb", 1<<62) },
		"a manifest too large":  func(zw *zip.Writer) { addLiar(t, zw, ManifestFile, maxManifestBytes+1) },
		"the same file twice": func(zw *zip.Writer) {
			addEntry(t, zw, &zip.FileHeader{Name: "fonts/f"}, "a")
			addEntry(t, zw, &zip.FileHeader{Name: "fonts/f"}, "b")
		},
	} {
		d := inUse(t)
		before := contents(t, string(d))

		if _, err := StageRestoreZip(
			context.Background(),
			d,
			writeArchive(t, fill),
		); !errors.Is(
			err,
			ErrBackupInvalid,
		) {
			t.Errorf("%s: err = %v", name, err)
		}

		if left, _ := os.ReadDir(d.Path("tmp")); len(left) != 0 || exists(string(d), pendingRestoreDir) {
			t.Errorf("%s: the refusal left files: %v", name, left)
		}

		after := contents(t, string(d))
		delete(after, backupErrorLogRel)

		if len(after) != len(before) {
			t.Errorf("%s: the workspace changed: %v", name, after)
		}
	}
}

// Entries that share the same compressed bytes: each ratio is possible and the sum is not.
func TestSecurity_ArchiveWhoseEntriesOverlapIsRefused(t *testing.T) {
	t.Parallel()

	var files []*zip.File
	for i := range 50 {
		files = append(files, &zip.File{
			Name: "store/aa/" + strings.Repeat("x", i+1), CompressedSize64: 100 << 10, UncompressedSize64: 100 << 20,
		})
	}

	if err := checkArchive(files, 200<<10); !errors.Is(err, ErrBackupInvalid) {
		t.Errorf("overlapping entries: err = %v", err)
	}

	if err := checkArchive(files, 50*100<<10); err != nil {
		t.Errorf("the same entries side by side: %v", err)
	}
}

// Silence and empty database pages compress as far as deflate goes (about 1012 to 1): a backup that holds them
// is a real one and restores.
func TestBackupOfSilenceAndEmptyPagesRestores(t *testing.T) {
	t.Parallel()

	const size = 24 << 20

	silence := make([]byte, size)
	copy(silence, "RIFF")
	binary.LittleEndian.PutUint32(silence[4:], size-8)
	copy(silence[8:], "WAVEfmt ")

	pages := make([]byte, size)
	copy(pages, "SQLite format 3\x00")

	d := seeded(t)
	writeFile(t, string(d), "store/aa/silence", string(silence))
	writeFile(t, string(d), "db.sqlite", string(pages))

	out := filepath.Join(t.TempDir(), "b.zip")
	if _, err := BackupZip(context.Background(), BackupOptions{Dir: d, Out: out, Snapshot: fakeSnapshot}); err != nil {
		t.Fatal(err)
	}

	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}

	highest := uint64(0)
	for _, zf := range zr.File {
		highest = max(highest, zf.UncompressedSize64/max(zf.CompressedSize64, 1))
	}

	_ = zr.Close()

	if highest <= 1000 {
		t.Fatalf("the highest ratio is %d: the test does not reach what it is about", highest)
	}

	fresh := newDir(t)
	if _, err := StageRestoreZip(context.Background(), fresh, out); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(fresh.Path(pendingRestoreDir, "store", "aa", "silence"))
	if err != nil || !bytes.Equal(got, silence) {
		t.Errorf("the staged file differs: %v", err)
	}
}

func TestRestoreSpaceCountsTheSecondCopy(t *testing.T) {
	t.Parallel()

	files := []*zip.File{
		{Name: "store/aa/x", UncompressedSize64: 100},
		{Name: "db.sqlite", UncompressedSize64: 10},
	}

	if err := checkRestoreSpace(files, 120); err != nil {
		t.Errorf("enough space: %v", err)
	}

	if err := checkRestoreSpace(files, 119); err == nil || errors.Is(err, ErrBackupInvalid) {
		t.Errorf("a full disk is not a bad backup: %v", err)
	}
}

func zipOf(t *testing.T, d Dir) string {
	t.Helper()

	out := filepath.Join(t.TempDir(), "b.zip")
	if _, err := BackupZip(context.Background(), BackupOptions{Dir: d, Out: out, Snapshot: fakeSnapshot}); err != nil {
		t.Fatal(err)
	}

	return out
}

func TestStageRestoreZipReplacesTheOneThatWaits(t *testing.T) {
	t.Parallel()

	first, second := seeded(t), seeded(t)
	writeFile(t, string(second), "db.sqlite", "the second database")

	d := inUse(t)
	a, b := zipOf(t, first), zipOf(t, second)

	if _, err := StageRestoreZip(context.Background(), d, a); err != nil {
		t.Fatal(err)
	}

	// A backup that is refused does not touch the one that waits.
	bad := writeArchive(t, func(zw *zip.Writer) { addEntry(t, zw, &zip.FileHeader{Name: "token"}, "x") })
	if _, err := StageRestoreZip(context.Background(), d, bad); err == nil {
		t.Fatal("a bad archive was staged")
	}

	if got := readFile(t, string(d), pendingRestoreDir+"/db.sqlite"); got != "the database" {
		t.Fatalf("the restore that waited holds %q", got)
	}

	// Nor does a new one that cannot take its place.
	if err := replacePending(d, d.Path("tmp", "not-there")); err == nil {
		t.Fatal("a missing stage replaced the restore that waits")
	}

	if got := readFile(t, string(d), pendingRestoreDir+"/db.sqlite"); got != "the database" {
		t.Fatalf("after a failed swap the restore that waited holds %q", got)
	}

	if _, err := StageRestoreZip(context.Background(), d, b); err != nil {
		t.Fatal(err)
	}

	if got := readFile(t, string(d), pendingRestoreDir+"/db.sqlite"); got != "the second database" {
		t.Errorf("the restore that waits holds %q", got)
	}
}

func TestStageRestoreZipAtTheSameTimeLeavesOneWholeRestore(t *testing.T) {
	t.Parallel()

	d, from := inUse(t), zipOf(t, seeded(t))

	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if _, err := StageRestoreZip(context.Background(), d, from); err != nil {
				t.Error(err)
			}
		})
	}

	wg.Wait()

	if _, err := VerifyBackup(d.Path(pendingRestoreDir)); err != nil {
		t.Error(err)
	}

	if left, _ := os.ReadDir(d.Path("tmp")); len(left) != 0 {
		t.Errorf("left in tmp: %v", left)
	}
}

func vaultOpens(string) error { return nil }

func staged(t *testing.T) Dir {
	t.Helper()

	d := inUse(t)
	if _, err := StageRestoreZip(context.Background(), d, zipOf(t, seeded(t))); err != nil {
		t.Fatal(err)
	}

	return d
}

func TestSecurity_PendingRestoreThatFailsIsNotTriedAgain(t *testing.T) {
	t.Parallel()

	wrongKey := errors.New("the key does not open it")

	for name, o := range map[string]RestoreOptions{
		"a rename fails":        {VerifyVault: vaultOpens, fault: failAt("put_in", 2)},
		"the vault key differs": {VerifyVault: func(string) error { return wrongKey }},
		"no key to try":         {},
	} {
		d := staged(t)

		if _, err := applyPending(context.Background(), d, o); err == nil {
			t.Fatalf("%s: the restore succeeded", name)
		}

		if readFile(t, string(d), "db.sqlite") != "my work" ||
			readFile(t, string(d), "vault.json") != "my credentials" {
			t.Errorf("%s: the workspace changed", name)
		}

		// The next start.
		if res, err := ApplyPendingRestore(context.Background(), d, vaultOpens); res != nil || err != nil {
			t.Errorf("%s: the next start tried again: %v %v", name, res, err)
		}

		if left, _ := filepath.Glob(d.Path(failedRestorePrefix + "*")); len(left) != 1 {
			t.Errorf("%s: set aside in %v", name, left)
		}
	}
}

// Closing the application while a large backup is copied is not a failure of the backup.
func TestPendingRestoreThatIsCancelledStaysPending(t *testing.T) {
	t.Parallel()

	d := staged(t)
	ctx, cancel := context.WithCancel(context.Background())

	if _, err := applyPending(ctx, d, RestoreOptions{VerifyVault: vaultOpens, fault: func(string) error {
		cancel()

		return nil
	}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}

	if readFile(t, string(d), "db.sqlite") != "my work" {
		t.Error("the workspace changed")
	}

	if res, err := ApplyPendingRestore(context.Background(), d, vaultOpens); err != nil || res == nil {
		t.Fatalf("the next start: %v %v", res, err)
	}

	requireRestoredAndKept(t, d)
}

// People attach this log to a public issue.
func TestSecurity_BackupErrorLogHoldsNoFolderOrCredential(t *testing.T) {
	t.Parallel()

	d := newDir(t)
	archives := t.TempDir()

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}

	LogBackupError(d, "test", fmt.Errorf(
		"open %s: %q: %s: %s: Bearer abc.def vvk_0123456789abcdef: disk full",
		d.Path(
			"db.sqlite",
		),
		filepath.Join(home, "secret project", "x"),
		strings.ToUpper(filepath.Join(archives, "b.zip")),
		filepath.ToSlash(d.Path("vault.json")),
	), archives)

	log := readFile(t, string(d), backupErrorLogRel)

	var rec backupErrorRecord
	if err := json.Unmarshal([]byte(log), &rec); err != nil {
		t.Fatal(err)
	}

	lower := strings.ToLower(rec.Error)
	for _, private := range []string{string(d), home, archives, filepath.ToSlash(string(d)), "abc.def", "vvk_"} {
		for _, spelling := range []string{private, strings.ReplaceAll(private, `\`, `\\`)} {
			if strings.Contains(lower, strings.ToLower(spelling)) {
				t.Errorf("the log holds %q: %s", spelling, rec.Error)
			}
		}
	}

	for _, kept := range []string{"<workspace>", "db.sqlite", "<home>", "disk full"} {
		if !strings.Contains(rec.Error, kept) {
			t.Errorf("the log lost %q: %s", kept, rec.Error)
		}
	}
}

// Plan 016 Step 1: BackupZip refuses to write an archive that exceeds the file count or byte ceilings of
// StageRestoreZip, pointing the caller to folder-based `workspace:backup` and leaving no partial zip behind.
func TestBackupZipRefusesArchivesOverRestoreCeilings(t *testing.T) {
	ws := newDir(t)
	writeFile(t, string(ws), "db.sqlite", "database")
	writeFile(t, string(ws), "store/aa/file1", strings.Repeat("a", 512))
	writeFile(t, string(ws), "store/bb/file2", strings.Repeat("b", 512))

	snap := func(_ context.Context, dbPath, dest string) error {
		raw, err := os.ReadFile(dbPath)
		if err != nil {
			return err
		}

		return os.WriteFile(dest, raw, 0o600)
	}

	t.Run("too many files", func(t *testing.T) {
		orig := exportMaxFiles
		exportMaxFiles = 3 // db.sqlite + 2 store files + manifest.json + SHA256SUMS = 5 > 3
		t.Cleanup(func() { exportMaxFiles = orig })

		out := filepath.Join(t.TempDir(), "too-many.zip")
		_, err := BackupZip(context.Background(), BackupOptions{
			Dir: ws, Out: out, Version: "test", Snapshot: snap,
		})
		if err == nil {
			t.Fatal("BackupZip succeeded above file ceiling")
		}

		if !strings.Contains(err.Error(), "workspace:backup") {
			t.Errorf("error should point to workspace:backup: %v", err)
		}

		if _, serr := os.Stat(out); !errors.Is(serr, os.ErrNotExist) {
			t.Errorf("partial zip left at %s: %v", out, serr)
		}
	})

	t.Run("too many bytes", func(t *testing.T) {
		orig := exportMaxBytes
		exportMaxBytes = 500
		t.Cleanup(func() { exportMaxBytes = orig })

		out := filepath.Join(t.TempDir(), "too-big.zip")
		_, err := BackupZip(context.Background(), BackupOptions{
			Dir: ws, Out: out, Version: "test", Snapshot: snap,
		})
		if err == nil {
			t.Fatal("BackupZip succeeded above byte ceiling")
		}

		if !strings.Contains(err.Error(), "workspace:backup") {
			t.Errorf("error should point to workspace:backup: %v", err)
		}

		if _, serr := os.Stat(out); !errors.Is(serr, os.ErrNotExist) {
			t.Errorf("partial zip left at %s: %v", out, serr)
		}
	})
}
