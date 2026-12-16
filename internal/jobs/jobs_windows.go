//go:build windows

package jobs

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows Job Control Limitations:
//   - Windows does not support POSIX process groups (pgid), tcsetpgrp terminal
//     handoff, SIGTSTP (Ctrl-Z process suspension), or SIGCONT resume.
//   - Background jobs (&), `jobs`, and `fg` (waiting on a running background job)
//     work, while `bg` returns an explicit unsupported explanation because
//     Windows cannot suspend/resume console jobs via Ctrl-Z.
//   - Each job is assigned to a Windows Job Object configured with
//     JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE so killing or closing the job terminates
//     both the process and any child processes it spawned.

type osJobData struct {
	jobHandle windows.Handle
}

var sigOnce sync.Once

// ConfigureShellSignals installs a Ctrl-C (os.Interrupt) handler that calls
// onInterrupt (for cancelling the foreground job) instead of exiting UniShell.
func ConfigureShellSignals(onInterrupt func()) {
	sigOnce.Do(func() {
		c := make(chan os.Signal, 1)
		signal.Notify(c, os.Interrupt)
		go func() {
			for range c {
				if onInterrupt != nil {
					onInterrupt()
				}
			}
		}()
	})
}

// SetupCmd leaves SysProcAttr default on Windows; Job Object assignment happens
// right after process creation via AttachProcess.
func SetupCmd(_ *exec.Cmd, _ int) {}

// NewOSJobData creates a Windows Job Object configured to kill all assigned
// processes on termination or handle close.
func NewOSJobData(_ int) (osJobData, error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return osJobData{}, fmt.Errorf("CreateJobObject: %w", err)
	}

	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(
		h,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
	if err != nil {
		_ = windows.CloseHandle(h)
		return osJobData{}, fmt.Errorf("SetInformationJobObject: %w", err)
	}

	return osJobData{jobHandle: h}, nil
}

// AttachProcess assigns pid to the Windows Job Object so terminating the job
// kills the process and all of its descendants.
func AttachProcess(data osJobData, pid int) error {
	if data.jobHandle == 0 || pid <= 0 {
		return nil
	}
	procHandle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return fmt.Errorf("OpenProcess(%d): %w", pid, err)
	}
	defer func() { _ = windows.CloseHandle(procHandle) }()

	if err := windows.AssignProcessToJobObject(data.jobHandle, procHandle); err != nil {
		return fmt.Errorf("AssignProcessToJobObject(%d): %w", pid, err)
	}
	return nil
}

// CloseOSData closes the Windows Job Object handle.
func CloseOSData(data osJobData) {
	if data.jobHandle != 0 {
		_ = windows.CloseHandle(data.jobHandle)
	}
}

// GiveTerminal is a no-op on Windows (no tcsetpgrp equivalent).
func GiveTerminal(_ int) error { return nil }

// ReclaimTerminal is a no-op on Windows.
func ReclaimTerminal() error { return nil }

// WaitForeground is unused for Windows child process-group wait; commands wait
// through their Go completion channels.
func WaitForeground(_ int) (int, bool, error) { return 0, false, nil }

// Foreground waits for a running background job to complete and returns its exit code.
func Foreground(t *Table, j *Job) (int, error) {
	if j == nil {
		return 1, fmt.Errorf("fg: nil job")
	}
	if j.DoneCh != nil {
		<-j.DoneCh
	}
	updated, ok := t.Get(j.ID)
	code := j.ExitCode
	if ok {
		code = updated.ExitCode
	}
	t.Remove(j.ID)
	return code, nil
}

// Background reports that Windows does not support SIGTSTP/SIGCONT job suspension.
func Background(_ *Table, j *Job) error {
	if j == nil {
		return fmt.Errorf("bg: nil job")
	}
	if j.State == StateRunning {
		return nil
	}
	return fmt.Errorf("bg: Ctrl-Z suspension and SIGCONT resume are not supported on Windows")
}

// ReapChildren is a no-op on Windows; background goroutines update StateDone on exit.
func ReapChildren(_ *Table) {}

func terminateJob(j *Job) error {
	if j.OS.jobHandle != 0 {
		err := windows.TerminateJobObject(j.OS.jobHandle, 1)
		_ = windows.CloseHandle(j.OS.jobHandle)
		j.OS.jobHandle = 0
		return err
	}
	return nil
}
