package service

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestExtraSearchDirsNameTheFoldersOfTheInstallers(t *testing.T) {
	t.Parallel()

	env := func(k string) string {
		return map[string]string{"APPDATA": `C:\U\AppData\Roaming`, "LOCALAPPDATA": `C:\U\AppData\Local`}[k]
	}

	win := extraSearchDirs("windows", `C:\U`, env)
	for _, want := range []string{
		filepath.Join(`C:\U\AppData\Roaming`, "npm"), filepath.Join(`C:\U`, "scoop", "shims"), filepath.Join(`C:\U`, ".bun", "bin"),
	} {
		if !slices.Contains(win, want) {
			t.Errorf("windows folders %v lack %s", win, want)
		}
	}

	if slices.Contains(win, "/usr/local/bin") {
		t.Error("a Windows search must not name Unix folders")
	}

	unix := extraSearchDirs("linux", "/home/u", func(string) string { return "" })
	if !slices.Contains(unix, filepath.Join("/home/u", ".local", "bin")) || !slices.Contains(unix, "/usr/local/bin") {
		t.Errorf("unix folders: %v", unix)
	}

	if exts := shimExtensions("windows"); !slices.Contains(exts, ".cmd") || !slices.Contains(exts, ".exe") {
		t.Errorf("a Windows shim is .cmd or .exe: %v", exts)
	}

	if exts := shimExtensions("linux"); len(exts) != 1 || exts[0] != "" {
		t.Errorf("a Unix program has no extension: %v", exts)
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
