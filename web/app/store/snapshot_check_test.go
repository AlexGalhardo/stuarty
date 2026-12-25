package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Plan 016 Step 2: CheckBackupDatabase opens a staged db.sqlite strictly read-only and rejects corrupt
// databases, unknown future migrations, and newer document schema versions without creating -wal/-shm files.
func TestCheckBackupDatabaseRefusesCorruptAndNewerDatabases(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("valid snapshot passes without creating sidecars", func(t *testing.T) {
		t.Parallel()

		d := newDir(t)
		st := openStore(t, d, Options{SchemaVersion: 1})
		snap := filepath.Join(t.TempDir(), "db.sqlite")

		if err := SnapshotDatabase(ctx, d.Path("db.sqlite"), snap); err != nil {
			t.Fatal(err)
		}

		_ = st.Close()

		if err := CheckBackupDatabase(ctx, snap, Options{SchemaVersion: 1}); err != nil {
			t.Fatalf("valid snapshot failed CheckBackupDatabase: %v", err)
		}

		for _, sidecar := range []string{snap + "-wal", snap + "-shm"} {
			if _, err := os.Stat(sidecar); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("read-only check created sidecar %s", sidecar)
			}
		}
	})

	t.Run("corrupt database is refused", func(t *testing.T) {
		t.Parallel()

		corrupt := filepath.Join(t.TempDir(), "db.sqlite")
		if err := os.WriteFile(corrupt, []byte("not a sqlite database at all"), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := CheckBackupDatabase(ctx, corrupt, Options{SchemaVersion: 1}); err == nil {
			t.Fatal("corrupt database passed CheckBackupDatabase")
		}
	})

	t.Run("unknown future migration is refused", func(t *testing.T) {
		t.Parallel()

		d := newDir(t)
		st := openStore(t, d, Options{})

		if _, err := st.db.ExecContext(
			ctx,
			"INSERT INTO migrations (id, batch, checksum, ran_at) VALUES ('29990101000000_future', 99, 'x', ?)",
			time.Now().UTC(),
		); err != nil {
			t.Fatal(err)
		}

		snap := filepath.Join(t.TempDir(), "db.sqlite")
		if err := SnapshotDatabase(ctx, d.Path("db.sqlite"), snap); err != nil {
			t.Fatal(err)
		}

		_ = st.Close()

		err := CheckBackupDatabase(ctx, snap, Options{})
		var newer *NewerWorkspaceError
		if !errors.As(err, &newer) || !strings.Contains(err.Error(), "29990101000000_future") {
			t.Fatalf("err = %v, want NewerWorkspaceError naming the future migration", err)
		}
	})

	t.Run("newer document schema_version is refused", func(t *testing.T) {
		t.Parallel()

		d := newDir(t)
		st := openStore(t, d, Options{SchemaVersion: 1})

		if _, err := st.db.ExecContext(ctx, `INSERT INTO timelines
 (id, name, schema_version, document, doc_sha256, width, height, fps_num, fps_den, created_ms, updated_ms, created_by)
 VALUES ('prj_future1', 'n', 99, '{}', 'x', 1, 1, 30, 1, 1, 1, 'local:ui')`); err != nil {
			t.Fatal(err)
		}

		snap := filepath.Join(t.TempDir(), "db.sqlite")
		if err := SnapshotDatabase(ctx, d.Path("db.sqlite"), snap); err != nil {
			t.Fatal(err)
		}

		_ = st.Close()

		err := CheckBackupDatabase(ctx, snap, Options{SchemaVersion: 1})
		var newer *NewerWorkspaceError
		if !errors.As(err, &newer) || !strings.Contains(err.Error(), "schema version 99") {
			t.Fatalf("err = %v, want NewerWorkspaceError naming schema version 99", err)
		}
	})
}
