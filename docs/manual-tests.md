# UniShell Manual Test Checklist (Week 7 — Job Control & PTY)

Because interactive terminal signals (`Ctrl-C`, `Ctrl-Z`), `tcsetpgrp`, and full-screen pseudo-terminal rendering (`vim`, `ssh`, `top`, `python`) require a real TTY attached to stdin/stdout, verify these scenarios manually on each target OS.

## 1. Linux & macOS (Unix Job Control + `creack/pty`)

- [ ] **Background job (`&`) and `jobs`**:
  - Run `sleep 10 &`
  - Confirm UniShell immediately prints `[1] <pid>` and returns to the prompt.
  - Run `jobs` and verify `[1] running  <pid> sleep 10` appears.
  - Wait 10 seconds, press Enter, and confirm `[1] Done     sleep 10` is reported.
- [ ] **Foregrounding (`fg`)**:
  - Run `sleep 15 &`
  - Run `fg` (or `fg %1`); confirm prompt blocks until `sleep 15` finishes.
- [ ] **Ctrl-C (`SIGINT`)**:
  - Run `sleep 30` in foreground, press `Ctrl-C`.
  - Confirm `sleep 30` terminates while UniShell stays alive and returns to the prompt.
- [ ] **Ctrl-Z (`SIGTSTP`) and `bg` / `fg`**:
  - Run `sleep 30` in foreground, press `Ctrl-Z`.
  - Confirm `[1]+ Stopped  sleep 30` prints and UniShell reclaims the prompt.
  - Run `jobs` -> shows `stopped`.
  - Run `bg %1` -> prints `[1]+ sleep 30 &` and `jobs` shows `running`.
  - Run `fg %1`, then press `Ctrl-C` to terminate it cleanly.
- [ ] **Interactive PTY (`github.com/creack/pty`)**:
  - Run `vim` (insert text, `:q!`), `top`, `python3` (REPL + `exit()`), and `ssh` (login/prompt).
  - Resize the terminal window while `vim` or `top` is open and verify the layout re-renders (`SIGWINCH` forwarding).

## 2. Windows (Job Objects + ConPTY)

- [ ] **Background job (`&`), `jobs`, and `fg`**:
  - Run `timeout /t 5 &` (or a background command), verify `[1] <pid>` prints immediately.
  - Run `jobs` -> shows `running`.
  - Run `fg %1` -> waits until completion and returns to the prompt.
- [ ] **Ctrl-C (`os.Interrupt`) and Job Object tree termination**:
  - Run a long-running foreground command that spawns child processes, press `Ctrl-C`.
  - Confirm the foreground command and its children terminate via the Windows Job Object while UniShell stays alive.
- [ ] **`bg` limitation message**:
  - Verify `bg` explains clearly that `Ctrl-Z` / `SIGTSTP` suspension is not supported on Windows.
- [ ] **Interactive ConPTY**:
  - Run `python` (interactive REPL), `ssh`, or `vim` (if installed).
  - Verify arrow keys, colors/VT sequences, and window resizing (polled `ResizePseudoConsole`) render cleanly.
