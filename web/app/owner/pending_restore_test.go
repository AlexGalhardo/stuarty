package owner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service/vault"
	"github.com/AlexGalhardo/stuarty/service/workspace"
	"github.com/AlexGalhardo/stuarty/web/app/store"
)

// A staged backup with no account whose vault the key of this machine does not open is refused, as
// `workspace:restore` refuses it: the start that would apply it fails and the one after it opens the workspace.
func TestSecurity_PendingRestoreWithAVaultOfAnotherKeyIsRefused(t *testing.T) {
	getenv := accountEnv(t)
	dir := workspace.Dir(getenv(workspace.EnvHome))

	o, ctx, _ := existingWorkspace(t, getenv)
	out := filepath.Join(t.TempDir(), "b.zip")

	if _, err := workspace.BackupZip(ctx, workspace.BackupOptions{
		Dir: dir, Out: out, Version: "test", Snapshot: store.SnapshotDatabase,
	}); err != nil {
		t.Fatal(err)
	}

	if err := o.Close(); err != nil {
		t.Fatal(err)
	}

	stage := func() {
		t.Helper()

		if _, err := workspace.StageRestoreZip(ctx, dir, out); err != nil {
			t.Fatal(err)
		}
	}

	start := func() error {
		again, err := Open(context.Background(), Config{Getenv: getenv, Inline: true})
		if err != nil {
			return err
		}

		return again.Close()
	}

	replaced := func() int {
		found, _ := filepath.Glob(dir.Path("replaced-*"))

		return len(found)
	}

	stage()

	if err := start(); err != nil || replaced() != 1 {
		t.Fatalf("with its own key: %v, replaced %d", err, replaced())
	}

	stage()

	key := vault.FormatKey(bytes.Repeat([]byte{7}, vault.KeySize))
	if err := os.WriteFile(getenv("STUARTY_MASTER_KEY_FILE"), []byte(key+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := start(); err == nil || replaced() != 1 {
		t.Fatalf("with another key: %v, replaced %d", err, replaced())
	}

	if err := start(); err != nil {
		t.Fatalf("the start after the refusal: %v", err)
	}
}

// Plan 016 Step 2: a staged pending restore with a corrupt database or an unknown future migration is
// refused before anything in the live workspace moves, leaving no replaced-<time>/ and letting the next
// start open the original workspace cleanly.
func TestPendingRestoreWithCorruptOrNewerDatabaseLeavesWorkspaceUntouched(t *testing.T) {
	writePending := func(t *testing.T, dir workspace.Dir, dbBytes []byte) {
		t.Helper()

		pending := dir.Path(".pending-restore")
		_ = os.RemoveAll(pending)

		if err := os.MkdirAll(pending, 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(pending, "db.sqlite"), dbBytes, 0o600); err != nil {
			t.Fatal(err)
		}

		sum := sha256.Sum256(dbBytes)
		hexSum := hex.EncodeToString(sum[:])
		m := workspace.Manifest{
			Format:         workspace.BackupFormat,
			Version:        workspace.BackupVersion,
			StuartyVersion: "test",
			CreatedAt:      time.Now().UTC().Format(time.RFC3339),
			Files: []workspace.BackupFileEntry{
				{Path: "db.sqlite", Size: int64(len(dbBytes)), SHA256: hexSum},
			},
		}

		raw, err := json.MarshalIndent(m, "", "\t")
		if err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(pending, workspace.ManifestFile), append(raw, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(
			filepath.Join(pending, workspace.SumsFile),
			[]byte(hexSum+"  db.sqlite\n"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
	}

	for _, kind := range []string{"corrupt", "newer_migration"} {
		t.Run(kind, func(t *testing.T) {
			getenv := accountEnv(t)
			dir := workspace.Dir(getenv(workspace.EnvHome))

			o, ctx, _ := existingWorkspace(t, getenv)
			if err := o.Close(); err != nil {
				t.Fatal(err)
			}

			var badDB []byte

			if kind == "corrupt" {
				badDB = []byte("corrupt sqlite payload that fails integrity check")
			} else {
				// Build a real DB snapshot with an unknown future migration row.
				otherEnv := accountEnv(t)
				otherDir := workspace.Dir(otherEnv(workspace.EnvHome))
				other, err := Open(ctx, Config{Getenv: otherEnv, Inline: true})
				if err != nil {
					t.Fatal(err)
				}

				if _, err := other.Store.DB().ExecContext(
					ctx,
					"INSERT INTO migrations (id, batch, checksum, ran_at) VALUES ('29990101000000_future_restore', 99, 'x', ?)",
					time.Now().UTC(),
				); err != nil {
					t.Fatal(err)
				}

				snap := filepath.Join(t.TempDir(), "future.sqlite")
				if err := store.SnapshotDatabase(ctx, otherDir.Path("db.sqlite"), snap); err != nil {
					t.Fatal(err)
				}

				_ = other.Close()

				if badDB, err = os.ReadFile(snap); err != nil {
					t.Fatal(err)
				}
			}

			writePending(t, dir, badDB)

			if _, err := Open(ctx, Config{Getenv: getenv, Inline: true}); err == nil {
				t.Fatalf("%s: expected Open to refuse the staged restore", kind)
			}

			if replaced, _ := filepath.Glob(dir.Path("replaced-*")); len(replaced) != 0 {
				t.Errorf("%s: live workspace was moved to %v before check", kind, replaced)
			}

			if failed, _ := filepath.Glob(dir.Path(".pending-restore-failed-*")); len(failed) != 1 {
				t.Errorf("%s: expected failed restore set aside, got %v", kind, failed)
			}

			// The very next start must open the original untouched workspace cleanly.
			again, err := Open(ctx, Config{Getenv: getenv, Inline: true})
			if err != nil {
				t.Fatalf("%s: start after refusal failed: %v", kind, err)
			}

			_ = again.Close()
		})
	}
}
