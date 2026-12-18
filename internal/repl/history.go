// Package repl implements UniShell's interactive line editor, persistent
// history, tab completion, syntax highlighting, prompt rendering, and non-TTY fallback.
package repl

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// DefaultHistoryPath returns the per-user history file path inside os.UserConfigDir().
func DefaultHistoryPath() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfgDir, "unishell", "history"), nil
}

// PersistentHistory stores shell command history in a file while suppressing
// empty lines and duplicate consecutive entries. It implements readline.History.
type PersistentHistory struct {
	mu      sync.Mutex
	path    string
	entries []string
}

// OpenHistory loads an existing history file (creating parent directories if
// needed) and returns a PersistentHistory ready for reading and appending.
func OpenHistory(path string) (*PersistentHistory, error) {
	if path == "" {
		return &PersistentHistory{}, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}

	h := &PersistentHistory{path: path}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return h, nil
		}
		return nil, err
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := unescapeHistoryLine(sc.Text())
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(h.entries) > 0 && h.entries[len(h.entries)-1] == line {
			continue
		}
		h.entries = append(h.entries, line)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return h, nil
}

// Write appends line to history unless it is blank or identical to the previous entry.
func (h *PersistentHistory) Write(line string) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return len(h.entries), nil
	}
	if len(h.entries) > 0 && h.entries[len(h.entries)-1] == line {
		return len(h.entries), nil
	}

	h.entries = append(h.entries, line)
	if h.path != "" {
		f, err := os.OpenFile(h.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return len(h.entries), err
		}
		_, writeErr := fmt.Fprintln(f, escapeHistoryLine(line))
		closeErr := f.Close()
		if writeErr != nil {
			return len(h.entries), writeErr
		}
		if closeErr != nil {
			return len(h.entries), closeErr
		}
	}
	return len(h.entries), nil
}

// GetLine returns the historic command at 0-based index pos.
func (h *PersistentHistory) GetLine(pos int) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if pos < 0 || pos >= len(h.entries) {
		return "", fmt.Errorf("history index %d out of range", pos)
	}
	return h.entries[pos], nil
}

// Len returns the number of entries stored in history.
func (h *PersistentHistory) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.entries)
}

// Dump returns a copy of all stored history entries.
func (h *PersistentHistory) Dump() interface{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	cp := make([]string, len(h.entries))
	copy(cp, h.entries)
	return cp
}

func escapeHistoryLine(s string) string {
	r := strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", "")
	return r.Replace(s)
}

func unescapeHistoryLine(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case 'n':
				b.WriteByte('\n')
				i++
				continue
			case '\\':
				b.WriteByte('\\')
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
