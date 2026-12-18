// Command unishell starts the interactive UniShell REPL or runs a .ush script file.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"sync"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/executor"
	"github.com/ram02krishna/unishell/internal/jobs"
	"github.com/ram02krishna/unishell/internal/repl"
	"github.com/ram02krishna/unishell/internal/translate"
)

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
	os.Exit(runCLI(context.Background(), os.Args[1:], "", os.Getenv("UNISHELL_RC"), os.Stdin, os.Stdout, os.Stderr, false))
}

func runCLI(ctx context.Context, args []string, homeDir, rcPath string, in io.Reader, out, errOut io.Writer, forcePlain bool) int {
	if len(args) > 0 && args[0] == "--explain" {
		text, err := translate.Explain(args[1:], runtime.GOOS)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 2
		}
		fmt.Fprint(out, text)
		return 0
	}

	fg := &fgCancelState{}
	jobs.ConfigureShellSignals(fg.Cancel)

	exec := executor.New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())
	defer exec.Env.Jobs().KillAll()

	streams := builtins.IO{In: in, Out: out, Err: errOut}

	if len(args) > 0 {
		return executor.RunScriptFile(ctx, exec, args[0], args[1:], streams)
	}

	if _, rcErr := executor.LoadStartupRC(ctx, exec, homeDir, rcPath, streams); rcErr != nil {
		fmt.Fprintf(errOut, "unishell: rc error: %v\n", rcErr)
	}

	return repl.Run(ctx, repl.Config{
		Executor:           exec,
		In:                 in,
		Out:                out,
		Err:                errOut,
		ForcePlain:         forcePlain,
		OnForegroundCancel: fg.Set,
	})
}
