package builtins

import (
	"context"
	"fmt"

	"github.com/ram02krishna/unishell/internal/jobs"
)

type jobsCommand struct{}

func (jobsCommand) Name() string { return "jobs" }

func (jobsCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "jobs", "List active and stopped background jobs.", nil, nil)
		return 0
	}
	if len(inv.Args) > 0 {
		fmt.Fprintln(streams.Err, "jobs: too many arguments")
		return 2
	}

	tbl := env.Jobs()
	jobs.ReapChildren(tbl)
	for _, j := range tbl.List() {
		fmt.Fprintf(streams.Out, "[%d] %-8s %d %s\n", j.ID, j.State, j.PID, j.Command)
	}
	return 0
}

type fgCommand struct{}

func (fgCommand) Name() string { return "fg" }

func (fgCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "fg [%job_id]", "Bring a background or stopped job to the foreground.", nil, nil)
		return 0
	}
	if len(inv.Args) > 1 {
		fmt.Fprintln(streams.Err, "fg: too many arguments")
		return 2
	}

	spec := ""
	if len(inv.Args) == 1 {
		spec = inv.Args[0]
	}

	tbl := env.Jobs()
	j, err := tbl.ResolveSpec(spec)
	if err != nil {
		fmt.Fprintf(streams.Err, "fg: %v\n", err)
		return 1
	}

	fmt.Fprintln(streams.Out, j.Command)
	code, fgErr := jobs.Foreground(tbl, j)
	if fgErr != nil {
		fmt.Fprintf(streams.Err, "%v\n", fgErr)
		return 1
	}
	return code
}

type bgCommand struct{}

func (bgCommand) Name() string { return "bg" }

func (bgCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "bg [%job_id]", "Resume a stopped job in the background (Unix only for Ctrl-Z stopped jobs).", nil, nil)
		return 0
	}
	if len(inv.Args) > 1 {
		fmt.Fprintln(streams.Err, "bg: too many arguments")
		return 2
	}

	spec := ""
	if len(inv.Args) == 1 {
		spec = inv.Args[0]
	}

	tbl := env.Jobs()
	j, err := tbl.ResolveSpec(spec)
	if err != nil {
		fmt.Fprintf(streams.Err, "bg: %v\n", err)
		return 1
	}

	if bgErr := jobs.Background(tbl, j); bgErr != nil {
		fmt.Fprintf(streams.Err, "%v\n", bgErr)
		return 1
	}
	fmt.Fprintf(streams.Out, "[%d]+ %s &\n", j.ID, j.Command)
	return 0
}
