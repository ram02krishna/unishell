package repl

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
	"github.com/ram02krishna/unishell/internal/jobs"
	"github.com/reeflective/readline"
	"golang.org/x/term"
)

// Config holds dependencies and options for running the UniShell REPL.
type Config struct {
	Executor           *executor.Executor
	In                 io.Reader
	Out                io.Writer
	Err                io.Writer
	HistoryPath        string
	Prompt             PromptConfig
	PlainPrompt        string
	ForcePlain         bool
	OnForegroundCancel func(context.CancelFunc)
}

// Run starts the UniShell REPL, using the interactive readline editor when
// stdin is a terminal and falling back gracefully to plain line input otherwise.
func Run(ctx context.Context, cfg Config) int {
	if cfg.Executor == nil {
		cfg.Executor = executor.New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())
	}
	if cfg.In == nil {
		cfg.In = os.Stdin
	}
	if cfg.Out == nil {
		cfg.Out = os.Stdout
	}
	if cfg.Err == nil {
		cfg.Err = os.Stderr
	}

	isTTY := false
	if !cfg.ForcePlain {
		if f, ok := cfg.In.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
			isTTY = true
		}
	}

	if !isTTY {
		return runPlain(ctx, cfg)
	}
	return runInteractive(ctx, cfg)
}

func runInteractive(ctx context.Context, cfg Config) int {
	exec := cfg.Executor
	rl := readline.NewShell()

	histPath := cfg.HistoryPath
	if histPath == "" {
		if p, err := DefaultHistoryPath(); err == nil {
			histPath = p
		}
	}
	hist, err := OpenHistory(histPath)
	if err != nil {
		fmt.Fprintf(cfg.Err, "unishell: history disabled (%v)\n", err)
		hist = &PersistentHistory{}
	}
	rl.History.Add("unishell", hist)

	builtinNames := exec.Registry.Names()
	dialectNames := DefaultDialectCommands()
	comp := NewCompleter(builtinNames)
	hl := &Highlighter{
		IsKnownCommand: NewDefaultCommandLookup(builtinNames, dialectNames),
	}

	promptCfg := cfg.Prompt
	explicitFormat := promptCfg.Format != ""
	if !explicitFormat {
		promptCfg = DefaultPromptConfig(true)
	}
	if p, ok := exec.Env.Get("UNISHELL_PROMPT"); ok && !explicitFormat && strings.TrimSpace(p) != "" {
		promptCfg.Format = p
	}
	if p, ok := exec.Env.Get("UNISHELL_SECONDARY_PROMPT"); ok && promptCfg.Secondary == "...> " && p != "" {
		promptCfg.Secondary = p
	}
	if c, ok := exec.Env.Get("UNISHELL_PROMPT_COLOR"); ok && !explicitFormat {
		if c == "0" || strings.EqualFold(c, "false") {
			promptCfg.UseColor = false
		}
	}
	if promptCfg.Secondary == "" {
		promptCfg.Secondary = "...> "
	}

	rl.AcceptMultiline = func(line []rune) bool {
		return !NeedsContinuation(string(line))
	}
	rl.SyntaxHighlighter = func(line []rune) string {
		return hl.Highlight(string(line))
	}
	rl.Completer = comp.ReadlineCompleter

	rl.Prompt.Primary(func() string {
		wd, _ := os.Getwd()
		liveCfg := promptCfg
		if !explicitFormat {
			if p, ok := exec.Env.Get("UNISHELL_PROMPT"); ok && strings.TrimSpace(p) != "" {
				liveCfg.Format = p
			}
		}
		return RenderPrompt(liveCfg, exec.Env.RawDialect(), wd, exec.Env.LastExitCode())
	})
	rl.Prompt.Secondary(func() string {
		if p, ok := exec.Env.Get("UNISHELL_SECONDARY_PROMPT"); ok && p != "" {
			return p
		}
		return promptCfg.Secondary
	})

	streams := builtins.IO{
		In:  cfg.In,
		Out: cfg.Out,
		Err: cfg.Err,
	}

	for {
		reportDoneJobs(exec.Env.Jobs(), cfg.Out)

		line, readErr := rl.Readline()
		if errors.Is(readErr, readline.ErrInterrupt) {
			continue
		}
		if errors.Is(readErr, io.EOF) {
			fmt.Fprintln(cfg.Out)
			return exec.Env.LastExitCode()
		}
		if readErr != nil {
			fmt.Fprintf(cfg.Err, "unishell: read error: %v\n", readErr)
			return 1
		}

		if strings.TrimSpace(line) == "" {
			continue
		}

		evalLineWithCancel(ctx, cfg, line, streams)
		if exitCode, requested := exec.Env.ExitStatus(); requested {
			return exitCode
		}
	}
}

func runPlain(ctx context.Context, cfg Config) int {
	exec := cfg.Executor
	reader := bufio.NewReader(cfg.In)
	streams := builtins.IO{
		In:  cfg.In,
		Out: cfg.Out,
		Err: cfg.Err,
	}

	var buf strings.Builder
	for {
		if cfg.PlainPrompt != "" && buf.Len() == 0 {
			reportDoneJobs(exec.Env.Jobs(), cfg.Out)
			fmt.Fprint(cfg.Out, cfg.PlainPrompt)
		}

		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			buf.WriteString(line)
			if err == nil && NeedsContinuation(buf.String()) {
				continue
			}

			script := buf.String()
			buf.Reset()

			if strings.TrimSpace(script) != "" {
				evalLineWithCancel(ctx, cfg, script, streams)
				if exitCode, requested := exec.Env.ExitStatus(); requested {
					return exitCode
				}
			}
		}

		if err != nil {
			if buf.Len() > 0 && strings.TrimSpace(buf.String()) != "" {
				evalLineWithCancel(ctx, cfg, buf.String(), streams)
				buf.Reset()
				if exitCode, requested := exec.Env.ExitStatus(); requested {
					return exitCode
				}
			}
			if errors.Is(err, io.EOF) {
				return exec.Env.LastExitCode()
			}
			fmt.Fprintf(cfg.Err, "unishell: read error: %v\n", err)
			return 1
		}
	}
}

func evalLineWithCancel(ctx context.Context, cfg Config, line string, streams builtins.IO) {
	fgCtx, cancel := context.WithCancel(ctx)
	if cfg.OnForegroundCancel != nil {
		cfg.OnForegroundCancel(cancel)
	}
	_, evalErr := cfg.Executor.Eval(fgCtx, line, streams)
	if cfg.OnForegroundCancel != nil {
		cfg.OnForegroundCancel(nil)
	}
	cancel()

	if evalErr != nil {
		fmt.Fprintf(cfg.Err, "unishell: %v\n", evalErr)
		cfg.Executor.Env.SetLastExitCode(2)
	}
}

func reportDoneJobs(tbl *jobs.Table, out io.Writer) {
	if tbl == nil {
		return
	}
	jobs.ReapChildren(tbl)
	for _, doneJob := range tbl.PruneDone() {
		fmt.Fprintf(out, "[%d] Done     %s\n", doneJob.ID, doneJob.Command)
	}
}
