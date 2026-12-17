//go:build windows

package proc

import (
	"fmt"
	"os"
	"strings"

	"github.com/shirou/gopsutil/v4/process"
)

// KillPID terminates the process identified by pid on Windows.
// Windows lacks POSIX signals (TERM/HUP/STOP/CONT), so any termination
// signal invokes TerminateProcess via os.Process.Kill().
func KillPID(pid int32, sig Signal) error {
	if sig == SigStop || sig == SigCont {
		return fmt.Errorf("signal %d is not supported on Windows", sig)
	}
	p, err := os.FindProcess(int(pid))
	if err != nil {
		return fmt.Errorf("find pid %d: %w", pid, err)
	}
	if err := p.Kill(); err != nil {
		return fmt.Errorf("kill pid %d: %w", pid, err)
	}
	return nil
}

func enrichProcess(info *ProcessInfo, p *process.Process) {
	if name, err := p.Name(); err == nil {
		info.Name = name
	}
	if user, err := p.Username(); err == nil && user != "" {
		// Strip Windows DOMAIN\ prefix for compact cross-OS ps output if desired, or keep clean user.
		if _, short, ok := strings.Cut(user, `\`); ok && short != "" {
			info.User = short
		} else {
			info.User = user
		}
	} else {
		info.User = "?"
	}
	if cpu, err := p.CPUPercent(); err == nil {
		info.CPUPercent = cpu
	}
	if mem, err := p.MemoryInfo(); err == nil && mem != nil {
		info.MemBytes = mem.RSS
	}
	if memPct, err := p.MemoryPercent(); err == nil {
		info.MemPercent = memPct
	}
	if statuses, err := p.Status(); err == nil && len(statuses) > 0 {
		info.Status = statuses[0]
	} else {
		info.Status = "running"
	}
}
