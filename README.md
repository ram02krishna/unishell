# UniShell

**UniShell** is a cross-platform shell written in Go. Users can type Linux (GNU bash), macOS (BSD userland, zsh-style), Windows `cmd`, or PowerShell commands on any operating system. Four dialect front-ends translate input into a canonical `Invocation`, while builtins are implemented natively in Go so behavior is identical across Linux, macOS, and Windows.

## Vision

Switching between Linux, macOS, and Windows shouldn't mean memorizing four sets of flags and file commands. UniShell provides:
- One consistent shell engine written in standard-library-first Go
- Four command dialects (`bash`, `mac`, `cmd`, `powershell`) plus `explain` mode to learn cross-platform equivalents
- Native Go builtins (`ls`, `cat`, `cp`, `mv`, `rm`, `grep`, `find`, `ps`, `kill`, and more) with deterministic output on every OS
- Explicit handling of macOS BSD userland differences and macOS-only commands (see [docs/macos-commands.md](docs/macos-commands.md))

## Current Status (Week 3 — AST Executor & Pipelines)

Implemented:
- Project layout (`cmd/unishell` and `internal/{lexer,parser,dialect,translate,executor,builtins,proc,pty,jobs,repl,plugin}`)
- Bash-style lexer (`internal/lexer`) for words, operators (`|`, `||`, `&`, `&&`, `;`, `>`, `>>`, `<`, `2>`, `2>&1`), single/double quotes, backslash escapes, comments, variable references (`$VAR`, `${VAR}`, `$?`), and command substitution (`$(...)`)
- Recursive-descent parser (`internal/parser`) producing `List`, `AndOr`, `Pipeline`, `Simple`, and `Redir` AST nodes with line/column syntax errors and `FuzzParse`
- AST executor (`internal/executor`) running `List`, `AndOr`, `Pipeline` (concurrent `os.Pipe` stages with `context.Context` cancellation and proper pipe closing), redirections (`>`, `>>`, `<`, `2>`, `2>&1`), and expansions (`$VAR`, `${VAR}`, `$?`, `~`, `filepath.Glob`, `$(...)`)
- Concurrency-safe `builtins.Command`, `builtins.Env`, `builtins.Registry`, and `builtins.IO` with `cd`, `pwd`, `exit`, `export`, `ast`, and `echo`
- Cross-platform GitHub Actions CI matrix (`ubuntu-latest` with `-race`, `macos-latest`, `windows-latest`)

## Planned Features

- **Week 4**: Full suite of native cross-platform builtins
- **Week 5**: Four-dialect translation layer, macOS-only command mappings, and `explain` mode (`v0.1.0`)
- **Week 6–12**: System/process commands (`ps`, `kill`), job control & PTY, interactive line editor (`v0.2.0`), scripting (`~/.unishrc`), out-of-process plugins, SSH remote mode, safety guardrails, benchmarks, and `v1.0.0` release

## Build & Test

Requires Go 1.27+.

```bash
go build ./...
go vet ./...
go test ./...
```

Run the shell locally:

```bash
go run ./cmd/unishell
```
