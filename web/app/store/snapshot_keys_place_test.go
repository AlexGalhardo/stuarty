package store

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/workspace"
)

const placeHash = "3333333333333333333333333333333333333333333333333333333333333333"

// addInstallationKey writes the two rows of a key of local mode.
func addInstallationKey(t *testing.T, s *Store) {
	t.Helper()

	for _, q := range []string{
		`INSERT INTO access_tokens (id, user_id, name, hash, abilities, created_at)
VALUES ('tokenplace', '` + service.InstallationKeyOwner + `', 'a', '` + placeHash + `', '["read"]', '2026-11-29T00:00:00Z')`,
		`INSERT INTO api_keys (id, token_id, user_id, name, created_ms)
VALUES ('key_place00001', 'tokenplace', '` + service.InstallationKeyOwner + `', 'a', 1)`,
	} {
		if _, err := s.DB().ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
}

// The folder of a backup is the person's choice: characters that mean something in a SQLite URI must not make
// the keys be deleted from another file and stay in the backup. The copy is one file with nothing beside it, and
// the backup verifies (SDD-007 section 3.11 item 14, T-304).
func TestSecurity_T304_ABackupHoldsNoKeyWhateverItsFolderIsCalled(t *testing.T) {
	d := newDir(t)
	s := openStore(t, d, Options{})
	addInstallationKey(t, s)

	for _, name := range []string{"plain", "100% #1", "a%41b", "with space & more"} {
		parent := t.TempDir()
		out := filepath.Join(parent, name)

		if _, err := workspace.Backup(ctx, workspace.BackupOptions{
			Dir: d, Out: out, Version: "test", Snapshot: SnapshotDatabase,
		}); err != nil {
			t.Errorf("%q: %v", name, err)

			continue
		}

		raw, err := os.ReadFile(filepath.Join(out, "db.sqlite"))
		if err != nil {
			t.Fatal(err)
		}

		for _, gone := range []string{"tokenplace", placeHash, "key_place00001"} {
			if bytes.Contains(raw, []byte(gone)) {
				t.Errorf("%q: the backup still holds %q of a key of the installation", name, gone)
			}
		}

		// Byte 18 of a database is 2 when it needs a write-ahead log, which a copy made by VACUUM INTO does not.
		if raw[18] != 1 {
			t.Errorf("%q: the copy needs a write-ahead log (%d)", name, raw[18])
		}

		if _, err := workspace.VerifyBackup(out); err != nil {
			t.Errorf("%q: the backup does not verify: %v", name, err)
		}

		entries, err := os.ReadDir(parent)
		if err != nil || len(entries) != 1 {
			t.Errorf("%q: the backup wrote beside its folder: %v, %v", name, entries, err)
		}
	}
}

// With no key of the installation, the copy is the one VACUUM INTO wrote: the same bytes, with no second pass.
func TestABackupWithNoLocalKeyIsTheCopyAsItWas(t *testing.T) {
	d := newDir(t)
	s := openStore(t, d, Options{})

	plain := filepath.Join(t.TempDir(), "plain.sqlite")
	if _, err := s.DB().ExecContext(ctx, "VACUUM INTO ?", plain); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(t.TempDir(), "db.sqlite")
	if err := SnapshotDatabase(ctx, d.Path("db.sqlite"), dest); err != nil {
		t.Fatal(err)
	}

	want, err := os.ReadFile(plain)
	if err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, want) {
		t.Errorf("the copy differs from the one of VACUUM INTO: %d and %d bytes", len(got), len(want))
	}
}

// A database from before the two tables has no key to drop, and its backup holds the rest as before.
func TestABackupOfADatabaseWithNoKeyTables(t *testing.T) {
	src := filepath.Join(t.TempDir(), "old.sqlite")

	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(src))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := db.ExecContext(
		ctx,
		`CREATE TABLE projects (id TEXT); INSERT INTO projects VALUES ('prj_old')`,
	); err != nil {
		t.Fatal(err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(t.TempDir(), "db.sqlite")
	if err := SnapshotDatabase(ctx, src, dest); err != nil {
		t.Fatal(err)
	}

	if raw, err := os.ReadFile(dest); err != nil || !bytes.Contains(raw, []byte("prj_old")) {
		t.Errorf("the copy lost a row: %v", err)
	}
}
