//go:build darwin

package proc

import (
	"fmt"
	"path/filepath"
	"syscall"

	"github.com/shirou/gopsutil/v4/process"
)

// KillPID sends sig to the process identified by pid on macOS.
func KillPID(pid int32, sig Signal) error {
	sysSig := toSyscallSignal(sig)
	if err := syscall.Kill(int(pid), sysSig); err != nil {
		return fmt.Errorf("kill pid %d: %w", pid, err)
	}
	return nil
}

func toSyscallSignal(sig Signal) syscall.Signal {
	switch sig {
	case SigKill:
		return syscall.SIGKILL
	case SigInt:
		return syscall.SIGINT
	case SigHup:
		return syscall.SIGHUP
	case SigStop:
		return syscall.SIGSTOP
	case SigCont:
		return syscall.SIGCONT
	default:
		return syscall.SIGTERM
	}
}

// macOS has no /proc; gopsutil uses sysctl/libproc, where restricted system PIDs
// may deny some attributes and p.Name() can occasionally fall back to Exe().
func enrichProcess(info *ProcessInfo, p *process.Process) {
	if name, err := p.Name(); err == nil && name != "" {
		info.Name = name
	} else if exe, err := p.Exe(); err == nil && exe != "" {
		info.Name = filepath.Base(exe)
	}
	if user, err := p.Username(); err == nil && user != "" {
		info.User = user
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
		info.Status = "?"
	}
}
