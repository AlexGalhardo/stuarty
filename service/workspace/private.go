package workspace

import (
	"fmt"
	"os"
	"path/filepath"
)

// CheckPrivateFile reports whether path is a regular file that only its owner reads (on Windows also SYSTEM and
// Administrators, SDD-007 section 3.2), and says what is wrong when it is not.
func CheckPrivateFile(path string) error { return checkTokenFile(path) }

// WritePrivate replaces path with data, readable by its owner only from the first byte. A crash leaves the old
// file or the new one.
func WritePrivate(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("workspace: %w", err)
	}

	tmp := f.Name()

	err = RestrictFile(tmp)
	if err == nil {
		_, err = f.Write(data)
	}

	if err == nil {
		err = f.Sync()
	}

	if cerr := f.Close(); err == nil {
		err = cerr
	}

	if err == nil {
		err = rename(tmp, path)
	}

	if err != nil {
		_ = os.Remove(tmp)

		return fmt.Errorf("workspace: write %s: %w", filepath.Base(path), err)
	}

	return nil
}
