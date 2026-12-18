package executor

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ram02krishna/unishell/internal/builtins"
)

// SafetyResult describes whether a parsed command is potentially destructive.
type SafetyResult struct {
	Destructive bool
	Reason      string
	Command     string
}

// DetectDestructive inspects both the raw dialect arguments and the canonical
// Invocation to flag dangerous recursive deletes, disk erasures, or system
// destruction before execution.
func DetectDestructive(rawArgs []string, inv builtins.Invocation, env *builtins.Env) SafetyResult {
	if res := checkRawDestructive(rawArgs, env); res.Destructive {
		return res
	}
	if res := checkCanonicalDestructive(inv, env); res.Destructive {
		return res
	}
	return SafetyResult{}
}

func checkRawDestructive(args []string, env *builtins.Env) SafetyResult {
	if len(args) == 0 {
		return SafetyResult{}
	}

	cmdLower := strings.ToLower(filepath.Base(args[0]))
	joined := strings.Join(args, " ")

	// sudo rm -rf ... (check both nested flags and target path)
	if cmdLower == "sudo" && len(args) > 1 {
		inner := args[1:]
		for len(inner) > 0 && strings.HasPrefix(inner[0], "-") {
			inner = inner[1:]
		}
		if len(inner) > 0 && strings.EqualFold(filepath.Base(inner[0]), "rm") {
			rec, force, targets := parseUnixRmFlags(inner[1:])
			if rec && force {
				return SafetyResult{
					Destructive: true,
					Reason:      "sudo recursive force deletion (sudo rm -rf)",
					Command:     joined,
				}
			}
			if rec && hasProtectedTarget(targets, env) {
				return SafetyResult{
					Destructive: true,
					Reason:      "sudo recursive deletion on a protected path",
					Command:     joined,
				}
			}
		}
	}

	// macOS destructive utilities: diskutil eraseDisk / apfs deleteContainer, tmutil delete
	switch cmdLower {
	case "diskutil":
		if len(args) >= 2 {
			sub := strings.ToLower(args[1])
			if sub == "erasedisk" || sub == "erasevolume" || sub == "partitiondisk" || sub == "zeroDisk" || sub == "zerodisk" {
				return SafetyResult{
					Destructive: true,
					Reason:      "macOS diskutil erase/partition operation",
					Command:     joined,
				}
			}
			if sub == "apfs" && len(args) >= 3 {
				apfsSub := strings.ToLower(args[2])
				if apfsSub == "deletecontainer" || apfsSub == "deletevolume" || apfsSub == "erasevolume" {
					return SafetyResult{
						Destructive: true,
						Reason:      "macOS APFS container/volume deletion",
						Command:     joined,
					}
				}
			}
		}
	case "tmutil":
		if len(args) >= 2 && strings.EqualFold(args[1], "delete") {
			return SafetyResult{
				Destructive: true,
				Reason:      "macOS Time Machine snapshot/backup deletion (tmutil delete)",
				Command:     joined,
			}
		}
	case "del", "erase":
		rec, quiet, targets := parseCmdDelFlags(args[1:])
		if rec && quiet && hasProtectedTarget(targets, env) {
			return SafetyResult{
				Destructive: true,
				Reason:      "Windows recursive quiet delete on root or home directory",
				Command:     joined,
			}
		}
	case "rd", "rmdir":
		rec, quiet, targets := parseCmdDelFlags(args[1:])
		if rec && (quiet || len(targets) > 0) && hasProtectedTarget(targets, env) {
			return SafetyResult{
				Destructive: true,
				Reason:      "Windows recursive directory removal on root or home directory",
				Command:     joined,
			}
		}
	case "remove-item", "ri":
		rec, force, targets := parsePSRemoveItemFlags(args[1:])
		if rec && force && hasProtectedTarget(targets, env) {
			return SafetyResult{
				Destructive: true,
				Reason:      "PowerShell Remove-Item -Recurse -Force on root or home directory",
				Command:     joined,
			}
		}
	case "format":
		for _, a := range args[1:] {
			if isDriveLetterOnly(a) {
				return SafetyResult{
					Destructive: true,
					Reason:      "disk volume format command",
					Command:     joined,
				}
			}
		}
	case "dd":
		for _, a := range args[1:] {
			if strings.HasPrefix(strings.ToLower(a), "of=/dev/") {
				return SafetyResult{
					Destructive: true,
					Reason:      "raw block-device write via dd",
					Command:     joined,
				}
			}
		}
	default:
		if strings.HasPrefix(cmdLower, "mkfs") {
			return SafetyResult{
				Destructive: true,
				Reason:      "filesystem format command (" + cmdLower + ")",
				Command:     joined,
			}
		}
	}

	return SafetyResult{}
}

func checkCanonicalDestructive(inv builtins.Invocation, env *builtins.Env) SafetyResult {
	if strings.EqualFold(inv.Cmd, "rm") {
		rec, force, targets := parseUnixRmFlags(inv.Args)
		if (rec && force || rec) && hasProtectedTarget(targets, env) {
			reason := "recursive deletion on a protected root or home directory"
			if rec && force {
				reason = "recursive force deletion (rm -rf) on a protected root or home directory"
			}
			return SafetyResult{
				Destructive: true,
				Reason:      reason,
				Command:     strings.TrimSpace(inv.Cmd + " " + strings.Join(inv.Args, " ")),
			}
		}
	}
	return SafetyResult{}
}

func parseUnixRmFlags(args []string) (recursive, force bool, targets []string) {
	endFlags := false
	for _, a := range args {
		if !endFlags && a == "--" {
			endFlags = true
			continue
		}
		if !endFlags && strings.HasPrefix(a, "-") && len(a) > 1 {
			switch a {
			case "--recursive":
				recursive = true
				continue
			case "--force":
				force = true
				continue
			}
			if !strings.HasPrefix(a, "--") {
				for _, ch := range a[1:] {
					switch ch {
					case 'r', 'R':
						recursive = true
					case 'f':
						force = true
					}
				}
				continue
			}
		}
		targets = append(targets, a)
	}
	return recursive, force, targets
}

func parseCmdDelFlags(args []string) (recursive, quiet bool, targets []string) {
	for _, a := range args {
		lower := strings.ToLower(a)
		if strings.HasPrefix(lower, "/") && len(lower) >= 2 && len(lower) <= 3 {
			switch lower {
			case "/s":
				recursive = true
				continue
			case "/q":
				quiet = true
				continue
			case "/f", "/p", "/a":
				continue
			}
		}
		targets = append(targets, a)
	}
	return recursive, quiet, targets
}

func parsePSRemoveItemFlags(args []string) (recursive, force bool, targets []string) {
	skipNext := false
	for _, a := range args {
		if skipNext {
			skipNext = false
			targets = append(targets, a)
			continue
		}
		lower := strings.ToLower(a)
		if strings.HasPrefix(lower, "-") {
			switch lower {
			case "-recurse", "-r":
				recursive = true
			case "-force", "-fo":
				force = true
			case "-path", "-literalpath":
				skipNext = true
			}
			continue
		}
		targets = append(targets, a)
	}
	return recursive, force, targets
}

func isDriveLetterOnly(s string) bool {
	trimmed := strings.TrimSpace(s)
	return len(trimmed) == 2 && trimmed[1] == ':' && ((trimmed[0] >= 'a' && trimmed[0] <= 'z') || (trimmed[0] >= 'A' && trimmed[0] <= 'Z'))
}

func hasProtectedTarget(targets []string, env *builtins.Env) bool {
	for _, t := range targets {
		if isProtectedPath(t, env) {
			return true
		}
	}
	return false
}

func isProtectedPath(raw string, env *builtins.Env) bool {
	p := strings.TrimSpace(raw)
	if p == "" {
		return false
	}

	// Unexpanded symbolic home references before checking path structure.
	lower := strings.ToLower(p)
	switch lower {
	case "/", "/*", "//", "~", "~/", `~\`, "$home", "${home}", "$home/", "%userprofile%", `%userprofile%\`, "$env:userprofile", `$env:userprofile\`:
		return true
	}

	norm := strings.ReplaceAll(p, `\`, "/")
	norm = strings.TrimSuffix(norm, "*")
	normLower := strings.ToLower(strings.TrimRight(norm, "/"))

	if norm == "/" || norm == "//" {
		return true
	}

	// Windows drive root: C:, C:/, C:\, C:\*
	if len(normLower) == 2 && normLower[1] == ':' && normLower[0] >= 'a' && normLower[0] <= 'z' {
		return true
	}

	// Critical top-level Unix/macOS system directories.
	switch normLower {
	case "/home", "/users", "/etc", "/usr", "/bin", "/sbin", "/var", "/lib", "/system", "/applications", "/root":
		return true
	}

	// Windows top-level system directories on any drive letter.
	if len(normLower) > 3 && normLower[1] == ':' && normLower[2] == '/' {
		rest := normLower[3:]
		if rest == "windows" || rest == "users" || rest == "program files" || rest == "program files (x86)" {
			return true
		}
	}

	// Resolved user home directory itself.
	if home := resolveSafetyHome(env); home != "" {
		homeNorm := strings.ToLower(strings.TrimRight(filepath.ToSlash(filepath.Clean(home)), "/"))
		if normLower == homeNorm {
			return true
		}
	}

	// Current directory when cwd itself is a root or home directory.
	if norm == "." || norm == "./" {
		if wd, err := os.Getwd(); err == nil {
			wdNorm := strings.ToLower(strings.TrimRight(filepath.ToSlash(filepath.Clean(wd)), "/"))
			if wdNorm == "" || wdNorm == "/" || isDriveLetterOnly(wdNorm) {
				return true
			}
			if home := resolveSafetyHome(env); home != "" {
				homeNorm := strings.ToLower(strings.TrimRight(filepath.ToSlash(filepath.Clean(home)), "/"))
				if wdNorm == homeNorm {
					return true
				}
			}
		}
	}

	return false
}

func resolveSafetyHome(env *builtins.Env) string {
	if env != nil {
		if h, ok := env.Get("HOME"); ok && h != "" {
			return h
		}
		if h, ok := env.Get("USERPROFILE"); ok && h != "" {
			return h
		}
	}
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return ""
}

func confirmDestructiveAction(res SafetyResult, streams builtins.IO) bool {
	fmt.Fprintf(streams.Err, "unishell: WARNING: potentially destructive command blocked (%s): %s\n", res.Reason, res.Command)
	fmt.Fprint(streams.Err, "Proceed anyway? [y/N]: ")

	var buf [1]byte
	var line strings.Builder
	for {
		n, err := streams.In.Read(buf[:])
		if n > 0 {
			if buf[0] == '\n' {
				break
			}
			if buf[0] != '\r' {
				line.WriteByte(buf[0])
			}
		}
		if err == io.EOF || (err != nil && n == 0) {
			break
		}
	}

	ans := strings.ToLower(strings.TrimSpace(line.String()))
	return ans == "y" || ans == "yes"
}
