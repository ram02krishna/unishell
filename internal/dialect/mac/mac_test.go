package mac

import (
	"errors"
	"strings"
	"testing"
)

func TestResolve(t *testing.T) {
	allCmds := []string{
		"open", "pbcopy", "pbpaste", "say", "caffeinate", "sw_vers",
		"system_profiler", "diskutil", "launchctl", "defaults",
		"networksetup", "scutil", "pmset", "mdfind", "osascript",
		"hdiutil", "codesign",
	}

	for _, name := range allCmds {
		t.Run("darwin native "+name, func(t *testing.T) {
			plan, ok := Resolve("darwin", []string{name, "arg1"}, nil)
			if !ok || !plan.Native || plan.Command != name {
				t.Fatalf("darwin Resolve(%q) = %#v, ok=%v", name, plan, ok)
			}
		})
	}

	tests := []struct {
		name        string
		hostOS      string
		args        []string
		available   map[string]bool
		wantCmd     string
		wantNote    string
		wantUnsup   bool
		wantHintSub string
	}{
		{
			name:     "open on linux",
			hostOS:   "linux",
			args:     []string{"open", "https://example.com"},
			wantCmd:  "xdg-open",
			wantNote: "open -> xdg-open",
		},
		{
			name:     "open on windows",
			hostOS:   "windows",
			args:     []string{"open", "readme.md"},
			wantCmd:  "cmd",
			wantNote: "open -> start",
		},
		{
			name:      "pbcopy on linux prefers wl-copy when available",
			hostOS:    "linux",
			args:      []string{"pbcopy"},
			available: map[string]bool{"wl-copy": true},
			wantCmd:   "wl-copy",
			wantNote:  "pbcopy -> wl-copy",
		},
		{
			name:     "pbcopy on windows maps to clip",
			hostOS:   "windows",
			args:     []string{"pbcopy"},
			wantCmd:  "clip",
			wantNote: "pbcopy -> clip",
		},
		{
			name:     "pbpaste on windows maps to powershell Get-Clipboard",
			hostOS:   "windows",
			args:     []string{"pbpaste"},
			wantCmd:  "powershell",
			wantNote: "pbpaste -> Get-Clipboard",
		},
		{
			name:     "sw_vers on linux with lsb_release",
			hostOS:   "linux",
			args:     []string{"sw_vers"},
			available: map[string]bool{"lsb_release": true},
			wantCmd:  "lsb_release",
			wantNote: "sw_vers -> lsb_release -a",
		},
		{
			name:     "sw_vers on windows maps to ver",
			hostOS:   "windows",
			args:     []string{"sw_vers"},
			wantCmd:  "cmd",
			wantNote: "sw_vers -> ver",
		},
		{
			name:     "diskutil list on linux maps to lsblk",
			hostOS:   "linux",
			args:     []string{"diskutil", "list"},
			wantCmd:  "lsblk",
			wantNote: "diskutil -> lsblk",
		},
		{
			name:     "launchctl list on windows maps to sc query",
			hostOS:   "windows",
			args:     []string{"launchctl", "list"},
			wantCmd:  "sc",
			wantNote: "launchctl -> sc query",
		},
		{
			name:     "scutil on linux maps to hostnamectl",
			hostOS:   "linux",
			args:     []string{"scutil", "--get", "ComputerName"},
			wantCmd:  "hostnamectl",
			wantNote: "scutil -> hostnamectl",
		},
		{
			name:        "osascript fails on linux with macOS only",
			hostOS:      "linux",
			args:        []string{"osascript", "-e", "beep"},
			wantUnsup:   true,
			wantHintSub: "macOS only",
		},
		{
			name:        "hdiutil fails on windows with macOS only",
			hostOS:      "windows",
			args:        []string{"hdiutil", "info"},
			wantUnsup:   true,
			wantHintSub: "macOS only",
		},
		{
			name:        "codesign fails on linux with macOS only",
			hostOS:      "linux",
			args:        []string{"codesign", "-dv", "app"},
			wantUnsup:   true,
			wantHintSub: "macOS only",
		},
		{
			name:      "pbcopy on linux with xsel",
			hostOS:    "linux",
			args:      []string{"pbcopy"},
			available: map[string]bool{"xsel": true},
			wantCmd:   "xsel",
			wantNote:  "pbcopy -> xsel",
		},
		{
			name:     "pbcopy on linux fallback xclip",
			hostOS:   "linux",
			args:     []string{"pbcopy"},
			wantCmd:  "xclip",
			wantNote: "pbcopy -> xclip",
		},
		{
			name:      "pbpaste on linux with wl-paste",
			hostOS:    "linux",
			args:      []string{"pbpaste"},
			available: map[string]bool{"wl-paste": true},
			wantCmd:   "wl-paste",
			wantNote:  "pbpaste -> wl-paste",
		},
		{
			name:      "pbpaste on linux with xsel",
			hostOS:    "linux",
			args:      []string{"pbpaste"},
			available: map[string]bool{"xsel": true},
			wantCmd:   "xsel",
			wantNote:  "pbpaste -> xsel",
		},
		{
			name:     "pbpaste on linux fallback xclip",
			hostOS:   "linux",
			args:     []string{"pbpaste"},
			wantCmd:  "xclip",
			wantNote: "pbpaste -> xclip",
		},
		{
			name:      "say on linux prefers spd-say when espeak absent",
			hostOS:    "linux",
			args:      []string{"say", "hello"},
			available: map[string]bool{"spd-say": true},
			wantCmd:   "spd-say",
			wantNote:  "say -> spd-say",
		},
		{
			name:     "say on windows uses PowerShell System.Speech",
			hostOS:   "windows",
			args:     []string{"say", "hello"},
			wantCmd:  "powershell",
			wantNote: "say -> System.Speech",
		},
		{
			name:     "caffeinate on linux maps to systemd-inhibit",
			hostOS:   "linux",
			args:     []string{"caffeinate"},
			wantCmd:  "systemd-inhibit",
			wantNote: "caffeinate -> systemd-inhibit",
		},
		{
			name:     "caffeinate on windows maps to powercfg",
			hostOS:   "windows",
			args:     []string{"caffeinate"},
			wantCmd:  "powercfg",
			wantNote: "caffeinate -> powercfg",
		},
		{
			name:     "sw_vers on linux fallback uname",
			hostOS:   "linux",
			args:     []string{"sw_vers"},
			wantCmd:  "uname",
			wantNote: "sw_vers -> uname -a",
		},
		{
			name:      "system_profiler on linux prefers lshw",
			hostOS:    "linux",
			args:      []string{"system_profiler"},
			available: map[string]bool{"lshw": true},
			wantCmd:   "lshw",
			wantNote:  "system_profiler -> lshw",
		},
		{
			name:     "system_profiler on linux fallback lscpu",
			hostOS:   "linux",
			args:     []string{"system_profiler"},
			wantCmd:  "lscpu",
			wantNote: "system_profiler -> lscpu",
		},
		{
			name:     "system_profiler on windows maps to systeminfo",
			hostOS:   "windows",
			args:     []string{"system_profiler"},
			wantCmd:  "systeminfo",
			wantNote: "system_profiler -> systeminfo",
		},
		{
			name:     "diskutil list on windows maps to powershell Get-Disk",
			hostOS:   "windows",
			args:     []string{"diskutil", "list"},
			wantCmd:  "powershell",
			wantNote: "diskutil -> Get-Disk",
		},
		{
			name:     "launchctl list on linux maps to systemctl",
			hostOS:   "linux",
			args:     []string{"launchctl", "list"},
			wantCmd:  "systemctl",
			wantNote: "launchctl -> systemctl list-units",
		},
		{
			name:      "defaults read on linux prefers dconf when gsettings missing",
			hostOS:    "linux",
			args:      []string{"defaults", "read", "com.apple.dock"},
			available: map[string]bool{"dconf": true},
			wantCmd:   "dconf",
			wantNote:  "defaults -> dconf read",
		},
		{
			name:     "defaults read on windows maps to reg query",
			hostOS:   "windows",
			args:     []string{"defaults", "read", "com.apple.dock"},
			wantCmd:  "reg",
			wantNote: "defaults -> reg query",
		},
		{
			name:     "networksetup on linux maps to nmcli",
			hostOS:   "linux",
			args:     []string{"networksetup", "-listallhardwareports"},
			wantCmd:  "nmcli",
			wantNote: "networksetup -> nmcli device",
		},
		{
			name:     "networksetup on windows maps to netsh",
			hostOS:   "windows",
			args:     []string{"networksetup", "-listallhardwareports"},
			wantCmd:  "netsh",
			wantNote: "networksetup -> netsh interface show interface",
		},
		{
			name:     "scutil on windows maps to hostname",
			hostOS:   "windows",
			args:     []string{"scutil", "--get", "ComputerName"},
			wantCmd:  "hostname",
			wantNote: "scutil -> hostname",
		},
		{
			name:     "pmset on linux maps to upower",
			hostOS:   "linux",
			args:     []string{"pmset", "-g", "batt"},
			wantCmd:  "upower",
			wantNote: "pmset -> upower -i",
		},
		{
			name:     "pmset on windows maps to powercfg /batteryreport",
			hostOS:   "windows",
			args:     []string{"pmset", "-g", "batt"},
			wantCmd:  "powercfg",
			wantNote: "pmset -> powercfg /batteryreport",
		},
		{
			name:      "mdfind on linux prefers locate",
			hostOS:    "linux",
			args:      []string{"mdfind", "invoice"},
			available: map[string]bool{"locate": true},
			wantCmd:   "locate",
			wantNote:  "mdfind -> locate",
		},
		{
			name:     "mdfind on linux fallback find",
			hostOS:   "linux",
			args:     []string{"mdfind", "invoice"},
			wantCmd:  "find",
			wantNote: "mdfind -> find",
		},
		{
			name:     "mdfind on windows maps to where /r",
			hostOS:   "windows",
			args:     []string{"mdfind", "invoice"},
			wantCmd:  "where",
			wantNote: "mdfind -> where /r",
		},
		{
			name:     "vm_stat on linux maps to vmstat",
			hostOS:   "linux",
			args:     []string{"vm_stat"},
			wantCmd:  "vmstat",
			wantNote: "vm_stat -> vmstat",
		},
		{
			name:     "vm_stat on windows maps to systeminfo",
			hostOS:   "windows",
			args:     []string{"vm_stat"},
			wantCmd:  "systeminfo",
			wantNote: "vm_stat -> systeminfo",
		},
		{
			name:     "top on linux maps to top -b -n 1",
			hostOS:   "linux",
			args:     []string{"top"},
			wantCmd:  "top",
			wantNote: "top -> top -b -n 1",
		},
		{
			name:     "top on windows maps to tasklist",
			hostOS:   "windows",
			args:     []string{"top"},
			wantCmd:  "tasklist",
			wantNote: "top -> tasklist",
		},
		{
			name:     "netstat on linux maps to ip route",
			hostOS:   "linux",
			args:     []string{"netstat", "-rn"},
			wantCmd:  "ip",
			wantNote: "netstat -> ip route",
		},
		{
			name:     "netstat on windows maps to route print",
			hostOS:   "windows",
			args:     []string{"netstat", "-rn"},
			wantCmd:  "route",
			wantNote: "netstat -> route print",
		},
		{
			name:     "sysctl on windows maps to systeminfo",
			hostOS:   "windows",
			args:     []string{"sysctl", "-a"},
			wantCmd:  "systeminfo",
			wantNote: "sysctl -> systeminfo",
		},
		{
			name:     "lsof on windows maps to openfiles",
			hostOS:   "windows",
			args:     []string{"lsof"},
			wantCmd:  "openfiles",
			wantNote: "lsof -> openfiles",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lookPath := func(bin string) (string, error) {
				if tc.available[bin] {
					return "/usr/bin/" + bin, nil
				}
				return "", errors.New("not found")
			}

			plan, ok := Resolve(tc.hostOS, tc.args, lookPath)
			if !ok {
				t.Fatalf("expected %q to be recognized as macOS-only", tc.args[0])
			}
			if tc.wantUnsup {
				if !plan.Unsupported || !strings.Contains(plan.Hint, tc.wantHintSub) {
					t.Fatalf("got plan=%#v, want unsupported containing %q", plan, tc.wantHintSub)
				}
				return
			}
			if plan.Command != tc.wantCmd {
				t.Fatalf("Command = %q, want %q", plan.Command, tc.wantCmd)
			}
			if plan.Note != tc.wantNote {
				t.Fatalf("Note = %q, want %q", plan.Note, tc.wantNote)
			}
		})
	}
}
