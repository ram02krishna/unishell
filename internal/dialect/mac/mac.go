// Package mac handles macOS-only commands from docs/macos-commands.md,
// running them natively on darwin, mapping to host equivalents on Linux and
// Windows, or failing clearly when no equivalent exists.
package mac

import (
	"fmt"
	"strings"
)

// Plan describes how a macOS-only command should be handled on a target OS.
type Plan struct {
	Native      bool
	Command     string
	Args        []string
	Note        string
	Unsupported bool
	Hint        string
	LinuxDesc   string
	CmdDesc     string
	PSDesc      string
}

type commandSpec struct {
	linuxDesc string
	cmdDesc   string
	psDesc    string
	hint      string
	linux     func(args []string, lookPath func(string) (string, error)) (string, []string, string)
	windows   func(args []string) (string, []string, string)
}

var catalog = map[string]commandSpec{
	"open": {
		linuxDesc: "xdg-open",
		cmdDesc:   "start",
		psDesc:    "Start-Process",
		linux: func(args []string, _ func(string) (string, error)) (string, []string, string) {
			return "xdg-open", args, "xdg-open"
		},
		windows: func(args []string) (string, []string, string) {
			cmdArgs := append([]string{"/c", "start", ""}, args...)
			return "cmd", cmdArgs, "start"
		},
	},
	"pbcopy": {
		linuxDesc: "xclip / xsel / wl-copy",
		cmdDesc:   "clip",
		psDesc:    "Set-Clipboard",
		linux: func(_ []string, lookPath func(string) (string, error)) (string, []string, string) {
			if hasBin(lookPath, "wl-copy") {
				return "wl-copy", nil, "wl-copy"
			}
			if hasBin(lookPath, "xsel") {
				return "xsel", []string{"--clipboard", "--input"}, "xsel"
			}
			return "xclip", []string{"-selection", "clipboard"}, "xclip"
		},
		windows: func(_ []string) (string, []string, string) {
			return "clip", nil, "clip"
		},
	},
	"pbpaste": {
		linuxDesc: "xclip / xsel / wl-paste",
		cmdDesc:   "powershell Get-Clipboard",
		psDesc:    "Get-Clipboard",
		linux: func(_ []string, lookPath func(string) (string, error)) (string, []string, string) {
			if hasBin(lookPath, "wl-paste") {
				return "wl-paste", nil, "wl-paste"
			}
			if hasBin(lookPath, "xsel") {
				return "xsel", []string{"--clipboard", "--output"}, "xsel"
			}
			return "xclip", []string{"-selection", "clipboard", "-o"}, "xclip"
		},
		windows: func(_ []string) (string, []string, string) {
			return "powershell", []string{"-NoProfile", "-Command", "Get-Clipboard"}, "Get-Clipboard"
		},
	},
	"say": {
		linuxDesc: "espeak / spd-say",
		cmdDesc:   "PowerShell System.Speech",
		psDesc:    "System.Speech.Synthesis.SpeechSynthesizer",
		linux: func(args []string, lookPath func(string) (string, error)) (string, []string, string) {
			if hasBin(lookPath, "spd-say") && !hasBin(lookPath, "espeak") {
				return "spd-say", args, "spd-say"
			}
			return "espeak", args, "espeak"
		},
		windows: func(args []string) (string, []string, string) {
			text := strings.ReplaceAll(strings.Join(args, " "), "'", "''")
			ps := fmt.Sprintf("Add-Type -AssemblyName System.Speech; (New-Object System.Speech.Synthesis.SpeechSynthesizer).Speak('%s')", text)
			return "powershell", []string{"-NoProfile", "-Command", ps}, "System.Speech"
		},
	},
	"caffeinate": {
		linuxDesc: "systemd-inhibit",
		cmdDesc:   "powercfg",
		psDesc:    "SetThreadExecutionState",
		linux: func(args []string, _ func(string) (string, error)) (string, []string, string) {
			if len(args) == 0 {
				return "systemd-inhibit", []string{"--what=idle", "sleep", "infinity"}, "systemd-inhibit"
			}
			return "systemd-inhibit", args, "systemd-inhibit"
		},
		windows: func(_ []string) (string, []string, string) {
			return "powercfg", []string{"/requests"}, "powercfg"
		},
	},
	"sw_vers": {
		linuxDesc: "lsb_release -a / uname -a",
		cmdDesc:   "ver",
		psDesc:    "Get-ComputerInfo",
		linux: func(_ []string, lookPath func(string) (string, error)) (string, []string, string) {
			if hasBin(lookPath, "lsb_release") {
				return "lsb_release", []string{"-a"}, "lsb_release -a"
			}
			return "uname", []string{"-a"}, "uname -a"
		},
		windows: func(_ []string) (string, []string, string) {
			return "cmd", []string{"/c", "ver"}, "ver"
		},
	},
	"system_profiler": {
		linuxDesc: "lshw / lscpu",
		cmdDesc:   "systeminfo",
		psDesc:    "Get-ComputerInfo",
		linux: func(_ []string, lookPath func(string) (string, error)) (string, []string, string) {
			if hasBin(lookPath, "lshw") {
				return "lshw", []string{"-short"}, "lshw"
			}
			return "lscpu", nil, "lscpu"
		},
		windows: func(_ []string) (string, []string, string) {
			return "systeminfo", nil, "systeminfo"
		},
	},
	"diskutil": {
		linuxDesc: "lsblk",
		cmdDesc:   "diskpart",
		psDesc:    "Get-Disk / Get-Volume",
		linux: func(_ []string, _ func(string) (string, error)) (string, []string, string) {
			return "lsblk", nil, "lsblk"
		},
		windows: func(_ []string) (string, []string, string) {
			return "powershell", []string{"-NoProfile", "-Command", "Get-Disk; Get-Volume"}, "Get-Disk"
		},
	},
	"launchctl": {
		linuxDesc: "systemctl list-units",
		cmdDesc:   "sc query",
		psDesc:    "Get-Service",
		linux: func(_ []string, _ func(string) (string, error)) (string, []string, string) {
			return "systemctl", []string{"list-units"}, "systemctl list-units"
		},
		windows: func(_ []string) (string, []string, string) {
			return "sc", []string{"query"}, "sc query"
		},
	},
	"defaults": {
		linuxDesc: "gsettings get / dconf read",
		cmdDesc:   "reg query",
		psDesc:    "Get-ItemProperty",
		linux: func(args []string, lookPath func(string) (string, error)) (string, []string, string) {
			if len(args) > 0 && args[0] == "read" {
				args = args[1:]
			}
			if hasBin(lookPath, "dconf") && !hasBin(lookPath, "gsettings") {
				return "dconf", append([]string{"read"}, args...), "dconf read"
			}
			return "gsettings", append([]string{"get"}, args...), "gsettings get"
		},
		windows: func(args []string) (string, []string, string) {
			if len(args) > 0 && args[0] == "read" {
				args = args[1:]
			}
			return "reg", append([]string{"query"}, args...), "reg query"
		},
	},
	"networksetup": {
		linuxDesc: "nmcli device",
		cmdDesc:   "netsh interface show interface",
		psDesc:    "Get-NetAdapter",
		linux: func(_ []string, _ func(string) (string, error)) (string, []string, string) {
			return "nmcli", []string{"device"}, "nmcli device"
		},
		windows: func(_ []string) (string, []string, string) {
			return "netsh", []string{"interface", "show", "interface"}, "netsh interface show interface"
		},
	},
	"scutil": {
		linuxDesc: "hostnamectl",
		cmdDesc:   "hostname",
		psDesc:    "$env:COMPUTERNAME",
		linux: func(_ []string, _ func(string) (string, error)) (string, []string, string) {
			return "hostnamectl", nil, "hostnamectl"
		},
		windows: func(_ []string) (string, []string, string) {
			return "hostname", nil, "hostname"
		},
	},
	"pmset": {
		linuxDesc: "upower -i",
		cmdDesc:   "powercfg /batteryreport",
		psDesc:    "Get-CimInstance Win32_Battery",
		linux: func(_ []string, _ func(string) (string, error)) (string, []string, string) {
			return "upower", []string{"-i", "/org/freedesktop/UPower/devices/battery_BAT0"}, "upower -i"
		},
		windows: func(_ []string) (string, []string, string) {
			return "powercfg", []string{"/batteryreport"}, "powercfg /batteryreport"
		},
	},
	"mdfind": {
		linuxDesc: "locate / find",
		cmdDesc:   "where /r",
		psDesc:    "Get-ChildItem -Recurse",
		linux: func(args []string, lookPath func(string) (string, error)) (string, []string, string) {
			if hasBin(lookPath, "locate") {
				return "locate", args, "locate"
			}
			pat := "*"
			if len(args) > 0 {
				pat = "*" + args[0] + "*"
			}
			return "find", []string{".", "-name", pat}, "find"
		},
		windows: func(args []string) (string, []string, string) {
			query := "*"
			if len(args) > 0 {
				query = "*" + args[0] + "*"
			}
			return "where", []string{"/r", ".", query}, "where /r"
		},
	},
	"osascript": {
		hint: "AppleScript automation has no Linux or Windows equivalent",
	},
	"hdiutil": {
		hint: "macOS disk image manipulation (.dmg) has no direct Linux or Windows equivalent",
	},
	"codesign": {
		hint: "macOS Mach-O code signing is only supported on macOS",
	},
	"vm_stat": {
		linuxDesc: "vmstat",
		cmdDesc:   "systeminfo",
		psDesc:    "Get-CimInstance Win32_OperatingSystem",
		linux: func(args []string, _ func(string) (string, error)) (string, []string, string) {
			return "vmstat", args, "vmstat"
		},
		windows: func(_ []string) (string, []string, string) {
			return "systeminfo", nil, "systeminfo"
		},
	},
	"top": {
		linuxDesc: "top -b -n 1",
		cmdDesc:   "tasklist",
		psDesc:    "Get-Process",
		linux: func(args []string, _ func(string) (string, error)) (string, []string, string) {
			return "top", []string{"-b", "-n", "1"}, "top -b -n 1"
		},
		windows: func(_ []string) (string, []string, string) {
			return "tasklist", nil, "tasklist"
		},
	},
	"netstat": {
		linuxDesc: "ip route",
		cmdDesc:   "route print",
		psDesc:    "Get-NetRoute",
		linux: func(_ []string, _ func(string) (string, error)) (string, []string, string) {
			return "ip", []string{"route"}, "ip route"
		},
		windows: func(_ []string) (string, []string, string) {
			return "route", []string{"print"}, "route print"
		},
	},
	"sysctl": {
		linuxDesc: "sysctl",
		cmdDesc:   "systeminfo",
		psDesc:    "Get-ComputerInfo",
		linux: func(args []string, _ func(string) (string, error)) (string, []string, string) {
			return "sysctl", args, "sysctl"
		},
		windows: func(_ []string) (string, []string, string) {
			return "systeminfo", nil, "systeminfo"
		},
	},
	"lsof": {
		linuxDesc: "lsof",
		cmdDesc:   "openfiles",
		psDesc:    "Get-Process",
		linux: func(args []string, _ func(string) (string, error)) (string, []string, string) {
			return "lsof", args, "lsof"
		},
		windows: func(args []string) (string, []string, string) {
			return "openfiles", args, "openfiles"
		},
	},
}

// IsMacOnly reports whether cmd is a macOS-specific command handled by this package.
func IsMacOnly(cmd string) bool {
	_, ok := catalog[cmd]
	return ok
}

// Resolve determines how to run or explain the macOS-only command args[0] on hostOS.
func Resolve(hostOS string, args []string, lookPath func(string) (string, error)) (Plan, bool) {
	if len(args) == 0 {
		return Plan{}, false
	}
	name := args[0]
	spec, ok := catalog[name]
	if !ok {
		return Plan{}, false
	}

	plan := Plan{
		LinuxDesc: spec.linuxDesc,
		CmdDesc:   spec.cmdDesc,
		PSDesc:    spec.psDesc,
	}

	if hostOS == "darwin" {
		plan.Native = true
		plan.Command = name
		plan.Args = append([]string(nil), args[1:]...)
		return plan, true
	}

	if spec.linux == nil || spec.windows == nil {
		plan.Unsupported = true
		plan.Hint = fmt.Sprintf("%s: macOS only (%s)", name, spec.hint)
		return plan, true
	}

	var mappedCmd string
	var mappedArgs []string
	var label string

	switch hostOS {
	case "windows":
		mappedCmd, mappedArgs, label = spec.windows(args[1:])
	default:
		mappedCmd, mappedArgs, label = spec.linux(args[1:], lookPath)
	}

	plan.Command = mappedCmd
	plan.Args = mappedArgs
	plan.Note = fmt.Sprintf("%s -> %s", name, label)
	return plan, true
}

func hasBin(lookPath func(string) (string, error), name string) bool {
	if lookPath == nil {
		return false
	}
	_, err := lookPath(name)
	return err == nil
}
