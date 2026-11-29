//go:build windows

package agenthost

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32              = windows.NewLazySystemDLL("kernel32.dll")
	procSuspendThread     = kernel32.NewProc("SuspendThread")
	procGetProcHandleCnt  = kernel32.NewProc("GetProcessHandleCount")
	errTestInjectedFailed = errors.New("injected failure")
)

// firstInstantSpec starts the test binary as a program whose first instruction is to start a child of
// its own and write the id of that child to a file.
func firstInstantSpec(t *testing.T) (StartSpec, string) {
	t.Helper()

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	pidfile := filepath.Join(t.TempDir(), "grandchild.pid")

	return StartSpec{
		Command: exe,
		Dir:     t.TempDir(),
		Env: []string{
			helperRoleEnv + "=" + roleFirstChild, helperPidfileEnv + "=" + pidfile,
			"SYSTEMROOT=" + os.Getenv("SYSTEMROOT"),
		},
	}, pidfile
}

// runsNow reports whether the process has already left its creation suspension, that is, whether it
// may have run an instruction. A thread that CREATE_SUSPENDED left alone has a suspend count of one;
// the thread is suspended once more to read the count and resumed at once.
func runsNow(t *testing.T, pid int) bool {
	t.Helper()

	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(snapshot) }()

	var entry windows.ThreadEntry32

	entry.Size = uint32(unsafe.Sizeof(entry))

	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != uint32(pid) {
			continue
		}

		return threadRuns(t, entry.ThreadID)
	}

	t.Fatalf("the process %d has no thread", pid)

	return false
}

func threadRuns(t *testing.T, id uint32) bool {
	t.Helper()

	thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, id)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(thread) }()

	before, _, callErr := procSuspendThread.Call(uintptr(thread))
	if before == ^uintptr(0) {
		t.Fatalf("SuspendThread: %v", callErr)
	}

	if _, err := windows.ResumeThread(thread); err != nil {
		t.Fatal(err)
	}

	return before == 0
}

func waitForFile(t *testing.T, path string, limit time.Duration) bool {
	t.Helper()

	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()

	end := time.After(limit)

	for {
		if _, err := os.Stat(path); err == nil {
			return true
		}

		select {
		case <-tick.C:
		case <-end:
			return false
		}
	}
}

// A program that starts a child as its very first act must not be able to leave that child outside
// the job that ends with the session (SDD-017 section 4). The hook runs where the child is already
// started and not yet in the job; the child has run nothing there if it is still suspended. When it
// runs, the test waits until its child exists, so the outcome does not depend on a race.
func TestSecurity_T73_ChildOfTheFirstInstantEndsWithTheSession(t *testing.T) {
	spec, pidfile := firstInstantSpec(t)

	var ranBeforeTheJob bool

	afterStart = func(cmd *exec.Cmd) {
		if ranBeforeTheJob = runsNow(t, cmd.Process.Pid); ranBeforeTheJob {
			waitForFile(t, pidfile, 30*time.Second)
		}
	}

	t.Cleanup(func() { afterStart = nil })

	p, err := startProcess(spec)
	if err != nil {
		t.Fatal(err)
	}

	if ranBeforeTheJob {
		t.Error("the agent was running before it was in its job object")
	}

	if !waitForFile(t, pidfile, 30*time.Second) {
		p.Stop(0)
		t.Fatal("the agent never started its child")
	}

	pid := readPid(t, pidfile)

	t.Cleanup(func() {
		if alive(pid) {
			if proc, err := os.FindProcess(pid); err == nil {
				_ = proc.Kill()
			}
		}
	})

	if !alive(pid) {
		t.Fatal("the child of the agent is not running before the end")
	}

	p.Stop(200 * time.Millisecond)
	gone(t, pid)
}

func handleCount(t *testing.T) uint32 {
	t.Helper()

	var n uint32

	r, _, err := procGetProcHandleCnt.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		t.Fatalf("GetProcessHandleCount: %v", err)
	}

	return n
}

// A child that cannot be put in the job, or cannot be let run, is ended at once: it never runs outside
// the job and never stays suspended, the session gets the error of a failed start, and no handle or
// pipe is left open.
func TestProcessStartFailureOfTheJobEndsTheChild(t *testing.T) {
	steps := []struct {
		name     string
		message  string
		failStep func()
	}{
		{"create the job", "create the job object", func() {
			createJob = func() (windows.Handle, error) { return 0, errTestInjectedFailed }
		}},
		{"set the limits", "set the job limits", func() {
			limitJob = func(windows.Handle) error { return errTestInjectedFailed }
		}},
		{"assign to the job", "assign", func() {
			assignJob = func(windows.Handle, uint32) error { return errors.New("assign: " + errTestInjectedFailed.Error()) }
		}},
		{"resume", "resume", func() {
			resumeJob = func(uint32) error { return errors.New("resume: " + errTestInjectedFailed.Error()) }
		}},
		{"resume that did not find the thread", "no thread", func() {
			resumeJob = func(uint32) error { return errNoThread }
		}},
	}

	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			saved := [4]any{createJob, limitJob, assignJob, resumeJob}

			t.Cleanup(func() {
				createJob, limitJob = saved[0].(func() (windows.Handle, error)), saved[1].(func(windows.Handle) error)
				assignJob, resumeJob = saved[2].(func(windows.Handle, uint32) error), saved[3].(func(uint32) error)
				afterStart = nil
			})

			step.failStep()

			var pids []int

			afterStart = func(cmd *exec.Cmd) { pids = append(pids, cmd.Process.Pid) }

			spec, pidfile := firstInstantSpec(t)

			// The first runs warm up what the process keeps for good; the next ones must not add a handle.
			for range 3 {
				if _, err := startProcess(spec); err == nil {
					t.Fatal("startProcess succeeded")
				}
			}

			before := handleCount(t)

			const rounds = 10

			for range rounds {
				p, err := startProcess(spec)
				if p != nil || !errors.Is(err, ErrStart) || !strings.Contains(err.Error(), step.message) {
					t.Fatalf("startProcess = %v, %v; want ErrStart with %q", p, err, step.message)
				}
			}

			if grown := int(handleCount(t)) - int(before); grown > 2 {
				t.Errorf("%d handles stay open after %d failed starts", grown, rounds)
			}

			for _, pid := range pids {
				if alive(pid) {
					t.Errorf("the child %d is still there after a failed start", pid)
				}
			}

			if _, err := os.Stat(pidfile); err == nil {
				t.Error("the child ran: it wrote its file")
			}
		})
	}
}
