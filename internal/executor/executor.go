// Package executor walks the UniShell AST and runs Simple commands,
// Pipelines, AndOr chains, Lists, redirections, and word expansions.
package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"sync"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/dialect"
	"github.com/ram02krishna/unishell/internal/dialect/mac"
	"github.com/ram02krishna/unishell/internal/parser"
	"github.com/ram02krishna/unishell/internal/translate"
)

// Executor evaluates parsed UniShell AST nodes against a builtin Registry and Env.
type Executor struct {
	Registry *builtins.Registry
	Env      *builtins.Env
}

// New constructs an Executor using the provided Registry and Env, defaulting
// to NewDefaultRegistry and NewEnvFromOS when nil.
func New(reg *builtins.Registry, env *builtins.Env) *Executor {
	if reg == nil {
		reg = builtins.NewDefaultRegistry()
	}
	if env == nil {
		env = builtins.NewEnvFromOS()
	}
	return &Executor{
		Registry: reg,
		Env:      env,
	}
}

// Eval parses input and executes the resulting AST.
func (e *Executor) Eval(ctx context.Context, input string, streams builtins.IO) (int, error) {
	tree, err := parser.Parse(input)
	if err != nil {
		return 2, err
	}
	return e.Execute(ctx, tree, streams), nil
}

// Execute runs every item in list and returns the final exit status.
func (e *Executor) Execute(ctx context.Context, list *parser.List, streams builtins.IO) int {
	streams = streams.Normalize()
	if list == nil || len(list.Items) == 0 {
		return e.Env.LastExitCode()
	}

	code := e.Env.LastExitCode()
	for _, item := range list.Items {
		if ctx.Err() != nil {
			code = contextExitCode(ctx.Err())
			e.Env.SetLastExitCode(code)
			return code
		}
		if exitCode, requested := e.Env.ExitStatus(); requested {
			return exitCode
		}

		code = e.execAndOr(ctx, item.Cmd, streams)
		e.Env.SetLastExitCode(code)

		if exitCode, requested := e.Env.ExitStatus(); requested {
			return exitCode
		}
	}
	return code
}

func (e *Executor) execAndOr(ctx context.Context, ao *parser.AndOr, streams builtins.IO) int {
	if ao == nil {
		return 0
	}

	code := e.execPipeline(ctx, ao.First, streams)
	e.Env.SetLastExitCode(code)

	for _, branch := range ao.Rest {
		if ctx.Err() != nil {
			return contextExitCode(ctx.Err())
		}
		if _, requested := e.Env.ExitStatus(); requested {
			return code
		}

		switch branch.Op {
		case "&&":
			if code != 0 {
				continue
			}
		case "||":
			if code == 0 {
				continue
			}
		}

		code = e.execPipeline(ctx, branch.Pipeline, streams)
		e.Env.SetLastExitCode(code)
	}
	return code
}

type pipePair struct {
	r *os.File
	w *os.File
}

func (e *Executor) execPipeline(ctx context.Context, p *parser.Pipeline, streams builtins.IO) int {
	if p == nil || len(p.Commands) == 0 {
		return 0
	}

	if len(p.Commands) == 1 {
		return e.execSimple(ctx, p.Commands[0], streams, nil)
	}

	n := len(p.Commands)
	safeStreams := syncPipelineStreams(streams)
	pipes := make([]pipePair, n-1)
	for i := 0; i < n-1; i++ {
		r, w, err := os.Pipe()
		if err != nil {
			for j := 0; j < i; j++ {
				_ = pipes[j].r.Close()
				_ = pipes[j].w.Close()
			}
			fmt.Fprintf(safeStreams.Err, "unishell: pipe error: %v\n", err)
			return 1
		}
		pipes[i] = pipePair{r: r, w: w}
	}

	codes := make([]int, n)
	var wg sync.WaitGroup

	for i := 0; i < n; i++ {
		stageIO := safeStreams
		var owned []*os.File

		if i > 0 {
			stageIO.In = pipes[i-1].r
			owned = append(owned, pipes[i-1].r)
		}
		if i < n-1 {
			stageIO.Out = pipes[i].w
			owned = append(owned, pipes[i].w)
		}

		wg.Add(1)
		go func(idx int, cmd *parser.Simple, sio builtins.IO, own []*os.File) {
			defer wg.Done()
			codes[idx] = e.execSimple(ctx, cmd, sio, own)
		}(i, p.Commands[i], stageIO, owned)
	}

	wg.Wait()
	return codes[n-1]
}

// execSimple runs one Simple command, closing any owned pipe endpoints as soon
// as they are no longer needed by the parent/stage goroutine.
func (e *Executor) execSimple(ctx context.Context, cmd *parser.Simple, baseIO builtins.IO, ownedPipes []*os.File) int {
	closeOwned := func() {
		for _, f := range ownedPipes {
			_ = f.Close()
		}
	}

	if ctx.Err() != nil {
		closeOwned()
		return contextExitCode(ctx.Err())
	}

	if cmd == nil {
		closeOwned()
		return 0
	}

	args, err := e.expandArgs(ctx, cmd.Args, baseIO.Err)
	if err != nil {
		closeOwned()
		fmt.Fprintf(baseIO.Err, "unishell: %v\n", err)
		return 1
	}

	resolvedIO, cleanupRedirs, err := e.applyRedirs(ctx, cmd.Redirs, baseIO)
	if err != nil {
		closeOwned()
		fmt.Fprintf(baseIO.Err, "unishell: %v\n", err)
		return 1
	}
	defer cleanupRedirs()

	if len(args) == 0 {
		closeOwned()
		return 0
	}

	if args[0] == "explain" {
		defer closeOwned()
		text, expErr := translate.Explain(args[1:], runtime.GOOS)
		if expErr != nil {
			fmt.Fprintf(resolvedIO.Err, "explain: %v\n", expErr)
			return 2
		}
		fmt.Fprint(resolvedIO.Out, text)
		return 0
	}

	rawDial, _ := dialect.Parse(e.Env.RawDialect())
	activeDial := dialect.Resolve(rawDial, args[0], runtime.GOOS)

	if activeDial == dialect.Mac {
		if plan, ok := mac.Resolve(runtime.GOOS, args, exec.LookPath); ok {
			if plan.Unsupported {
				closeOwned()
				fmt.Fprintln(resolvedIO.Err, plan.Hint)
				return 1
			}
			if plan.Note != "" {
				fmt.Fprintln(resolvedIO.Err, plan.Note)
			}
			return e.runExternal(ctx, plan.Command, plan.Args, resolvedIO, closeOwned)
		}
	}

	inv, transErr := translate.Translate(activeDial, args)
	if transErr != nil {
		closeOwned()
		fmt.Fprintf(resolvedIO.Err, "unishell: %v\n", transErr)
		return 2
	}

	if builtin, ok := e.Registry.Lookup(inv.Cmd); ok {
		defer closeOwned()
		return builtin.Run(ctx, e.Env, inv, resolvedIO)
	}

	return e.runExternal(ctx, inv.Cmd, inv.Args, resolvedIO, closeOwned)
}

func (e *Executor) applyRedirs(ctx context.Context, redirs []parser.Redir, baseIO builtins.IO) (builtins.IO, func(), error) {
	resolved := baseIO.Normalize()
	var opened []*os.File
	cleanup := func() {
		for _, f := range opened {
			_ = f.Close()
		}
	}

	for _, r := range redirs {
		if r.Op == "2>&1" {
			resolved.Err = resolved.Out
			continue
		}

		target, err := e.expandRedirTarget(ctx, r.Target, baseIO.Err)
		if err != nil {
			cleanup()
			return resolved, func() {}, err
		}

		switch r.Op {
		case ">":
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				cleanup()
				return resolved, func() {}, err
			}
			opened = append(opened, f)
			resolved.Out = f
		case ">>":
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
			if err != nil {
				cleanup()
				return resolved, func() {}, err
			}
			opened = append(opened, f)
			resolved.Out = f
		case "<":
			f, err := os.Open(target)
			if err != nil {
				cleanup()
				return resolved, func() {}, err
			}
			opened = append(opened, f)
			resolved.In = f
		case "2>":
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				cleanup()
				return resolved, func() {}, err
			}
			opened = append(opened, f)
			resolved.Err = f
		default:
			cleanup()
			return resolved, func() {}, fmt.Errorf("unsupported redirection %q", r.Op)
		}
	}

	return resolved, cleanup, nil
}

func (e *Executor) runExternal(ctx context.Context, name string, args []string, streams builtins.IO, closeOwned func()) int {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = streams.In
	cmd.Stdout = streams.Out
	cmd.Stderr = streams.Err
	cmd.Env = e.Env.Environ()

	if err := cmd.Start(); err != nil {
		closeOwned()
		fmt.Fprintf(streams.Err, "unishell: %v\n", err)
		if errors.Is(err, exec.ErrNotFound) {
			return 127
		}
		return 1
	}

	// Close parent copies of pipe endpoints immediately after Start so only the
	// child holds them and downstream stages receive EOF when the child exits.
	closeOwned()

	err := cmd.Wait()
	if err == nil {
		return 0
	}

	if ctx.Err() != nil {
		return contextExitCode(ctx.Err())
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}

	fmt.Fprintf(streams.Err, "unishell: %v\n", err)
	return 1
}

func contextExitCode(err error) int {
	if errors.Is(err, context.DeadlineExceeded) {
		return 124
	}
	return 130
}

type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

func syncPipelineStreams(streams builtins.IO) builtins.IO {
	streams = streams.Normalize()
	if streams.Out == streams.Err {
		if _, ok := streams.Out.(*os.File); !ok {
			sw := &syncWriter{w: streams.Out}
			streams.Out = sw
			streams.Err = sw
		}
		return streams
	}
	if _, ok := streams.Out.(*os.File); !ok {
		streams.Out = &syncWriter{w: streams.Out}
	}
	if _, ok := streams.Err.(*os.File); !ok {
		streams.Err = &syncWriter{w: streams.Err}
	}
	return streams
}
