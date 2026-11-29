//go:build unix

package mcpclient

import (
	"os/exec"
	"sync"
	"syscall"
)

// treeKiller ends every process of a server. After Close, Kill does nothing.
type treeKiller interface {
	Kill()
	Close()
}

// prepare puts the child in a process group of its own, so that the whole tree can be killed. The group
// is made between the fork and the exec, so the program never runs outside it.
func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

type groupKiller struct {
	mu  sync.Mutex
	pid int
}

// attach is called after the start; on Unix the group exists already.
func attach(cmd *exec.Cmd) (treeKiller, error) { return &groupKiller{pid: cmd.Process.Pid}, nil }

// Kill signals the whole group; the negative pid is what makes it the group. A group that is already
// gone is the normal case.
func (g *groupKiller) Kill() {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.pid != 0 {
		_ = syscall.Kill(-g.pid, syscall.SIGKILL)
	}
}

// Close forgets the group. Once its leader was waited for and the group is empty, the system may give the
// same number to the group of another program, which must not be killed.
func (g *groupKiller) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.pid = 0
}
