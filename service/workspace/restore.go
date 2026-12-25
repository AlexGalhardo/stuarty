package workspace

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// restoreWorkDir holds a restore in progress (SDD-009 section 21.4). What is in it says how far the restore
// went, so RecoverRestore can finish or undo one that a crash interrupted, with no journal:
//
//	incoming/       the files of the backup are being copied and checked; the workspace is untouched
//	new/ and old/   the copy is complete and the data of the workspace is moving to old/
//	new/ alone      the old data is whole in replaced-<time>/ and new/ is moving into the workspace
const (
	restoreWorkDir     = ".restore-work"
	restoreIncomingDir = "incoming"
	restoreNewDir      = "new"
	restoreOldDir      = "old"
)

// workspaceData are the entries of a workspace that hold what a backup restores.
var workspaceData = []string{
	backupDBFile, backupDBFile + "-wal", backupDBFile + "-shm", backupVaultRel,
	"store", "library", "fonts", "providers",
}

// RestoreOptions configures Restore.
type RestoreOptions struct {
	Dir          Dir    // the workspace; the caller holds its lock
	From         string // a backup folder
	Replace      bool   // move what the workspace holds to replaced-<time>/ instead of refusing
	WithoutVault bool   // leave the vault out: the accounts are connected again
	Now          func() time.Time
	// VerifyVault opens the vault file at the path with the master key at hand and reports whether
	// it can be read (the key is not in the backup). It is required when the backup has a vault and
	// WithoutVault is false.
	VerifyVault func(vaultPath string) error
	// VerifyDatabase checks the backup's db.sqlite (integrity, migration version, schema version)
	// before any workspace data is moved. Nil skips the check.
	VerifyDatabase func(dbPath string) error

	// fault makes a step fail in a test; the name is the one of the step.
	fault func(step string) error
}

// RestoreResult is what Restore did.
type RestoreResult struct {
	Manifest   *Manifest
	ReplacedTo string // the folder the old data was moved to, empty when there was none
	VaultDrop  bool   // the vault of the backup was left out
}

// Restore puts a backup into a workspace. In this order: every file of the backup is checked against its
// manifest; the vault of the backup is opened with the key at hand and a key that does not open it
// refuses the restore; a workspace that has data is refused, unless Replace is set; the files are copied
// to a folder of their own and checked there; and only then the data of the workspace is moved aside to
// replaced-<time>/, never deleted, and the new files take its place. Until that last step the workspace is
// untouched, and the step itself is renames inside one volume. When one of them fails they are undone, and
// when even that is not possible the error says where the data is.
func Restore(ctx context.Context, o RestoreOptions) (*RestoreResult, error) {
	if o.Now == nil {
		o.Now = time.Now
	}

	if err := RecoverRestore(o.Dir); err != nil {
		return nil, err
	}

	switch left, err := entryExists(o.Dir.Path(restoreWorkDir)); {
	case err != nil:
		return nil, err
	case left:
		return nil, fmt.Errorf(
			"workspace: the files of an earlier restore cannot be removed: close what uses %s and try again",
			o.Dir.Path(restoreWorkDir),
		)
	}

	m, err := VerifyBackup(o.From)
	if err != nil {
		return nil, err
	}

	if o.VerifyDatabase != nil {
		if err := o.VerifyDatabase(filepath.Join(o.From, backupDBFile)); err != nil {
			return nil, err
		}
	}

	res := &RestoreResult{Manifest: m}
	if res.VaultDrop, err = o.checkVault(m); err != nil {
		return nil, err
	}

	present, err := o.Dir.dataPresent()
	if err != nil {
		return nil, err
	}

	if len(present) > 0 && !o.Replace {
		return nil, fmt.Errorf(
			"%w (%s): restore into an empty workspace (a new server, or an empty volume), or add --replace "+
				"to move the data aside to replaced-<time>/ first",
			ErrNotEmpty, strings.Join(present, ", "),
		)
	}

	s := &restoreSwap{dir: o.Dir, now: o.Now, fault: o.fault}

	files, err := s.copyIn(ctx, o.From, m, res.VaultDrop)
	if err != nil {
		return nil, errors.Join(err, s.removeWork())
	}

	if err := s.swap(present, files); err != nil {
		return nil, err
	}

	res.ReplacedTo = s.aside

	return res, nil
}

// checkVault opens the vault of the backup, when it has one, and reports whether it is left out.
func (o RestoreOptions) checkVault(m *Manifest) (drop bool, err error) {
	hasVault := false
	for _, f := range m.Files {
		hasVault = hasVault || f.Path == backupVaultRel
	}

	switch {
	case !hasVault:
		return false, nil
	case o.WithoutVault:
		return true, nil
	case o.VerifyVault == nil:
		return false, ErrVaultKey
	}

	if err := o.VerifyVault(filepath.Join(o.From, backupVaultRel)); err != nil {
		return false, fmt.Errorf("%w: %w", ErrVaultKey, err)
	}

	return false, nil
}

// dataPresent names the entries of the workspace that hold data. An empty database file (the workspace was
// opened and nothing was saved) and an empty folder are not data.
func (d Dir) dataPresent() ([]string, error) {
	var present []string

	for _, name := range workspaceData {
		empty, err := emptyEntry(d.Path(name))
		if err != nil {
			return nil, fmt.Errorf("workspace: look at %s before the restore: %w", name, err)
		}

		if !empty {
			present = append(present, name)
		}
	}

	return present, nil
}

// emptyEntry reports whether path does not exist, is an empty file or is an empty folder. A link is never
// empty: it is how a person keeps a folder on another disk, which may only be away.
func emptyEntry(path string) (bool, error) {
	info, err := os.Lstat(path)

	switch {
	case errors.Is(err, fs.ErrNotExist):
		return true, nil
	case err != nil:
		return false, err
	case info.Mode().IsRegular():
		return info.Size() == 0, nil
	case !info.IsDir():
		return false, nil
	}

	left, err := os.ReadDir(path)

	return len(left) == 0, err
}

func entryExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}

	return err == nil, err
}

// restoreSwap is the part of a restore that writes.
type restoreSwap struct {
	dir   Dir
	now   func() time.Time
	fault func(step string) error

	committed bool     // the old data is whole outside the workspace, in aside when there was any
	aside     string   // replaced-<time>/
	placed    []string // the entries of the backup that are in the workspace
}

func (s *restoreSwap) work(elem ...string) string {
	return s.dir.Path(append([]string{restoreWorkDir}, elem...)...)
}

func (s *restoreSwap) step(name string) error {
	if s.fault == nil {
		return nil
	}

	return s.fault(name)
}

// copyIn copies the files of the backup to incoming/ and checks the copies against the manifest. Files that
// never change once written (the originals under store/) are hard linked when the file system allows it.
func (s *restoreSwap) copyIn(
	ctx context.Context, from string, m *Manifest, dropVault bool,
) ([]BackupFileEntry, error) {
	root := s.work(restoreIncomingDir)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("workspace: prepare the restore: %w", err)
	}

	files := make([]BackupFileEntry, 0, len(m.Files))

	for _, f := range m.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if f.Path == backupVaultRel && dropVault {
			continue
		}

		if err := s.step("copy"); err != nil {
			return nil, err
		}

		src := filepath.Join(from, filepath.FromSlash(f.Path))
		dst := filepath.Join(root, filepath.FromSlash(f.Path))

		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return nil, fmt.Errorf("workspace: restore %s: %w", f.Path, err)
		}

		if !strings.HasPrefix(f.Path, "store/") || os.Link(src, dst) != nil {
			if _, err := copyHashed(src, dst, f.Path); err != nil {
				return nil, fmt.Errorf("workspace: restore %s: %w", f.Path, err)
			}
		}

		files = append(files, f)
	}

	if err := s.step("verify"); err != nil {
		return nil, err
	}

	if err := verifyFiles(root, &Manifest{Files: files}); err != nil {
		return nil, fmt.Errorf("workspace: the restored files do not match the manifest: %w", err)
	}

	return files, ctx.Err()
}

// swap moves the data of the workspace aside and the checked files into its place, or leaves the workspace
// as it was. It does not look at the context: it is a few renames, and stopping among them helps nobody.
func (s *restoreSwap) swap(present []string, files []BackupFileEntry) error {
	err := s.takeOut(present)
	if err == nil {
		err = s.putIn(files)
	}

	if err != nil {
		if undo := s.undo(); undo != nil {
			return fmt.Errorf(
				"workspace: the restore failed (%w) and the data of the workspace could not be put back yet: "+
					"nothing was deleted, it is in %s, and the next start tries again: %w",
				err, s.oldData(), undo,
			)
		}

		return fmt.Errorf("workspace: the restore failed and the workspace is as it was: %w", err)
	}

	// The restore is done: a folder that cannot be removed now is removed by the next start.
	_ = s.removeWork()

	return nil
}

func (s *restoreSwap) takeOut(present []string) error {
	if err := os.Mkdir(s.work(restoreOldDir), 0o700); err != nil {
		return err
	}

	if err := rename(s.work(restoreIncomingDir), s.work(restoreNewDir)); err != nil {
		return err
	}

	for _, name := range present {
		if err := s.step("take_out"); err != nil {
			return err
		}

		if err := rename(s.dir.Path(name), s.work(restoreOldDir, name)); err != nil {
			return fmt.Errorf("move %s aside: %w", name, err)
		}
	}

	if err := s.step("commit"); err != nil {
		return err
	}

	// This one rename (or removal) is the point where the restore changes direction: before it a crash is
	// undone, after it a crash is completed.
	if len(present) == 0 {
		if err := removeEntry(s.work(restoreOldDir)); err != nil {
			return err
		}

		s.committed = true

		return nil
	}

	aside, err := s.asideName()
	if err != nil {
		return err
	}

	if err := rename(s.work(restoreOldDir), aside); err != nil {
		return err
	}

	s.committed, s.aside = true, aside

	return nil
}

// asideName is replaced-<time>/, with a number when that second already has one: the data of an earlier
// restore is never mixed with this one.
func (s *restoreSwap) asideName() (string, error) {
	base := s.dir.Path("replaced-" + s.now().UTC().Format("20060102T150405Z"))
	name := base

	for i := 2; ; i++ {
		_, err := os.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			return name, nil
		}

		if err != nil {
			return "", err
		}

		name = fmt.Sprintf("%s-%d", base, i)
	}
}

func (s *restoreSwap) putIn(files []BackupFileEntry) error {
	placed, err := s.moveAll(s.work(restoreNewDir), "put_in")
	s.placed = placed

	if err != nil {
		return err
	}

	if err := s.step("check"); err != nil {
		return err
	}

	// The bytes were checked in incoming/ and a rename does not change them; this finds a file that
	// something else (an antivirus) took away since.
	for _, f := range files {
		info, err := os.Lstat(s.dir.Path(filepath.FromSlash(f.Path)))
		if err != nil {
			return fmt.Errorf("%s is missing after the restore: %w", f.Path, err)
		}

		if !info.Mode().IsRegular() || info.Size() != f.Size {
			return fmt.Errorf("%s changed after the restore", f.Path)
		}
	}

	return nil
}

// moveAll moves every entry of from into the workspace and returns the names it moved. An empty folder of the
// same name gives way, and anything else stops it: nothing is ever overwritten.
func (s *restoreSwap) moveAll(from, step string) (moved []string, err error) {
	entries, err := os.ReadDir(from)
	if err != nil {
		return nil, err
	}

	for _, e := range entries {
		if err := s.step(step); err != nil {
			return moved, err
		}

		target := s.dir.Path(e.Name())

		empty, err := emptyEntry(target)
		if err != nil {
			return moved, err
		}

		if !empty {
			return moved, fmt.Errorf("%s is in the way", target)
		}

		if err := removeEntry(target); err != nil {
			return moved, err
		}

		if err := rename(filepath.Join(from, e.Name()), target); err != nil {
			return moved, fmt.Errorf("move %s into the workspace: %w", e.Name(), err)
		}

		moved = append(moved, e.Name())
	}

	return moved, nil
}

// undo puts the workspace back as it was before swap. Every state it can stop in is one that
// RecoverRestore understands.
func (s *restoreSwap) undo() error {
	if s.committed {
		if err := s.takeNewOut(); err != nil {
			return err
		}
	}

	if there, err := entryExists(s.work(restoreOldDir)); err != nil {
		return err
	} else if there {
		if _, err := s.moveAll(s.work(restoreOldDir), "put_back"); err != nil {
			return err
		}
	}

	// The data is back. What is left is a copy of the backup, which the next start removes if this does not.
	_ = s.removeWork()

	return nil
}

// takeNewOut moves the files of the backup out of the workspace again and brings old/ back.
func (s *restoreSwap) takeNewOut() error {
	for len(s.placed) > 0 {
		name := s.placed[len(s.placed)-1]

		if err := s.step("take_new_out"); err != nil {
			return err
		}

		if err := rename(s.dir.Path(name), s.work(restoreNewDir, name)); err != nil {
			return fmt.Errorf("move the restored %s out: %w", name, err)
		}

		s.placed = s.placed[:len(s.placed)-1]
	}

	if s.aside == "" {
		return os.Mkdir(s.work(restoreOldDir), 0o700)
	}

	if err := rename(s.aside, s.work(restoreOldDir)); err != nil {
		return err
	}

	s.committed, s.aside = false, ""

	return nil
}

// oldData is where the data of the workspace is when undo could not finish.
func (s *restoreSwap) oldData() string {
	if s.aside != "" {
		return s.aside
	}

	return s.work(restoreOldDir) + " and " + string(s.dir)
}

// removeWork deletes the working folder. new/ stops being new/ first and old/ goes next, only when it is
// empty: a crash in between never leaves a state that RecoverRestore would read as a restore to complete.
func (s *restoreSwap) removeWork() error {
	if there, err := entryExists(s.work(restoreNewDir)); err != nil {
		return err
	} else if there {
		if err := rename(s.work(restoreNewDir), s.work(restoreIncomingDir)); err != nil {
			return err
		}
	}

	if err := removeEntry(s.work(restoreOldDir)); err != nil {
		return err
	}

	return retryOnWindows(func() error { return os.RemoveAll(s.work()) })
}

// RecoverRestore finishes or undoes a restore that a crash interrupted, and does nothing when there is none.
// The caller holds the workspace lock. It runs before the database is opened: a start that went on without
// it would find no database and make an empty one while the data is still aside.
func RecoverRestore(dir Dir) error {
	s := &restoreSwap{dir: dir, now: time.Now}

	if there, err := entryExists(s.work()); err != nil || !there {
		return err
	}

	// old/ first: while it exists the restore did not commit and its content goes back; new/ alone is a
	// restore that committed and only has to be completed.
	for _, name := range []string{restoreOldDir, restoreNewDir} {
		there, err := entryExists(s.work(name))
		if err != nil {
			return err
		}

		if !there {
			continue
		}

		if _, err := s.moveAll(s.work(name), "recover"); err != nil {
			return fmt.Errorf(
				"workspace: a restore was interrupted and cannot be completed yet; nothing was deleted, the "+
					"rest of the data is in %s: %w", s.work(name), err,
			)
		}

		break
	}

	// The workspace is whole: files that cannot be removed now do not stop a start.
	_ = s.removeWork()

	return nil
}

// removeEntry removes a file or an empty folder, if it is there. Windows can still list an entry that has just
// left a folder, so the folder is not empty at once.
func removeEntry(path string) error {
	return retryOnWindows(func() error {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}

		return nil
	})
}

// rename is os.Rename that waits a moment on Windows for a scanner that holds a file of the folder.
func rename(from, to string) error {
	return retryOnWindows(func() error { return os.Rename(from, to) })
}
