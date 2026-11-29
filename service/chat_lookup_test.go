package service

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestExtraSearchDirsNameTheFoldersOfTheInstallers(t *testing.T) {
	t.Parallel()

	roaming, local, userHome := filepath.FromSlash("C:/U/AppData/Roaming"), filepath.FromSlash("C:/U/AppData/Local"),
		filepath.FromSlash("C:/U")
	env := func(k string) string { return map[string]string{"APPDATA": roaming, "LOCALAPPDATA": local}[k] }

	win := extraSearchDirs("windows", userHome, env)
	for _, want := range []string{
		filepath.Join(roaming, "npm"), filepath.Join(userHome, "scoop", "shims"), filepath.Join(userHome, ".bun", "bin"),
	} {
		if !slices.Contains(win, want) {
			t.Errorf("windows folders %v lack %s", win, want)
		}
	}

	if slices.Contains(win, filepath.FromSlash("/usr/local/bin")) {
		t.Error("a Windows search must not name Unix folders")
	}

	home := filepath.FromSlash("/home/u")
	unix := extraSearchDirs("linux", home, func(string) string { return "" })

	if !slices.Contains(unix, filepath.Join(home, ".local", "bin")) || !slices.Contains(unix, "/usr/local/bin") {
		t.Errorf("unix folders: %v", unix)
	}

	if exts := shimExtensions("windows"); !slices.Contains(exts, ".cmd") || !slices.Contains(exts, ".exe") {
		t.Errorf("a Windows shim is .cmd or .exe: %v", exts)
	}

	if exts := shimExtensions("linux"); len(exts) != 1 || exts[0] != "" {
		t.Errorf("a Unix program has no extension: %v", exts)
	}
}

// With no variable set, no folder is relative: a relative one would be searched in the working directory of the
// server, where a program of somebody else may be.
func TestSecurity_T72_AnUnsetVariableAddsNoRelativeFolderToTheSearch(t *testing.T) {
	t.Parallel()

	none := func(string) string { return "" }

	if dirs := extraSearchDirs("windows", "", none); len(dirs) != 0 {
		t.Errorf("with no variable and no home there is nothing to search: %v", dirs)
	}

	for _, dir := range extraSearchDirs("linux", "", none) {
		if !strings.HasPrefix(filepath.ToSlash(dir), "/") {
			t.Errorf("the folder %q is relative", dir)
		}
	}
}

func TestRunnableNeedsARegularFileAndAnExecuteBitOutsideWindows(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		goos string
		mode os.FileMode
		want bool
	}{
		{"windows", 0o644, true},
		{"linux", 0o755, true},
		{"linux", 0o644, false},
		{"windows", os.ModeDir | 0o755, false},
		{"darwin", os.ModeDir | 0o755, false},
	} {
		if got := runnable(tc.goos, tc.mode); got != tc.want {
			t.Errorf("runnable(%s, %v) = %v, want %v", tc.goos, tc.mode, got, tc.want)
		}
	}
}

func TestLookProgramFindsAShimOutsideThePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", t.TempDir())

	dir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	name := "stuarty-test-agent"
	file := filepath.Join(dir, name+shimExtensions(runtime.GOOS)[0])

	if err := os.WriteFile(file, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := lookProgram(name)
	if err != nil || got != file {
		t.Fatalf("lookProgram = %q, %v; want %q", got, err, file)
	}

	if _, err := lookProgram("stuarty-no-such-agent"); err == nil {
		t.Fatal("a program that is nowhere must be an error")
	}
}

// D-164 question 4: a plan token of Sign in with ChatGPT never runs a chat; a key of OpenAI, and the key that
// the sign-in of OpenRouter issues, do.
func TestSecurity_T207_ASignInWithChatGPTNeverRunsAChat(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		kind     string
		signedIn bool
		want     bool
	}{
		{"openai", true, true},
		{"openai", false, false},
		{"openrouter", true, false},
		{"openrouter", false, false},
		{"anthropic", false, false},
	} {
		if got := refusesChat(tc.kind, tc.signedIn); got != tc.want {
			t.Errorf("refusesChat(%q, %v) = %v, want %v", tc.kind, tc.signedIn, got, tc.want)
		}
	}
}
