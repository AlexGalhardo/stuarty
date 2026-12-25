package owner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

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
