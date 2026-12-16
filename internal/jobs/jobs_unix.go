//go:build linux || darwin

package jobs

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

// Unix Job Control Limitations:
//   - Process-group terminal handoff (tcsetpgrp) only succeeds when stdin is
//     connected to a controlling TTY; in piped/non-interactive runs or CI tests
//     without a PTY, ENOTTY is returned and tcsetpgrp is skipped gracefully.
//   - In-process Go builtins cannot be suspended independently with SIGTSTP
//     because they share the shell's OS process; only external child processes
//     placed in separate process groups support Ctrl-Z suspension and fg/bg.

type osJobData struct {
	pgid int
}

var shellSigOnce sync.Once

// ConfigureShellSignals prepares an interactive Unix shell so Ctrl-C and Ctrl-Z
// affect foreground child process groups rather than killing or stopping UniShell.
func ConfigureShellSignals(onInterrupt func()) {
	shellSigOnce.Do(func() {
		// Ignore terminal job-control stop signals so tcsetpgrp from a background
		// shell process never suspends UniShell itself.
		signal.Ignore(syscall.SIGTTOU, syscall.SIGTTIN, syscall.SIGTSTP)

		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT)
		go func() {
			for range sigCh {
				if onInterrupt != nil {
					onInterrupt()
				}
			}
		}()
	})
}

// SetupCmd configures cmd to run in its own process group (or join pgid).
func SetupCmd(cmd *exec.Cmd, pgid int) {
	attr := &syscall.SysProcAttr{
		Setpgid: true,
		Pgid:    pgid,
	}
	cmd.SysProcAttr = attr
}

// AttachProcess is a no-op on Unix (process group membership is set via SetupCmd).
func AttachProcess(_ osJobData, _ int) error {
	return nil
}

// NewOSJobData records the Unix process group ID for a job.
func NewOSJobData(pgid int) (osJobData, error) {
	return osJobData{pgid: pgid}, nil
}

// CloseOSData releases OS handles held by a finished job (no-op on Unix).
func CloseOSData(_ osJobData) {}

// GiveTerminal hands controlling terminal foreground focus to pgid via tcsetpgrp.
func GiveTerminal(pgid int) error {
	if pgid <= 0 {
		return nil
	}
	fd := int(os.Stdin.Fd())
	err := unix.IoctlSetPointerInt(fd, unix.TIOCSPGRP, pgid)
	if errors.Is(err, unix.ENOTTY) || errors.Is(err, unix.ENODEV) || errors.Is(err, unix.EBADF) {
		return nil
	}
	return err
}

// ReclaimTerminal returns controlling terminal focus to UniShell's process group.
func ReclaimTerminal() error {
	return GiveTerminal(unix.Getpgrp())
}

// WaitForeground waits for a foreground process group until it exits or stops (SIGTSTP).
// Returns (exitCode, stopped, error).
func WaitForeground(pgid int) (int, bool, error) {
	if pgid <= 0 {
		return 0, false, nil
	}

	_ = GiveTerminal(pgid)
	defer func() { _ = ReclaimTerminal() }()

	var status unix.WaitStatus
	for {
		_, err := unix.Wait4(-pgid, &status, unix.WUNTRACED, nil)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			if errors.Is(err, unix.ECHILD) {
				return 0, false, nil
			}
			return 1, false, err
		}
		if status.Stopped() {
			return 148, true, nil
		}
		if status.Exited() {
			return status.ExitStatus(), false, nil
		}
		if status.Signaled() {
			return 128 + int(status.Signal()), false, nil
		}
	}
}

// Foreground resumes a stopped or backgrounded job in the foreground and waits for it.
func Foreground(t *Table, j *Job) (int, error) {
	if j == nil {
		return 1, fmt.Errorf("fg: nil job")
	}
	if j.State == StateDone {
		return j.ExitCode, nil
	}

	pgid := j.PGID
	if pgid <= 0 {
		pgid = j.PID
	}

	if j.State == StateStopped {
		if err := unix.Kill(-pgid, syscall.SIGCONT); err != nil {
			return 1, fmt.Errorf("fg: %w", err)
		}
	}
	t.SetState(j.ID, StateRunning, 0)

	code, stopped, err := WaitForeground(pgid)
	if err != nil {
		return 1, err
	}
	if stopped {
		t.SetState(j.ID, StateStopped, code)
		return code, nil
	}

	t.SetState(j.ID, StateDone, code)
	t.Remove(j.ID)
	return code, nil
}

// Background resumes a stopped job in the background with SIGCONT.
func Background(t *Table, j *Job) error {
	if j == nil {
		return fmt.Errorf("bg: nil job")
	}
	if j.State == StateRunning {
		return nil
	}
	if j.State == StateDone {
		return fmt.Errorf("bg: job %%%d already completed", j.ID)
	}

	pgid := j.PGID
	if pgid <= 0 {
		pgid = j.PID
	}
	if err := unix.Kill(-pgid, syscall.SIGCONT); err != nil {
		return fmt.Errorf("bg: %w", err)
	}
	t.SetState(j.ID, StateRunning, 0)

	go func() {
		var ws unix.WaitStatus
		for {
			_, err := unix.Wait4(-pgid, &ws, unix.WUNTRACED, nil)
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if err != nil {
				t.SetState(j.ID, StateDone, 0)
				return
			}
			if ws.Stopped() {
				t.SetState(j.ID, StateStopped, 148)
				return
			}
			code := 0
			if ws.Exited() {
				code = ws.ExitStatus()
			} else if ws.Signaled() {
				code = 128 + int(ws.Signal())
			}
			t.SetState(j.ID, StateDone, code)
			return
		}
	}()
	return nil
}

// ReapChildren performs non-blocking SIGCHLD reaping of backgrounded jobs.
func ReapChildren(t *Table) {
	if t == nil {
		return
	}
	for _, j := range t.List() {
		if j.State != StateRunning || j.PGID <= 0 {
			continue
		}
		var ws unix.WaitStatus
		wpid, err := unix.Wait4(-j.PGID, &ws, unix.WNOHANG|unix.WUNTRACED, nil)
		if err != nil {
			if errors.Is(err, unix.ECHILD) {
				t.SetState(j.ID, StateDone, j.ExitCode)
			}
			continue
		}
		if wpid == 0 {
			continue
		}
		if ws.Stopped() {
			t.SetState(j.ID, StateStopped, 148)
		} else if ws.Exited() {
			t.SetState(j.ID, StateDone, ws.ExitStatus())
		} else if ws.Signaled() {
			t.SetState(j.ID, StateDone, 128+int(ws.Signal()))
		}
	}
}

func terminateJob(j *Job) error {
	pgid := j.PGID
	if pgid <= 0 {
		pgid = j.PID
	}
	if pgid <= 0 {
		return nil
	}
	return unix.Kill(-pgid, syscall.SIGTERM)
}
