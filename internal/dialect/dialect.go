// Package dialect defines UniShell's four shell dialects (bash, mac, cmd,
// powershell) and detects which dialect a command belongs to in auto mode.
package dialect

import (
	"fmt"
	"strings"
)

// Dialect identifies a shell command syntax and userland convention.
type Dialect string

const (
	Auto       Dialect = "auto"
	Bash       Dialect = "bash"
	Mac        Dialect = "mac"
	Cmd        Dialect = "cmd"
	PowerShell Dialect = "powershell"
)

// All returns the four concrete dialects in canonical display order.
func All() []Dialect {
	return []Dialect{Bash, Mac, Cmd, PowerShell}
}

// Parse normalizes a dialect name or alias into a Dialect value.
func Parse(raw string) (Dialect, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return Auto, nil
	case "bash", "gnu", "linux":
		return Bash, nil
	case "mac", "macos", "bsd", "darwin", "zsh":
		return Mac, nil
	case "cmd", "windows":
		return Cmd, nil
	case "powershell", "ps", "pwsh":
		return PowerShell, nil
	default:
		return "", fmt.Errorf("unknown dialect %q (expected bash, mac, cmd, powershell, or auto)", raw)
	}
}

// NativeForOS returns the default concrete dialect for ambiguous commands
// on the given GOOS value.
func NativeForOS(hostOS string) Dialect {
	if hostOS == "darwin" {
		return Mac
	}
	return Bash
}

// Resolve returns the concrete dialect for d on hostOS, detecting from
// firstWord when d is Auto.
func Resolve(d Dialect, firstWord, hostOS string) Dialect {
	if d != "" && d != Auto {
		return d
	}
	return Detect(firstWord, hostOS)
}

// Detect guesses the dialect from the command's first word in auto mode.
// Ambiguous commands such as ls or cat resolve to NativeForOS(hostOS).
func Detect(firstWord, hostOS string) Dialect {
	lower := strings.ToLower(strings.TrimSpace(firstWord))
	if lower == "" {
		return NativeForOS(hostOS)
	}

	if isCmdCommand(lower) {
		return Cmd
	}
	if isPowerShellCommand(lower) {
		return PowerShell
	}
	if isMacOnlyCommand(lower) {
		return Mac
	}
	return NativeForOS(hostOS)
}

func isCmdCommand(lower string) bool {
	switch lower {
	case "dir", "type", "copy", "move", "del", "erase", "md", "rd", "rmdir",
		"cls", "findstr", "ren", "rename", "ver", "echo.", "tasklist", "taskkill", "ipconfig":
		return true
	default:
		return false
	}
}

func isPowerShellCommand(lower string) bool {
	switch lower {
	case "get-childitem", "gci",
		"get-content", "gc",
		"copy-item", "cpi",
		"move-item", "mi",
		"remove-item", "ri",
		"new-item", "ni",
		"select-string", "sls",
		"get-location", "gl",
		"set-location", "sl",
		"write-output",
		"clear-host",
		"get-process", "gps",
		"stop-process", "spps",
		"get-netipconfiguration",
		"get-psdrive":
		return true
	default:
		return false
	}
}

func isMacOnlyCommand(lower string) bool {
	switch lower {
	case "open", "pbcopy", "pbpaste", "say", "caffeinate", "sw_vers",
		"system_profiler", "diskutil", "launchctl", "defaults", "networksetup",
		"scutil", "pmset", "mdfind", "osascript", "hdiutil", "codesign", "vm_stat":
		return true
	default:
		return false
	}
}
