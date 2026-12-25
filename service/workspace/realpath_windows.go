package workspace

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// realPath is the path of a folder with every link resolved, as the system reports it for the open folder.
// filepath.EvalSymlinks is not enough: since Go 1.23 it leaves a junction as it is.
func realPath(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}

	defer func() { _ = f.Close() }()

	buf := make([]uint16, windows.MAX_LONG_PATH)

	n, err := windows.GetFinalPathNameByHandle(windows.Handle(f.Fd()), &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return "", err
	}

	real := windows.UTF16ToString(buf[:n])

	share, network := strings.CutPrefix(real, `\\?\UNC\`)
	if !network {
		return strings.TrimPrefix(real, `\\?\`), nil
	}

	// A drive letter that the person mapped to a share is their own choice; a local folder that is a link to
	// one would write the backup to the network without saying so.
	if !remoteDrive(path) {
		return "", errNetworkTarget
	}

	return `\\` + share, nil
}

func remoteDrive(path string) bool {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`)

	return err == nil && windows.GetDriveType(root) == windows.DRIVE_REMOTE
}
