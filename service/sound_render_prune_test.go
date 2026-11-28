package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// An edit drops the renders of the revision before it, but a request that rendered one a moment earlier still
// reads its files: only the files older than the grace go, and the render being made is never touched.
func TestPruneSoundRendersKeepsWhatWasJustRendered(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	old := time.Now().Add(-time.Minute)

	for name, mod := range map[string]time.Time{
		"aaaa.f32": old, "aaaa.wav": old, "aaaa.json": old, // a stale render
		"bbbb.f32": time.Now(), "bbbb.wav": time.Now(), // rendered a moment ago, still being read
		"cccc.mix": old, // the render of the revision being made
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}

	pruneSoundRenders(dir, "cccc", renderGrace)

	left := map[string]bool{}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	for _, e := range entries {
		left[e.Name()] = true
	}

	for name, want := range map[string]bool{
		"aaaa.f32": false, "aaaa.wav": false, "aaaa.json": false, "bbbb.f32": true, "bbbb.wav": true, "cccc.mix": true,
	} {
		if left[name] != want {
			t.Errorf("%s kept = %v, want %v", name, left[name], want)
		}
	}

	removeSoundRender(dir, "cccc")

	if _, err := os.Stat(filepath.Join(dir, "cccc.mix")); err == nil {
		t.Error("a half-written render was not removed")
	}

	if _, err := os.Stat(filepath.Join(dir, "bbbb.wav")); err != nil {
		t.Error("another render was removed with it")
	}

	// A folder that is not there is nothing to prune.
	pruneSoundRenders(filepath.Join(dir, "missing"), "", renderGrace)
}
