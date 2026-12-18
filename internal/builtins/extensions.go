package builtins

import (
	"context"
	"fmt"
	"strings"

	"github.com/ram02krishna/unishell/internal/plugin"
)

type safetyCommand struct{}

func (safetyCommand) Name() string { return "safety" }

func (safetyCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "safety [on|off|status]",
			"Enable, disable, or inspect destructive-command confirmation checks.", nil, nil)
		return 0
	}
	if env == nil {
		return 1
	}
	if len(inv.Args) == 0 || (len(inv.Args) == 1 && strings.EqualFold(inv.Args[0], "status")) {
		state := "off"
		if env.SafeMode() {
			state = "on"
		}
		fmt.Fprintf(streams.Out, "safety: %s\n", state)
		return 0
	}
	if len(inv.Args) > 1 {
		_, _ = fmt.Fprintln(streams.Err, "safety: too many arguments")
		return 2
	}
	switch strings.ToLower(strings.TrimSpace(inv.Args[0])) {
	case "on", "true", "1":
		env.SetSafeMode(true)
		fmt.Fprintln(streams.Out, "safety: on")
		return 0
	case "off", "false", "0":
		env.SetSafeMode(false)
		fmt.Fprintln(streams.Out, "safety: off")
		return 0
	default:
		fmt.Fprintf(streams.Err, "safety: invalid option %q (expected on, off, or status)\n", inv.Args[0])
		return 2
	}
}

type pluginsCommand struct{}

func (pluginsCommand) Name() string { return "plugins" }

func (pluginsCommand) Run(ctx context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "plugins",
			"List discovered out-of-process JSON-RPC plugins in ~/.config/unishell/plugins.", nil, nil)
		return 0
	}
	if len(inv.Args) > 0 {
		fmt.Fprintln(streams.Err, "plugins: too many arguments")
		return 2
	}

	dir, err := plugin.DefaultPluginDir()
	if err != nil {
		fmt.Fprintf(streams.Err, "plugins: %v\n", err)
		return 1
	}
	items, err := plugin.Discover(dir)
	if err != nil {
		fmt.Fprintf(streams.Err, "plugins: %v\n", err)
		return 1
	}
	if len(items) == 0 {
		fmt.Fprintf(streams.Out, "No plugins found in %s\n", toSlash(dir))
		return 0
	}

	for _, item := range items {
		info, dErr := plugin.Describe(ctx, item.Path)
		if dErr != nil {
			fmt.Fprintf(streams.Out, "%s\t(describe error: %v)\n", item.Name, dErr)
			continue
		}
		if info.Description != "" {
			fmt.Fprintf(streams.Out, "%s\t%s\n", item.Name, info.Description)
		} else {
			fmt.Fprintln(streams.Out, item.Name)
		}
	}
	return 0
}
