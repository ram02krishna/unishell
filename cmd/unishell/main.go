// Command unishell starts the interactive UniShell REPL.
package main

import (
	"context"
	"fmt"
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
	code := repl.Run(context.Background(), repl.Config{
		Executor:           exec,
		In:                 os.Stdin,
		Out:                os.Stdout,
		Err:                os.Stderr,
		OnForegroundCancel: fg.Set,
	})
	exec.Env.Jobs().KillAll()
	os.Exit(code)
}
