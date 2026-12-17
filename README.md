# UniShell

**UniShell** is a cross-platform shell written in Go. Users can type Linux (GNU bash), macOS (BSD userland, zsh-style), Windows `cmd`, or PowerShell commands on any operating system. Four dialect front-ends translate input into a canonical `Invocation`, while builtins are implemented natively in Go so behavior is identical across Linux, macOS, and Windows.

## Vision

Switching between Linux, macOS, and Windows shouldn't mean memorizing four sets of flags and file commands. UniShell provides:
- One consistent shell engine written in standard-library-first Go
- Four command dialects (`bash`, `mac`, `cmd`, `powershell`) plus `explain` mode to learn cross-platform equivalents
- Native Go builtins (`ls`, `cat`, `cp`, `mv`, `rm`, `grep`, `find`, `ps`, `kill`, and more) with deterministic output on every OS
- Explicit handling of macOS BSD userland differences and macOS-only commands (see [docs/macos-commands.md](docs/macos-commands.md))

## Current Status (Week 8 — Interactive Line Editor)

Implemented:
- Project layout (`cmd/unishell` and `internal/{lexer,parser,dialect,translate,executor,builtins,proc,pty,jobs,repl,plugin}`)
- Bash-style lexer (`internal/lexer`), recursive-descent parser (`internal/parser`) with `FuzzParse`, and AST executor (`internal/executor`)
- Four-dialect detection & translation (`internal/dialect`, `internal/translate`, `internal/dialect/mac`, `explain` mode)
- Native Go builtins (`internal/builtins`) for filesystem, text, system/process/network, and job control (`jobs`, `fg`, `bg`)
- OS-isolated process/system layer (`internal/proc` via `github.com/shirou/gopsutil/v4`)
- Cross-platform job control (`internal/jobs`) and PTY (`internal/pty` via `github.com/creack/pty` and Windows ConPTY)
- Interactive line editor (`internal/repl` via `github.com/reeflective/readline`):
  - Persistent history in `os.UserConfigDir()/unishell/history` with `Ctrl-R` search and consecutive-duplicate suppression
  - Context-aware tab completion for builtins, `PATH` executables, file paths, builtin flags, and dialect-specific commands
  - Real-time ANSI syntax highlighting (valid commands, unknown commands, strings, operators, variables, comments)
  - Configurable prompt (`UNISHELL_PROMPT`) showing dialect, cwd, last exit code, and git branch read directly from `.git/HEAD`
  - Multi-line continuation for open quotes, command substitutions, trailing `\`, and trailing `|`/`&&`/`||`
  - Graceful fallback to plain line input when stdin is not a terminal
- Cross-platform GitHub Actions CI matrix (`ubuntu-latest` with `-race`, `macos-latest`, `windows-latest`)

## Planned Features

- **Week 9**: Scripting (`if`/`for`/`while`, functions, `local`, `return`, `[ ... ]`, `~/.unishrc`, script files, `$UNISHELL_OS`)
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
