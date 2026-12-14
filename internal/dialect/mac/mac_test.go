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
