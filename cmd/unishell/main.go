// Command unishell starts the interactive UniShell REPL.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/executor"
)

const defaultPrompt = "unishell> "

func main() {
	exec := executor.New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())
	code := runREPL(context.Background(), os.Stdin, os.Stdout, os.Stderr, defaultPrompt, exec)
	os.Exit(code)
}

func runREPL(ctx context.Context, in io.Reader, out, errOut io.Writer, prompt string, exec *executor.Executor) int {
	if exec == nil {
		exec = executor.New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())
	}
	reader := bufio.NewReader(in)
	streams := builtins.IO{
		In:  in,
		Out: out,
		Err: errOut,
	}

	for {
		if prompt != "" {
			fmt.Fprint(out, prompt)
		}

		line, err := reader.ReadString('\n')
		if len(strings.TrimSpace(line)) > 0 {
			_, evalErr := exec.Eval(ctx, line, streams)
			if evalErr != nil {
				fmt.Fprintf(errOut, "unishell: %v\n", evalErr)
				exec.Env.SetLastExitCode(2)
			}
			if exitCode, requested := exec.Env.ExitStatus(); requested {
				return exitCode
			}
		}

		if err != nil {
			if errors.Is(err, io.EOF) {
				return exec.Env.LastExitCode()
			}
			fmt.Fprintf(errOut, "unishell: read error: %v\n", err)
			return 1
		}
	}
}
