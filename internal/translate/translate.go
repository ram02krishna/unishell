// Package translate converts commands written in Bash, Mac, Cmd, or PowerShell
// dialects into canonical Invocations and formats cross-dialect explanations.
package translate

import (
	"fmt"
	"os"
	"strings"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/dialect"
)

type cmdMapping struct {
	canonical string
	fromCmd   func(args []string) (builtins.Invocation, error)
	fromPS    func(args []string) (builtins.Invocation, error)
}

var cmdDispatch = map[string]string{
	"dir":      "ls",
	"type":     "cat",
	"copy":     "cp",
	"move":     "mv",
	"del":      "rm",
	"erase":    "rm",
	"md":       "mkdir",
	"findstr":  "grep",
	"cls":      "clear",
	"echo.":    "echo",
	"tasklist": "ps",
	"taskkill": "kill",
	"ipconfig": "netinfo",
	"whoami":   "whoami",
	"hostname": "hostname",
}

var psDispatch = map[string]string{
	"get-childitem":        "ls",
	"gci":                  "ls",
	"get-content":          "cat",
	"gc":                   "cat",
	"copy-item":            "cp",
	"cpi":                  "cp",
	"move-item":            "mv",
	"mi":                   "mv",
	"remove-item":          "rm",
	"ri":                   "rm",
	"new-item":             "mkdir",
	"ni":                   "mkdir",
	"select-string":        "grep",
	"sls":                  "grep",
	"get-location":         "pwd",
	"gl":                   "pwd",
	"set-location":         "cd",
	"sl":                   "cd",
	"write-output":         "echo",
	"clear-host":           "clear",
	"get-process":          "ps",
	"gps":                  "ps",
	"stop-process":         "kill",
	"spps":                 "kill",
	"get-netipconfiguration": "netinfo",
	"get-psdrive":          "df",
}

// Translate converts a dialect-specific command invocation into a canonical
// builtins.Invocation. Unknown dialect flags return a descriptive error.
func Translate(d dialect.Dialect, args []string) (builtins.Invocation, error) {
	if len(args) == 0 {
		return builtins.Invocation{}, nil
	}

	rawCmd := args[0]
	rest := args[1:]

	switch d {
	case dialect.Bash, dialect.Auto, "":
		return translateBash(rawCmd, rest)

	case dialect.Mac:
		return translateMac(rawCmd, rest)

	case dialect.Cmd:
		return translateCmd(rawCmd, rest)

	case dialect.PowerShell:
		return translatePowerShell(rawCmd, rest)

	default:
		return builtins.Invocation{}, fmt.Errorf("unsupported dialect %q", d)
	}
}

func translateBash(rawCmd string, args []string) (builtins.Invocation, error) {
	switch rawCmd {
	case "ifconfig":
		return builtins.Invocation{Cmd: "netinfo", Args: append([]string(nil), args...), Flags: map[string]string{}}, nil
	case "ip":
		if len(args) > 0 && (args[0] == "addr" || args[0] == "address" || args[0] == "a") {
			return builtins.Invocation{Cmd: "netinfo", Args: append([]string(nil), args[1:]...), Flags: map[string]string{}}, nil
		}
		return builtins.Invocation{Cmd: rawCmd, Args: append([]string(nil), args...), Flags: map[string]string{}}, nil
	default:
		return builtins.Invocation{Cmd: rawCmd, Args: append([]string(nil), args...), Flags: map[string]string{}}, nil
	}
}

func translateMac(rawCmd string, args []string) (builtins.Invocation, error) {
	switch rawCmd {
	case "ifconfig":
		return builtins.Invocation{
			Cmd:   "netinfo",
			Args:  append([]string{"--bsd"}, args...),
			Flags: map[string]string{"bsd": "true"},
		}, nil
	default:
		return builtins.Invocation{Cmd: rawCmd, Args: append([]string(nil), args...), Flags: map[string]string{}}, nil
	}
}

func translateCmd(rawCmd string, args []string) (builtins.Invocation, error) {
	lower := strings.ToLower(rawCmd)

	if lower == "cd" {
		if len(args) == 0 {
			return builtins.Invocation{Cmd: "pwd", Flags: map[string]string{}}, nil
		}
		return builtins.Invocation{Cmd: "cd", Args: append([]string(nil), args...), Flags: map[string]string{}}, nil
	}

	if lower == "echo" {
		return builtins.Invocation{Cmd: "echo", Args: append([]string(nil), args...), Flags: map[string]string{}}, nil
	}
	if lower == "echo." {
		return builtins.Invocation{Cmd: "echo", Args: nil, Flags: map[string]string{}}, nil
	}
	if lower == "set" {
		if len(args) == 0 {
			return builtins.Invocation{Cmd: "env", Flags: map[string]string{}}, nil
		}
		return builtins.Invocation{Cmd: "export", Args: append([]string(nil), args...), Flags: map[string]string{}}, nil
	}

	canonical, ok := cmdDispatch[lower]
	if !ok {
		return builtins.Invocation{Cmd: rawCmd, Args: append([]string(nil), args...), Flags: map[string]string{}}, nil
	}

	switch canonical {
	case "ls":
		return cmdDir(args)
	case "cat":
		return cmdNoFlags("type", "cat", args)
	case "cp":
		return cmdCopy(args)
	case "mv":
		return cmdMove(args)
	case "rm":
		return cmdDel(rawCmd, args)
	case "mkdir":
		return cmdMkdir(args)
	case "grep":
		return cmdFindstr(args)
	case "clear":
		return cmdNoFlags("cls", "clear", args)
	case "ps":
		return cmdTasklist(args)
	case "kill":
		return cmdTaskkill(args)
	case "netinfo":
		return cmdIpconfig(args)
	case "whoami", "hostname":
		return cmdNoFlags(lower, canonical, args)
	default:
		return builtins.Invocation{Cmd: canonical, Args: append([]string(nil), args...), Flags: map[string]string{}}, nil
	}
}

func isCmdFlag(a string) bool {
	if !strings.HasPrefix(a, "/") || len(a) <= 1 {
		return false
	}
	low := strings.ToLower(a)
	if strings.HasPrefix(low, "/c:") || strings.HasPrefix(low, "/a:") || strings.HasPrefix(low, "/-") {
		return true
	}
	// Multi-segment /foo/bar arguments are POSIX paths, not cmd flags.
	if strings.ContainsRune(a[1:], '/') {
		return false
	}
	// Single-segment /dir existing on disk (e.g. /tmp) is a POSIX path.
	if len(a) > 2 {
		if _, err := os.Stat(a); err == nil {
			return false
		}
	}
	return true
}

func cmdDir(args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	var outFlags []string
	var pos []string
	seenA, seenR := false, false

	for _, a := range args {
		low := strings.ToLower(a)
		if isCmdFlag(a) {
			switch {
			case low == "/w" || low == "/b":
				flags["wide"] = "true"
			case low == "/a" || strings.HasPrefix(low, "/a:"):
				if !seenA {
					outFlags = append(outFlags, "-a")
					seenA = true
				}
				flags["a"] = "true"
			case low == "/s":
				if !seenR {
					outFlags = append(outFlags, "-R")
					seenR = true
				}
				flags["R"] = "true"
			case low == "/q":
				// Owner display toggle; accepted in canonical ls -l/default.
			default:
				return builtins.Invocation{}, fmt.Errorf("cmd dir: unknown flag %q", a)
			}
			continue
		}
		pos = append(pos, a)
	}

	return builtins.Invocation{
		Cmd:   "ls",
		Args:  append(outFlags, pos...),
		Flags: flags,
	}, nil
}

func cmdNoFlags(cmdName, canonical string, args []string) (builtins.Invocation, error) {
	var pos []string
	for _, a := range args {
		if isCmdFlag(a) {
			return builtins.Invocation{}, fmt.Errorf("cmd %s: unknown flag %q", cmdName, a)
		}
		pos = append(pos, a)
	}
	return builtins.Invocation{Cmd: canonical, Args: pos, Flags: map[string]string{}}, nil
}

func cmdCopy(args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	var pos []string
	for _, a := range args {
		low := strings.ToLower(a)
		if isCmdFlag(a) {
			switch low {
			case "/y", "/v", "/-y":
				flags[strings.TrimPrefix(low, "/")] = "true"
			default:
				return builtins.Invocation{}, fmt.Errorf("cmd copy: unknown flag %q", a)
			}
			continue
		}
		pos = append(pos, a)
	}
	return builtins.Invocation{Cmd: "cp", Args: pos, Flags: flags}, nil
}

func cmdMove(args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	var pos []string
	for _, a := range args {
		low := strings.ToLower(a)
		if isCmdFlag(a) {
			switch low {
			case "/y", "/-y":
				flags[strings.TrimPrefix(low, "/")] = "true"
			default:
				return builtins.Invocation{}, fmt.Errorf("cmd move: unknown flag %q", a)
			}
			continue
		}
		pos = append(pos, a)
	}
	return builtins.Invocation{Cmd: "mv", Args: pos, Flags: flags}, nil
}

func cmdDel(rawCmd string, args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	var outFlags []string
	var pos []string
	seenR, seenF := false, false

	for _, a := range args {
		low := strings.ToLower(a)
		if isCmdFlag(a) {
			switch low {
			case "/s":
				if !seenR {
					outFlags = append(outFlags, "-r")
					seenR = true
				}
				flags["r"] = "true"
			case "/q", "/f":
				if !seenF {
					outFlags = append(outFlags, "-f")
					seenF = true
				}
				flags["f"] = "true"
			default:
				return builtins.Invocation{}, fmt.Errorf("cmd %s: unknown flag %q", rawCmd, a)
			}
			continue
		}
		pos = append(pos, a)
	}
	return builtins.Invocation{Cmd: "rm", Args: append(outFlags, pos...), Flags: flags}, nil
}

func cmdMkdir(args []string) (builtins.Invocation, error) {
	var pos []string
	for _, a := range args {
		if isCmdFlag(a) {
			return builtins.Invocation{}, fmt.Errorf("cmd md: unknown flag %q", a)
		}
		pos = append(pos, a)
	}
	// Windows md creates intermediate directories by default.
	return builtins.Invocation{
		Cmd:   "mkdir",
		Args:  append([]string{"-p"}, pos...),
		Flags: map[string]string{"p": "true"},
	}, nil
}

func cmdFindstr(args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	var outFlags []string
	var pos []string
	seenI, seenN, seenV, seenR := false, false, false, false

	for _, a := range args {
		low := strings.ToLower(a)
		if isCmdFlag(a) {
			switch {
			case low == "/i":
				if !seenI {
					outFlags = append(outFlags, "-i")
					seenI = true
				}
				flags["i"] = "true"
			case low == "/n":
				if !seenN {
					outFlags = append(outFlags, "-n")
					seenN = true
				}
				flags["n"] = "true"
			case low == "/v":
				if !seenV {
					outFlags = append(outFlags, "-v")
					seenV = true
				}
				flags["v"] = "true"
			case low == "/s":
				if !seenR {
					outFlags = append(outFlags, "-r")
					seenR = true
				}
				flags["r"] = "true"
			case low == "/r":
				// Regex matching is default in grep.
			case strings.HasPrefix(low, "/c:"):
				pos = append(pos, a[3:])
			default:
				return builtins.Invocation{}, fmt.Errorf("cmd findstr: unknown flag %q", a)
			}
			continue
		}
		pos = append(pos, a)
	}
	return builtins.Invocation{Cmd: "grep", Args: append(outFlags, pos...), Flags: flags}, nil
}

func translatePowerShell(rawCmd string, args []string) (builtins.Invocation, error) {
	lower := strings.ToLower(rawCmd)
	canonical, ok := psDispatch[lower]
	if !ok {
		return builtins.Invocation{Cmd: rawCmd, Args: append([]string(nil), args...), Flags: map[string]string{}}, nil
	}

	switch canonical {
	case "ls":
		return psGetChildItem(rawCmd, args)
	case "cat":
		return psPathOnly(rawCmd, "cat", args)
	case "cp":
		return psCopyMove(rawCmd, "cp", true, args)
	case "mv":
		return psCopyMove(rawCmd, "mv", false, args)
	case "rm":
		return psRemoveItem(rawCmd, args)
	case "mkdir":
		return psNewItem(rawCmd, args)
	case "grep":
		return psSelectString(rawCmd, args)
	case "pwd":
		return psNoFlags(rawCmd, "pwd", args)
	case "cd":
		return psPathOnly(rawCmd, "cd", args)
	case "echo":
		return psWriteOutput(rawCmd, args)
	case "clear":
		return psNoFlags(rawCmd, "clear", args)
	case "ps":
		return psGetProcess(rawCmd, args)
	case "kill":
		return psStopProcess(rawCmd, args)
	case "netinfo":
		return psNetIPConfig(rawCmd, args)
	case "df":
		return psGetPSDrive(rawCmd, args)
	default:
		return builtins.Invocation{Cmd: canonical, Args: append([]string(nil), args...), Flags: map[string]string{}}, nil
	}
}

func cmdTasklist(args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		low := strings.ToLower(a)
		if isCmdFlag(a) {
			switch low {
			case "/v", "/nh":
				flags[strings.TrimPrefix(low, "/")] = "true"
			case "/fi":
				if i+1 >= len(args) {
					return builtins.Invocation{}, fmt.Errorf("cmd tasklist: /fi requires a filter")
				}
				i++
				pos = append(pos, args[i])
			default:
				return builtins.Invocation{}, fmt.Errorf("cmd tasklist: unknown flag %q", a)
			}
			continue
		}
		pos = append(pos, a)
	}
	return builtins.Invocation{Cmd: "ps", Args: pos, Flags: flags}, nil
}

func cmdTaskkill(args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	var outArgs []string
	force := false

	for i := 0; i < len(args); i++ {
		a := args[i]
		low := strings.ToLower(a)
		if isCmdFlag(a) {
			switch low {
			case "/f":
				force = true
				flags["9"] = "true"
			case "/pid", "/im":
				if i+1 >= len(args) {
					return builtins.Invocation{}, fmt.Errorf("cmd taskkill: %s requires a value", a)
				}
				i++
				outArgs = append(outArgs, args[i])
			case "/t":
				flags["t"] = "true"
			default:
				return builtins.Invocation{}, fmt.Errorf("cmd taskkill: unknown flag %q", a)
			}
			continue
		}
		outArgs = append(outArgs, a)
	}
	if force {
		outArgs = append([]string{"-9"}, outArgs...)
	}
	return builtins.Invocation{Cmd: "kill", Args: outArgs, Flags: flags}, nil
}

func cmdIpconfig(args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	var pos []string
	for _, a := range args {
		low := strings.ToLower(a)
		if isCmdFlag(a) {
			switch low {
			case "/all":
				flags["all"] = "true"
			default:
				return builtins.Invocation{}, fmt.Errorf("cmd ipconfig: unknown flag %q", a)
			}
			continue
		}
		pos = append(pos, a)
	}
	return builtins.Invocation{Cmd: "netinfo", Args: pos, Flags: flags}, nil
}

func psGetProcess(cmdName string, args []string) (builtins.Invocation, error) {
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		low := strings.ToLower(a)
		if strings.HasPrefix(low, "-") && len(low) > 1 {
			if low == "-name" {
				if i+1 >= len(args) {
					return builtins.Invocation{}, fmt.Errorf("powershell %s: -Name requires a value", cmdName)
				}
				i++
				pos = append(pos, args[i])
				continue
			}
			return builtins.Invocation{}, fmt.Errorf("powershell %s: unknown flag %q", cmdName, a)
		}
		pos = append(pos, a)
	}
	return builtins.Invocation{Cmd: "ps", Args: pos, Flags: map[string]string{}}, nil
}

func psStopProcess(cmdName string, args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	var outArgs []string
	force := false

	for i := 0; i < len(args); i++ {
		a := args[i]
		low := strings.ToLower(a)
		if strings.HasPrefix(low, "-") && len(low) > 1 {
			switch low {
			case "-id", "-name":
				if i+1 >= len(args) {
					return builtins.Invocation{}, fmt.Errorf("powershell %s: %s requires a value", cmdName, a)
				}
				i++
				outArgs = append(outArgs, args[i])
			case "-force":
				force = true
				flags["9"] = "true"
			default:
				return builtins.Invocation{}, fmt.Errorf("powershell %s: unknown flag %q", cmdName, a)
			}
			continue
		}
		outArgs = append(outArgs, a)
	}
	if force {
		outArgs = append([]string{"-9"}, outArgs...)
	}
	return builtins.Invocation{Cmd: "kill", Args: outArgs, Flags: flags}, nil
}

func psNetIPConfig(cmdName string, args []string) (builtins.Invocation, error) {
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		low := strings.ToLower(a)
		if strings.HasPrefix(low, "-") && len(low) > 1 {
			if low == "-interfacealias" {
				if i+1 >= len(args) {
					return builtins.Invocation{}, fmt.Errorf("powershell %s: -InterfaceAlias requires a value", cmdName)
				}
				i++
				pos = append(pos, args[i])
				continue
			}
			return builtins.Invocation{}, fmt.Errorf("powershell %s: unknown flag %q", cmdName, a)
		}
		pos = append(pos, a)
	}
	return builtins.Invocation{Cmd: "netinfo", Args: pos, Flags: map[string]string{}}, nil
}

func psGetPSDrive(cmdName string, args []string) (builtins.Invocation, error) {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			return builtins.Invocation{}, fmt.Errorf("powershell %s: unknown flag %q", cmdName, a)
		}
	}
	return builtins.Invocation{Cmd: "df", Args: []string{"-h"}, Flags: map[string]string{"h": "true"}}, nil
}

func psNoFlags(cmdName, canonical string, args []string) (builtins.Invocation, error) {
	if len(args) > 0 {
		if strings.HasPrefix(args[0], "-") {
			return builtins.Invocation{}, fmt.Errorf("powershell %s: unknown flag %q", cmdName, args[0])
		}
		return builtins.Invocation{}, fmt.Errorf("powershell %s: unexpected argument %q", cmdName, args[0])
	}
	return builtins.Invocation{Cmd: canonical, Flags: map[string]string{}}, nil
}

func psPathOnly(cmdName, canonical string, args []string) (builtins.Invocation, error) {
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		low := strings.ToLower(a)
		if strings.HasPrefix(low, "-") && len(low) > 1 {
			if low == "-path" {
				if i+1 >= len(args) {
					return builtins.Invocation{}, fmt.Errorf("powershell %s: -Path requires a value", cmdName)
				}
				i++
				pos = append(pos, args[i])
				continue
			}
			return builtins.Invocation{}, fmt.Errorf("powershell %s: unknown flag %q", cmdName, a)
		}
		pos = append(pos, a)
	}
	return builtins.Invocation{Cmd: canonical, Args: pos, Flags: map[string]string{}}, nil
}

func psGetChildItem(cmdName string, args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	var outFlags []string
	var pos []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		low := strings.ToLower(a)
		if strings.HasPrefix(low, "-") && len(low) > 1 {
			switch low {
			case "-recurse":
				outFlags = append(outFlags, "-R")
				flags["R"] = "true"
			case "-force":
				outFlags = append(outFlags, "-a")
				flags["a"] = "true"
			case "-name":
				flags["name"] = "true"
			case "-path":
				if i+1 >= len(args) {
					return builtins.Invocation{}, fmt.Errorf("powershell %s: -Path requires a value", cmdName)
				}
				i++
				pos = append(pos, args[i])
			default:
				return builtins.Invocation{}, fmt.Errorf("powershell %s: unknown flag %q", cmdName, a)
			}
			continue
		}
		pos = append(pos, a)
	}
	return builtins.Invocation{Cmd: "ls", Args: append(outFlags, pos...), Flags: flags}, nil
}

func psCopyMove(cmdName, canonical string, allowRecurse bool, args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	var outFlags []string
	var pos []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		low := strings.ToLower(a)
		if strings.HasPrefix(low, "-") && len(low) > 1 {
			switch low {
			case "-recurse":
				if !allowRecurse {
					return builtins.Invocation{}, fmt.Errorf("powershell %s: unknown flag %q", cmdName, a)
				}
				outFlags = append(outFlags, "-r")
				flags["r"] = "true"
			case "-force":
				flags["force"] = "true"
			case "-path", "-destination":
				if i+1 >= len(args) {
					return builtins.Invocation{}, fmt.Errorf("powershell %s: %s requires a value", cmdName, a)
				}
				i++
				pos = append(pos, args[i])
			default:
				return builtins.Invocation{}, fmt.Errorf("powershell %s: unknown flag %q", cmdName, a)
			}
			continue
		}
		pos = append(pos, a)
	}
	return builtins.Invocation{Cmd: canonical, Args: append(outFlags, pos...), Flags: flags}, nil
}

func psRemoveItem(cmdName string, args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	var outFlags []string
	var pos []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		low := strings.ToLower(a)
		if strings.HasPrefix(low, "-") && len(low) > 1 {
			switch low {
			case "-recurse":
				outFlags = append(outFlags, "-r")
				flags["r"] = "true"
			case "-force":
				outFlags = append(outFlags, "-f")
				flags["f"] = "true"
			case "-path":
				if i+1 >= len(args) {
					return builtins.Invocation{}, fmt.Errorf("powershell %s: -Path requires a value", cmdName)
				}
				i++
				pos = append(pos, args[i])
			default:
				return builtins.Invocation{}, fmt.Errorf("powershell %s: unknown flag %q", cmdName, a)
			}
			continue
		}
		pos = append(pos, a)
	}
	return builtins.Invocation{Cmd: "rm", Args: append(outFlags, pos...), Flags: flags}, nil
}

func psNewItem(cmdName string, args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	itemType := ""
	force := false
	var pos []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		low := strings.ToLower(a)
		if strings.HasPrefix(low, "-") && len(low) > 1 {
			switch low {
			case "-itemtype", "-type":
				if i+1 >= len(args) {
					return builtins.Invocation{}, fmt.Errorf("powershell %s: %s requires a value", cmdName, a)
				}
				i++
				itemType = strings.ToLower(args[i])
			case "-path", "-name":
				if i+1 >= len(args) {
					return builtins.Invocation{}, fmt.Errorf("powershell %s: %s requires a value", cmdName, a)
				}
				i++
				pos = append(pos, args[i])
			case "-force":
				force = true
				flags["p"] = "true"
			default:
				return builtins.Invocation{}, fmt.Errorf("powershell %s: unknown flag %q", cmdName, a)
			}
			continue
		}
		pos = append(pos, a)
	}

	switch itemType {
	case "", "directory":
		outArgs := pos
		if force {
			outArgs = append([]string{"-p"}, pos...)
		}
		return builtins.Invocation{Cmd: "mkdir", Args: outArgs, Flags: flags}, nil
	case "file":
		return builtins.Invocation{Cmd: "touch", Args: pos, Flags: map[string]string{}}, nil
	default:
		return builtins.Invocation{}, fmt.Errorf("powershell %s: unsupported -ItemType %q", cmdName, itemType)
	}
}

func psSelectString(cmdName string, args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	var outFlags []string
	var pattern string
	var hasPattern bool
	var pos []string
	caseSensitive := false
	notMatch := false

	for i := 0; i < len(args); i++ {
		a := args[i]
		low := strings.ToLower(a)
		if strings.HasPrefix(low, "-") && len(low) > 1 {
			switch low {
			case "-pattern":
				if i+1 >= len(args) {
					return builtins.Invocation{}, fmt.Errorf("powershell %s: -Pattern requires a value", cmdName)
				}
				i++
				pattern = args[i]
				hasPattern = true
			case "-path":
				if i+1 >= len(args) {
					return builtins.Invocation{}, fmt.Errorf("powershell %s: -Path requires a value", cmdName)
				}
				i++
				pos = append(pos, args[i])
			case "-casesensitive":
				caseSensitive = true
			case "-notmatch":
				notMatch = true
			default:
				return builtins.Invocation{}, fmt.Errorf("powershell %s: unknown flag %q", cmdName, a)
			}
			continue
		}
		pos = append(pos, a)
	}

	if !caseSensitive {
		outFlags = append(outFlags, "-i")
		flags["i"] = "true"
	}
	if notMatch {
		outFlags = append(outFlags, "-v")
		flags["v"] = "true"
	}
	if hasPattern {
		pos = append([]string{pattern}, pos...)
	}

	return builtins.Invocation{Cmd: "grep", Args: append(outFlags, pos...), Flags: flags}, nil
}

func psWriteOutput(cmdName string, args []string) (builtins.Invocation, error) {
	flags := map[string]string{}
	var outFlags []string
	var pos []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		low := strings.ToLower(a)
		if strings.HasPrefix(low, "-") && len(low) > 1 {
			switch low {
			case "-nonewline":
				outFlags = append(outFlags, "-n")
				flags["n"] = "true"
			case "-inputobject":
				if i+1 >= len(args) {
					return builtins.Invocation{}, fmt.Errorf("powershell %s: -InputObject requires a value", cmdName)
				}
				i++
				pos = append(pos, args[i])
			default:
				return builtins.Invocation{}, fmt.Errorf("powershell %s: unknown flag %q", cmdName, a)
			}
			continue
		}
		pos = append(pos, a)
	}
	return builtins.Invocation{Cmd: "echo", Args: append(outFlags, pos...), Flags: flags}, nil
}
