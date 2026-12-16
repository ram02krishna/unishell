// Package pty runs interactive programs inside a pseudo-terminal using
// github.com/creack/pty on Unix and Windows ConPTY on Windows.
package pty

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"
)

const (
	defaultCols = 80
	defaultRows = 24
)

var interactivePrograms = map[string]bool{
	"vim":     true,
	"nvim":    true,
	"vi":      true,
	"nano":    true,
	"emacs":   true,
	"ssh":     true,
	"top":     true,
	"htop":    true,
	"less":    true,
	"more":    true,
	"man":     true,
	"python":  true,
	"python3": true,
	"irb":     true,
	"node":    true,
	"psql":    true,
	"sqlite3": true,
}

// IsInteractiveTTY reports whether os.Stdin is attached to a terminal.
func IsInteractiveTTY() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

// ShouldUsePTY reports whether cmdName should be launched in a pseudo-terminal
// when the shell itself is running interactively on a terminal.
func ShouldUsePTY(cmdName string, stdinIsTTY bool) bool {
	if !stdinIsTTY {
		return false
	}
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(cmdName)), ".exe")
	return interactivePrograms[base]
}

func currentTermSize() (cols, rows int) {
	if term.IsTerminal(int(os.Stdout.Fd())) {
		if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 && h > 0 {
			return w, h
		}
	}
	if term.IsTerminal(int(os.Stdin.Fd())) {
		if w, h, err := term.GetSize(int(os.Stdin.Fd())); err == nil && w > 0 && h > 0 {
			return w, h
		}
	}
	return defaultCols, defaultRows
}
