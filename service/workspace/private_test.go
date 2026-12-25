package workspace

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func requirePrivate(t *testing.T, path string) {
	t.Helper()

	if err := CheckPrivateFile(path); err != nil {
		t.Error(err)
	}
}

func TestSecurity_RestrictFileLeavesTheOwnerOnly(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	loosen(t, path)

	if CheckPrivateFile(path) == nil {
		t.Fatal("a loose file passes the check")
	}

	if err := RestrictFile(path); err != nil {
		t.Fatal(err)
	}

	requirePrivate(t, path)

	if got := readFile(t, filepath.Dir(path), "f"); got != "x" {
		t.Errorf("the owner reads %q", got)
	}

	if err := RestrictFile(path + "-missing"); err == nil {
		t.Error("a missing file was restricted")
	}
}

func TestSecurity_WritePrivateReplacesALooseFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}

	loosen(t, path)

	if err := WritePrivate(path, []byte("new")); err != nil {
		t.Fatal(err)
	}

	requirePrivate(t, path)

	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 || readFile(t, filepath.Dir(path), "key") != "new" {
		t.Errorf("left %v", left)
	}
}

func TestSecurity_BackupAndRestoreFilesAreOwnerOnly(t *testing.T) {
	t.Parallel()

	folder := backupOf(t, seeded(t))
	archive := zipOf(t, seeded(t))
	d := newDir(t)

	if _, err := StageRestoreZip(context.Background(), d, archive); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{
		filepath.Join(folder, "db.sqlite"), filepath.Join(folder, "vault.json"), archive,
		d.Path(pendingRestoreDir, "db.sqlite"), d.Path(pendingRestoreDir, "vault.json"),
	} {
		requirePrivate(t, path)
	}

	if _, err := ApplyPendingRestore(context.Background(), d, vaultOpens); err != nil {
		t.Fatal(err)
	}

	requirePrivate(t, d.Path("db.sqlite"))
	requirePrivate(t, d.Path("vault.json"))
}

// The export writes beside its destination: it takes no file of the person that has a similar name.
func TestBackupZipTouchesNoOtherFile(t *testing.T) {
	t.Parallel()

	out := filepath.Join(t.TempDir(), "b.zip")
	writeFile(t, filepath.Dir(out), "b.zip.tmp", "mine")

	if _, err := BackupZip(context.Background(), BackupOptions{
		Dir: seeded(t), Out: out, Snapshot: fakeSnapshot,
	}); err != nil {
		t.Fatal(err)
	}

	if left, _ := os.ReadDir(
		filepath.Dir(out),
	); len(left) != 2 ||
		readFile(t, filepath.Dir(out), "b.zip.tmp") != "mine" {
		t.Errorf("the folder holds %v", left)
	}
}
