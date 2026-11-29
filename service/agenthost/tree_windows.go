//go:build windows

package agenthost

import (
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// treeKiller ends every process of a session.
type treeKiller interface {
	Kill()
	Close()
}

// prepare starts the child without a console window of its own and suspended: attach puts it in its
// job object and only then lets it run. A child that ran first could start a process before it was in
// the job, and that process would never be killed.
func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_SUSPENDED,
	}
}

// jobKiller is a job object that kills every member when it is terminated or when the last
// handle to it closes, which includes the death of Stuarty itself.
type jobKiller struct {
	mu  sync.Mutex
	job windows.Handle
}

// The steps of attach, as variables so that a test can look between them or make one fail. Nothing but
// a test that does not run in parallel assigns them.
var (
	createJob = func() (windows.Handle, error) { return windows.CreateJobObject(nil, nil) }
	limitJob  = setKillOnClose
	assignJob = assignToJob
	resumeJob = resume
)

// attach puts the suspended child in a job object that kills its members when the handle closes, and
// lets it run. After an error the child may be suspended, running (another program resumed it) or ended
// already, so the caller kills it and waits for it.
func attach(cmd *exec.Cmd) (treeKiller, error) {
	job, err := createJob()
	if err != nil {
		return nil, fmt.Errorf("create the job object: %w", err)
	}

	if err := limitJob(job); err != nil {
		_ = windows.CloseHandle(job)

		return nil, fmt.Errorf("set the job limits: %w", err)
	}

	pid := uint32(cmd.Process.Pid) //nolint:gosec // a Windows pid is a 32-bit DWORD

	if err := assignJob(job, pid); err != nil {
		_ = windows.CloseHandle(job)

		return nil, err
	}

	if err := resumeJob(pid); err != nil {
		// The job still holds the child: closing it ends it.
		_ = windows.CloseHandle(job)

		return nil, err
	}

	return &jobKiller{job: job}, nil
}

func setKillOnClose(job windows.Handle) error {
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}

	_, err := windows.SetInformationJobObject(
		job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)),
	)

	return err
}

func assignToJob(job windows.Handle, pid uint32) error {
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return fmt.Errorf("open the child: %w", err)
	}
	defer func() { _ = windows.CloseHandle(proc) }()

	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		return fmt.Errorf("assign the child to the job: %w", err)
	}

	return nil
}

var (
	errNoThread     = errors.New("the child has no thread to resume")
	errNotSuspended = errors.New("the child was not suspended once")
)

// resume lets a suspended process run. os/exec closes the handle of its main thread, so the thread is
// found in a snapshot of the system: a process that has not run yet has only that one.
func resume(pid uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return fmt.Errorf("list the threads: %w", err)
	}
	defer func() { _ = windows.CloseHandle(snapshot) }()

	var entry windows.ThreadEntry32

	entry.Size = uint32(unsafe.Sizeof(entry))

	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}

		return resumeThread(entry.ThreadID)
	}

	return errNoThread
}

func resumeThread(id uint32) error {
	thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, id)
	if err != nil {
		return fmt.Errorf("open the thread: %w", err)
	}
	defer func() { _ = windows.CloseHandle(thread) }()

	// The answer is how many times the thread was suspended. Anything but once means that the program may
	// have run before it was in the job, or that it still does not run.
	was, err := windows.ResumeThread(thread)
	if err != nil {
		return fmt.Errorf("resume the thread: %w", err)
	}

	if was != 1 {
		return errNotSuspended
	}

	return nil
}

// Kill terminates every process of the job.
func (j *jobKiller) Kill() {
	j.mu.Lock()
	defer j.mu.Unlock()

	if j.job != 0 {
		_ = windows.TerminateJobObject(j.job, 1)
	}
}

// Close releases the handle; the job is empty by then.
func (j *jobKiller) Close() {
	j.mu.Lock()
	defer j.mu.Unlock()

	if j.job != 0 {
		_ = windows.CloseHandle(j.job)
		j.job = 0
	}
}
