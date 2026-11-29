//go:build windows

package mcpclient

import (
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

// alive reports whether a process with this id is running.
func alive(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()

	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}

	return code == 259 // STILL_ACTIVE
}

// A local server never opens a console window on Windows (SDD-014 section 14.4 item 6).
func TestPrepareHidesTheWindow(t *testing.T) {
	t.Parallel()

	cmd := exec.Command("x")
	prepare(cmd)

	attr := cmd.SysProcAttr
	if attr == nil || !attr.HideWindow || attr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Fatalf("SysProcAttr = %+v, want HideWindow and CREATE_NO_WINDOW", attr)
	}
}
