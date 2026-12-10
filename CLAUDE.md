# UniShell
A cross-platform shell written in Go. Users can type Linux (GNU bash), macOS
(BSD userland, zsh-style), Windows cmd, or PowerShell commands on any OS.
Four dialect front-ends translate input into a canonical Invocation; builtins
are implemented natively in Go so behavior is identical on Linux, macOS and
Windows. macOS-only commands (open, pbcopy, pbpaste, defaults, diskutil,
launchctl, sw_vers, caffeinate and similar) are supported through the macOS
dialect: they run natively on macOS, map to the closest equivalent on Linux
and Windows, or fail with a clear explanation when no equivalent exists.

## Architecture
cmd/unishell (entrypoint);
internal/{lexer,parser,dialect,translate,executor,builtins,proc,pty,jobs,repl,plugin}
- The parser produces an AST (Simple, Pipeline, AndOr, List, Redir)
- Dialect front-ends convert commands into Invocation{Cmd, Args, Flags}
- Four dialects: Bash (Linux, GNU userland), Mac (macOS, BSD userland), Cmd, PowerShell. The macOS-only command mapping lives in docs/macos-commands.md
- Builtins implement Command.Run(ctx, env, inv, io) int and write to the IO struct, never to os.Stdout directly
- OS-specific code lives in *_linux.go, *_darwin.go, *_unix.go and *_windows.go files with build tags

## Rules
- Latest stable Go; standard library first. Add a dependency only when justified, and say why in the PR description
- Table-driven tests; every package has tests; run go vet and go test ./... before finishing
- Must build and pass tests on linux, macOS and Windows (CI matrix)
- Treat GNU (Linux) and BSD (macOS) userland as different dialects: never assume GNU flags, and handle BSD differences explicitly
- Small functions, clear names, doc comments on exported identifiers
- Never write code outside the scope of the current week's task
