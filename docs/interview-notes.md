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
