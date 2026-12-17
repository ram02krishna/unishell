//go:build linux || darwin

package pty

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/creack/pty"
	"golang.org/x/term"
)

// Unix PTY Notes:
//   - On Linux, reading the PTY master after the slave closes yields EIO; this
//     is treated as a normal end-of-stream rather than an error.
//   - Raw terminal mode is enabled only when os.Stdin is a real TTY so non-TTY
//     automations and tests still execute inside a PTY with default 80x24 size.

// Run executes name with args inside a Unix PTY, forwarding terminal resize
// events (SIGWINCH) and putting an interactive stdin into raw mode.
func Run(ctx context.Context, name string, args, env []string, in io.Reader, out io.Writer) (int, error) {
	if in == nil {
		in = os.Stdin
	}
	if out == nil {
		out = os.Stdout
	}

	cols, rows := currentTermSize()
	cmd := exec.CommandContext(ctx, name, args...)
	if len(env) > 0 {
		cmd.Env = env
	}

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{
		Cols: uint16(cols),
		Rows: uint16(rows),
	})
	if err != nil {
		return 1, err
	}
	defer func() { _ = ptmx.Close() }()

	if term.IsTerminal(int(os.Stdin.Fd())) {
		if oldState, rawErr := term.MakeRaw(int(os.Stdin.Fd())); rawErr == nil {
			defer func() { _ = term.Restore(int(os.Stdin.Fd()), oldState) }()
		}
	}

	winchCh := make(chan os.Signal, 1)
	signal.Notify(winchCh, syscall.SIGWINCH)
	stopResize := make(chan struct{})
	defer func() {
		signal.Stop(winchCh)
		close(stopResize)
	}()

	go func() {
		for {
			select {
			case <-stopResize:
				return
			case <-winchCh:
				if w, h := currentTermSize(); w > 0 && h > 0 {
					_ = pty.Setsize(ptmx, &pty.Winsize{Cols: uint16(w), Rows: uint16(h)})
				}
			}
		}
	}()

	// Copy stdin -> PTY master in background; do not block waiting for stdin if
	// the child exits first.
	go func() {
		_, _ = io.Copy(ptmx, in)
	}()

	outDone := make(chan struct{})
	go func() {
		defer close(outDone)
		buf := make([]byte, 4096)
		for {
			n, rErr := ptmx.Read(buf)
			if n > 0 {
				_, _ = out.Write(buf[:n])
			}
			if rErr != nil {
				// Linux PTYs return EIO when the child closes the slave end.
				if errors.Is(rErr, io.EOF) || errors.Is(rErr, syscall.EIO) {
					return
				}
				return
			}
		}
	}()

	waitErr := cmd.Wait()
	_ = ptmx.Close()
	<-outDone

	if waitErr == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	return 1, waitErr
}
