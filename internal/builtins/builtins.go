// Package builtins implements native Go shell builtins so shell behavior
// is consistent across Linux, macOS, and Windows.
package builtins

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/ram02krishna/unishell/internal/parser"
)

// IO holds the input, output, and error streams used by builtins.
// Builtins must write to Out and Err instead of os.Stdout or os.Stderr directly.
type IO struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// State holds mutable shell session state shared across commands in the REPL.
type State struct {
	LastExitCode  int
	ExitRequested bool
	ExitCode      int
}

// IsBuiltin reports whether name corresponds to a registered Week 1 builtin.
func IsBuiltin(name string) bool {
	switch name {
	case "cd", "pwd", "exit", "export", "ast":
		return true
	default:
		return false
	}
}

// Run executes the named builtin if it exists. It returns the exit code and
// whether the command was handled as a builtin.
func Run(name string, args []string, state *State, streams IO) (int, bool) {
	if state == nil {
		state = &State{}
	}
	streams = normalizeIO(streams)

	switch name {
	case "cd":
		return runCD(args, streams), true
	case "pwd":
		return runPWD(args, streams), true
	case "exit":
		return runExit(args, state, streams), true
	case "export":
		return runExport(args, streams), true
	case "ast":
		return runAST(args, streams), true
	default:
		return 0, false
	}
}

func normalizeIO(streams IO) IO {
	if streams.Out == nil {
		streams.Out = io.Discard
	}
	if streams.Err == nil {
		streams.Err = io.Discard
	}
	return streams
}

// cd MUST be implemented as a shell builtin rather than an external child process.
// Each OS process has its own process-local current working directory; if cd ran
// in a child process, chdir would only affect that child, which immediately exits
// and leaves the parent shell's working directory unchanged.
func runCD(args []string, streams IO) int {
	if len(args) > 1 {
		fmt.Fprintln(streams.Err, "cd: too many arguments")
		return 1
	}

	var target string
	if len(args) == 0 {
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintf(streams.Err, "cd: cannot determine home directory: %v\n", err)
			return 1
		}
		target = home
	} else {
		target = args[0]
	}

	if err := os.Chdir(target); err != nil {
		fmt.Fprintf(streams.Err, "cd: %v\n", err)
		return 1
	}

	if wd, err := os.Getwd(); err == nil {
		_ = os.Setenv("PWD", wd)
	}
	return 0
}

func runPWD(args []string, streams IO) int {
	if len(args) > 0 {
		fmt.Fprintln(streams.Err, "pwd: too many arguments")
		return 1
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(streams.Err, "pwd: %v\n", err)
		return 1
	}
	fmt.Fprintln(streams.Out, wd)
	return 0
}

func runExit(args []string, state *State, streams IO) int {
	if len(args) > 1 {
		fmt.Fprintln(streams.Err, "exit: too many arguments")
		return 1
	}

	code := state.LastExitCode
	if len(args) == 1 {
		parsed, err := strconv.Atoi(args[0])
		if err != nil {
			fmt.Fprintf(streams.Err, "exit: %s: numeric argument required\n", args[0])
			state.ExitRequested = true
			state.ExitCode = 2
			return 2
		}
		code = parsed
	}

	state.ExitRequested = true
	state.ExitCode = code
	return code
}

func runExport(args []string, streams IO) int {
	if len(args) == 0 {
		env := os.Environ()
		sort.Strings(env)
		for _, entry := range env {
			fmt.Fprintln(streams.Out, entry)
		}
		return 0
	}

	exitCode := 0
	for _, arg := range args {
		key, val, hasEq := strings.Cut(arg, "=")
		if !isValidEnvKey(key) {
			fmt.Fprintf(streams.Err, "export: %q: not a valid identifier\n", arg)
			exitCode = 1
			continue
		}
		if hasEq {
			if err := os.Setenv(key, val); err != nil {
				fmt.Fprintf(streams.Err, "export: %v\n", err)
				exitCode = 1
			}
		}
	}
	return exitCode
}

func isValidEnvKey(key string) bool {
	if key == "" {
		return false
	}
	for i, r := range key {
		if i == 0 {
			if !unicode.IsLetter(r) && r != '_' {
				return false
			}
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return false
		}
	}
	return true
}

func runAST(args []string, streams IO) int {
	snippet := strings.TrimSpace(strings.Join(args, " "))
	if snippet == "" {
		fmt.Fprintln(streams.Err, "usage: ast <shell-input>")
		return 1
	}

	tree, err := parser.Parse(snippet)
	if err != nil {
		fmt.Fprintf(streams.Err, "ast: %v\n", err)
		return 1
	}

	fmt.Fprint(streams.Out, parser.Format(tree))
	return 0
}
