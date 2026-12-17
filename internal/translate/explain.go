package translate

import (
	"fmt"
	"strings"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/dialect"
	"github.com/ram02krishna/unishell/internal/dialect/mac"
)

// Explain formats a cross-dialect explanation showing the canonical command and
// its equivalents in bash, mac, cmd, and powershell.
func Explain(args []string, hostOS string) (string, error) {
	if len(args) == 0 {
		return "", fmt.Errorf("usage: explain <command> [args...]")
	}

	detected := dialect.Detect(args[0], hostOS)

	if mac.IsMacOnly(args[0]) {
		return explainMacOnly(args), nil
	}

	inv, err := Translate(detected, args)
	if err != nil {
		return "", err
	}

	equiv := renderEquivalents(inv)
	var b strings.Builder
	fmt.Fprintf(&b, "Input:      %s\n", strings.Join(args, " "))
	fmt.Fprintf(&b, "Dialect:    %s\n", detected)
	fmt.Fprintf(&b, "Canonical:  %s\n", formatInvocation(inv))
	b.WriteString("Equivalents:\n")
	for _, d := range dialect.All() {
		fmt.Fprintf(&b, "  %-11s %s\n", string(d)+":", equiv[d])
	}
	return b.String(), nil
}

func explainMacOnly(args []string) string {
	linuxPlan, _ := mac.Resolve("linux", args, nil)
	winPlan, _ := mac.Resolve("windows", args, nil)

	bashVal := linuxPlan.LinuxDesc
	cmdVal := winPlan.CmdDesc
	psVal := winPlan.PSDesc
	if linuxPlan.Unsupported {
		bashVal = fmt.Sprintf("(%s)", linuxPlan.Hint)
	}
	if winPlan.Unsupported {
		cmdVal = fmt.Sprintf("(%s)", winPlan.Hint)
		psVal = fmt.Sprintf("(%s)", winPlan.Hint)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Input:      %s\n", strings.Join(args, " "))
	fmt.Fprintf(&b, "Dialect:    %s\n", dialect.Mac)
	fmt.Fprintf(&b, "Canonical:  %s (macOS-only)\n", strings.Join(args, " "))
	b.WriteString("Equivalents:\n")
	fmt.Fprintf(&b, "  %-11s %s\n", "bash:", bashVal)
	fmt.Fprintf(&b, "  %-11s %s\n", "mac:", strings.Join(args, " "))
	fmt.Fprintf(&b, "  %-11s %s\n", "cmd:", cmdVal)
	fmt.Fprintf(&b, "  %-11s %s\n", "powershell:", psVal)
	return b.String()
}

func formatInvocation(inv builtins.Invocation) string {
	if len(inv.Args) == 0 {
		return inv.Cmd
	}
	return inv.Cmd + " " + strings.Join(inv.Args, " ")
}

func renderEquivalents(inv builtins.Invocation) map[dialect.Dialect]string {
	pos, flags := splitFlagsAndPositional(inv.Args)
	posSuffix := ""
	if len(pos) > 0 {
		posSuffix = " " + strings.Join(pos, " ")
	}

	switch inv.Cmd {
	case "ls":
		bash := joinParts("ls", flags, pos)
		macStr := joinParts("ls", replaceFlag(flags, "--color", "-G"), pos)
		var cmdParts []string
		cmdParts = append(cmdParts, "dir")
		if hasFlag(flags, "-a") {
			cmdParts = append(cmdParts, "/a")
		}
		if hasFlag(flags, "-R") {
			cmdParts = append(cmdParts, "/s")
		}
		var psParts []string
		psParts = append(psParts, "Get-ChildItem")
		if hasFlag(flags, "-R") {
			psParts = append(psParts, "-Recurse")
		}
		if hasFlag(flags, "-a") {
			psParts = append(psParts, "-Force")
		}
		return map[dialect.Dialect]string{
			dialect.Bash:       bash,
			dialect.Mac:        macStr,
			dialect.Cmd:        strings.Join(cmdParts, " ") + posSuffix,
			dialect.PowerShell: strings.Join(psParts, " ") + posSuffix,
		}

	case "cat":
		return simpleEquiv(inv, "cat", "cat", "type", "Get-Content")
	case "cp":
		cmdStr := "copy" + posSuffix
		psParts := []string{"Copy-Item"}
		if hasFlag(flags, "-r") || hasFlag(flags, "-R") {
			psParts = append(psParts, "-Recurse")
		}
		return map[dialect.Dialect]string{
			dialect.Bash:       formatInvocation(inv),
			dialect.Mac:        formatInvocation(inv),
			dialect.Cmd:        cmdStr,
			dialect.PowerShell: strings.Join(psParts, " ") + posSuffix,
		}
	case "mv":
		return simpleEquiv(inv, "mv", "mv", "move", "Move-Item")
	case "rm":
		var cmdParts []string
		cmdParts = append(cmdParts, "del")
		if hasFlag(flags, "-r") || hasFlag(flags, "-R") {
			cmdParts = append(cmdParts, "/s")
		}
		if hasFlag(flags, "-f") {
			cmdParts = append(cmdParts, "/q")
		}
		var psParts []string
		psParts = append(psParts, "Remove-Item")
		if hasFlag(flags, "-r") || hasFlag(flags, "-R") {
			psParts = append(psParts, "-Recurse")
		}
		if hasFlag(flags, "-f") {
			psParts = append(psParts, "-Force")
		}
		return map[dialect.Dialect]string{
			dialect.Bash:       formatInvocation(inv),
			dialect.Mac:        formatInvocation(inv),
			dialect.Cmd:        strings.Join(cmdParts, " ") + posSuffix,
			dialect.PowerShell: strings.Join(psParts, " ") + posSuffix,
		}
	case "mkdir":
		psParts := []string{"New-Item", "-ItemType", "Directory"}
		if hasFlag(flags, "-p") {
			psParts = append(psParts, "-Force")
		}
		return map[dialect.Dialect]string{
			dialect.Bash:       formatInvocation(inv),
			dialect.Mac:        formatInvocation(inv),
			dialect.Cmd:        "md" + posSuffix,
			dialect.PowerShell: strings.Join(psParts, " ") + posSuffix,
		}
	case "grep":
		var cmdParts []string
		cmdParts = append(cmdParts, "findstr")
		if hasFlag(flags, "-i") {
			cmdParts = append(cmdParts, "/i")
		}
		if hasFlag(flags, "-n") {
			cmdParts = append(cmdParts, "/n")
		}
		if hasFlag(flags, "-v") {
			cmdParts = append(cmdParts, "/v")
		}
		if hasFlag(flags, "-r") || hasFlag(flags, "-R") {
			cmdParts = append(cmdParts, "/s")
		}
		psParts := []string{"Select-String"}
		if !hasFlag(flags, "-i") {
			psParts = append(psParts, "-CaseSensitive")
		}
		if hasFlag(flags, "-v") {
			psParts = append(psParts, "-NotMatch")
		}
		if len(pos) > 0 {
			psParts = append(psParts, "-Pattern", pos[0])
			if len(pos) > 1 {
				psParts = append(psParts, "-Path")
				psParts = append(psParts, pos[1:]...)
			}
		}
		return map[dialect.Dialect]string{
			dialect.Bash:       formatInvocation(inv),
			dialect.Mac:        formatInvocation(inv),
			dialect.Cmd:        strings.Join(cmdParts, " ") + posSuffix,
			dialect.PowerShell: strings.Join(psParts, " "),
		}
	case "pwd":
		return map[dialect.Dialect]string{
			dialect.Bash:       "pwd",
			dialect.Mac:        "pwd",
			dialect.Cmd:        "cd",
			dialect.PowerShell: "Get-Location",
		}
	case "echo":
		psParts := []string{"Write-Output"}
		if hasFlag(flags, "-n") {
			psParts = append(psParts, "-NoNewline")
		}
		return map[dialect.Dialect]string{
			dialect.Bash:       formatInvocation(inv),
			dialect.Mac:        formatInvocation(inv),
			dialect.Cmd:        "echo" + posSuffix,
			dialect.PowerShell: strings.Join(psParts, " ") + posSuffix,
		}
	case "clear":
		return map[dialect.Dialect]string{
			dialect.Bash:       "clear",
			dialect.Mac:        "clear",
			dialect.Cmd:        "cls",
			dialect.PowerShell: "Clear-Host",
		}
	case "ps":
		psCmd := "Get-Process"
		if len(pos) > 0 {
			psCmd += " -Name " + pos[0]
		}
		return map[dialect.Dialect]string{
			dialect.Bash:       formatInvocation(inv),
			dialect.Mac:        "ps aux" + posSuffix,
			dialect.Cmd:        "tasklist" + posSuffix,
			dialect.PowerShell: psCmd,
		}
	case "kill":
		cmdKill := "taskkill"
		psKill := "Stop-Process"
		if len(pos) > 0 {
			cmdKill += " /pid " + pos[0]
			psKill += " -Id " + pos[0]
		}
		if hasFlag(flags, "-9") {
			cmdKill += " /f"
			psKill += " -Force"
		}
		return map[dialect.Dialect]string{
			dialect.Bash:       formatInvocation(inv),
			dialect.Mac:        formatInvocation(inv),
			dialect.Cmd:        cmdKill,
			dialect.PowerShell: psKill,
		}
	case "df":
		return map[dialect.Dialect]string{
			dialect.Bash:       formatInvocation(inv),
			dialect.Mac:        formatInvocation(inv),
			dialect.Cmd:        "wmic logicaldisk get size,freespace,caption",
			dialect.PowerShell: "Get-PSDrive",
		}
	case "env":
		return map[dialect.Dialect]string{
			dialect.Bash:       "env",
			dialect.Mac:        "env",
			dialect.Cmd:        "set",
			dialect.PowerShell: "Get-ChildItem Env:",
		}
	case "netinfo":
		return map[dialect.Dialect]string{
			dialect.Bash:       "ip addr",
			dialect.Mac:        "ifconfig",
			dialect.Cmd:        "ipconfig",
			dialect.PowerShell: "Get-NetIPConfiguration",
		}
	case "whoami":
		return simpleEquiv(inv, "whoami", "whoami", "whoami", "whoami")
	case "hostname":
		return simpleEquiv(inv, "hostname", "hostname", "hostname", "hostname")
	default:
		text := formatInvocation(inv)
		return map[dialect.Dialect]string{
			dialect.Bash:       text,
			dialect.Mac:        text,
			dialect.Cmd:        text,
			dialect.PowerShell: text,
		}
	}
}

func simpleEquiv(inv builtins.Invocation, bashName, macName, cmdName, psName string) map[dialect.Dialect]string {
	suffix := ""
	if len(inv.Args) > 0 {
		suffix = " " + strings.Join(inv.Args, " ")
	}
	return map[dialect.Dialect]string{
		dialect.Bash:       bashName + suffix,
		dialect.Mac:        macName + suffix,
		dialect.Cmd:        cmdName + suffix,
		dialect.PowerShell: psName + suffix,
	}
}

func splitFlagsAndPositional(args []string) ([]string, []string) {
	var flags, pos []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flags = append(flags, a)
		} else {
			pos = append(pos, a)
		}
	}
	return pos, flags
}

func hasFlag(flags []string, target string) bool {
	for _, f := range flags {
		if f == target {
			return true
		}
		if len(target) == 2 && strings.HasPrefix(f, "-") && !strings.HasPrefix(f, "--") && strings.ContainsRune(f[1:], rune(target[1])) {
			return true
		}
	}
	return false
}

func replaceFlag(flags []string, oldFlag, newFlag string) []string {
	out := make([]string, len(flags))
	for i, f := range flags {
		if strings.HasPrefix(f, oldFlag) {
			out[i] = newFlag
		} else {
			out[i] = f
		}
	}
	return out
}

func joinParts(cmd string, flags, pos []string) string {
	parts := []string{cmd}
	parts = append(parts, flags...)
	parts = append(parts, pos...)
	return strings.Join(parts, " ")
}
