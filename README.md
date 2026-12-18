# UniShell

**UniShell** is a cross-platform shell written in Go. Users can type Linux (GNU bash), macOS (BSD userland, zsh-style), Windows `cmd`, or PowerShell commands on any operating system. Four dialect front-ends translate input into a canonical `Invocation`, while builtins are implemented natively in Go so behavior is identical across Linux, macOS, and Windows.

## Vision

Switching between Linux, macOS, and Windows shouldn't mean memorizing four sets of flags and file commands. UniShell provides:
- One consistent shell engine written in standard-library-first Go
- Four command dialects (`bash`, `mac`, `cmd`, `powershell`) plus `explain` mode to learn cross-platform equivalents
- Native Go builtins (`ls`, `cat`, `cp`, `mv`, `rm`, `grep`, `find`, `ps`, `kill`, and more) with deterministic output on every OS
- Explicit handling of macOS BSD userland differences and macOS-only commands (see [docs/macos-commands.md](docs/macos-commands.md))

## Current Status (Week 9 — Scripting & Startup Config)

Implemented:
- Project layout (`cmd/unishell` and `internal/{lexer,parser,dialect,translate,executor,builtins,proc,pty,jobs,repl,plugin}`)
- Bash-style lexer (`internal/lexer`), recursive-descent parser (`internal/parser`) with `FuzzParse`, line + offending-text error reporting, and AST executor (`internal/executor`)
- Scripting (`if/elif/else/fi`, `for ... in ... do ... done`, `while`, functions, `local`, `return`, `exit`, `[ ... ]` / `test`, `$((...))`, `alias`/`unalias`, `$UNISHELL_OS`)
- Startup configuration (`~/.unishrc` for aliases, exports, prompt settings, and dialect) and script file execution (`unishell script.ush` with `$1..$9`, `$#`, `$@`, and `#!/usr/bin/env unishell`)
- Golden-tested example scripts under `examples/`
- Four-dialect detection & translation (`internal/dialect`, `internal/translate`, `internal/dialect/mac`, `explain` mode)
- Native Go builtins (`internal/builtins`) for filesystem, text, system/process/network, scripting, and job control (`jobs`, `fg`, `bg`)
- OS-isolated process/system layer (`internal/proc` via `github.com/shirou/gopsutil/v4`)
- Cross-platform job control (`internal/jobs`) and PTY (`internal/pty` via `github.com/creack/pty` and Windows ConPTY)
- Interactive line editor (`internal/repl` via `github.com/reeflective/readline`) with persistent history, tab completion, syntax highlighting, configurable `.git/HEAD` prompt, multi-line continuation, and non-TTY fallback
- Cross-platform GitHub Actions CI matrix (`ubuntu-latest` with `-race`, `macos-latest`, `windows-latest`)

## Planned Features

- **Week 10–12**: Out-of-process JSON-RPC plugins, SSH remote mode, safety guardrails, benchmarks/hardening, and `v1.0.0` release

## Build & Test

Requires Go 1.27+.

```bash
go build ./...
go vet ./...
go test ./...
```

Run the shell locally or execute a `.ush` script:

```bash
go run ./cmd/unishell
go run ./cmd/unishell examples/01_control_flow.ush
```
