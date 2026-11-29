//go:build windows

package agenthost

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"runtime/pprof"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/AlexGalhardo/stuarty/core/chat"
)

var (
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procSuspendThread    = kernel32.NewProc("SuspendThread")
	procGetProcHandleCnt = kernel32.NewProc("GetProcessHandleCount")
	errInjected          = errors.New("injected failure")
)

// keepSteps puts the steps of a start back after a test that changes them. They are shared by the
// whole package, so such a test never calls t.Parallel: it then runs while no parallel test does.
func keepSteps(t *testing.T) {
	t.Helper()

	started, create, limit, assign, resumed := afterStart, createJob, limitJob, assignJob, resumeJob

	t.Cleanup(func() {
		afterStart, createJob, limitJob, assignJob, resumeJob = started, create, limit, assign, resumed
	})
}

// helperSpec starts the test binary in a role. With roleFirstChild, its first act is to start a child
// of its own and write the id of that child to the file.
func helperSpec(t *testing.T, role string) (StartSpec, string) {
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
			helperRoleEnv + "=" + role, helperPidfileEnv + "=" + pidfile,
			"SYSTEMROOT=" + os.Getenv("SYSTEMROOT"),
		},
	}, pidfile
}

// openProcess opens a process that is still there. While the handle is open Windows gives its id to no
// other process, so what is learned through the handle is about this process and no other.
func openProcess(t *testing.T, pid int) windows.Handle {
	t.Helper()

	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}

	return h
}

// hasEnded reports whether the process ends within the limit.
func hasEnded(t *testing.T, process windows.Handle, limit time.Duration) bool {
	t.Helper()

	event, err := windows.WaitForSingleObject(process, uint32(limit.Milliseconds()))
	if err != nil {
		t.Fatal(err)
	}

	return event == windows.WAIT_OBJECT_0
}

// endFromOutside ends a process as another program would, and returns once it has ended.
func endFromOutside(t *testing.T, pid int) {
	t.Helper()

	h := openProcess(t, pid)
	defer func() { _ = windows.CloseHandle(h) }()

	if err := windows.TerminateProcess(h, 1); err != nil {
		t.Fatal(err)
	}

	if !hasEnded(t, h, 30*time.Second) {
		t.Fatalf("the process %d did not end", pid)
	}
}

// suspend suspends the first thread of the process once more. It returns the thread, for the caller to
// close, and how many times the thread was suspended before.
func suspend(t *testing.T, pid int) (windows.Handle, uint32) {
	t.Helper()

	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(snapshot) }()

	var entry windows.ThreadEntry32

	entry.Size = uint32(unsafe.Sizeof(entry))

	err = windows.Thread32First(snapshot, &entry)
	for err == nil && entry.OwnerProcessID != uint32(pid) {
		err = windows.Thread32Next(snapshot, &entry)
	}

	if err != nil {
		t.Fatalf("the process %d has no thread: %v", pid, err)
	}

	thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
	if err != nil {
		t.Fatal(err)
	}

	before, _, callErr := procSuspendThread.Call(uintptr(thread))
	if uint32(before) == ^uint32(0) {
		_ = windows.CloseHandle(thread)

		t.Fatalf("SuspendThread: %v", callErr)
	}

	return thread, uint32(before)
}

// runsNow reports whether the process has left the suspension it was created with, that is, whether it
// may have run an instruction.
func runsNow(t *testing.T, pid int) bool {
	t.Helper()

	thread, before := suspend(t, pid)
	defer func() { _ = windows.CloseHandle(thread) }()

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
// the job that ends with the session (SDD-017 section 4). The test looks at the agent at the last
// moment before it is put in the job: it has run nothing if it is still suspended. If it runs, the test
// waits there until its child exists, outside the job, so the outcome does not depend on a race.
func TestSecurity_T73_ChildOfTheFirstInstantEndsWithTheSession(t *testing.T) {
	keepSteps(t)

	spec, pidfile := helperSpec(t, roleFirstChild)

	var looked, ranBeforeTheJob bool

	assignJob = func(job windows.Handle, pid uint32) error {
		looked = true

		if ranBeforeTheJob = runsNow(t, int(pid)); ranBeforeTheJob {
			waitForFile(t, pidfile, 30*time.Second)
		}

		return assignToJob(job, pid)
	}

	p, err := startProcess(spec)

	if !looked || ranBeforeTheJob {
		t.Errorf("looked before the job = %v, the agent was already running = %v", looked, ranBeforeTheJob)
	}

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { p.Stop(0) })

	if !waitForFile(t, pidfile, 30*time.Second) {
		t.Fatal("the agent never started its child")
	}

	grandchild := openProcess(t, readPid(t, pidfile))
	defer func() { _ = windows.CloseHandle(grandchild) }()

	if hasEnded(t, grandchild, 0) {
		t.Fatal("the child of the agent is not running before the end")
	}

	p.Stop(0)

	if !hasEnded(t, grandchild, 15*time.Second) {
		t.Error("the child of the agent outlived the session")
	}
}

func handleCount(t *testing.T) int {
	t.Helper()

	var n uint32

	r, _, err := procGetProcHandleCnt.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		t.Fatalf("GetProcessHandleCount: %v", err)
	}

	return int(n)
}

// handlesLeft is how many handles the rounds leave open. Each thread of the Go runtime has handles that
// are never closed, and the load of the machine decides when a thread is made, so only rounds in which
// none was made are counted. The runtime reuses its threads, so it stops making them.
func handlesLeft(t *testing.T, rounds int, round func()) int {
	t.Helper()

	threads := pprof.Lookup("threadcreate")

	for range 100 {
		made, before := threads.Count(), handleCount(t)

		for range rounds {
			round()
		}

		left := handleCount(t) - before
		if threads.Count() == made {
			return left
		}
	}

	t.Fatal("the Go runtime never stopped making threads")

	return 0
}

// A child that cannot be put in the job, or cannot be let run, is ended at once: the session gets the
// error of a failed start, and no process, handle or pipe is left. Where Windows can be made to refuse
// a step, the real step fails; the others return an error of the test.
func TestProcessStartFailureOfTheJobEndsTheChild(t *testing.T) {
	// No process has this id: the ids of Windows are multiples of four.
	const noProcess = ^uint32(0)

	steps := []struct {
		name    string
		message string
		// between runs between the start of the child and the job.
		between func(t *testing.T, pid int)
		arrange func(t *testing.T)
		// runs is a child that another program lets run, so it only sleeps.
		runs bool
	}{
		{name: "create the job", message: "create the job object", arrange: func(*testing.T) {
			createJob = func() (windows.Handle, error) { return 0, errInjected }
		}},
		{name: "set the limits", message: "set the job limits", arrange: func(*testing.T) {
			limitJob = func(windows.Handle) error { return setKillOnClose(0) }
		}},
		{name: "open the child", message: "open the child", arrange: func(*testing.T) {
			assignJob = func(job windows.Handle, _ uint32) error { return assignToJob(job, noProcess) }
		}},
		{name: "assign to the job", message: "assign the child to the job", arrange: func(*testing.T) {
			assignJob = func(_ windows.Handle, pid uint32) error { return assignToJob(0, pid) }
		}},
		{name: "find the thread", message: errNoThread.Error(), arrange: func(*testing.T) {
			resumeJob = func(uint32) error { return resume(noProcess) }
		}},
		{name: "open the thread", message: "open the thread", arrange: func(*testing.T) {
			resumeJob = func(uint32) error { return resumeThread(0) }
		}},
		{name: "resume the thread", message: errInjected.Error(), arrange: func(*testing.T) {
			resumeJob = func(uint32) error { return errInjected }
		}},
		{name: "suspended twice", message: errNotSuspended.Error(), between: func(t *testing.T, pid int) {
			t.Helper()

			thread, _ := suspend(t, pid)
			_ = windows.CloseHandle(thread)
		}},
		{
			name: "resumed by another program", message: errNotSuspended.Error(), runs: true,
			between: func(t *testing.T, pid int) {
				t.Helper()

				if err := resume(uint32(pid)); err != nil {
					t.Fatal(err)
				}
			},
		},
		{name: "ended before the job", message: "assign the child to the job", between: endFromOutside},
		// Which step sees the end depends on how much of the thread Windows still keeps.
		{name: "ended between the job and the resume", arrange: func(t *testing.T) {
			t.Helper()

			assignJob = func(job windows.Handle, pid uint32) error {
				if err := assignToJob(job, pid); err != nil {
					return err
				}

				endFromOutside(t, int(pid))

				return nil
			}
		}},
	}

	// The garbage collector closes a pipe that was left open, which would hide it in this count or in
	// the one of a later step.
	defer debug.SetGCPercent(debug.SetGCPercent(-1))

	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			keepSteps(t)

			if step.arrange != nil {
				step.arrange(t)
			}

			role := roleFirstChild
			if step.runs {
				role = roleSleep
			}

			spec, pidfile := helperSpec(t, role)

			var child windows.Handle

			afterStart = func(cmd *exec.Cmd) {
				child = openProcess(t, cmd.Process.Pid)

				if step.between != nil {
					step.between(t, cmd.Process.Pid)
				}
			}

			failedStart := func() {
				p, err := startProcess(spec)
				if p != nil {
					p.Stop(0)
					t.Fatal("startProcess succeeded")
				}

				if !errors.Is(err, ErrStart) || startReason(err) != ReasonStartFailed ||
					!strings.Contains(err.Error(), step.message) {
					t.Fatalf("startProcess = %v; want ErrStart with %q", err, step.message)
				}

				if !hasEnded(t, child, 0) {
					t.Fatal("the child is still there after a failed start")
				}

				_ = windows.CloseHandle(child)
			}

			// The first one loads what the process keeps for good.
			failedStart()

			const rounds = 10

			// A leak leaves at least one handle in each round; a few more or fewer are not from the rounds.
			if left := handlesLeft(t, rounds, failedStart); left > rounds/2 {
				t.Errorf("%d handles stay open after %d failed starts", left, rounds)
			}

			if _, err := os.Stat(pidfile); err == nil {
				t.Error("the child ran: it wrote its file")
			}
		})
	}
}

// The person is told the same as for any program that could not be started, and no session is left.
func TestProcessStartFailureOfTheJobIsAFailedStart(t *testing.T) {
	keepSteps(t)

	resumeJob = func(uint32) error { return errInjected }

	e := newEnv(t, Limits{}, nil)

	_, err := e.host.Start(context.Background(), e.request("prj_a", e.profile("echo")))

	var se *StartError
	if !errors.As(err, &se) || se.Reason != ReasonStartFailed || se.Detail != "the program could not be started" {
		t.Errorf("Start = %v", err)
	}

	if e.host.LiveCount() != 0 {
		t.Error("a failed start left a live session")
	}

	rows, _ := e.store.SessionList(context.Background(), "prj_a")
	if len(rows) != 1 || rows[0].State != chat.StateEnded || rows[0].EndReason != chat.EndStartFailed {
		t.Errorf("rows = %+v", rows)
	}
}
