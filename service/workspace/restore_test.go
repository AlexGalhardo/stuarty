package workspace

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var errFault = errors.New("a fault of the test")

// contents maps every file under root to what it holds.
func contents(t *testing.T, root string) map[string]string {
	t.Helper()

	out := map[string]string{}

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}

		out[filepath.ToSlash(rel)] = readFile(t, root, filepath.ToSlash(rel))

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// inUse is a workspace with data that differs from the one of seeded, a database log included.
func inUse(t *testing.T) Dir {
	t.Helper()

	d := newDir(t)
	if err := d.EnsureLayout(); err != nil {
		t.Fatal(err)
	}

	writeFile(t, string(d), "db.sqlite", "my work")
	writeFile(t, string(d), "db.sqlite-wal", "my last minute")
	writeFile(t, string(d), "vault.json", "my credentials")
	writeFile(t, string(d), "store/zz/zzzz", "my original")
	writeFile(t, string(d), "exports/mine.mp4", "my export")

	return d
}

func restoreInto(d Dir, from string, fault func(string) error) (*RestoreResult, error) {
	return Restore(context.Background(), RestoreOptions{
		Dir: d, From: from, Replace: true, VerifyVault: func(string) error { return nil }, fault: fault,
	})
}

// failAt fails the nth time a step is reached, and every step named in always.
func failAt(step string, nth int, always ...string) func(string) error {
	seen := 0

	return func(got string) error {
		if slices.Contains(always, got) {
			return errFault
		}

		if got == step {
			seen++
			if seen == nth {
				return errFault
			}
		}

		return nil
	}
}

// restoreSteps are the places a restore over inUse can stop at.
var restoreSteps = []struct {
	name string
	nth  int
	done bool // a crash here is completed by the next start, not undone
}{
	{"copy", 1, false},
	{"copy", 4, false},
	{"verify", 1, false},
	{"take_out", 1, false},
	{"take_out", 3, false},
	{"commit", 1, false},
	{"put_in", 1, true},
	{"put_in", 3, true},
	{"check", 1, true},
}

func TestSecurity_RestoreThatFailsLeavesTheWorkspaceAsItWas(t *testing.T) {
	t.Parallel()

	for _, at := range restoreSteps {
		t.Run(fmt.Sprintf("%s %d", at.name, at.nth), func(t *testing.T) {
			t.Parallel()

			d, from := inUse(t), backupOf(t, seeded(t))
			before := contents(t, string(d))

			if _, err := restoreInto(d, from, failAt(at.name, at.nth)); !errors.Is(err, errFault) {
				t.Fatalf("err = %v, want the fault", err)
			}

			if after := contents(t, string(d)); !maps.Equal(before, after) {
				t.Fatalf("the workspace changed:\nbefore %v\nafter  %v", before, after)
			}

			if left, _ := filepath.Glob(d.Path("replaced-*")); len(left) != 0 || exists(string(d), restoreWorkDir) {
				t.Errorf("the restore left its folders: %v", left)
			}

			if _, err := restoreInto(d, from, nil); err != nil {
				t.Errorf("a second try after the failure: %v", err)
			}
		})
	}
}

// A crash (a kill, a power cut) runs no rollback: the next start finds what the restore left on the disk.
func TestSecurity_RestoreInterruptedByACrashIsRecovered(t *testing.T) {
	t.Parallel()

	for _, at := range restoreSteps {
		t.Run(fmt.Sprintf("%s %d", at.name, at.nth), func(t *testing.T) {
			t.Parallel()

			d, from := inUse(t), backupOf(t, seeded(t))
			before := contents(t, string(d))
			crashAt(d, from, failAt(at.name, at.nth))

			// The start makes the empty folders first, then recovers.
			if err := d.EnsureLayout(); err != nil {
				t.Fatal(err)
			}

			if err := RecoverRestore(d); err != nil {
				t.Fatal(err)
			}

			if exists(string(d), restoreWorkDir) {
				t.Error("the working folder is still there")
			}

			if !at.done {
				if after := contents(t, string(d)); !maps.Equal(before, after) {
					t.Fatalf("the workspace changed:\nbefore %v\nafter  %v", before, after)
				}

				return
			}

			requireRestoredAndKept(t, d)
		})
	}
}

// crashAt runs a restore that stops dead at a fault: a panic runs none of the rollback.
func crashAt(d Dir, from string, fault func(string) error) {
	defer func() { _ = recover() }()

	_, _ = restoreInto(d, from, func(step string) error {
		if err := fault(step); err != nil {
			panic(err)
		}

		return nil
	})
}

func requireRestoredAndKept(t *testing.T, d Dir) {
	t.Helper()

	if readFile(t, string(d), "db.sqlite") != "the database" || exists(string(d), "db.sqlite-wal") ||
		readFile(t, string(d), "store/ab/abcdef") != "original media" || exists(string(d), "store/zz") {
		t.Errorf("the workspace does not hold the backup: %v", contents(t, string(d)))
	}

	kept, _ := filepath.Glob(d.Path("replaced-*"))
	if len(kept) != 1 {
		t.Fatalf("the old data is in %v, want one folder", kept)
	}

	if got := contents(t, kept[0]); !maps.Equal(got, map[string]string{
		"db.sqlite": "my work", "db.sqlite-wal": "my last minute", "vault.json": "my credentials",
		"store/zz/zzzz": "my original",
	}) {
		t.Errorf("the old data is not whole: %v", got)
	}
}

// When the rollback cannot finish either, no byte of the person is gone, the error names the folder that
// holds the data, and the next start puts things right.
func TestSecurity_RestoreWhoseRollbackFailsKeepsTheDataAndSaysWhere(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, step, blocked string
		nth                 int
		where               string // the start of the folder that the error names
		done                bool
	}{
		{"while the data moves out", "take_out", "put_back", 3, restoreWorkDir, false},
		{"while the backup moves in", "put_in", "take_new_out", 3, "replaced-", true},
		{"while the old data moves back", "put_in", "put_back", 3, restoreWorkDir, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			d, from := inUse(t), backupOf(t, seeded(t))
			before := contents(t, string(d))

			_, err := restoreInto(d, from, failAt(tc.step, tc.nth, tc.blocked))
			if !errors.Is(err, errFault) || !strings.Contains(err.Error(), d.Path(tc.where)) {
				t.Fatalf("err = %v, want it to name %s", err, d.Path(tc.where))
			}

			held := map[string]int{}
			for _, content := range contents(t, string(d)) {
				held[content]++
			}

			for rel, content := range before {
				if held[content] == 0 {
					t.Errorf("%s of the person is not on the disk any more", rel)
				}
			}

			if err := RecoverRestore(d); err != nil {
				t.Fatal(err)
			}

			if tc.done {
				requireRestoredAndKept(t, d)
			} else if after := contents(t, string(d)); !maps.Equal(before, after) {
				t.Errorf("the next start did not put the data back:\nbefore %v\nafter  %v", before, after)
			}
		})
	}
}

func TestRestoreIntoAnEmptyWorkspaceThatFailsLeavesItEmpty(t *testing.T) {
	t.Parallel()

	from := backupOf(t, seeded(t))

	for _, step := range []string{"put_in", "check"} {
		d := newDir(t)
		if _, err := restoreInto(d, from, failAt(step, 1)); !errors.Is(err, errFault) {
			t.Fatalf("%s: err = %v", step, err)
		}

		if left := contents(t, string(d)); len(left) != 0 {
			t.Errorf("%s: the workspace holds %v", step, left)
		}
	}
}

func TestRestoreCancelledWhileCopyingChangesNothing(t *testing.T) {
	t.Parallel()

	d, from := inUse(t), backupOf(t, seeded(t))
	before := contents(t, string(d))
	ctx, cancel := context.WithCancel(context.Background())

	_, err := Restore(ctx, RestoreOptions{
		Dir: d, From: from, Replace: true, VerifyVault: func(string) error { return nil },
		fault: func(string) error {
			cancel()

			return nil
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}

	if after := contents(t, string(d)); !maps.Equal(before, after) {
		t.Errorf("the workspace changed: %v", after)
	}
}

// Two restores in one second keep two folders: the second never writes over the data of the first.
func TestRestoreNeverMixesTheDataItMovesAside(t *testing.T) {
	t.Parallel()

	d, from := inUse(t), backupOf(t, seeded(t))
	at := func() time.Time { return time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC) }

	for i, want := range []string{"replaced-20261225T100000Z", "replaced-20261225T100000Z-2"} {
		res, err := Restore(context.Background(), RestoreOptions{
			Dir: d, From: from, Replace: true, Now: at, VerifyVault: func(string) error { return nil },
		})
		if err != nil {
			t.Fatal(err)
		}

		if filepath.Base(res.ReplacedTo) != want {
			t.Errorf("restore %d moved the data to %s, want %s", i+1, res.ReplacedTo, want)
		}
	}

	if got := readFile(t, d.Path("replaced-20261225T100000Z"), "db.sqlite"); got != "my work" {
		t.Errorf("the first data kept = %q", got)
	}
}

// Recovery never writes over data: with a database in the way it stops and says where the rest is.
func TestRecoverRestoreOverwritesNothing(t *testing.T) {
	t.Parallel()

	d, from := inUse(t), backupOf(t, seeded(t))
	crashAt(d, from, failAt("take_out", 3))
	writeFile(t, string(d), "db.sqlite", "made since")

	if err := RecoverRestore(d); err == nil || !strings.Contains(err.Error(), d.Path(restoreWorkDir, restoreOldDir)) {
		t.Fatalf("err = %v", err)
	}

	if readFile(t, string(d), "db.sqlite") != "made since" ||
		readFile(t, d.Path(restoreWorkDir, restoreOldDir), "db.sqlite") != "my work" {
		t.Error("the recovery wrote over data")
	}
}

// A link is refused before anything is opened, the manifest included: a pipe in its place would block for ever.
func TestSecurity_VerifyBackupOpensNoLink(t *testing.T) {
	t.Parallel()

	for _, rel := range []string{"db.sqlite", ManifestFile} {
		out := backupOf(t, seeded(t))
		gone := filepath.Join(t.TempDir(), "nowhere")

		if err := os.Remove(filepath.Join(out, rel)); err != nil {
			t.Fatal(err)
		}

		if err := os.Symlink(gone, filepath.Join(out, rel)); err != nil {
			// skip-env: symlink-privilege
			t.Skipf( // verify:env-skip creating a symbolic link needs a privilege on Windows
				"this system does not allow a symbolic link here: %v", err)
		}

		_, err := VerifyBackup(out)
		if !errors.Is(err, ErrBackupInvalid) || !strings.Contains(err.Error(), "not a regular file") {
			t.Errorf("%s: err = %v", rel, err)
		}
	}
}
