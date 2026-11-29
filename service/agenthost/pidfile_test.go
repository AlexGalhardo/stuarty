package agenthost

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writePidFile(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "grandchild.pid")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

// A file that has nothing in it yet is not ready: it is read again, and the pid that comes is the one
// returned.
func TestReadPidWaitsForAFileThatIsStillEmpty(t *testing.T) {
	t.Parallel()

	path := writePidFile(t, "")
	tries := 0

	pid, err := readPidWithin(path, 10*time.Second, func() {
		tries++

		if err := os.WriteFile(path, []byte("1234\n"), 0o600); err != nil {
			t.Error(err)
		}
	})

	if err != nil || pid != 1234 || tries != 1 {
		t.Errorf("pid = %d, err = %v, tries = %d; want 1234, nil, 1", pid, err, tries)
	}
}

// A file that is not there is an error at once, with no wait.
func TestReadPidFailsAtOnceWhenTheFileIsMissing(t *testing.T) {
	t.Parallel()

	notReady := 0

	_, err := readPidWithin(filepath.Join(t.TempDir(), "none.pid"), 10*time.Second, func() { notReady++ })
	if err == nil || notReady != 0 {
		t.Errorf("err = %v, calls = %d; want an error and no wait", err, notReady)
	}
}

// Content that is not a pid is an error at once.
func TestReadPidFailsAtOnceWhenTheFileIsNotAPid(t *testing.T) {
	t.Parallel()

	notReady := 0

	_, err := readPidWithin(writePidFile(t, "abc"), 10*time.Second, func() { notReady++ })
	if err == nil || notReady != 0 {
		t.Errorf("err = %v, calls = %d; want an error and no wait", err, notReady)
	}
}

// A file that stays empty past the limit is an error, not an endless wait.
func TestReadPidGivesUpWhenTheFileStaysEmpty(t *testing.T) {
	t.Parallel()

	if _, err := readPidWithin(writePidFile(t, " \n"), 50*time.Millisecond, nil); err == nil {
		t.Error("an empty file was read as a pid")
	}
}
