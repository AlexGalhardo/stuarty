//go:build !windows

package workspace

import "path/filepath"

// realPath is the path of a folder with every link resolved.
func realPath(path string) (string, error) { return filepath.EvalSymlinks(path) }
