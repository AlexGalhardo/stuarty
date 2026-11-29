//go:build unix

package agenthost

import "syscall"

// endChildrenWithTheTests does nothing on Unix: only a Windows test starts a program that a broken
// start would leave outside the session.
func endChildrenWithTheTests() error { return nil }

// alive reports whether a process with this id is running.
func alive(pid int) bool {
	err := syscall.Kill(pid, 0)

	return err == nil || err == syscall.EPERM
}
