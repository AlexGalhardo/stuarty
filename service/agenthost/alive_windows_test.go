//go:build windows

package agenthost

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// endChildrenWithTheTests puts the test process in a job object that kills its members when the handle
// closes. What the tests start joins that job too, so it ends with the test process however the tests
// end: a failure, a panic or the time limit of go test. The handle is never closed on purpose.
func endChildrenWithTheTests() error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fmt.Errorf("create the job object: %w", err)
	}

	if err := setKillOnClose(job); err != nil {
		return fmt.Errorf("set the job limits: %w", err)
	}

	if err := windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		return fmt.Errorf("assign the tests to the job: %w", err)
	}

	return nil
}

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
