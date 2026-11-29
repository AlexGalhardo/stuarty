//go:build windows

package agenthost

import (
	"errors"

	"golang.org/x/sys/windows"
)

// isBusy reports whether Windows refused the open because another program holds the file without
// sharing it (a sharing or a lock violation). The file is there and will be readable later.
func isBusy(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
