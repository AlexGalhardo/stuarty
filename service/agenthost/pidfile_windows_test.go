//go:build windows

package agenthost

import (
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// holdWithoutSharing opens the file as a program that shares it with nobody does (a scanner, an
// indexer), so that any other open fails with a sharing violation until the returned release is called.
func holdWithoutSharing(t *testing.T, path string) (release func()) {
	t.Helper()

	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}

	h, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}

	released := false
	release = func() {
		if !released {
			released = true

			_ = windows.CloseHandle(h)
		}
	}

	t.Cleanup(release)

	// The windows-2025 runner image lets a second open through: with no refusal there is nothing to test here.
	// Asked of Win32 itself, so that a Go read that slips past a refusing system still fails the tests.
	second, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err == nil {
		_ = windows.CloseHandle(second)
		release()
		t.Skip("verify:env-skip this Windows does not refuse the open of a file held without sharing")
	}

	return release
}

// The bug of the pid file: Windows refused to open a file that was already there because another
// program held it. That is not a failed test of the product, only a file that is not ready.
func TestReadPidWaitsForAFileThatAnotherProgramHolds(t *testing.T) {
	t.Parallel()

	path := writePidFile(t, "4321")
	release := holdWithoutSharing(t, path)
	tries := 0

	// The release is the signal: it comes after the first refused read, so the order is fixed.
	pid, err := readPidWithin(path, 10*time.Second, func() {
		tries++

		release()
	})

	if err != nil || pid != 4321 || tries != 1 {
		t.Errorf("pid = %d, err = %v, tries = %d; want 4321, nil, 1", pid, err, tries)
	}
}

// A file that stays held past the limit is an error.
func TestReadPidGivesUpWhenAnotherProgramKeepsTheFile(t *testing.T) {
	t.Parallel()

	path := writePidFile(t, "4321")
	holdWithoutSharing(t, path)

	if _, err := readPidWithin(path, 50*time.Millisecond, nil); err == nil {
		t.Error("a file that stayed held was read")
	}
}
