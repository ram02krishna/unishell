// Package proc wraps github.com/shirou/gopsutil/v4 and OS-specific process
// signal/termination primitives behind build-tagged files.
package proc

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

// Signal represents a portable process termination or control signal.
type Signal int

const (
	SigTerm Signal = iota
	SigKill
	SigInt
	SigHup
	SigStop
	SigCont
)

// ParseSignal parses signal names ("TERM", "KILL", "-9", "15", etc.) into a Signal.
func ParseSignal(raw string) (Signal, error) {
	s := strings.TrimSpace(strings.TrimPrefix(raw, "-"))
	s = strings.TrimPrefix(strings.ToUpper(s), "SIG")

	if num, err := strconv.Atoi(s); err == nil {
		switch num {
		case 1:
			return SigHup, nil
		case 2:
			return SigInt, nil
		case 9:
			return SigKill, nil
		case 15:
			return SigTerm, nil
		case 17, 19, 23:
			return SigStop, nil
		case 18, 25:
			return SigCont, nil
		default:
			return 0, fmt.Errorf("unsupported signal number %d", num)
		}
	}

	switch s {
	case "", "TERM":
		return SigTerm, nil
	case "KILL":
		return SigKill, nil
	case "INT":
		return SigInt, nil
	case "HUP":
		return SigHup, nil
	case "STOP":
		return SigStop, nil
	case "CONT":
		return SigCont, nil
	default:
		return 0, fmt.Errorf("unknown signal %q", raw)
	}
}

// ProcessInfo holds cross-platform metadata for a single running process.
type ProcessInfo struct {
	PID        int32
	User       string
	Name       string
	CPUPercent float64
	MemBytes   uint64
	MemPercent float32
	Status     string
}

// DiskInfo holds usage statistics for a mounted filesystem or drive.
type DiskInfo struct {
	Filesystem  string
	Mountpoint  string
	Fstype      string
	Total       uint64
	Used        uint64
	Free        uint64
	UsedPercent float64
}

// NetInterface holds address and state information for a network interface.
type NetInterface struct {
	Name  string
	MAC   string
	Addrs []string
	Up    bool
	MTU   int
}

// UptimeInfo holds boot time, uptime duration, and load averages when supported.
type UptimeInfo struct {
	BootTime time.Time
	Uptime   time.Duration
	Load1    float64
	Load5    float64
	Load15   float64
	HasLoad  bool
}

// ListProcesses returns running processes sorted by PID, optionally filtered
// case-insensitively by name substring.
func ListProcesses(filter string) ([]ProcessInfo, error) {
	procs, err := process.Processes()
	if err != nil {
		return nil, err
	}

	lowFilter := strings.ToLower(strings.TrimSpace(filter))
	out := make([]ProcessInfo, 0, len(procs))

	for _, p := range procs {
		info := ProcessInfo{PID: p.Pid}
		enrichProcess(&info, p)
		if info.Name == "" {
			info.Name = "?"
		}
		if lowFilter != "" && !strings.Contains(strings.ToLower(info.Name), lowFilter) {
			continue
		}
		out = append(out, info)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].PID < out[j].PID
	})
	return out, nil
}

// FindProcessesByName returns processes whose executable name matches name
// (case-insensitively, ignoring optional .exe suffix).
func FindProcessesByName(name string) ([]ProcessInfo, error) {
	all, err := ListProcesses("")
	if err != nil {
		return nil, err
	}
	target := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".exe")
	var matches []ProcessInfo
	for _, p := range all {
		cand := strings.TrimSuffix(strings.ToLower(filepath.Base(p.Name)), ".exe")
		if cand == target {
			matches = append(matches, p)
		}
	}
	return matches, nil
}

// ListDisks returns mounted filesystem usage statistics sorted by mountpoint.
func ListDisks() ([]DiskInfo, error) {
	parts, err := disk.Partitions(false)
	if err != nil {
		return nil, err
	}

	out := make([]DiskInfo, 0, len(parts))
	for _, part := range parts {
		usage, uErr := disk.Usage(part.Mountpoint)
		if uErr != nil {
			continue
		}
		out = append(out, DiskInfo{
			Filesystem:  filepath.ToSlash(part.Device),
			Mountpoint:  filepath.ToSlash(part.Mountpoint),
			Fstype:      part.Fstype,
			Total:       usage.Total,
			Used:        usage.Used,
			Free:        usage.Free,
			UsedPercent: usage.UsedPercent,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Mountpoint < out[j].Mountpoint
	})
	return out, nil
}

// ListInterfaces returns host network interfaces sorted by name.
func ListInterfaces() ([]NetInterface, error) {
	ifaces, err := gnet.Interfaces()
	if err != nil {
		return nil, err
	}

	out := make([]NetInterface, 0, len(ifaces))
	for _, iface := range ifaces {
		var addrs []string
		for _, a := range iface.Addrs {
			if a.Addr != "" {
				addrs = append(addrs, a.Addr)
			}
		}
		up := false
		for _, f := range iface.Flags {
			if strings.EqualFold(f, "up") {
				up = true
				break
			}
		}
		out = append(out, NetInterface{
			Name:  iface.Name,
			MAC:   iface.HardwareAddr,
			Addrs: addrs,
			Up:    up,
			MTU:   iface.MTU,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// GetUptime returns system uptime, boot time, and load averages where supported.
func GetUptime() (UptimeInfo, error) {
	upSec, err := host.Uptime()
	if err != nil {
		return UptimeInfo{}, err
	}
	bootSec, err := host.BootTime()
	if err != nil {
		bootSec = 0
	}

	info := UptimeInfo{
		BootTime: time.Unix(int64(bootSec), 0),
		Uptime:   time.Duration(upSec) * time.Second,
	}
	if avg, lErr := load.Avg(); lErr == nil && avg != nil {
		info.Load1 = avg.Load1
		info.Load5 = avg.Load5
		info.Load15 = avg.Load15
		info.HasLoad = true
	}
	return info, nil
}
