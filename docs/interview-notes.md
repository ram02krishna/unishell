# UniShell — Interview Notes

## Week 1 — Foundation and REPL

### Design & Trade-offs
UniShell starts with a minimal package skeleton matching the full 12-week architecture (`cmd/unishell` and `internal/*`) while keeping the Week 1 execution path intentionally simple: whitespace splitting (`strings.Fields`), four state-mutating or core builtins (`cd`, `pwd`, `exit`, `export`), and direct `os/exec` dispatch for external binaries. Builtins accept explicit `io.Reader`/`io.Writer` streams instead of writing directly to `os.Stdout` or `os.Stderr`, trading a tiny bit of wiring now so Week 3 pipelines and unit tests work with in-memory buffers without refactoring.

### Interview Questions & Answers

1. **Why must `cd` be implemented as a shell builtin rather than an external child process?**
   Each process has its own process-local current working directory (CWD) maintained by the OS kernel. If `cd` ran as an external child process, `chdir` would only change the child's CWD, which disappears as soon as the child exits, leaving the parent shell in the original directory. The same applies to `export` (modifying environment variables) and `exit` (terminating the shell loop).

2. **Why pass explicit `io.Writer` streams (`Out`, `Err`) into builtins instead of calling `fmt.Println` / `os.Stdout`?**
   Hardcoding `os.Stdout` makes builtins impossible to compose cleanly in in-process pipelines (where stage 1's stdout must write into stage 2's `os.Pipe` writer) and forces brittle global stdout swapping in tests. Passing `Out` and `Err` writers makes builtins testable with `bytes.Buffer` and ready for Week 3's pipe executor.

3. **How does `os/exec` report non-zero exit codes from child processes, and why is distinguishing `*exec.ExitError` important?**
   When an external command runs and exits with a non-zero status (e.g., `git status` outside a repo), `cmd.Run()` returns an `*exec.ExitError` whose `ExitCode()` gives the exact child exit status to store in `$?`. Other errors—such as `exec.ErrNotFound` when a binary does not exist—mean the process never started, so the shell prints an error message and sets a non-zero status (e.g., `127`) instead of crashing.

---

## Week 2 — Lexer and Parser

### Design & Trade-offs
`internal/lexer` represents each `TokenWord` as a slice of typed `WordPart` segments (`PartLiteral`, `PartSingleQuoted`, `PartDoubleQuoted`, `PartEscaped`, `PartVar`) instead of flattening tokens into plain strings. Flattening early would destroy the distinction between `echo '*.go'`, `echo "*.go"`, `echo \*`, and `echo *.go`, making Week 3's executor unable to suppress variable expansion inside single quotes or glob expansion inside double quotes and escapes. `internal/parser` uses a hand-written recursive-descent parser matching POSIX precedence (`List` -> `AndOr` -> `Pipeline` -> `Simple`), which keeps syntax error reporting with exact line/column coordinates simple and avoids code-generation dependencies.

### Interview Questions & Answers

1. **Why does `TokenWord` store structured `WordPart` segments instead of a single `string`?**
   A single shell argument can mix quoting modes, such as `pre"mid $VAR"'$NO'*.go`. Storing typed `WordPart` segments lets the parser keep globs unexpanded and lets the executor apply POSIX rules accurately per segment: no expansion in single quotes, variable expansion without globbing in double quotes, and glob expansion only on unquoted, unescaped literals.

2. **How are operator tokens like `2>` or `#` comments disambiguated from ordinary words?**
   `2>` is recognized as `TokenRedirErr` only when `2>` starts at a token boundary (e.g., `cmd 2>err.log`), whereas `echo2>out.log` lexes `echo2` as a `TokenWord` followed by `TokenRedirOut` (`>`), and `cmd 2 > out` lexes `2` as an argument. Similarly, `#` starts a comment only at the start of a token, so `foo#bar` and `"#tag"` remain literal text.

3. **Why choose a hand-written recursive-descent parser over a parser generator (like goyacc)?**
   Shell command grammar has small, fixed precedence levels (`;`/`&`/newline, `&&`/`||`, `|`, simple commands with prefix/suffix redirections) and context-sensitive lexical rules (quoting, comments, fd redirections). A recursive-descent parser gives full control over error messages with line/column numbers, zero build-time codegen, and clean fuzzing via `testing.F`.

---

## Week 3 — AST Executor, Pipelines, and Builtin IO

### Design & Trade-offs
`internal/executor` executes `Simple` single-stage commands in the caller goroutine so state-mutating builtins (`cd`, `export`, `exit`) update the active session directly, while multi-stage `Pipeline` nodes allocate `os.Pipe()` pairs and launch one goroutine per stage, returning the last stage's exit code. Each stage owns its incoming read end and outgoing write end: external commands close parent copies immediately after `cmd.Start()` (once the child process inherits them), and builtins close them in `defer` as soon as `Command.Run` returns—preventing hung readers and leaked file descriptors. `builtins.Env` stores session variables behind a `sync.RWMutex` instead of mutating process-global `os.Setenv` during command execution, trading direct global env mutation for zero data races under `go test -race` and isolated `Clone()` environments for `$(...)` command substitutions.

### Interview Questions & Answers

1. **Why must parent/goroutine pipe descriptors be closed immediately after `cmd.Start()` rather than waiting until `cmd.Wait()`?**
   A pipe reader only receives `EOF` when **all** file descriptors referencing the write end are closed. If the parent goroutine kept the write end open until `cmd.Wait()` on stage 1, stage 2 could never see `EOF` if stage 1 waited on something downstream or if stage 2 finished early and closed its read end—leading to deadlocks or broken-pipe hangs.

2. **Why does `cd` still execute in the shell process while `export` uses `builtins.Env`?**
   `os/exec.Cmd` accepts an explicit `cmd.Env` slice per child process, so `Env` can stay completely in-memory, mutex-protected, and isolated per command substitution (`Env.Clone()`). In contrast, the OS working directory is per-process, so `cd` must call `os.Chdir` in-process (and external commands inherit the process CWD unless `cmd.Dir` is overridden).

3. **How are `> out.txt 2>&1` and `2>&1 > out.txt` handled differently?**
   Redirections are applied strictly left-to-right on a stage's `builtins.IO` copy: `> out.txt 2>&1` first redirects `Out` to `out.txt` and then aliases `Err = Out`, sending both streams to the file; `2>&1 > out.txt` first aliases `Err` to the original `Out` (e.g., terminal or pipe) and then redirects `Out` to `out.txt`.

---

## Week 4 — Native Cross-Platform Builtins

### Design & Trade-offs
All filesystem and text builtins live in `internal/builtins` behind the `Command` interface, reading exclusively from `IO.In` and writing to `IO.Out` / `IO.Err`. Paths are normalized with `filepath.ToSlash`, line endings are normalized from `\r\n` to `\n`, and `Env.Dialect()` explicitly switches flag parsing between GNU (`bash`/Linux) and BSD (`mac`/macOS) for divergent flags (`ls -G` vs `--color`, `sed -i` suffix requirements, `stat -f` vs `-c`, `date -v` vs `-d`, `find` path requirements, negative `head -n -K`, and `xargs -r`). Implementing these in pure Go rather than shelling out to host binaries adds upfront code, but guarantees identical exit codes, regex syntax (`regexp`), and pipeline behavior across Linux, macOS, and Windows.

### Interview Questions & Answers

1. **Why handle GNU vs BSD flag differences inside `internal/builtins` rather than silently accepting every flag everywhere?**
   Real GNU and BSD userlands disagree on key flags (`sed -i 's/a/b/'` vs `sed -i '' 's/a/b/'`, `stat -c` vs `stat -f`, `date -d` vs `date -v`, `head -n -1`, `find -name` without a path, `xargs -r`). Switching behavior explicitly via `Env.Dialect()` surfaces realistic portability bugs early and prepares the commands for Week 5's dialect layer.

2. **How does `tail -f` avoid leaking goroutines or hanging tests?**
   `tail -f` polls file size growth on a short ticker inside a `select` loop listening on `ctx.Done()`. When the caller cancels the `context.Context` (e.g., Ctrl-C or test timeout), `followTail` stops its ticker, closes any open handle, and returns `0` cleanly.

3. **How does `xargs` invoke builtins in-process without creating a circular dependency with `internal/executor`?**
   `internal/executor` already imports `internal/builtins`, so `internal/builtins` cannot import `internal/executor`. Instead, `xargsCommand` holds a pointer to `*Registry`: it resolves builtins directly via `reg.Lookup` (running them with `IO.Out`/`IO.Err`) and falls back to `exec.CommandContext` with `env.Environ()` for external binaries.

---

## Week 5 — Dialect Layer and `--explain`

### Design & Trade-offs
`internal/dialect` separates dialect detection (`Detect`) from command/flag translation (`internal/translate`) and macOS-only fallback resolution (`internal/dialect/mac`). Every dialect front-end compiles down to a single canonical `builtins.Invocation{Cmd, Args, Flags}`, so `ls -a`, `dir /w /a`, and `Get-ChildItem -Force` execute through the exact same native Go `ls` builtin and produce identical output on Linux, macOS, and Windows. Rather than silently ignoring unknown flags in `cmd` or `powershell` commands, `translate` validates dialect flags explicitly and returns a descriptive error—trading strictness for predictable cross-platform behavior and honest `explain` output.

### Interview Questions & Answers

1. **Why translate all four dialects into a canonical `Invocation` instead of implementing separate execution engines per dialect?**
   A single canonical `Invocation` keeps `executor` and `builtins` dialect-agnostic: pipelines, redirections, and native builtins only have to be implemented and tested once, while each dialect front-end is a pure, easily unit-tested mapping function.

2. **How does `auto` mode resolve ambiguous commands like `ls` or `cat` without breaking scripts?**
   Unambiguous words (`dir`, `findstr`, `Get-ChildItem`, `pbcopy`, `sw_vers`) route directly to `cmd`, `powershell`, or `mac`. Ambiguous Unix commands (`ls`, `cat`, `sed`, `stat`, `date`, `find`, `head`, `xargs`) fall back to `NativeForOS(runtime.GOOS)` (`mac` on Darwin, `bash` on Linux/Windows), and users can override anytime with `dialect <mode>`.

3. **How are macOS-only commands tested on Linux and Windows without running macOS binaries?**
   `internal/dialect/mac.Resolve(hostOS, args, lookPath)` is a pure function parameterized by `hostOS` and a binary lookup callback. Unit tests verify native Darwin plans, Linux/Windows equivalent mappings (`pbcopy -> clip`, `sw_vers -> ver`), and `"macOS only"` errors (`osascript`, `hdiutil`, `codesign`) on every OS, while CI runs end-to-end execution across all three OS runners.

---

## Week 6 — Process and Network Commands

### Design & Trade-offs
`internal/proc` isolates OS-specific process inspection and termination (`proc_linux.go`, `proc_darwin.go`, `proc_windows.go`) while delegating cross-platform process, disk, host, load, and network collection to `github.com/shirou/gopsutil/v4`. Because macOS has no `/proc` and restricted system PIDs can return permission errors for individual attributes via `sysctl`/`libproc`, `enrichProcess` handles per-field errors gracefully (with `Exe()` fallback for process names on Darwin) rather than failing the whole `ps` listing. For `kill`, PID arguments signal/terminate directly while name-based kills prompt for confirmation on `IO.In` so typos cannot silently kill multiple matching processes.

### Interview Questions & Answers

1. **Why add `github.com/shirou/gopsutil/v4` instead of parsing `/proc` directly in pure Go stdlib?**
   Only Linux exposes `/proc`; macOS relies on `sysctl`/`libproc` Mach APIs and Windows uses Win32/PDH/WMI APIs. `gopsutil/v4` gives a single battle-tested Go abstraction for processes, disks, uptime, and network interfaces across all three OSes without maintaining hundreds of lines of `cgo` or raw `syscall` bindings.

2. **How does `kill` behave differently on Linux/macOS vs Windows?**
   On Linux and macOS (`proc_linux.go`, `proc_darwin.go`), `KillPID` sends POSIX signals (`SIGTERM`, `SIGKILL`, `SIGINT`, `SIGHUP`, `SIGSTOP`, `SIGCONT`) via `syscall.Kill`. Windows has no POSIX signal delivery, so `proc_windows.go` uses `os.FindProcess` + `Kill()` (`TerminateProcess`) and returns a clear error for Unix-only job signals (`SIGSTOP`/`SIGCONT`).

3. **Why do `ps` and `kill` tests spawn a temporary helper binary instead of inspecting or killing real OS processes?**
   System processes vary across CI images and killing arbitrary processes is destructive and flaky. Spawning a dedicated `prochelper`/`sleeper` child process gives deterministic PID, name, CPU%, and memory verification and safe termination testing on every OS.

---

## Week 7 — Job Control and PTY

### Design & Trade-offs
`internal/jobs` tracks job IDs and states (`running`, `stopped`, `done`) behind a mutex-protected `Table`, isolating Unix process groups/`tcsetpgrp`/`Wait4(WUNTRACED)` (`jobs_unix.go`) from Windows Job Objects (`jobs_windows.go`). On Unix interactive TTYs, waiting via `Wait4` with `WUNTRACED` is essential because Go's standard `cmd.Wait()` blocks on `SIGTSTP`-stopped children instead of returning control to the shell. `internal/pty` uses `github.com/creack/pty` on Unix (`SIGWINCH` forwarding) and Windows ConPTY (`CreatePseudoConsole` + `ResizePseudoConsole` via `golang.org/x/sys/windows`), trading a small dimension-polling loop on Windows for zero CGo dependencies.

### Interview Questions & Answers

1. **Why can't `cmd.Wait()` be used when supporting `Ctrl-Z` (`SIGTSTP`) job control on Unix?**
   `os/exec.Cmd.Wait()` waits for process termination without `WUNTRACED`. When the user presses `Ctrl-Z`, the foreground process group stops rather than exiting, so `cmd.Wait()` would hang until `SIGCONT` arrives—preventing the shell from reclaiming the terminal via `tcsetpgrp` and printing the prompt.

2. **Why does UniShell use Windows Job Objects (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) for jobs on Windows?**
   Windows does not have Unix process groups (`kill(-pgid, sig)`). Assigning a spawned process to a Job Object configured with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` ensures that terminating or closing the job kills both the direct child and any grandchildren it spawned.

3. **Why is a pseudo-terminal (PTY / ConPTY) required for `vim`, `ssh`, or `top` instead of standard `os.Pipe` stdio?**
   Interactive programs call `isatty()` / `tcgetattr()` / console mode APIs to enable raw keystroke input, cursor positioning, and terminal dimensions. Standard pipes are not TTYs, causing programs like `vim` or `top` to fall back to degraded output or refuse to run; a PTY master/slave pair (or Windows ConPTY) emulates a real terminal and forwards resize events (`SIGWINCH` / `ResizePseudoConsole`).

---

## Week 8 — Interactive Line Editor

### Design & Trade-offs
We evaluated `github.com/reeflective/readline` vs `github.com/chzyer/readline` and chose `github.com/reeflective/readline` (`v1.3.0`) because it provides first-class hooks for live `SyntaxHighlighter`, categorized `Completer` menus, `AcceptMultiline` continuation, custom `History` sources, and `Ctrl-R` search with active maintenance and cross-platform Windows/Unix support—whereas `chzyer/readline` lacks live syntax highlighting and categorized completions. All completion (`Completer.Complete`), highlighting (`Highlighter.Highlight`), history deduplication (`PersistentHistory`), multi-line detection (`NeedsContinuation`), and `.git/HEAD` prompt rendering (`RenderPrompt`) are implemented as pure, UI-independent components tested independently of the terminal UI, with plain `bufio.Reader` fallback when stdin is not a TTY.

### Interview Questions & Answers

1. **Why read `.git/HEAD` directly in Go instead of shelling out to `git rev-parse --abbrev-ref HEAD` on every prompt?**
   Prompt rendering runs on every single Enter keystroke. Spawning a `git` subprocess takes tens of milliseconds (especially on Windows) and adds process creation overhead even in non-git directories, whereas walking up parent directories to read `.git/HEAD` takes microseconds and handles both normal branches (`ref: refs/heads/...`), detached HEADs, and `.git` worktree pointer files (`gitdir: ...`).

2. **Why must `SyntaxHighlighter` preserve exact non-ANSI characters and whitespace offsets?**
   Terminal line editors track cursor position against the underlying `[]rune` buffer; inserting ANSI SGR escape sequences (`\x1b[...m`) is safe only when the visible characters and spacing match the input buffer 1:1. Stripping ANSI sequences from `Highlight(line)` must equal `line` identically.

3. **Why decouple completion and highlighting from the terminal UI?**
   Testing raw TTY escape sequences and keystrokes requires fragile PTY harnesses, whereas decoupling `Completer.Complete` and `Highlighter.Highlight` into pure functions enables fast, deterministic unit tests across Linux, macOS, and Windows CI runners.


## Week 9 — Scripting, Control Flow, Functions & Startup Config

### Design & Trade-offs (6 lines)
Control-flow constructs (`if/elif/else/fi`, `for`, `while`, functions, and `{ ... }`) attach to `Simple.Compound` rather than replacing `Pipeline.Commands`, preserving existing AST consumers while automatically inheriting redirection and pipeline support. Keyword recognition checks unquoted `PartLiteral` tokens only in command position, so `"fi"` or `echo done` remain literal arguments as in POSIX shells. Function scopes use a save-and-restore frame stack (`PushScope`/`PopScope`) and positional parameter stack on `Env`, keeping reads O(1) while restoring shadowed outer variables on normal exit or `return`. Integer `$((...))` and native `[` / `test` builtins ensure scripts behave identically without spawning `/bin/test` or `expr` across Linux, macOS, and Windows.

### Interview Questions & Answers
1. **Why restrict control-flow keywords (`if`, `fi`, `for`, `done`) to unquoted command positions?**
   In POSIX shell grammar, words like `done` or `if` are ordinary string arguments in `echo done` and only act as structural delimiters when unquoted at statement boundaries. Checking `PartLiteral` at `parseCommand` / block-stop boundaries preserves exact shell quoting semantics.

2. **How do `local` variables avoid mutating caller state across nested or early `return` paths?**
   Each function entry pushes a frame storing the prior value (or unset marker) for every variable declared via `local`. `defer env.PopScope()` restores all saved bindings on unwind regardless of whether the function finished normally or exited early via `return`.

3. **Why re-use `#` comment lexing for script shebangs (`#!/usr/bin/env unishell`) instead of stripping line 1?**
   Treating line 1's `#!` as a regular comment keeps 1-based line coordinates exact in syntax error messages (`line N, column M`) without needing line-offset adjustments.


## Week 10 — Out-of-Process Plugins, SSH Remote Mode & Safety Guardrails

### Design & Trade-offs (6 lines)
UniShell uses out-of-process `unishell-<name>` executables communicating via JSON-RPC 2.0 over stdin/stdout instead of Go's `plugin` package, which fails on Windows and breaks on minor Go version/build-flag mismatches. Before passing `Env` to plugins, secret-like environment keys (`TOKEN`, `SECRET`, `PASSWORD`, `KEY`, `AUTH`) are stripped so credentials are never leaked over IPC. Remote mode (`internal/remote`) pairs `golang.org/x/crypto/ssh` with mandatory `knownhosts.New` verification (refusing unknown or mismatched host keys with no insecure fallback) and translates commands across dialects for the probed remote OS. Finally, the safety layer inspects both raw dialect syntax (catching `del /s /q`, `Remove-Item -Recurse -Force`, `diskutil eraseDisk`, `tmutil delete`, and `sudo rm -rf`) and canonical `Invocation` arguments so translated commands cannot bypass root/home protection.

### Interview Questions & Answers
1. **Why avoid Go's stdlib `plugin` package in favor of out-of-process JSON-RPC binaries?**
   Go's `plugin` package does not support Windows at all and requires plugins to be compiled with the exact same Go version and dependency graph as the host. Spawning `unishell-<name>` executables with a newline-delimited JSON-RPC 2.0 protocol works identically on Linux, macOS, and Windows and supports plugins written in any language.

2. **How does `remote user@host` prevent MITM attacks and keep credentials out of the repository?**
   `internal/remote` enforces `ssh/knownhosts` validation on every connection—failing loudly if `known_hosts` is missing, the host is absent, or its key changed—and never invokes `ssh.InsecureIgnoreHostKey()`. Tests generate ephemeral Ed25519 keys inside `t.TempDir()`, and `.gitignore` blocks key/secret files from ever being committed.

3. **Why run the destructive-command detector both before and after dialect translation?**
   MacOS-specific commands (`diskutil eraseDisk`, `tmutil delete`) and `sudo rm -rf` are caught on raw input before platform resolution, while Windows `del /s /q` and PowerShell `Remove-Item -Recurse -Force` are caught both in raw dialect flags and as canonical `rm -r -f` invocations on protected roots or home paths.


## Week 11 — Benchmarks, Profiling & Hardening

### Design & Trade-offs (6 lines)
`pprof` allocation profiling revealed that `cat`, `wc`, and `grep` allocated 2x file size per call via `os.ReadFile` + `strings.ReplaceAll` and allocated per-word/per-line slices (`strings.Fields`, `splitLines`). Switching `cat`, `wc`, and `grep` to `sync.Pool`-backed 64 KB streaming readers (`streamNormalized`, `countStreamWC`, `matchReader`) kept cross-chunk CRLF and UTF-8 handling exact while cutting benchmark allocations from 16.1 GB to 170 MB over 2 seconds and speeding up multi-stage pipelines 4.6x. Fuzzing was extended to `FuzzTranslateAndExplain` and sandboxed `FuzzParseAndExecute` (with a stripped builtin registry, `PATH=""`, and `t.TempDir()` isolation) so random inputs cannot touch host files. For linting, `.golangci.yml` excludes terminal writer `fmt.Fprint*` errors while enforcing `errcheck`, `staticcheck`, and `unused` across Linux, macOS, and Windows.

### Interview Questions & Answers
1. **Why did `wc` stay CPU-bound after streaming before we replaced `consumeByte` closures with a byte lookup table?**
   Even after eliminating the `strings.Fields` slice allocation, calling closures per byte forced indirect state updates and extra checks on every byte. Moving the ASCII fast-path into a register-local loop with a `[256]bool` lookup table nearly doubled `wc` throughput (`307 -> 594 MB/s`) with `< 1 KB` per file.

2. **How do you make an end-to-end `FuzzParseAndExecute` target safe against destructive inputs?**
   Each fuzz iteration changes into an ephemeral `t.TempDir()`, clears `PATH`, enables `UNISHELL_SAFE_MODE=1`, caps execution with a 100 ms `context.WithTimeout`, and restricts commands to a read/text subset registry so neither external OS tools nor destructive filesystem mutations can run.

3. **How do you enforce cross-chunk `\r\n -> \n` normalization when streaming files in fixed buffers?**
   Track a `prevCR` boolean when a chunk ends with `\r`. On the next chunk's first byte, if `\n` follows, drop the carried `\r`; otherwise emit the literal `\r` first (and flush any final trailing `\r` at `io.EOF`).
