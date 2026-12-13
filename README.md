# UniShell

**UniShell** is a cross-platform shell written in Go. Users can type Linux (GNU bash), macOS (BSD userland, zsh-style), Windows `cmd`, or PowerShell commands on any operating system. Four dialect front-ends translate input into a canonical `Invocation`, while builtins are implemented natively in Go so behavior is identical across Linux, macOS, and Windows.

## Vision

Switching between Linux, macOS, and Windows shouldn't mean memorizing four sets of flags and file commands. UniShell provides:
- One consistent shell engine written in standard-library-first Go
- Four command dialects (`bash`, `mac`, `cmd`, `powershell`) plus `explain` mode to learn cross-platform equivalents
- Native Go builtins (`ls`, `cat`, `cp`, `mv`, `rm`, `grep`, `find`, `ps`, `kill`, and more) with deterministic output on every OS
- Explicit handling of macOS BSD userland differences and macOS-only commands (see [docs/macos-commands.md](docs/macos-commands.md))

## Current Status (Week 4 — Native Cross-Platform Builtins)

Implemented:
- Project layout (`cmd/unishell` and `internal/{lexer,parser,dialect,translate,executor,builtins,proc,pty,jobs,repl,plugin}`)
- Bash-style lexer (`internal/lexer`) for words, operators (`|`, `||`, `&`, `&&`, `;`, `>`, `>>`, `<`, `2>`, `2>&1`), quotes, escapes, comments, variables (`$VAR`, `${VAR}`, `$?`), and `$(...)`
- Recursive-descent parser (`internal/parser`) producing `List`, `AndOr`, `Pipeline`, `Simple`, and `Redir` AST nodes with `FuzzParse`
- AST executor (`internal/executor`) running concurrent `os.Pipe` pipelines, redirections, and expansions (`$VAR`, `~`, `filepath.Glob`, `$(...)`)
- Native Go builtins (`internal/builtins`) with `--help`, normalized forward-slash output, line-ending normalization, GNU vs BSD dialect flag switching, and golden tests:
  - Session/debug: `cd`, `pwd`, `exit`, `export`, `ast`, `echo` (`-n`)
  - Filesystem: `ls` (`-laRh`, `-G`/`--color`), `cat`, `cp` (`-r`), `mv`, `rm` (`-rf`), `mkdir` (`-p`), `touch`, `stat` (`-c`/`-f`)
  - Text/utilities: `head` (`-n`), `tail` (`-n`, `-f`), `wc` (`-lwc`), `grep` (`-invr`), `find` (`-name`, `-type`), `sort` (`-rnuf`), `uniq` (`-cdui`), `date` (`-d`/`-v`, `+FORMAT`), `sed` (`s///`, `-i`), `xargs` (`-r`, `-n`)
- Cross-platform GitHub Actions CI matrix (`ubuntu-latest` with `-race`, `macos-latest`, `windows-latest`)

## Planned Features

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
