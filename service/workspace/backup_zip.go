package workspace

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	pendingRestoreDir = ".pending-restore"
	backupErrorLogRel = "logs/backup-errors.log"
	maxRestoreFiles   = 50_000
	maxRestoreBytes   = 10 << 30 // 10 GiB safety ceiling against zip bombs
)

type backupErrorRecord struct {
	At        string `json:"at"`
	Operation string `json:"operation"`
	Error     string `json:"error"`
}

// LogBackupError appends a timestamped JSONL error record to <workspace>/logs/backup-errors.log
// so backup/restore failures are always preserved on disk for user feedback and GitHub issues.
func LogBackupError(dir Dir, operation string, err error) {
	if err == nil || string(dir) == "" {
		return
	}

	logPath := dir.Path(filepath.FromSlash(backupErrorLogRel))
	if mkErr := os.MkdirAll(filepath.Dir(logPath), 0o700); mkErr != nil {
		return
	}

	rec := backupErrorRecord{
		At:        time.Now().UTC().Format(time.RFC3339),
		Operation: operation,
		Error:     err.Error(),
	}

	line, mErr := json.Marshal(rec)
	if mErr != nil {
		return
	}

	f, openErr := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if openErr != nil {
		return
	}

	_, _ = f.Write(append(line, '\n'))
	_ = f.Close()
}

// ZipBackupSummary describes a portable .zip workspace backup created by BackupZip.
type ZipBackupSummary struct {
	Path      string `json:"path"`
	Files     int    `json:"files"`
	Bytes     int64  `json:"bytes"`
	CreatedAt string `json:"created_at"`
}

// BackupZip creates a verified, self-contained .zip archive of the workspace (consistent SQLite
// snapshot + vault + store/library/fonts/providers + manifest.json + SHA256SUMS) at o.Out.
// The archive is written to a sibling temporary file and renamed atomically so a half-written
// backup never replaces an existing file.
func BackupZip(ctx context.Context, o BackupOptions) (summary *ZipBackupSummary, retErr error) {
	defer func() {
		if retErr != nil {
			LogBackupError(o.Dir, "backup_export", retErr)
		}
	}()

	if o.Out == "" {
		return nil, errors.New("workspace: backup zip needs a destination file path")
	}

	dest, err := filepath.Abs(o.Out)
	if err != nil {
		return nil, fmt.Errorf("workspace: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return nil, fmt.Errorf("workspace: create backup destination folder: %w", err)
	}

	tmpBase := o.Dir.Path("tmp")
	if err := os.MkdirAll(tmpBase, 0o700); err != nil {
		return nil, fmt.Errorf("workspace: create tmp folder: %w", err)
	}

	stageDir, err := os.MkdirTemp(tmpBase, "backup-zip-*")
	if err != nil {
		return nil, fmt.Errorf("workspace: create staging folder: %w", err)
	}

	defer func() { _ = os.RemoveAll(stageDir) }()

	stageOpts := o
	stageOpts.Out = stageDir

	manifest, err := Backup(ctx, stageOpts)
	if err != nil {
		return nil, err
	}

	tmpZip := dest + ".tmp"
	_ = os.Remove(tmpZip)

	if err := packDirToZip(ctx, stageDir, tmpZip); err != nil {
		_ = os.Remove(tmpZip)

		return nil, err
	}

	info, err := os.Stat(tmpZip)
	if err != nil {
		_ = os.Remove(tmpZip)

		return nil, err
	}

	if err := os.Rename(tmpZip, dest); err != nil {
		_ = os.Remove(tmpZip)

		return nil, fmt.Errorf("workspace: move backup archive into place: %w", err)
	}

	return &ZipBackupSummary{
		Path:      dest,
		Files:     len(manifest.Files),
		Bytes:     info.Size(),
		CreatedAt: manifest.CreatedAt,
	}, nil
}

func packDirToZip(ctx context.Context, srcDir, destZip string) error {
	root, err := os.OpenRoot(srcDir)
	if err != nil {
		return fmt.Errorf("workspace: open backup root: %w", err)
	}
	defer func() { _ = root.Close() }()

	f, err := os.OpenFile(destZip, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("workspace: open backup archive: %w", err)
	}

	zw := zip.NewWriter(f)

	walkErr := filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}

		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}

		hdr.Name = filepath.ToSlash(rel)
		// Store already-compressed media files without wasting CPU, compress DB/JSON/text.
		switch strings.ToLower(path.Ext(hdr.Name)) {
		case ".mp4", ".mov", ".mkv", ".webm", ".mp3", ".m4a", ".aac", ".png", ".jpg", ".jpeg", ".webp", ".woff2":
			hdr.Method = zip.Store
		default:
			hdr.Method = zip.Deflate
		}

		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}

		in, err := root.Open(hdr.Name)
		if err != nil {
			return err
		}

		_, copyErr := io.Copy(w, in)
		closeErr := in.Close()

		if copyErr != nil {
			return copyErr
		}

		return closeErr
	})

	if closeErr := zw.Close(); walkErr == nil {
		walkErr = closeErr
	}

	if syncErr := f.Sync(); walkErr == nil {
		walkErr = syncErr
	}

	if closeErr := f.Close(); walkErr == nil {
		walkErr = closeErr
	}

	return walkErr
}

// StageRestoreZip extracts and cryptographically verifies a portable .zip backup into the
// workspace's pending-restore staging directory. The restore is applied automatically by
// ApplyPendingRestore on the next server startup (before SQLite opens the database).
func StageRestoreZip(ctx context.Context, dir Dir, zipPath string) (manifest *Manifest, retErr error) {
	defer func() {
		if retErr != nil {
			LogBackupError(dir, "backup_restore_stage", retErr)
		}
	}()

	if zipPath == "" {
		return nil, errors.New("workspace: restore needs a backup archive path")
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot open zip archive: %w", ErrBackupInvalid, err)
	}

	defer func() { _ = zr.Close() }()

	tmpBase := dir.Path("tmp")
	if err := os.MkdirAll(tmpBase, 0o700); err != nil {
		return nil, fmt.Errorf("workspace: create tmp folder: %w", err)
	}

	stageDir, err := os.MkdirTemp(tmpBase, "restore-stage-*")
	if err != nil {
		return nil, fmt.Errorf("workspace: create restore staging folder: %w", err)
	}

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stageDir)
		}
	}()

	if err := extractArchiveToStage(ctx, zr, stageDir); err != nil {
		return nil, err
	}

	manifest, err = VerifyBackup(stageDir)
	if err != nil {
		return nil, err
	}

	pending := dir.Path(pendingRestoreDir)
	_ = os.RemoveAll(pending)

	if err := os.Rename(stageDir, pending); err != nil {
		return nil, fmt.Errorf("workspace: stage pending restore: %w", err)
	}

	cleanup = false

	return manifest, nil
}

func extractArchiveToStage(ctx context.Context, zr *zip.ReadCloser, stageDir string) error {
	stageRoot, err := os.OpenRoot(stageDir)
	if err != nil {
		return fmt.Errorf("workspace: open restore staging root: %w", err)
	}

	defer func() { _ = stageRoot.Close() }()

	cleanStage := filepath.Clean(stageDir) + string(os.PathSeparator)

	var totalBytes int64
	var fileCount int

	for _, zf := range zr.File {
		if err := ctx.Err(); err != nil {
			return err
		}

		if zf.FileInfo().IsDir() {
			continue
		}

		fileCount++
		if fileCount > maxRestoreFiles {
			return fmt.Errorf("%w: archive holds more than %d files", ErrBackupInvalid, maxRestoreFiles)
		}

		name, dst, err := validateZipEntry(zf, stageDir, cleanStage)
		if err != nil {
			return err
		}

		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}

		written, err := extractZipEntry(stageRoot, zf, name, maxRestoreBytes-totalBytes)
		if err != nil {
			return err
		}

		totalBytes += written
	}

	return nil
}

func validateZipEntry(zf *zip.File, stageDir, cleanStage string) (string, string, error) {
	if strings.Contains(zf.Name, "..") || filepath.IsAbs(zf.Name) {
		return "", "", fmt.Errorf("%w: path traversal %q is not allowed in archive", ErrBackupInvalid, zf.Name)
	}

	name := filepath.ToSlash(zf.Name)
	if !allowedZipEntry(name) {
		return "", "", fmt.Errorf("%w: unexpected path %q inside archive", ErrBackupInvalid, zf.Name)
	}

	if zf.Mode()&os.ModeSymlink != 0 {
		return "", "", fmt.Errorf("%w: symbolic link %q is not allowed in a backup", ErrBackupInvalid, zf.Name)
	}

	dst := filepath.Clean(filepath.Join(stageDir, filepath.FromSlash(name)))
	if !strings.HasPrefix(dst, cleanStage) {
		return "", "", fmt.Errorf("%w: path %q escapes staging directory", ErrBackupInvalid, zf.Name)
	}

	return name, dst, nil
}

func allowedZipEntry(name string) bool {
	if name == ManifestFile || name == SumsFile {
		return true
	}

	return allowedBackupPath(name)
}

func extractZipEntry(root *os.Root, zf *zip.File, relName string, remaining int64) (int64, error) {
	if remaining < 0 {
		return 0, fmt.Errorf("%w: archive exceeds maximum restore size", ErrBackupInvalid)
	}

	rc, err := zf.Open()
	if err != nil {
		return 0, err
	}

	defer func() { _ = rc.Close() }()

	out, err := root.OpenFile(relName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, err
	}

	n, copyErr := io.Copy(out, io.LimitReader(rc, remaining+1))
	closeErr := out.Close()

	if copyErr != nil {
		return 0, copyErr
	}

	if closeErr != nil {
		return 0, closeErr
	}

	if n > remaining {
		return 0, fmt.Errorf("%w: archive exceeds maximum restore size", ErrBackupInvalid)
	}

	return n, nil
}

// ApplyPendingRestore applies a previously staged backup (.pending-restore/) before SQLite opens
// the workspace database. Existing workspace data is moved aside safely to replaced-<timestamp>/.
// Returns (nil, nil) when no restore is pending.
func ApplyPendingRestore(ctx context.Context, dir Dir) (result *RestoreResult, retErr error) {
	defer func() {
		if retErr != nil {
			LogBackupError(dir, "backup_restore_apply", retErr)
		}
	}()

	pending := dir.Path(pendingRestoreDir)
	if _, err := os.Stat(pending); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	res, err := Restore(ctx, RestoreOptions{
		Dir:          dir,
		From:         pending,
		Replace:      true,
		WithoutVault: false,
		Now:          time.Now,
		// Local-account workspaces seal the vault key inside accounts.vault_key in db.sqlite,
		// so the vault is unlocked with the user's password right after the database is opened.
		VerifyVault: func(string) error { return nil },
	})
	if err != nil {
		return nil, err
	}

	_ = os.RemoveAll(pending)

	return res, nil
}
