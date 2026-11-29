package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// renderFiles writes files with the time they were last written.
func renderFiles(t *testing.T, dir string, files map[string]time.Time) {
	t.Helper()

	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}

	for name, mod := range files {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
}

func checkFiles(t *testing.T, dir string, want map[string]bool) {
	t.Helper()

	for name, kept := range want {
		if _, err := os.Stat(filepath.Join(dir, name)); (err == nil) != kept {
			t.Errorf("%s kept = %v, want %v", name, err == nil, kept)
		}
	}
}

// An edit drops the renders of the revision before it, but a request that asked for one a moment earlier still
// reads its files: only the renders older than the grace go, each whole, and neither the render being made nor the
// one of the current revision is ever touched.
func TestPruneSoundRendersKeepsWhatIsStillRead(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	now := time.Now()
	old := now.Add(-time.Minute)

	renderFiles(t, dir, map[string]time.Time{
		"aaaa.f32": old, "aaaa.wav": old, "aaaa.json": old, // a stale render
		"bbbb.f32": old, "bbbb.wav": now, // finished a moment ago: its first file is older
		"cccc.mix": old,                  // the render being made
		"dddd.f32": old, "dddd.wav": old, // made long ago, asked for a moment ago
		"eeee.f32": old, "eeee.wav": old, // the render of the current revision, which a player reads for minutes
	})

	r := &soundRenders{current: "eeee", used: map[string]time.Time{"aaaa": old, "dddd": now}}

	if !r.prune(dir, "cccc", now) {
		t.Error("two older renders are in their grace, and the prune says there is none")
	}

	checkFiles(t, dir, map[string]bool{
		"aaaa.f32": false, "aaaa.wav": false, "aaaa.json": false, "bbbb.f32": true, "bbbb.wav": true,
		"cccc.mix": true, "dddd.f32": true, "dddd.wav": true, "eeee.f32": true, "eeee.wav": true,
	})

	if _, kept := r.used["aaaa"]; kept {
		t.Error("a render that is gone is still remembered")
	}

	removeSoundRender(dir, "cccc")

	if _, err := os.Stat(filepath.Join(dir, "cccc.mix")); err == nil {
		t.Error("a half-written render was not removed")
	}

	if _, err := os.Stat(filepath.Join(dir, "bbbb.wav")); err != nil {
		t.Error("another render was removed with it")
	}

	// A folder that is not there is nothing to prune.
	if r.prune(filepath.Join(dir, "missing"), "", now) {
		t.Error("a folder that is not there has a render left")
	}
}

// The prune that follows an edit waits for the grace, and then for the render that is being made; it leaves the
// render of the current revision, which is already older than the grace, for the player that reads it, and comes
// back while an older one is still in its grace.
func TestPruneAfterAnEditLeavesTheCurrentRender(t *testing.T) {
	t.Parallel()

	var (
		waits []time.Duration
		runs  []func()
	)

	s := &svc{workspace: t.TempDir()}
	s.soundRenders.after = func(d time.Duration, f func()) { waits, runs = append(waits, d), append(runs, f) }

	dir := s.soundDir("aud_0000000001")
	renderFiles(t, dir, map[string]time.Time{
		"first.f32":   time.Now().Add(-time.Minute),
		"second.f32":  time.Now(),
		"current.f32": time.Now().Add(-renderGrace - 500*time.Millisecond),
	})

	s.dropSoundRenders("aud_0000000001", "second")
	s.dropSoundRenders("aud_0000000001", "current")

	if len(runs) != 1 || waits[0] <= renderGrace {
		t.Fatalf("two edits in a row scheduled %v, want one prune after the grace", waits)
	}

	checkFiles(t, dir, map[string]bool{"first.f32": true, "second.f32": true, "current.f32": true})

	// While a render holds the lock, the prune waits.
	lock := s.soundRenders.of("aud_0000000001")
	lock.Lock()

	done := make(chan struct{})

	go func() {
		defer close(done)

		runs[0]()
	}()

	checkFiles(t, dir, map[string]bool{"first.f32": true})
	lock.Unlock()
	<-done

	checkFiles(t, dir, map[string]bool{"first.f32": false, "second.f32": true, "current.f32": true})

	if len(runs) != 2 {
		t.Fatalf("%d prunes were scheduled, want one more for the render in its grace", len(runs))
	}

	renderFiles(t, dir, map[string]time.Time{"second.f32": time.Now().Add(-time.Minute)})
	runs[1]()

	checkFiles(t, dir, map[string]bool{"second.f32": false, "current.f32": true})

	if len(runs) != 2 {
		t.Error("a prune is still scheduled when only the current render is left")
	}
}
