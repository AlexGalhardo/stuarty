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
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	pendingRestoreDir   = ".pending-restore"
	backupErrorLogRel   = "logs/backup-errors.log"
	restoreReplaced     = "replaced-restore-*"
	failedRestorePrefix = pendingRestoreDir + "-failed-"
	maxRestoreFiles     = 50_000
	maxRestoreBytes     = 32 << 30 // the ceiling of a project bundle (service/bundle_import.go)
	maxManifestBytes    = 64 << 20 // manifest.json and SHA256SUMS are read whole in memory

	// MaxDeflateRatio is the most that deflate can compress: 258 bytes in 2 bits. Silent audio and the
	// empty pages of a database come close to it (Go reaches 1012 on zeros), so a lower ceiling refuses real
	// archives. Above it the archive lies about its sizes or its entries share the same compressed bytes.
	MaxDeflateRatio     = 1032
	maxRestoreBombRatio = MaxDeflateRatio
	restoreBombFloor    = 1 << 20
)

// Export ceilings match StageRestoreZip so BackupZip never produces a "verified" archive that restore refuses.
// Kept as variables so tests can exercise the ceiling refusal without writing 50,001 files or 32 GiB.
var (
	exportMaxFiles         = maxRestoreFiles
	exportMaxBytes         = int64(maxRestoreBytes)
	exportMaxManifestBytes = int64(maxManifestBytes)
)

// staging lets one restore be staged at a time: each needs the space of a whole workspace, and the last step
// replaces the restore that was waiting. It is a channel so that a caller who gives up stops waiting.
var staging = make(chan struct{}, 1)

type backupErrorRecord struct {
	At        string `json:"at"`
	Operation string `json:"operation"`
	Error     string `json:"error"`
}

// LogBackupError appends a timestamped JSONL error record to <workspace>/logs/backup-errors.log
// so backup/restore failures are always preserved on disk for user feedback and GitHub issues. People attach
// that file to a public issue, so the folders of the person and anything that looks like a credential are left
// out; folders names the others that the error may hold, such as the one of the archive.
func LogBackupError(dir Dir, operation string, err error, folders ...string) {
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
		Error:     redactBackupError(err.Error(), dir, folders),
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

// credentialPattern is the shape of the credentials that Stuarty makes or holds.
var credentialPattern = regexp.MustCompile(
	`(?i)\b(vv[lk]_[0-9a-z_-]{8,}|sk-[\w-]{8,}|gh[a-z]_\w{16,}|base64:[0-9a-z+/=]{16,}|bearer\s+\S+)`,
)

// redactBackupError replaces the folders of the person, in every way an error spells them, by a name that says
// which one it was, and the credentials.
func redactBackupError(text string, dir Dir, folders []string) string {
	type place struct{ path, name string }

	places := []place{{string(dir), "<workspace>"}}
	for _, f := range folders {
		places = append(places, place{f, "<folder>"})
	}

	if home, err := os.UserHomeDir(); err == nil {
		places = append(places, place{home, "<home>"})
	}

	for _, p := range places {
		if final, err := filepath.EvalSymlinks(p.path); err == nil && final != p.path {
			places = append(places, place{final, p.name})
		}
	}

	// The longest first: the workspace is usually inside the home folder.
	slices.SortStableFunc(places, func(a, b place) int { return len(b.path) - len(a.path) })

	for _, p := range places {
		clean := filepath.Clean(p.path)
		if p.path == "" || filepath.Dir(clean) == clean {
			continue // a root names nobody
		}

		slashed := filepath.ToSlash(clean)
		for _, spelling := range []string{clean, strings.ReplaceAll(clean, `\`, `\\`), slashed} {
			// Folded, because Windows and macOS accept a path in any case.
			text = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(spelling)).ReplaceAllLiteralString(text, p.name)
		}
	}

	return credentialPattern.ReplaceAllLiteralString(text, "<credential>")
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
			LogBackupError(o.Dir, "backup_export", retErr, filepath.Dir(o.Out))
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

	if err := checkZipExportCeilings(stageDir); err != nil {
		return nil, err
	}

	// A name of its own: the person may have a file called like the destination with another ending.
	tmp, err := os.CreateTemp(filepath.Dir(dest), "."+filepath.Base(dest)+".*.tmp")
	if err != nil {
		return nil, fmt.Errorf("workspace: open backup archive: %w", err)
	}

	tmpZip := tmp.Name()

	if err := RestrictFile(tmpZip); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpZip)

		return nil, err
	}

	if err := packDirToZip(ctx, stageDir, tmp); err != nil {
		_ = os.Remove(tmpZip)

		return nil, err
	}

	info, err := os.Stat(tmpZip)
	if err != nil {
		_ = os.Remove(tmpZip)

		return nil, err
	}

	if err := rename(tmpZip, dest); err != nil {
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

// checkZipExportCeilings refuses to pack a staged backup that exceeds the file count, total byte, or manifest
// ceilings enforced by StageRestoreZip, pointing the caller to folder-based `workspace:backup` instead.
func checkZipExportCeilings(stageDir string) error {
	var (
		fileCount  int
		totalBytes int64
	)

	err := filepath.WalkDir(stageDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(stageDir, p)
		if err != nil {
			return err
		}

		name := filepath.ToSlash(rel)
		size := info.Size()

		if (name == ManifestFile || name == SumsFile) && size > exportMaxManifestBytes {
			return fmt.Errorf(
				"workspace: %s (%d bytes) exceeds the zip backup manifest limit (%d bytes); "+
					"use `stuarty workspace:backup` to back up to a folder instead",
				name, size, exportMaxManifestBytes,
			)
		}

		fileCount++
		if fileCount > exportMaxFiles {
			return fmt.Errorf(
				"workspace: backup holds more than %d files, above the zip backup limit; "+
					"use `stuarty workspace:backup` to back up to a folder instead",
				exportMaxFiles,
			)
		}

		totalBytes += size
		if totalBytes > exportMaxBytes {
			return fmt.Errorf(
				"workspace: backup exceeds the zip backup size limit (%d bytes); "+
					"use `stuarty workspace:backup` to back up to a folder instead",
				exportMaxBytes,
			)
		}

		return nil
	})

	return err
}

// packDirToZip writes the files of srcDir as a zip to f, and closes f.
func packDirToZip(ctx context.Context, srcDir string, f *os.File) error {
	root, err := os.OpenRoot(srcDir)
	if err != nil {
		_ = f.Close()

		return fmt.Errorf("workspace: open backup root: %w", err)
	}
	defer func() { _ = root.Close() }()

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
			LogBackupError(dir, "backup_restore_stage", retErr, filepath.Dir(zipPath))
		}
	}()

	if zipPath == "" {
		return nil, errors.New("workspace: restore needs a backup archive path")
	}

	select {
	case staging <- struct{}{}:
		defer func() { <-staging }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	zr, err := openArchive(zipPath)
	if err != nil {
		return nil, err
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

	free, err := FreeBytes(tmpBase)
	if err != nil {
		return nil, fmt.Errorf("workspace: read the free disk space: %w", err)
	}

	if err := checkRestoreSpace(zr.File, free); err != nil {
		return nil, err
	}

	if err := extractArchiveToStage(ctx, zr, stageDir); err != nil {
		return nil, err
	}

	manifest, err = VerifyBackup(stageDir)
	if err != nil {
		return nil, err
	}

	if err := replacePending(dir, stageDir); err != nil {
		return nil, fmt.Errorf("workspace: stage pending restore: %w", err)
	}

	cleanup = false

	return manifest, nil
}

// replacePending makes stageDir the restore that waits for the next start. The one that waited is moved away
// first and comes back when the new one cannot take its place.
func replacePending(dir Dir, stageDir string) error {
	pending := dir.Path(pendingRestoreDir)

	waiting, err := entryExists(pending)
	if err != nil {
		return err
	}

	if !waiting {
		return rename(stageDir, pending)
	}

	holder, err := os.MkdirTemp(dir.Path("tmp"), restoreReplaced)
	if err != nil {
		return err
	}

	old := filepath.Join(holder, "old")
	if err := rename(pending, old); err != nil {
		return errors.Join(err, os.Remove(holder))
	}

	if err := rename(stageDir, pending); err != nil {
		if back := rename(old, pending); back != nil {
			return fmt.Errorf("%w; the restore that was waiting is in %s: %w", err, old, back)
		}

		return errors.Join(err, os.Remove(holder))
	}

	_ = os.RemoveAll(holder)

	return nil
}

// openArchive opens a .zip backup and checks what its directory declares, before anything is written.
func openArchive(zipPath string) (*zip.ReadCloser, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot open zip archive: %w", ErrBackupInvalid, err)
	}

	info, err := os.Stat(zipPath)
	if err == nil {
		err = checkArchive(zr.File, info.Size())
	}

	if err != nil {
		_ = zr.Close()

		return nil, err
	}

	return zr, nil
}

// checkArchive refuses an archive whose declared sizes no honest archive has. Extraction then holds every
// entry to its declared size: archive/zip stops at the first byte past it.
func checkArchive(files []*zip.File, archiveSize int64) error {
	var total uint64

	seen := make(map[string]bool, len(files))

	for _, zf := range files {
		size := zf.UncompressedSize64

		switch {
		case seen[zf.Name]:
			return fmt.Errorf("%w: archive holds %q twice", ErrBackupInvalid, zf.Name)
		case (zf.Name == ManifestFile || zf.Name == SumsFile) && size > maxManifestBytes:
			return fmt.Errorf("%w: %s is larger than any manifest", ErrBackupInvalid, zf.Name)
		case size > maxRestoreBytes || total+size > maxRestoreBytes:
			return fmt.Errorf("%w: archive exceeds maximum restore size", ErrBackupInvalid)
		case implausibleRatio(size, zf.CompressedSize64):
			return fmt.Errorf("%w: %q has an impossible compression ratio", ErrBackupInvalid, zf.Name)
		}

		seen[zf.Name] = true
		total += size
	}

	// Entries that share the same compressed bytes are each plausible and together are not.
	if implausibleRatio(total, uint64(max(archiveSize, 0))) {
		return fmt.Errorf("%w: the archive has an impossible compression ratio", ErrBackupInvalid)
	}

	return nil
}

func implausibleRatio(size, compressed uint64) bool {
	return size > restoreBombFloor && size/maxRestoreBombRatio > compressed
}

// checkRestoreSpace wants room for the files of the archive and for the second copy that Restore makes of
// everything but the originals, which it links.
func checkRestoreSpace(files []*zip.File, free uint64) error {
	var need uint64

	for _, zf := range files {
		need += zf.UncompressedSize64
		if !strings.HasPrefix(zf.Name, "store/") {
			need += zf.UncompressedSize64
		}
	}

	if need > free {
		return fmt.Errorf(
			"workspace: restoring this backup needs %d MiB of free disk space and there are %d MiB",
			need>>20+1, free>>20,
		)
	}

	return nil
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

	if !zf.Mode().IsRegular() {
		return "", "", fmt.Errorf("%w: %q is a link or a special file", ErrBackupInvalid, zf.Name)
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

	if err := RestrictFile(out.Name()); err != nil {
		_ = out.Close()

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

// ApplyPendingRestoreOptions configures ApplyPendingRestoreWith.
type ApplyPendingRestoreOptions struct {
	VerifyVault    func(vaultPath string) error
	VerifyDatabase func(dbPath string) error
}

// ApplyPendingRestore applies a previously staged backup (.pending-restore/) before SQLite opens the workspace
// database, and first finishes a restore that a crash interrupted. The data of the workspace moves to
// replaced-<timestamp>/. verifyVault is the one of RestoreOptions: a backup with a vault needs it. Returns
// (nil, nil) when no restore is pending.
//
// A restore that fails leaves the workspace as it was and is set aside in .pending-restore-failed-<timestamp>/,
// so the next start opens the workspace instead of failing again. One that was only cancelled (the application
// was closed while it copied) stays pending.
func ApplyPendingRestore(
	ctx context.Context, dir Dir, verifyVault func(vaultPath string) error,
) (result *RestoreResult, retErr error) {
	return applyPending(ctx, dir, RestoreOptions{VerifyVault: verifyVault})
}

// ApplyPendingRestoreWith is ApplyPendingRestore with additional verification callbacks (such as VerifyDatabase
// to validate SQLite integrity and migration version before moving live workspace data).
func ApplyPendingRestoreWith(
	ctx context.Context, dir Dir, o ApplyPendingRestoreOptions,
) (result *RestoreResult, retErr error) {
	return applyPending(ctx, dir, RestoreOptions{
		VerifyVault:    o.VerifyVault,
		VerifyDatabase: o.VerifyDatabase,
	})
}

func applyPending(ctx context.Context, dir Dir, o RestoreOptions) (result *RestoreResult, retErr error) {
	defer func() {
		if retErr != nil {
			LogBackupError(dir, "backup_restore_apply", retErr)
		}
	}()

	if err := RecoverRestore(dir); err != nil {
		return nil, err
	}

	pending := dir.Path(pendingRestoreDir)
	if there, err := entryExists(pending); err != nil || !there {
		return nil, err
	}

	o.Dir, o.From, o.Replace, o.Now = dir, pending, true, time.Now

	res, err := Restore(ctx, o)
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}

		failed, setErr := setFailedAside(dir)
		if setErr != nil {
			return nil, fmt.Errorf(
				"%w; the backup could not be set aside and is tried again at the next start: %w",
				err,
				setErr,
			)
		}

		return nil, fmt.Errorf(
			"the backup was not restored: %w; the next start opens the workspace without it (the files of the backup are in %s)",
			err,
			failed,
		)
	}

	if err := dropPending(dir); err != nil {
		return nil, fmt.Errorf(
			"workspace: the backup is restored, and %s has to be deleted before the next start or it is restored again: %w",
			pending,
			err,
		)
	}

	return res, nil
}

// setFailedAside renames the pending restore so that no start tries it again. Only the last one is kept: the
// person has the archive it came from.
func setFailedAside(dir Dir) (string, error) {
	earlier, err := filepath.Glob(dir.Path(failedRestorePrefix + "*"))
	if err != nil {
		return "", err
	}

	for _, old := range earlier {
		_ = os.RemoveAll(old)
	}

	failed := dir.Path(failedRestorePrefix + time.Now().UTC().Format("20060102T150405.000Z"))

	return failed, rename(dir.Path(pendingRestoreDir), failed)
}

// dropPending removes the restore that was applied. The rename decides: a folder that is half deleted under its
// own name would be tried, and fail, at the next start, and a whole one would replace the work made since.
func dropPending(dir Dir) error {
	if err := os.MkdirAll(dir.Path("tmp"), 0o700); err != nil {
		return err
	}

	holder, err := os.MkdirTemp(dir.Path("tmp"), restoreReplaced)
	if err != nil {
		return err
	}

	if err := rename(dir.Path(pendingRestoreDir), filepath.Join(holder, "applied")); err != nil {
		return errors.Join(err, os.Remove(holder))
	}

	_ = os.RemoveAll(holder)

	return nil
}
