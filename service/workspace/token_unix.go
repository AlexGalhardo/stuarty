//go:build !windows

package workspace

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// restrictTokenFile has nothing to add: the file was created with mode 0600.
func restrictTokenFile(string) error { return nil }

// RestrictFile makes a file readable and writable by its owner only (SDD-007 section 3.2). A file system that
// keeps no permissions (a USB stick with exFAT, some network mounts) has nothing to set, and that is no error.
func RestrictFile(path string) error {
	err := os.Chmod(path, 0o600)
	if err == nil || errors.Is(err, errors.ErrUnsupported) {
		return nil
	}

	// The owner of a file may always change its mode where modes exist: a refusal to the owner is the file
	// system saying that it has none.
	if fi, serr := os.Stat(path); serr == nil && errors.Is(err, os.ErrPermission) {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) == os.Geteuid() {
			return nil
		}
	}

	return fmt.Errorf("workspace: make a file private to its owner: %w", err)
}

// checkTokenFile requires a regular file (not a symlink) owned by the
// effective user with no group or other access (SDD-007 section 3.2).
func checkTokenFile(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%w: %s is not a regular file", ErrTokenPermissions, path)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Geteuid() {
		return fmt.Errorf("%w: %s is owned by another user", ErrTokenPermissions, path)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%w: mode is %04o; run: chmod 600 %s", ErrTokenPermissions, fi.Mode().Perm(), path)
	}
	return nil
}
