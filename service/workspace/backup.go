package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// The format of a workspace backup (SDD-009 section 21.4).
const (
	BackupFormat   = "stuarty-backup"
	BackupVersion  = 1
	ManifestFile   = "manifest.json"
	SumsFile       = "SHA256SUMS"
	backupDBFile   = "db.sqlite"
	backupVaultRel = "vault.json"
)

// backupTrees are the directories of the workspace that hold data a backup keeps. Everything else
// (artifacts, frames, bitmaps, exports, tmp, logs, tools, chat, publish, backups) is rebuilt or is not data.
var backupTrees = []string{"store", "library", "fonts", "providers"}

// ErrBackupInvalid is a backup that cannot be trusted: a missing manifest, a file that is not in it,
// a path outside the allowed trees, or a checksum that does not match.
var ErrBackupInvalid = errors.New("workspace: the backup is not valid")

// ErrNotEmpty is a restore into a workspace that already has data.
var ErrNotEmpty = errors.New("workspace: the workspace already has data")

// ErrVaultKey is a restore whose master key does not open the vault of the backup.
var ErrVaultKey = errors.New("workspace: the master key does not open the vault of this backup")

// BackupFileEntry is one file of a backup.
type BackupFileEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Manifest is manifest.json of a backup. MasterKeyIncluded is always false: a backup never holds the
// master key (ADR-0033).
type Manifest struct {
	Format            string            `json:"format"`
	Version           int               `json:"version"`
	StuartyVersion    string            `json:"stuarty_version"`
	CreatedAt         string            `json:"created_at"`
	MasterKeyIncluded bool              `json:"master_key_included"`
	Files             []BackupFileEntry `json:"files"`
}

// BackupOptions configures Backup.
type BackupOptions struct {
	Dir     Dir    // the workspace; it is not locked, a server may be running
	Out     string // the folder to write: it must not exist or be empty
	Version string // the version of Stuarty that makes the backup
	Now     func() time.Time
	// Snapshot writes a consistent copy of the database at dbPath to dest (store.SnapshotDatabase).
	Snapshot func(ctx context.Context, dbPath, dest string) error
}

// Backup writes a consistent copy of the data of a workspace to o.Out and returns its manifest. The
// database goes first, as a snapshot made through the database itself, then the files, so every file
// the snapshot refers to is there. Files that never change once written (the originals under store/)
// are hard linked when the file system allows it, and copied otherwise.
func Backup(ctx context.Context, o BackupOptions) (*Manifest, error) {
	if o.Now == nil {
		o.Now = time.Now
	}

	if o.Snapshot == nil {
		return nil, errors.New("workspace: backup needs a database snapshot function")
	}

	if err := o.prepareOut(); err != nil {
		return nil, err
	}

	var entries []BackupFileEntry

	db := filepath.Join(o.Out, backupDBFile)
	if err := o.Snapshot(ctx, o.Dir.Path(backupDBFile), db); err != nil {
		return nil, err
	}

	if err := RestrictFile(db); err != nil {
		return nil, err
	}

	e, err := hashFile(db, backupDBFile)
	if err != nil {
		return nil, err
	}

	entries = append(entries, e)

	if src := o.Dir.Path(backupVaultRel); fileExists(src) {
		e, err := copyHashed(src, filepath.Join(o.Out, backupVaultRel), backupVaultRel)
		if err != nil {
			return nil, err
		}

		entries = append(entries, e)
	}

	for _, tree := range backupTrees {
		got, err := backupTree(ctx, o.Dir.Path(tree), filepath.Join(o.Out, tree), tree, tree == "store")
		if err != nil {
			return nil, err
		}

		entries = append(entries, got...)
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })

	m := &Manifest{
		Format: BackupFormat, Version: BackupVersion, StuartyVersion: o.Version,
		CreatedAt: o.Now().UTC().Format(time.RFC3339), Files: entries,
	}

	if err := writeManifest(o.Out, m); err != nil {
		return nil, err
	}

	return m, nil
}

func (o BackupOptions) prepareOut() error {
	if o.Out == "" {
		return errors.New("workspace: backup needs a folder to write to")
	}

	if rel, err := filepath.Rel(
		string(o.Dir),
		o.Out,
	); err == nil && rel != ".." &&
		!strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		for _, tree := range backupTrees {
			if rel == tree || strings.HasPrefix(rel, tree+string(filepath.Separator)) {
				return fmt.Errorf("workspace: the backup folder %s is inside %s/ of the workspace", o.Out, tree)
			}
		}
	}

	if left, err := os.ReadDir(o.Out); err == nil && len(left) > 0 {
		return fmt.Errorf("workspace: the backup folder %s is not empty", o.Out)
	}

	return os.MkdirAll(o.Out, 0o700)
}

func writeManifest(out string, m *Manifest) error {
	raw, err := json.MarshalIndent(m, "", "\t")
	if err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(out, ManifestFile), append(raw, '\n'), 0o600); err != nil {
		return err
	}

	var sums strings.Builder
	for _, f := range m.Files {
		fmt.Fprintf(&sums, "%s  %s\n", f.SHA256, f.Path)
	}

	return os.WriteFile(filepath.Join(out, SumsFile), []byte(sums.String()), 0o600)
}

// backupTree copies the regular files under src to dst (symbolic links and the in-progress folder of the
// store are skipped). With link set a file is hard linked when it can be.
func backupTree(ctx context.Context, src, dst, rel string, link bool) ([]BackupFileEntry, error) {
	var out []BackupFileEntry

	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && p == src {
				return fs.SkipAll
			}

			return err
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		sub, _ := filepath.Rel(src, p)
		if d.IsDir() {
			if d.Name() == ".incoming" {
				return filepath.SkipDir
			}

			return os.MkdirAll(filepath.Join(dst, sub), 0o700)
		}

		if !d.Type().IsRegular() {
			return nil
		}

		name := path.Join(rel, filepath.ToSlash(sub))
		target := filepath.Join(dst, sub)

		var e BackupFileEntry

		// The workspace is the owner's own folder, not a place an attacker writes to.
		if link && os.Link(p, target) == nil { //nolint:gosec // G122: see above
			e, err = hashFile(target, name)
		} else {
			e, err = copyHashed(p, target, name)
		}

		if err != nil {
			return err
		}

		out = append(out, e)

		return nil
	})

	return out, err
}

func fileExists(p string) bool {
	info, err := os.Stat(p)

	return err == nil && info.Mode().IsRegular()
}

func hashFile(p, name string) (BackupFileEntry, error) {
	f, err := os.Open(p)
	if err != nil {
		return BackupFileEntry{}, err
	}

	defer func() { _ = f.Close() }()

	h := sha256.New()

	n, err := io.Copy(h, f)
	if err != nil {
		return BackupFileEntry{}, err
	}

	return BackupFileEntry{Path: name, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

// copyHashed copies src to dst, readable by its owner only, and hashes what it wrote in the same pass, so the checksum is
// the one of the bytes of the copy even when the source changes meanwhile.
func copyHashed(src, dst, name string) (BackupFileEntry, error) {
	in, err := os.Open(src)
	if err != nil {
		return BackupFileEntry{}, err
	}

	defer func() { _ = in.Close() }()

	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return BackupFileEntry{}, err
	}

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return BackupFileEntry{}, err
	}

	if err := RestrictFile(dst); err != nil {
		_ = out.Close()

		return BackupFileEntry{}, err
	}

	h := sha256.New()

	n, err := io.Copy(io.MultiWriter(out, h), in)
	if err != nil {
		_ = out.Close()

		return BackupFileEntry{}, err
	}

	if err := out.Sync(); err != nil {
		_ = out.Close()

		return BackupFileEntry{}, err
	}

	if err := out.Close(); err != nil {
		return BackupFileEntry{}, err
	}

	return BackupFileEntry{Path: name, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

// ReadManifest reads and checks manifest.json of a backup folder: the format, the version and that every
// path is a relative path inside one of the allowed trees.
func ReadManifest(from string) (*Manifest, error) {
	raw, err := os.ReadFile(filepath.Join(from, ManifestFile))
	if err != nil {
		return nil, fmt.Errorf("%w: %s has no %s", ErrBackupInvalid, from, ManifestFile)
	}

	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("%w: %s is not readable: %w", ErrBackupInvalid, ManifestFile, err)
	}

	if m.Format != BackupFormat {
		return nil, fmt.Errorf("%w: %s is not a Stuarty backup", ErrBackupInvalid, from)
	}

	if m.Version != BackupVersion {
		return nil, fmt.Errorf(
			"%w: the backup is version %d and this build reads version %d",
			ErrBackupInvalid,
			m.Version,
			BackupVersion,
		)
	}

	if m.MasterKeyIncluded {
		return nil, fmt.Errorf("%w: a backup never holds the master key", ErrBackupInvalid)
	}

	for _, f := range m.Files {
		if !allowedBackupPath(f.Path) {
			return nil, fmt.Errorf(
				"%w: %s lists the path %q, which a backup never holds",
				ErrBackupInvalid,
				ManifestFile,
				f.Path,
			)
		}
	}

	return &m, nil
}

func allowedBackupPath(p string) bool {
	if p == "" || path.IsAbs(p) || p != path.Clean(p) || strings.ContainsAny(p, "\\:") {
		return false
	}

	if p == backupDBFile || p == backupVaultRel {
		return true
	}

	for _, tree := range backupTrees {
		if strings.HasPrefix(p, tree+"/") && !strings.Contains(p, "..") {
			return true
		}
	}

	return false
}

// VerifyBackup checks every file of a backup folder against its manifest: a regular file, present, the size
// and the SHA-256 as listed, and no file that the manifest does not list.
func VerifyBackup(from string) (*Manifest, error) {
	// First, before any file is opened: a symbolic link would be followed, pointing anywhere, and a pipe
	// would block the read for ever.
	held, err := regularFiles(from)
	if err != nil {
		return nil, err
	}

	m, err := ReadManifest(from)
	if err != nil {
		return nil, err
	}

	listed := map[string]bool{ManifestFile: true, SumsFile: true}
	for _, f := range m.Files {
		listed[f.Path] = true
	}

	for _, rel := range held {
		if !listed[rel] {
			return nil, fmt.Errorf("%w: %s is in the backup but not in its manifest", ErrBackupInvalid, rel)
		}
	}

	if err := verifyFiles(from, m); err != nil {
		return nil, err
	}

	return m, nil
}

// regularFiles lists the files under a backup folder and refuses anything that is not a regular file. It
// opens no file.
func regularFiles(from string) ([]string, error) {
	var out []string

	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("%w: %w", ErrBackupInvalid, err)
		}

		if d.IsDir() {
			return nil
		}

		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}

		rel = filepath.ToSlash(rel)

		if !d.Type().IsRegular() {
			return fmt.Errorf("%w: %s is not a regular file (a link or a special file)", ErrBackupInvalid, rel)
		}

		out = append(out, rel)

		return nil
	})

	return out, err
}

func verifyFiles(root string, m *Manifest) error {
	for _, f := range m.Files {
		got, err := hashFile(filepath.Join(root, filepath.FromSlash(f.Path)), f.Path)
		if err != nil {
			return fmt.Errorf("%w: %s cannot be read: %w", ErrBackupInvalid, f.Path, err)
		}

		if got.Size != f.Size || got.SHA256 != f.SHA256 {
			return fmt.Errorf("%w: the checksum of %s does not match the manifest", ErrBackupInvalid, f.Path)
		}
	}

	return nil
}
