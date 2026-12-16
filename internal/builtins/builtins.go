// Package builtins implements native Go shell builtins so shell behavior
// is consistent across Linux, macOS, and Windows.
package builtins

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/ram02krishna/unishell/internal/parser"
)

// IO holds the input, output, and error streams used by builtins.
// Builtins must write to Out and Err instead of os.Stdout or os.Stderr directly.
type IO struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// Normalize returns a copy of IO with nil Out/Err replaced by io.Discard
// and nil In replaced by an empty reader.
func (streams IO) Normalize() IO {
	if streams.In == nil {
		streams.In = strings.NewReader("")
	}
	if streams.Out == nil {
		streams.Out = io.Discard
	}
	if streams.Err == nil {
		streams.Err = io.Discard
	}
	return streams
}

// Invocation is the canonical command representation produced by dialect
// front-ends and passed to builtins.
type Invocation struct {
	Cmd   string
	Args  []string
	Flags map[string]string
}

// Env stores shell environment variables and session state in a concurrency-safe
// container so concurrent pipeline stages can run safely under -race.
type Env struct {
	mu            sync.RWMutex
	vars          map[string]string
	lastExitCode  int
	exitRequested bool
	exitCode      int
}

// NewEnv creates an Env initialized with a copy of initial variables.
func NewEnv(initial map[string]string) *Env {
	vars := make(map[string]string, len(initial))
	for k, v := range initial {
		vars[k] = v
	}
	return &Env{vars: vars}
}

// NewEnvFromOS creates an Env populated from os.Environ().
func NewEnvFromOS() *Env {
	raw := os.Environ()
	vars := make(map[string]string, len(raw))
	for _, entry := range raw {
		if k, v, ok := strings.Cut(entry, "="); ok {
			vars[k] = v
		}
	}
	return &Env{vars: vars}
}

// Clone returns an independent copy of the environment variables and last exit code.
func (e *Env) Clone() *Env {
	e.mu.RLock()
	defer e.mu.RUnlock()

	vars := make(map[string]string, len(e.vars))
	for k, v := range e.vars {
		vars[k] = v
	}
	return &Env{
		vars:         vars,
		lastExitCode: e.lastExitCode,
	}
}

// Get returns the value of key and whether it is set.
func (e *Env) Get(key string) (string, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	v, ok := e.vars[key]
	return v, ok
}

// Set sets key to val in the shell environment.
func (e *Env) Set(key, val string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.vars == nil {
		e.vars = make(map[string]string)
	}
	e.vars[key] = val
}

// Environ returns sorted KEY=VALUE entries suitable for exec.Cmd.Env.
func (e *Env) Environ() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()

	out := make([]string, 0, len(e.vars))
	for k, v := range e.vars {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

// LastExitCode returns the most recent command exit status ($?).
func (e *Env) LastExitCode() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.lastExitCode
}

// SetLastExitCode updates the most recent command exit status ($?).
func (e *Env) SetLastExitCode(code int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lastExitCode = code
}

// RequestExit records that the exit builtin requested shell termination.
func (e *Env) RequestExit(code int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.exitRequested = true
	e.exitCode = code
}

// ExitStatus reports whether exit was requested and the requested exit code.
func (e *Env) ExitStatus() (int, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.exitCode, e.exitRequested
}

// Command is implemented by every native UniShell builtin.
type Command interface {
	Name() string
	Run(ctx context.Context, env *Env, inv Invocation, io IO) int
}

// Registry maps builtin command names to their Command implementations.
type Registry struct {
	mu       sync.RWMutex
	commands map[string]Command
}

// NewRegistry returns an empty builtin Registry.
func NewRegistry() *Registry {
	return &Registry{
		commands: make(map[string]Command),
	}
}

// NewDefaultRegistry returns a Registry populated with all core builtins.
func NewDefaultRegistry() *Registry {
	r := NewRegistry()
	r.Register(cdCommand{})
	r.Register(pwdCommand{})
	r.Register(exitCommand{})
	r.Register(exportCommand{})
	r.Register(astCommand{})
	r.Register(echoCommand{})
	return r
}

// Register adds or replaces a builtin Command in the Registry.
func (r *Registry) Register(cmd Command) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.commands[cmd.Name()] = cmd
}

// Lookup returns the builtin Command registered under name, if any.
func (r *Registry) Lookup(name string) (Command, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cmd, ok := r.commands[name]
	return cmd, ok
}

// Names returns all registered builtin names in sorted order.
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.commands))
	for name := range r.commands {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

type cdCommand struct{}

func (cdCommand) Name() string { return "cd" }

// cd MUST be implemented as a shell builtin rather than an external child process.
// Each OS process has its own process-local current working directory; if cd ran
// in a child process, chdir would only affect that child, which immediately exits
// and leaves the parent shell's working directory unchanged.
func (cdCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if len(inv.Args) > 1 {
		fmt.Fprintln(streams.Err, "cd: too many arguments")
		return 1
	}

	var target string
	if len(inv.Args) == 0 {
		if home, ok := env.Get("HOME"); ok && home != "" {
			target = home
		} else {
			homeDir, err := os.UserHomeDir()
			if err != nil {
				fmt.Fprintf(streams.Err, "cd: cannot determine home directory: %v\n", err)
				return 1
			}
			target = homeDir
		}
	} else {
		target = inv.Args[0]
	}

	if err := os.Chdir(target); err != nil {
		fmt.Fprintf(streams.Err, "cd: %v\n", err)
		return 1
	}

	if wd, err := os.Getwd(); err == nil && env != nil {
		env.Set("PWD", wd)
	}
	return 0
}

type pwdCommand struct{}

func (pwdCommand) Name() string { return "pwd" }

func (pwdCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if len(inv.Args) > 0 {
		fmt.Fprintln(streams.Err, "pwd: too many arguments")
		return 1
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(streams.Err, "pwd: %v\n", err)
		return 1
	}
	fmt.Fprintln(streams.Out, wd)
	return 0
}

type exitCommand struct{}

func (exitCommand) Name() string { return "exit" }

func (exitCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if len(inv.Args) > 1 {
		fmt.Fprintln(streams.Err, "exit: too many arguments")
		return 1
	}

	code := 0
	if env != nil {
		code = env.LastExitCode()
	}

	if len(inv.Args) == 1 {
		parsed, err := strconv.Atoi(inv.Args[0])
		if err != nil {
			fmt.Fprintf(streams.Err, "exit: %s: numeric argument required\n", inv.Args[0])
			if env != nil {
				env.RequestExit(2)
			}
			return 2
		}
		code = parsed
	}

	if env != nil {
		env.RequestExit(code)
	}
	return code
}

type exportCommand struct{}

func (exportCommand) Name() string { return "export" }

func (exportCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if env == nil {
		env = NewEnv(nil)
	}

	if len(inv.Args) == 0 {
		for _, entry := range env.Environ() {
			fmt.Fprintln(streams.Out, entry)
		}
		return 0
	}

	exitCode := 0
	for _, arg := range inv.Args {
		key, val, hasEq := strings.Cut(arg, "=")
		if !isValidEnvKey(key) {
			fmt.Fprintf(streams.Err, "export: %q: not a valid identifier\n", arg)
			exitCode = 1
			continue
		}
		if hasEq {
			env.Set(key, val)
		}
	}
	return exitCode
}

type astCommand struct{}

func (astCommand) Name() string { return "ast" }

func (astCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	snippet := strings.TrimSpace(strings.Join(inv.Args, " "))
	if snippet == "" {
		fmt.Fprintln(streams.Err, "usage: ast <shell-input>")
		return 1
	}

	tree, err := parser.Parse(snippet)
	if err != nil {
		fmt.Fprintf(streams.Err, "ast: %v\n", err)
		return 1
	}

	fmt.Fprint(streams.Out, parser.Format(tree))
	return 0
}

type echoCommand struct{}

func (echoCommand) Name() string { return "echo" }

func (echoCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	fmt.Fprintln(streams.Out, strings.Join(inv.Args, " "))
	return 0
}

func isValidEnvKey(key string) bool {
	if key == "" {
		return false
	}
	for i, r := range key {
		if i == 0 {
			if !unicode.IsLetter(r) && r != '_' {
				return false
			}
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return false
		}
	}
	return true
}
