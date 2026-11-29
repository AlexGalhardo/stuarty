package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// lookProgram finds a program of a local agent: the search path of the server first, as exec.LookPath does
// (which tries every extension of PATHEXT on Windows), then the folders where the installers of these agents put
// a shim that is often not on the path of a desktop application (npm, bun and scoop on Windows, the folders of
// the user on the other systems). It returns the absolute path of a regular file (SDD-017 sections 3 and 14.5).
func lookProgram(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err == nil {
		return path, nil
	}

	home, _ := os.UserHomeDir()

	for _, dir := range extraSearchDirs(runtime.GOOS, home, os.Getenv) {
		for _, ext := range shimExtensions(runtime.GOOS) {
			candidate := filepath.Join(dir, name+ext)

			if info, serr := os.Stat(candidate); serr == nil && runnable(runtime.GOOS, info.Mode()) {
				return candidate, nil
			}
		}
	}

	return "", err
}

// runnable reports whether a file can be a program: a regular file, with an execute bit where the system has one
// (on Windows the extension is what says it).
func runnable(goos string, mode os.FileMode) bool {
	return mode.IsRegular() && (goos == "windows" || mode.Perm()&0o111 != 0)
}

// shimExtensions are the extensions a program may have on a system: a Windows shim is a .cmd, .exe, .bat or .com.
func shimExtensions(goos string) []string {
	if goos == "windows" {
		return []string{".exe", ".cmd", ".bat", ".com"}
	}

	return []string{""}
}

// extraSearchDirs are the folders searched after the path, for a system and a home folder. They hold the
// executables of the person, never a folder that another user can write to. A variable that is not set adds
// nothing: joined to a name it would be a relative folder, searched in the working directory of the server.
func extraSearchDirs(goos, home string, getenv func(string) string) []string {
	var dirs []string

	add := func(parts ...string) { dirs = append(dirs, parts...) }

	if goos == "windows" {
		if roaming := getenv("APPDATA"); roaming != "" {
			add(filepath.Join(roaming, "npm"))
		}

		if local := getenv("LOCALAPPDATA"); local != "" {
			add(filepath.Join(local, "Programs"))
		}

		if home != "" {
			add(filepath.Join(home, "scoop", "shims"), filepath.Join(home, ".bun", "bin"),
				filepath.Join(home, ".local", "bin"), filepath.Join(home, "AppData", "Roaming", "npm"))
		}

		return dirs
	}

	if home != "" {
		add(filepath.Join(home, ".local", "bin"), filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, ".npm-global", "bin"), filepath.Join(home, ".cargo", "bin"))
	}

	add("/opt/homebrew/bin", "/usr/local/bin")

	return dirs
}
