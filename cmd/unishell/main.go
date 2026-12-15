// Command unishell starts the interactive UniShell REPL.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/ram02krishna/unishell/internal/builtins"
)

const defaultPrompt = "unishell> "

func main() {
	state := &builtins.State{}
	code := runREPL(os.Stdin, os.Stdout, os.Stderr, defaultPrompt, state)
	os.Exit(code)
}

func runREPL(in io.Reader, out, errOut io.Writer, prompt string, state *builtins.State) int {
	if state == nil {
		state = &builtins.State{}
	}
	reader := bufio.NewReader(in)

	for {
		if prompt != "" {
			fmt.Fprint(out, prompt)
		}

		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			evalLine(line, in, out, errOut, state)
			if state.ExitRequested {
				return state.ExitCode
			}
		}

		if err != nil {
			if errors.Is(err, io.EOF) {
				return state.LastExitCode
			}
			fmt.Fprintf(errOut, "unishell: read error: %v\n", err)
			return 1
		}
	}
}

func evalLine(line string, in io.Reader, out, errOut io.Writer, state *builtins.State) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return
	}

	streams := builtins.IO{
		In:  in,
		Out: out,
		Err: errOut,
	}

	// Pass raw unsplit input to the ast debug builtin so quotes and operators
	// remain intact before Week 3 replaces whitespace splitting with the AST executor.
	if trimmed == "ast" || strings.HasPrefix(trimmed, "ast ") || strings.HasPrefix(trimmed, "ast\t") {
		rawArg := strings.TrimSpace(strings.TrimPrefix(trimmed, "ast"))
		var args []string
		if rawArg != "" {
			args = []string{rawArg}
		}
		state.LastExitCode, _ = builtins.Run("ast", args, state, streams)
		return
	}

	fields := strings.Fields(trimmed)
	for i, tok := range fields {
		if tok == "$?" {
			fields[i] = strconv.Itoa(state.LastExitCode)
		}
	}

	name := fields[0]
	args := fields[1:]

	if code, handled := builtins.Run(name, args, state, streams); handled {
		state.LastExitCode = code
		return
	}

	state.LastExitCode = runExternal(name, args, in, out, errOut)
}

func runExternal(name string, args []string, in io.Reader, out, errOut io.Writer) int {
	cmd := exec.Command(name, args...)
	cmd.Stdin = in
	cmd.Stdout = out
	cmd.Stderr = errOut

	err := cmd.Run()
	if err == nil {
		return 0
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}

	fmt.Fprintf(errOut, "unishell: %v\n", err)
	if errors.Is(err, exec.ErrNotFound) {
		return 127
	}
	return 1
}
