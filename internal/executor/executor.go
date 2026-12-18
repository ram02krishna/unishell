// Package executor walks the UniShell AST and runs Simple commands,
// Pipelines, AndOr chains, Lists, redirections, job control, PTY, and word expansions.
package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/dialect"
	"github.com/ram02krishna/unishell/internal/dialect/mac"
	"github.com/ram02krishna/unishell/internal/jobs"
	"github.com/ram02krishna/unishell/internal/parser"
	"github.com/ram02krishna/unishell/internal/plugin"
	"github.com/ram02krishna/unishell/internal/pty"
	"github.com/ram02krishna/unishell/internal/remote"
	"github.com/ram02krishna/unishell/internal/translate"
)

// Executor evaluates parsed UniShell AST nodes against a builtin Registry and Env.
type Executor struct {
	Registry       *builtins.Registry
	Env            *builtins.Env
	InteractiveTTY bool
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
		Registry:       reg,
		Env:            env,
		InteractiveTTY: pty.IsInteractiveTTY(),
	}
}

type startNotifier struct {
	once sync.Once
	ch   chan struct{}
}

func (s *startNotifier) Notify() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		close(s.ch)
	})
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
		if retCode, returned := e.Env.ReturnStatus(); returned && e.Env.FuncDepth() > 0 {
			return retCode
		}

		if item.Background {
			code = e.startBackground(item.Cmd, streams)
		} else {
			code = e.execAndOr(ctx, item.Cmd, streams, nil, nil)
		}
		e.Env.SetLastExitCode(code)

		if exitCode, requested := e.Env.ExitStatus(); requested {
			return exitCode
		}
		if retCode, returned := e.Env.ReturnStatus(); returned && e.Env.FuncDepth() > 0 {
			return retCode
		}
	}
	return code
}

func (e *Executor) startBackground(ao *parser.AndOr, streams builtins.IO) int {
	label := summarizeAndOr(ao)
	doneCh := make(chan struct{})
	started := &startNotifier{ch: make(chan struct{})}

	osData, err := jobs.NewOSJobData(0)
	if err != nil {
		fmt.Fprintf(streams.Err, "unishell: job setup failed: %v\n", err)
		return 1
	}

	tbl := e.Env.Jobs()
	job := tbl.Add(label, 0, 0, jobs.StateRunning, doneCh, osData)

	bgStreams := syncPipelineStreams(streams)
	if bgStreams.In == os.Stdin {
		bgStreams.In = strings.NewReader("")
	}

	go func() {
		defer close(doneCh)
		defer started.Notify()

		code := e.execAndOr(context.Background(), ao, bgStreams, job, started)
		tbl.SetState(job.ID, jobs.StateDone, code)
		jobs.CloseOSData(job.OS)
	}()

	<-started.ch
	leadPID := 0
	if snap, ok := tbl.GetSnapshot(job.ID); ok {
		leadPID = snap.PID
	}
	fmt.Fprintf(streams.Out, "[%d] %d\n", job.ID, leadPID)
	return 0
}

func (e *Executor) execAndOr(ctx context.Context, ao *parser.AndOr, streams builtins.IO, bgJob *jobs.Job, started *startNotifier) int {
	if ao == nil {
		started.Notify()
		return 0
	}

	code := e.execPipeline(ctx, ao.First, streams, bgJob, started)
	if bgJob == nil {
		e.Env.SetLastExitCode(code)
	}

	for _, branch := range ao.Rest {
		if ctx.Err() != nil {
			return contextExitCode(ctx.Err())
		}
		if _, requested := e.Env.ExitStatus(); requested {
			return code
		}
		if _, returned := e.Env.ReturnStatus(); returned && e.Env.FuncDepth() > 0 {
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

		code = e.execPipeline(ctx, branch.Pipeline, streams, bgJob, started)
		if bgJob == nil {
			e.Env.SetLastExitCode(code)
		}
	}
	return code
}

type pipePair struct {
	r *os.File
	w *os.File
}

func (e *Executor) execPipeline(ctx context.Context, p *parser.Pipeline, streams builtins.IO, bgJob *jobs.Job, started *startNotifier) int {
	if p == nil || len(p.Commands) == 0 {
		started.Notify()
		return 0
	}

	if len(p.Commands) == 1 {
		return e.execSimple(ctx, p.Commands[0], streams, nil, bgJob, started)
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
			started.Notify()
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
			var stageStarted *startNotifier
			if idx == 0 {
				stageStarted = started
			}
			stageExec := &Executor{
				Registry: e.Registry,
				Env:      e.Env.Clone(),
			}
			codes[idx] = stageExec.execSimple(ctx, cmd, sio, own, bgJob, stageStarted)
		}(i, p.Commands[i], stageIO, owned)
	}

	wg.Wait()
	return codes[n-1]
}

// execSimple runs one Simple command, closing any owned pipe endpoints as soon
// as they are no longer needed by the parent/stage goroutine.
func (e *Executor) execSimple(ctx context.Context, cmd *parser.Simple, baseIO builtins.IO, ownedPipes []*os.File, bgJob *jobs.Job, started *startNotifier) int {
	closeOwned := func() {
		for _, f := range ownedPipes {
			_ = f.Close()
		}
	}

	if ctx.Err() != nil {
		closeOwned()
		started.Notify()
		return contextExitCode(ctx.Err())
	}

	if cmd == nil {
		closeOwned()
		started.Notify()
		return 0
	}

	resolvedIO, hasOutErrRedir, cleanupRedirs, err := e.applyRedirs(ctx, cmd.Redirs, baseIO)
	if err != nil {
		closeOwned()
		started.Notify()
		fmt.Fprintf(baseIO.Err, "unishell: %v\n", err)
		return 1
	}
	defer cleanupRedirs()

	if cmd.Compound != nil {
		defer closeOwned()
		started.Notify()
		return e.execCompound(ctx, cmd.Compound, resolvedIO)
	}

	cmdWords := e.expandLeadingAlias(cmd.Args)

	if handled, code := e.tryPureAssignments(ctx, cmdWords, resolvedIO.Err); handled {
		closeOwned()
		started.Notify()
		return code
	}

	args, err := e.expandArgs(ctx, cmdWords, resolvedIO.Err)
	if err != nil {
		closeOwned()
		started.Notify()
		fmt.Fprintf(resolvedIO.Err, "unishell: %v\n", err)
		return 1
	}

	if len(args) == 0 {
		closeOwned()
		started.Notify()
		return 0
	}

	if args[0] == "explain" {
		defer closeOwned()
		started.Notify()
		text, expErr := translate.Explain(args[1:], runtime.GOOS)
		if expErr != nil {
			fmt.Fprintf(resolvedIO.Err, "explain: %v\n", expErr)
			return 2
		}
		_, _ = fmt.Fprint(resolvedIO.Out, text)
		return 0
	}

	if args[0] == "remote" {
		defer closeOwned()
		started.Notify()
		return e.runRemote(ctx, args[1:], resolvedIO)
	}

	rawDial, _ := dialect.Parse(e.Env.RawDialect())
	activeDial := dialect.Resolve(rawDial, args[0], runtime.GOOS)

	if activeDial == dialect.Mac {
		if plan, ok := mac.Resolve(runtime.GOOS, args, exec.LookPath); ok {
			if e.Env.SafeMode() {
				if sr := DetectDestructive(args, builtins.Invocation{}, e.Env); sr.Destructive {
					if !confirmDestructiveAction(sr, resolvedIO) {
						closeOwned()
						started.Notify()
						fmt.Fprintln(resolvedIO.Err, "unishell: aborted")
						return 1
					}
				}
			}
			if plan.Unsupported {
				closeOwned()
				started.Notify()
				fmt.Fprintln(resolvedIO.Err, plan.Hint)
				return 1
			}
			if plan.Note != "" {
				fmt.Fprintln(resolvedIO.Err, plan.Note)
			}
			return e.runExternal(ctx, plan.Command, plan.Args, resolvedIO, closeOwned, len(ownedPipes) == 0 && !hasOutErrRedir, bgJob, started)
		}
	}

	inv, transErr := translate.Translate(activeDial, args)
	if transErr != nil {
		closeOwned()
		started.Notify()
		fmt.Fprintf(resolvedIO.Err, "unishell: %v\n", transErr)
		return 2
	}

	if e.Env.SafeMode() {
		if sr := DetectDestructive(args, inv, e.Env); sr.Destructive {
			if !confirmDestructiveAction(sr, resolvedIO) {
				closeOwned()
				started.Notify()
				fmt.Fprintln(resolvedIO.Err, "unishell: aborted")
				return 1
			}
		}
	}

	if fnBody, ok := e.Env.GetFunc(inv.Cmd); ok {
		defer closeOwned()
		started.Notify()
		return e.execFunction(ctx, fnBody, inv.Args, resolvedIO)
	}

	if builtin, ok := e.Registry.Lookup(inv.Cmd); ok {
		defer closeOwned()
		started.Notify()
		return builtin.Run(ctx, e.Env, inv, resolvedIO)
	}

	if p, ok, pErr := plugin.Lookup("", inv.Cmd); pErr != nil {
		closeOwned()
		started.Notify()
		fmt.Fprintf(resolvedIO.Err, "unishell: plugin lookup error: %v\n", pErr)
		return 1
	} else if ok {
		defer closeOwned()
		started.Notify()
		return e.execPlugin(ctx, p, inv.Args, string(rawDial), resolvedIO)
	}

	return e.runExternal(ctx, inv.Cmd, inv.Args, resolvedIO, closeOwned, len(ownedPipes) == 0 && !hasOutErrRedir, bgJob, started)
}

func (e *Executor) execPlugin(ctx context.Context, p plugin.Discovered, args []string, dial string, streams builtins.IO) int {
	var stdinText string
	if streams.In != nil && streams.In != os.Stdin {
		if data, err := io.ReadAll(streams.In); err == nil {
			stdinText = string(data)
		}
	}
	cwd, _ := os.Getwd()
	envMap := make(map[string]string)
	for _, entry := range e.Env.Environ() {
		if k, v, ok := strings.Cut(entry, "="); ok {
			envMap[k] = v
		}
	}
	res, err := plugin.Run(ctx, p.Path, plugin.RunRequest{
		Args:    args,
		Stdin:   stdinText,
		Cwd:     cwd,
		Dialect: dial,
		Env:     envMap,
	})
	if err != nil {
		fmt.Fprintf(streams.Err, "unishell: %v\n", err)
		if res.ExitCode != 0 {
			return res.ExitCode
		}
		return 1
	}
	if res.Stdout != "" {
		_, _ = fmt.Fprint(streams.Out, res.Stdout)
	}
	if res.Stderr != "" {
		_, _ = fmt.Fprint(streams.Err, res.Stderr)
	}
	return res.ExitCode
}

func (e *Executor) runRemote(ctx context.Context, args []string, streams builtins.IO) int {
	if len(args) == 1 && args[0] == "--help" {
		fmt.Fprintln(streams.Out, "Usage: remote [-p port] [-i identity_file] [--known-hosts path] user@host")
		return 0
	}
	tgt, err := remote.ParseArgs(args)
	if err != nil {
		fmt.Fprintf(streams.Err, "remote: %v\n", err)
		return 2
	}
	cfg := remote.Config{
		Target: tgt,
		Env:    e.Env,
	}
	if e.Env.SafeMode() {
		cfg.ConfirmUnsafe = func(_ string, cmdLine string) bool {
			sr := SafetyResult{Destructive: true, Reason: "remote destructive command", Command: cmdLine}
			if !detectRemoteLineUnsafe(cmdLine, e.Env) {
				return true
			}
			return confirmDestructiveAction(sr, streams)
		}
	}
	return remote.RunSession(ctx, cfg, streams)
}

func detectRemoteLineUnsafe(cmdLine string, env *builtins.Env) bool {
	fields := strings.Fields(cmdLine)
	if len(fields) == 0 {
		return false
	}
	return DetectDestructive(fields, builtins.Invocation{Cmd: fields[0], Args: fields[1:]}, env).Destructive
}

func (e *Executor) applyRedirs(ctx context.Context, redirs []parser.Redir, baseIO builtins.IO) (builtins.IO, bool, func(), error) {
	resolved := baseIO.Normalize()
	var opened []*os.File
	hasOutErrRedir := false
	cleanup := func() {
		for _, f := range opened {
			_ = f.Close()
		}
	}

	for _, r := range redirs {
		if r.Op == "2>&1" {
			resolved.Err = resolved.Out
			hasOutErrRedir = true
			continue
		}

		target, err := e.expandRedirTarget(ctx, r.Target, baseIO.Err)
		if err != nil {
			cleanup()
			return resolved, false, func() {}, err
		}

		switch r.Op {
		case ">":
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				cleanup()
				return resolved, false, func() {}, err
			}
			opened = append(opened, f)
			resolved.Out = f
			hasOutErrRedir = true
		case ">>":
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
			if err != nil {
				cleanup()
				return resolved, false, func() {}, err
			}
			opened = append(opened, f)
			resolved.Out = f
			hasOutErrRedir = true
		case "<":
			f, err := os.Open(target)
			if err != nil {
				cleanup()
				return resolved, false, func() {}, err
			}
			opened = append(opened, f)
			resolved.In = f
		case "2>":
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				cleanup()
				return resolved, false, func() {}, err
			}
			opened = append(opened, f)
			resolved.Err = f
			hasOutErrRedir = true
		default:
			cleanup()
			return resolved, false, func() {}, fmt.Errorf("unsupported redirection %q", r.Op)
		}
	}

	return resolved, hasOutErrRedir, cleanup, nil
}

func (e *Executor) runExternal(ctx context.Context, name string, args []string, streams builtins.IO, closeOwned func(), allowPTY bool, bgJob *jobs.Job, started *startNotifier) int {
	if bgJob == nil && allowPTY && pty.ShouldUsePTY(name, e.InteractiveTTY) {
		closeOwned()
		started.Notify()
		code, err := pty.Run(ctx, name, args, e.Env.Environ(), streams.In, streams.Out)
		if err != nil {
			fmt.Fprintf(streams.Err, "unishell: %v\n", err)
		}
		return code
	}

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = streams.In
	cmd.Stdout = streams.Out
	cmd.Stderr = streams.Err
	cmd.Env = e.Env.Environ()

	if bgJob != nil {
		if snap, ok := e.Env.Jobs().GetSnapshot(bgJob.ID); ok && snap.PGID > 0 {
			jobs.SetupCmd(cmd, snap.PGID)
		} else {
			jobs.SetupCmd(cmd, 0)
		}
	} else {
		jobs.SetupCmd(cmd, 0)
	}

	if err := cmd.Start(); err != nil {
		closeOwned()
		started.Notify()
		fmt.Fprintf(streams.Err, "unishell: %v\n", err)
		if errors.Is(err, exec.ErrNotFound) {
			return 127
		}
		return 1
	}

	pid := cmd.Process.Pid
	if bgJob != nil {
		e.Env.Jobs().SetPID(bgJob.ID, pid, pid)
		_ = jobs.AttachProcess(bgJob.OS, pid)
		started.Notify()
	} else {
		if runtime.GOOS == "windows" {
			if osData, jErr := jobs.NewOSJobData(pid); jErr == nil {
				_ = jobs.AttachProcess(osData, pid)
				stopWatch := make(chan struct{})
				watchDone := make(chan struct{})
				go func() {
					defer close(watchDone)
					select {
					case <-ctx.Done():
						jobs.CloseOSData(osData)
					case <-stopWatch:
					}
				}()
				defer func() {
					close(stopWatch)
					<-watchDone
					jobs.CloseOSData(osData)
				}()
			}
		}
		started.Notify()
	}

	// Close parent copies of pipe endpoints immediately after Start so only the
	// child holds them and downstream stages receive EOF when the child exits.
	closeOwned()

	// On interactive Unix TTY foreground commands with direct stdio, wait using
	// Wait4(WUNTRACED) + tcsetpgrp so Ctrl-Z stops the job and returns control.
	if bgJob == nil && e.InteractiveTTY && runtime.GOOS != "windows" && isFileStreams(streams) {
		code, stopped, wErr := jobs.WaitForeground(pid)
		if stopped {
			osData, _ := jobs.NewOSJobData(pid)
			cmdLine := strings.TrimSpace(name + " " + strings.Join(args, " "))
			stoppedJob := e.Env.Jobs().Add(cmdLine, pid, pid, jobs.StateStopped, make(chan struct{}), osData)
			fmt.Fprintf(streams.Err, "\n[%d]+ Stopped  %s\n", stoppedJob.ID, stoppedJob.Command)
			return code
		}
		_ = cmd.Process.Release()
		if wErr != nil && ctx.Err() == nil {
			fmt.Fprintf(streams.Err, "unishell: %v\n", wErr)
		}
		if ctx.Err() != nil {
			return contextExitCode(ctx.Err())
		}
		return code
	}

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

func isFileStreams(s builtins.IO) bool {
	_, okIn := s.In.(*os.File)
	_, okOut := s.Out.(*os.File)
	_, okErr := s.Err.(*os.File)
	return okIn && okOut && okErr
}

func summarizeAndOr(ao *parser.AndOr) string {
	if ao == nil || ao.First == nil || len(ao.First.Commands) == 0 {
		return ""
	}
	var stages []string
	for _, c := range ao.First.Commands {
		if c.Compound != nil {
			stages = append(stages, summarizeCompound(c.Compound))
			continue
		}
		var words []string
		for _, a := range c.Args {
			words = append(words, a.Raw)
		}
		stages = append(stages, strings.Join(words, " "))
	}
	return strings.Join(stages, " | ")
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
