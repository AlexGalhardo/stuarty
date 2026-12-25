package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/AlexGalhardo/stuarty/service/pathguard"
)

// ArchiveUse is what the path of a backup archive is for.
type ArchiveUse int

const (
	// ArchiveWrite is the destination of an export: the file may not exist yet.
	ArchiveWrite ArchiveUse = iota
	// ArchiveRead is the source of a restore: the file must exist.
	ArchiveRead
)

// errNetworkTarget is a local folder that is a link to a network share.
var errNetworkTarget = errors.New("workspace: the folder leads to a network share")

// ArchivePath checks the path of a .zip backup that a person typed or chose, and returns it in its plain
// form. The syntax rules are the ones of an import (pathguard.Clean: absolute, no UNC, device or extended
// path, so nothing here opens a connection, ADR-0032). The file itself may not be a link, and it may not
// lie inside the workspace, however the path spells it: another case, a short name, or a folder above it
// that is a link or a junction. Every refusal is a *pathguard.Error and never holds the path.
func (d Dir) ArchivePath(path string, use ArchiveUse) (string, error) {
	cleaned, err := pathguard.Clean(path, runtime.GOOS)
	if err != nil {
		return "", err
	}

	refuse := func(message, hint string) (string, error) {
		return "", &pathguard.Error{Code: pathguard.CodePathNotAllowed, Message: message, Hint: hint}
	}

	if !strings.EqualFold(filepath.Ext(cleaned), ".zip") {
		return refuse("the backup file must end in .zip.", "Choose a file name that ends in .zip.")
	}

	switch info, err := os.Lstat(cleaned); {
	case err == nil && !info.Mode().IsRegular():
		return refuse("the path is a link, a folder or a special file.", "Choose a plain file.")
	case err != nil && (use == ArchiveRead || !errors.Is(err, fs.ErrNotExist)):
		return "", &pathguard.Error{
			Code: pathguard.CodeFileNotFound, Message: "the backup file does not exist or cannot be read.",
			Hint: "Check the path and the permissions of the file.",
		}
	}

	folder, err := realFolder(filepath.Dir(cleaned))
	if err != nil {
		if errors.Is(err, errNetworkTarget) {
			return refuse("the folder is a link to a network share.", "Choose a folder on this computer.")
		}

		return refuse("the folder cannot be opened.", "Check that the drive and the folder exist.")
	}

	inside, err := d.holds(folder)
	if err != nil {
		return "", err
	}

	if inside {
		return refuse("the backup file cannot be inside the workspace.", "Choose a folder outside the workspace.")
	}

	return cleaned, nil
}

// realFolder is the real path of the deepest folder of path that exists: the folders below it are the
// ones an export would create. A name that exists and leads nowhere (a dangling link) is an error.
func realFolder(path string) (string, error) {
	for {
		_, err := os.Stat(path)
		if err == nil {
			return realPath(path)
		}

		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}

		if _, lerr := os.Lstat(path); lerr == nil {
			return "", err
		}

		parent := filepath.Dir(path)
		if parent == path {
			return "", err
		}

		path = parent
	}
}

// holds reports whether folder, a real path, is the workspace or lies under it. It compares the folders
// themselves and not their names, so the case of the letters does not matter where the volume ignores it.
func (d Dir) holds(folder string) (bool, error) {
	root, err := os.Stat(string(d))
	if err != nil {
		return false, err
	}

	for {
		if info, err := os.Stat(folder); err == nil && os.SameFile(root, info) {
			return true, nil
		}

		parent := filepath.Dir(folder)
		if parent == folder {
			return false, nil
		}

		folder = parent
	}
}
