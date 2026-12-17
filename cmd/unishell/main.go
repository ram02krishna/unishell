// Command unishell starts the interactive UniShell REPL.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/executor"
	"github.com/ram02krishna/unishell/internal/jobs"
	"github.com/ram02krishna/unishell/internal/translate"
)

const defaultPrompt = "unishell> "

type fgCancelState struct {
	mu     sync.Mutex
	cancel context.CancelFunc
}

func (f *fgCancelState) Set(cancel context.CancelFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancel = cancel
}

func (f *fgCancelState) Cancel() {
	f.mu.Lock()
	c := f.cancel
	f.mu.Unlock()
	if c != nil {
		c()
	}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--explain" {
		out, err := translate.Explain(os.Args[2:], runtime.GOOS)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Print(out)
		os.Exit(0)
	}

	fg := &fgCancelState{}
	jobs.ConfigureShellSignals(fg.Cancel)

	exec := executor.New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())
	code := runREPLWithCancel(context.Background(), os.Stdin, os.Stdout, os.Stderr, defaultPrompt, exec, fg)
	exec.Env.Jobs().KillAll()
	os.Exit(code)
}

func runREPL(ctx context.Context, in io.Reader, out, errOut io.Writer, prompt string, exec *executor.Executor) int {
	return runREPLWithCancel(ctx, in, out, errOut, prompt, exec, &fgCancelState{})
}

func runREPLWithCancel(ctx context.Context, in io.Reader, out, errOut io.Writer, prompt string, exec *executor.Executor, fg *fgCancelState) int {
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
		tbl := exec.Env.Jobs()
		jobs.ReapChildren(tbl)
		for _, doneJob := range tbl.PruneDone() {
			if prompt != "" {
				fmt.Fprintf(out, "[%d] Done     %s\n", doneJob.ID, doneJob.Command)
			}
		}

		if prompt != "" {
			fmt.Fprint(out, prompt)
		}

		line, err := reader.ReadString('\n')
		if len(strings.TrimSpace(line)) > 0 {
			fgCtx, cancel := context.WithCancel(ctx)
			fg.Set(cancel)
			_, evalErr := exec.Eval(fgCtx, line, streams)
			fg.Set(nil)
			cancel()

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
