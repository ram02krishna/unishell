# UniShell

**UniShell** is a cross-platform shell written in Go. Users can type Linux (GNU bash), macOS (BSD userland, zsh-style), Windows `cmd`, or PowerShell commands on any operating system. Four dialect front-ends translate input into a canonical `Invocation`, while builtins are implemented natively in Go so behavior is identical across Linux, macOS, and Windows.

## Vision

Switching between Linux, macOS, and Windows shouldn't mean memorizing four sets of flags and file commands. UniShell provides:
- One consistent shell engine written in standard-library-first Go
- Four command dialects (`bash`, `mac`, `cmd`, `powershell`) plus `explain` mode to learn cross-platform equivalents
- Native Go builtins (`ls`, `cat`, `cp`, `mv`, `rm`, `grep`, `find`, `ps`, `kill`, and more) with deterministic output on every OS
- Explicit handling of macOS BSD userland differences and macOS-only commands (see [docs/macos-commands.md](docs/macos-commands.md))

## Current Status (Week 5 — Four-Dialect Layer & `explain` MVP)

Implemented:
- Project layout (`cmd/unishell` and `internal/{lexer,parser,dialect,translate,executor,builtins,proc,pty,jobs,repl,plugin}`)
- Bash-style lexer (`internal/lexer`) and recursive-descent parser (`internal/parser`) with `FuzzParse`
- AST executor (`internal/executor`) running concurrent `os.Pipe` pipelines, redirections (`>`, `>>`, `<`, `2>`, `2>&1`), and expansions (`$VAR`, `~`, `filepath.Glob`, `$(...)`)
- Native Go builtins (`internal/builtins`) with `--help`, normalized forward-slash output, line-ending normalization, and GNU vs BSD dialect flag switching
- Four-dialect detection & translation (`internal/dialect`, `internal/translate`):
  - `bash` (Linux/GNU), `mac` (macOS/BSD), `cmd` (`dir`, `type`, `copy`, `move`, `del`, `md`, `findstr`, `cd` no-arg, `echo`, `cls`), and `powershell` (`Get-ChildItem`, `Get-Content`, `Copy-Item`, `Move-Item`, `Remove-Item`, `New-Item -ItemType Directory`, `Select-String`, `Get-Location`, `Write-Output`, `Clear-Host`)
  - Override via `dialect bash|mac|cmd|powershell|auto`
  - `explain <command>` builtin and `unishell --explain <command>` CLI flag showing canonical invocation and all four dialects
  - macOS-only command layer (`internal/dialect/mac`) running natively on macOS, mapping to Linux/Windows equivalents with a one-line note, or failing with `"macOS only"` when no equivalent exists
- Cross-platform GitHub Actions CI matrix (`ubuntu-latest` with `-race`, `macos-latest`, `windows-latest`)

## Planned Features

- **Week 6**: Process & network builtins (`ps`, `kill`, `df`, `du`, `uptime`, `whoami`, `hostname`, `env`, `netinfo`) and `internal/proc` (`gopsutil`)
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
