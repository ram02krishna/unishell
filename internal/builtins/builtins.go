// Package builtins implements native Go shell builtins so shell behavior
// is consistent across Linux, macOS, and Windows.
package builtins

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/ram02krishna/unishell/internal/jobs"
	"github.com/ram02krishna/unishell/internal/parser"
)

// Dialect constants controlling GNU (Linux) vs BSD (macOS) builtin flag semantics.
const (
	DialectAuto = "auto"
	DialectGNU  = "gnu"
	DialectBSD  = "bsd"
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

// savedVar remembers a variable's previous state before a local declaration
// so PopScope can restore outer bindings when a function returns.
type savedVar struct {
	val string
	set bool
}

type localFrame struct {
	saved map[string]savedVar
}

// Env stores shell environment variables and session state in a concurrency-safe
// container so concurrent pipeline stages can run safely under -race.
type Env struct {
	mu              sync.RWMutex
	vars            map[string]string
	lastExitCode    int
	exitRequested   bool
	exitCode        int
	returnRequested bool
	returnCode      int
	funcDepth       int
	localFrames     []localFrame
	scriptName      string
	posArgs         []string
	funcs           map[string]*parser.List
	aliases         map[string]string
	dialect         string
	safeMode        bool
	jobs            *jobs.Table
}

// NewEnv creates an Env initialized with a copy of initial variables.
func NewEnv(initial map[string]string) *Env {
	vars := make(map[string]string, len(initial)+1)
	for k, v := range initial {
		vars[k] = v
	}
	if _, ok := vars["UNISHELL_OS"]; !ok {
		vars["UNISHELL_OS"] = runtime.GOOS
	}
	safe := parseSafeModeEnv(vars["UNISHELL_SAFE_MODE"])
	return &Env{
		vars:       vars,
		scriptName: "unishell",
		dialect:    DialectAuto,
		safeMode:   safe,
		jobs:       jobs.NewTable(),
	}
}

// NewEnvFromOS creates an Env populated from os.Environ().
func NewEnvFromOS() *Env {
	raw := os.Environ()
	vars := make(map[string]string, len(raw)+1)
	for _, entry := range raw {
		if k, v, ok := strings.Cut(entry, "="); ok {
			vars[k] = v
		}
	}
	vars["UNISHELL_OS"] = runtime.GOOS
	safe := parseSafeModeEnv(vars["UNISHELL_SAFE_MODE"])
	return &Env{
		vars:       vars,
		scriptName: "unishell",
		dialect:    DialectAuto,
		safeMode:   safe,
		jobs:       jobs.NewTable(),
	}
}

func parseSafeModeEnv(val string) bool {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "0", "false", "off", "no":
		return false
	default:
		return true
	}
}

// Jobs returns the shell's job control table.
func (e *Env) Jobs() *jobs.Table {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.jobs == nil {
		e.jobs = jobs.NewTable()
	}
	return e.jobs
}

// Clone returns an independent copy of the environment variables, dialect,
// functions, aliases, positional args, and last exit code.
func (e *Env) Clone() *Env {
	e.mu.RLock()
	defer e.mu.RUnlock()

	vars := make(map[string]string, len(e.vars))
	for k, v := range e.vars {
		vars[k] = v
	}
	var posCopy []string
	if len(e.posArgs) > 0 {
		posCopy = append([]string(nil), e.posArgs...)
	}
	var funcsCopy map[string]*parser.List
	if len(e.funcs) > 0 {
		funcsCopy = make(map[string]*parser.List, len(e.funcs))
		for k, v := range e.funcs {
			funcsCopy[k] = v
		}
	}
	var aliasesCopy map[string]string
	if len(e.aliases) > 0 {
		aliasesCopy = make(map[string]string, len(e.aliases))
		for k, v := range e.aliases {
			aliasesCopy[k] = v
		}
	}
	script := e.scriptName
	if script == "" {
		script = "unishell"
	}
	return &Env{
		vars:         vars,
		lastExitCode: e.lastExitCode,
		scriptName:   script,
		posArgs:      posCopy,
		funcs:        funcsCopy,
		aliases:      aliasesCopy,
		dialect:      e.dialect,
		safeMode:     e.safeMode,
	}
}

// SafeMode reports whether destructive-command confirmation is enabled.
func (e *Env) SafeMode() bool {
	if e == nil {
		return true
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.safeMode
}

// SetSafeMode enables or disables destructive-command confirmation prompts.
func (e *Env) SetSafeMode(enabled bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.safeMode = enabled
	if e.vars == nil {
		e.vars = make(map[string]string)
	}
	if enabled {
		e.vars["UNISHELL_SAFE_MODE"] = "1"
	} else {
		e.vars["UNISHELL_SAFE_MODE"] = "0"
	}
}

// SetDialect sets the active dialect mode (auto, bash, mac, cmd, or powershell).
func (e *Env) SetDialect(d string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	switch strings.ToLower(strings.TrimSpace(d)) {
	case DialectBSD, "mac", "macos", "darwin", "zsh":
		e.dialect = "mac"
	case DialectGNU, "bash", "linux":
		e.dialect = "bash"
	case "cmd", "windows":
		e.dialect = "cmd"
	case "powershell", "ps", "pwsh":
		e.dialect = "powershell"
	default:
		e.dialect = DialectAuto
	}
}

// RawDialect returns the configured dialect mode (auto, bash, mac, cmd, or powershell).
func (e *Env) RawDialect() string {
	if e == nil {
		return DialectAuto
	}
	e.mu.RLock()
	d := e.dialect
	e.mu.RUnlock()
	if d == "" {
		return DialectAuto
	}
	return d
}

// Dialect returns the resolved flag dialect (DialectGNU or DialectBSD).
func (e *Env) Dialect() string {
	if e == nil {
		if runtime.GOOS == "darwin" {
			return DialectBSD
		}
		return DialectGNU
	}
	e.mu.RLock()
	d := e.dialect
	e.mu.RUnlock()
	if d == "" || d == DialectAuto {
		if runtime.GOOS == "darwin" {
			return DialectBSD
		}
		return DialectGNU
	}
	if d == "mac" || d == DialectBSD {
		return DialectBSD
	}
	return DialectGNU
}

// IsBSD reports whether the effective flag dialect is BSD (macOS).
func (e *Env) IsBSD() bool {
	return e.Dialect() == DialectBSD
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

// PushScope begins a new function scope so local variables and return calls
// remain isolated from outer callers.
func (e *Env) PushScope() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.funcDepth++
	e.localFrames = append(e.localFrames, localFrame{
		saved: make(map[string]savedVar),
	})
}

// PopScope ends the active function scope and restores any shadowed variables.
func (e *Env) PopScope() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.funcDepth > 0 {
		e.funcDepth--
	}
	if len(e.localFrames) > 0 {
		top := e.localFrames[len(e.localFrames)-1]
		e.localFrames = e.localFrames[:len(e.localFrames)-1]
		for k, prev := range top.saved {
			if prev.set {
				if e.vars == nil {
					e.vars = make(map[string]string)
				}
				e.vars[k] = prev.val
			} else {
				delete(e.vars, k)
			}
		}
	}
	e.returnRequested = false
	e.returnCode = 0
}

// FuncDepth reports the current function call nesting depth.
func (e *Env) FuncDepth() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.funcDepth
}

// DeclareLocal binds a variable inside the innermost function scope.
// It returns false when called outside a function.
func (e *Env) DeclareLocal(key, val string, hasVal bool) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.funcDepth == 0 || len(e.localFrames) == 0 {
		return false
	}
	if e.vars == nil {
		e.vars = make(map[string]string)
	}
	top := &e.localFrames[len(e.localFrames)-1]
	if _, already := top.saved[key]; !already {
		oldVal, wasSet := e.vars[key]
		top.saved[key] = savedVar{val: oldVal, set: wasSet}
	}
	if hasVal {
		e.vars[key] = val
	} else {
		delete(e.vars, key)
	}
	return true
}

// RequestReturn asks the innermost executing shell function to return code.
// It returns false if not currently inside a function.
func (e *Env) RequestReturn(code int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.funcDepth == 0 {
		return false
	}
	e.returnRequested = true
	e.returnCode = code
	return true
}

// ReturnStatus reports whether the current function requested return.
func (e *Env) ReturnStatus() (int, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.returnCode, e.returnRequested
}

// SetScriptName configures $0 for the active shell or script invocation.
func (e *Env) SetScriptName(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.scriptName = name
}

// ScriptName returns the current $0 value.
func (e *Env) ScriptName() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.scriptName == "" {
		return "unishell"
	}
	return e.scriptName
}

// PushPositional temporarily replaces $1..$N positional arguments and returns
// a callback that restores the prior arguments.
func (e *Env) PushPositional(args []string) func() {
	e.mu.Lock()
	prev := append([]string(nil), e.posArgs...)
	e.posArgs = append([]string(nil), args...)
	e.mu.Unlock()
	return func() {
		e.mu.Lock()
		e.posArgs = prev
		e.mu.Unlock()
	}
}

// GetPositional returns positional parameter $idx (0 is script name, 1+ are args).
func (e *Env) GetPositional(idx int) (string, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if idx == 0 {
		if e.scriptName == "" {
			return "unishell", true
		}
		return e.scriptName, true
	}
	if idx < 1 || idx > len(e.posArgs) {
		return "", false
	}
	return e.posArgs[idx-1], true
}

// PositionalArgs returns a copy of $1..$N.
func (e *Env) PositionalArgs() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return append([]string(nil), e.posArgs...)
}

// ArgCount returns the number of positional arguments ($#).
func (e *Env) ArgCount() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.posArgs)
}

// SetFunc registers or replaces a shell function definition in this Env.
func (e *Env) SetFunc(name string, body *parser.List) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.funcs == nil {
		e.funcs = make(map[string]*parser.List)
	}
	e.funcs[name] = body
}

// GetFunc retrieves a defined shell function body by name.
func (e *Env) GetFunc(name string) (*parser.List, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.funcs == nil {
		return nil, false
	}
	body, ok := e.funcs[name]
	return body, ok
}

// FuncNames returns sorted names of all defined shell functions.
func (e *Env) FuncNames() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	names := make([]string, 0, len(e.funcs))
	for k := range e.funcs {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// SetAlias defines or updates an alias mapping.
func (e *Env) SetAlias(name, val string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.aliases == nil {
		e.aliases = make(map[string]string)
	}
	e.aliases[name] = val
}

// GetAlias looks up an alias value by name.
func (e *Env) GetAlias(name string) (string, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.aliases == nil {
		return "", false
	}
	v, ok := e.aliases[name]
	return v, ok
}

// Unalias removes an alias (or all aliases when all is true).
func (e *Env) Unalias(name string, all bool) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if all {
		e.aliases = nil
		return true
	}
	if e.aliases == nil {
		return false
	}
	if _, ok := e.aliases[name]; !ok {
		return false
	}
	delete(e.aliases, name)
	return true
}

// Aliases returns a shallow copy of all configured aliases.
func (e *Env) Aliases() map[string]string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make(map[string]string, len(e.aliases))
	for k, v := range e.aliases {
		out[k] = v
	}
	return out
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

// NewDefaultRegistry returns a Registry populated with all native UniShell builtins.
func NewDefaultRegistry() *Registry {
	r := NewRegistry()
	r.Register(cdCommand{})
	r.Register(pwdCommand{})
	r.Register(exitCommand{})
	r.Register(exportCommand{})
	r.Register(astCommand{})
	r.Register(echoCommand{})
	r.Register(clearCommand{})
	r.Register(dialectCommand{})

	// Filesystem builtins (Week 4).
	r.Register(lsCommand{})
	r.Register(catCommand{})
	r.Register(cpCommand{})
	r.Register(mvCommand{})
	r.Register(rmCommand{})
	r.Register(mkdirCommand{})
	r.Register(touchCommand{})
	r.Register(statCommand{})

	// Text and utility builtins (Week 4).
	r.Register(headCommand{})
	r.Register(tailCommand{})
	r.Register(wcCommand{})
	r.Register(grepCommand{})
	r.Register(findCommand{})
	r.Register(sortCommand{})
	r.Register(uniqCommand{})
	r.Register(dateCommand{})
	r.Register(sedCommand{})
	r.Register(xargsCommand{reg: r})

	// System, process, and network builtins (Week 6).
	r.Register(psCommand{})
	r.Register(killCommand{})
	r.Register(dfCommand{})
	r.Register(duCommand{})
	r.Register(uptimeCommand{})
	r.Register(whoamiCommand{})
	r.Register(hostnameCommand{})
	r.Register(envCommand{})
	r.Register(netinfoCommand{})

	// Job control builtins (Week 7).
	r.Register(jobsCommand{})
	r.Register(fgCommand{})
	r.Register(bgCommand{})

	// Scripting builtins (Week 9).
	r.Register(testCommand{})
	r.Register(bracketCommand{})
	r.Register(localCommand{})
	r.Register(returnCommand{})
	r.Register(aliasCommand{})
	r.Register(unaliasCommand{})
	r.Register(trueCommand{})
	r.Register(falseCommand{})

	// Extensions & safety builtins (Week 10).
	r.Register(safetyCommand{})
	r.Register(pluginsCommand{})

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
// Unsupported flags: -L, -P, -e, -@.
func (cdCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "cd [dir]", "Change the shell working directory (defaults to HOME).",
			nil, []string{"-L", "-P", "-e", "-@"})
		return 0
	}
	if len(inv.Args) > 1 {
		_, _ = fmt.Fprintln(streams.Err, "cd: too many arguments")
		return 1
	}

	var target string
	if len(inv.Args) == 0 {
		if home, ok := env.Get("HOME"); ok && home != "" {
			target = home
		} else {
			homeDir, err := os.UserHomeDir()
			if err != nil {
				_, _ = fmt.Fprintf(streams.Err, "cd: cannot determine home directory: %v\n", err)
				return 1
			}
			target = homeDir
		}
	} else {
		target = inv.Args[0]
	}

	if err := os.Chdir(target); err != nil {
		_, _ = fmt.Fprintf(streams.Err, "cd: %v\n", err)
		return 1
	}

	if wd, err := os.Getwd(); err == nil && env != nil {
		env.Set("PWD", wd)
	}
	return 0
}

type pwdCommand struct{}

func (pwdCommand) Name() string { return "pwd" }

// Unsupported flags: -L, -P.
func (pwdCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "pwd", "Print the current working directory using forward slashes.",
			nil, []string{"-L", "-P"})
		return 0
	}
	if len(inv.Args) > 0 {
		_, _ = fmt.Fprintln(streams.Err, "pwd: too many arguments")
		return 1
	}
	wd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(streams.Err, "pwd: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintln(streams.Out, toSlash(wd))
	return 0
}

type exitCommand struct{}

func (exitCommand) Name() string { return "exit" }

// Unsupported flags: none.
func (exitCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "exit [code]", "Exit the shell with code (defaults to last exit code).", nil, nil)
		return 0
	}
	if len(inv.Args) > 1 {
		_, _ = fmt.Fprintln(streams.Err, "exit: too many arguments")
		return 1
	}

	code := 0
	if env != nil {
		code = env.LastExitCode()
	}

	if len(inv.Args) == 1 {
		parsed, err := strconv.Atoi(inv.Args[0])
		if err != nil {
			_, _ = fmt.Fprintf(streams.Err, "exit: %s: numeric argument required\n", inv.Args[0])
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

// Unsupported flags: -f, -n, -p.
func (exportCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "export [KEY=VALUE ...]", "Set or list shell environment variables.",
			nil, []string{"-f", "-n", "-p"})
		return 0
	}
	if env == nil {
		env = NewEnv(nil)
	}

	if len(inv.Args) == 0 {
		for _, entry := range env.Environ() {
			_, _ = fmt.Fprintln(streams.Out, entry)
		}
		return 0
	}

	exitCode := 0
	for _, arg := range inv.Args {
		key, val, hasEq := strings.Cut(arg, "=")
		if !isValidEnvKey(key) {
			_, _ = fmt.Fprintf(streams.Err, "export: %q: not a valid identifier\n", arg)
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
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "ast <shell-input>", "Parse shell input and print the AST tree.", nil, nil)
		return 0
	}
	snippet := strings.TrimSpace(strings.Join(inv.Args, " "))
	if snippet == "" {
		_, _ = fmt.Fprintln(streams.Err, "usage: ast <shell-input>")
		return 1
	}

	tree, err := parser.Parse(snippet)
	if err != nil {
		_, _ = fmt.Fprintf(streams.Err, "ast: %v\n", err)
		return 1
	}

	_, _ = fmt.Fprint(streams.Out, parser.Format(tree))
	return 0
}

type echoCommand struct{}

func (echoCommand) Name() string { return "echo" }

// Unsupported flags: -e, -E (backslashes are not interpreted by echo).
func (echoCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "echo [-n] [text ...]", "Write arguments to standard output.",
			[]string{"-n  do not output the trailing newline"}, []string{"-e", "-E"})
		return 0
	}

	noNewline := false
	args := inv.Args
	if len(args) > 0 && args[0] == "-n" {
		noNewline = true
		args = args[1:]
	}

	out := strings.Join(args, " ")
	if noNewline {
		_, _ = fmt.Fprint(streams.Out, out)
	} else {
		_, _ = fmt.Fprintln(streams.Out, out)
	}
	return 0
}

type clearCommand struct{}

func (clearCommand) Name() string { return "clear" }

func (clearCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "clear", "Clear the terminal screen.", nil, nil)
		return 0
	}
	_, _ = fmt.Fprint(streams.Out, "\033[2J\033[H")
	return 0
}

type dialectCommand struct{}

func (dialectCommand) Name() string { return "dialect" }

func (dialectCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "dialect [bash|mac|cmd|powershell|auto]",
			"Show or set the active command dialect mode.", nil, nil)
		return 0
	}
	if len(inv.Args) == 0 {
		_, _ = fmt.Fprintf(streams.Out, "dialect: %s\n", env.RawDialect())
		return 0
	}
	if len(inv.Args) > 1 {
		_, _ = fmt.Fprintln(streams.Err, "dialect: too many arguments")
		return 2
	}
	arg := strings.ToLower(strings.TrimSpace(inv.Args[0]))
	switch arg {
	case "bash", "mac", "cmd", "powershell", "auto":
		env.SetDialect(arg)
		_, _ = fmt.Fprintf(streams.Out, "dialect: %s\n", env.RawDialect())
		return 0
	default:
		_, _ = fmt.Fprintf(streams.Err, "dialect: unknown dialect %q (expected bash, mac, cmd, powershell, or auto)\n", inv.Args[0])
		return 2
	}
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
