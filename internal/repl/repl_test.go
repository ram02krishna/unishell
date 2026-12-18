package repl

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/executor"
)

var ansiRegexp = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func TestPersistentHistory(t *testing.T) {
	histPath := filepath.Join(t.TempDir(), "unishell", "history")
	h, err := OpenHistory(histPath)
	if err != nil {
		t.Fatalf("OpenHistory: %v", err)
	}

	// Blank and consecutive duplicates must be suppressed.
	_, _ = h.Write("   ")
	_, _ = h.Write("ls -la")
	_, _ = h.Write("ls -la")
	_, _ = h.Write("pwd")
	_, _ = h.Write("ls -la") // non-consecutive duplicate is kept
	_, _ = h.Write("echo 'line1\nline2'")

	if h.Len() != 4 {
		t.Fatalf("history Len = %d, want 4", h.Len())
	}

	// Reload from disk and verify persistence and ordering.
	reloaded, err := OpenHistory(histPath)
	if err != nil {
		t.Fatalf("reload OpenHistory: %v", err)
	}
	if reloaded.Len() != 4 {
		t.Fatalf("reloaded Len = %d, want 4", reloaded.Len())
	}
	want := []string{"ls -la", "pwd", "ls -la", "echo 'line1\nline2'"}
	for i, w := range want {
		got, gErr := reloaded.GetLine(i)
		if gErr != nil || got != w {
			t.Fatalf("GetLine(%d) = (%q, %v), want %q", i, got, gErr, w)
		}
	}
	if _, err := reloaded.GetLine(99); err == nil {
		t.Fatal("expected out-of-range error")
	}
}

func TestPromptAndGitBranch(t *testing.T) {
	repo := t.TempDir()
	sub := filepath.Join(repo, "cmd", "app")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	gitDir := filepath.Join(repo, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatalf("MkdirAll .git: %v", err)
	}

	// Normal branch ref.
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/week-08-repl\n"), 0o644); err != nil {
		t.Fatalf("WriteFile HEAD: %v", err)
	}
	if got := GitBranch(sub); got != "week-08-repl" {
		t.Fatalf("GitBranch(sub) = %q, want week-08-repl", got)
	}

	// Detached HEAD short SHA.
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("0123456789abcdef\n"), 0o644); err != nil {
		t.Fatalf("WriteFile detached HEAD: %v", err)
	}
	if got := GitBranch(sub); got != "0123456" {
		t.Fatalf("GitBranch(detached) = %q, want 0123456", got)
	}

	// Restore branch for RenderPrompt check.
	_ = os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
	cfg := PromptConfig{Format: DefaultPromptFormat, UseColor: false}
	prompt := RenderPrompt(cfg, "mac", sub, 2)
	if !strings.Contains(prompt, "[mac]") || !strings.Contains(prompt, "git:(main)") || !strings.Contains(prompt, "[2]") {
		t.Fatalf("unexpected rendered prompt: %q", prompt)
	}

	// Directory without .git returns empty branch.
	noGit := t.TempDir()
	if got := GitBranch(noGit); got != "" {
		t.Fatalf("GitBranch(noGit) = %q, want empty", got)
	}
}

func TestNeedsContinuation(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  bool
	}{
		{name: "empty", input: "", want: false},
		{name: "simple complete", input: "ls -la", want: false},
		{name: "complete pipeline", input: "ls | grep go", want: false},
		{name: "open single quote", input: "echo 'hello", want: true},
		{name: "closed single quote", input: "echo 'hello'", want: false},
		{name: "open double quote", input: `echo "hello`, want: true},
		{name: "escaped quote inside double quote", input: `echo "hi \"`, want: true},
		{name: "closed double quote", input: `echo "hi \"there\""`, want: false},
		{name: "trailing pipe", input: "ls |", want: true},
		{name: "trailing pipe with spaces", input: "ls |   ", want: true},
		{name: "trailing and-and", input: "go vet ./... &&", want: true},
		{name: "trailing or-or", input: "false ||", want: true},
		{name: "trailing backslash", input: `echo a \`, want: true},
		{name: "open command substitution", input: "echo $(pwd", want: true},
		{name: "closed command substitution", input: "echo $(pwd)", want: false},
		{name: "open if block", input: "if true; then\n  echo hi", want: true},
		{name: "closed if block", input: "if true; then\n  echo hi\nfi", want: false},
		{name: "open for loop", input: "for x in a b; do\n  echo $x", want: true},
		{name: "closed for loop", input: "for x in a b; do\n  echo $x\ndone", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := NeedsContinuation(tc.input); got != tc.want {
				t.Fatalf("NeedsContinuation(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestHighlighter(t *testing.T) {
	hl := &Highlighter{
		IsKnownCommand: func(name string) bool {
			return name == "echo" || name == "grep" || name == "ls"
		},
	}

	line := `ls -l | unknowncmd "hello $USER" 'raw' # note`
	highlighted := hl.Highlight(line)

	// Stripping ANSI codes must reproduce the exact input character-for-character.
	plain := ansiRegexp.ReplaceAllString(highlighted, "")
	if plain != line {
		t.Fatalf("stripped highlight = %q, want %q", plain, line)
	}

	if !strings.Contains(highlighted, ansiGreen+"ls"+ansiReset) {
		t.Fatalf("expected valid command green in %q", highlighted)
	}
	if !strings.Contains(highlighted, ansiCyan+"|"+ansiReset) {
		t.Fatalf("expected operator cyan in %q", highlighted)
	}
	if !strings.Contains(highlighted, ansiRed+"unknowncmd"+ansiReset) {
		t.Fatalf("expected unknown command red in %q", highlighted)
	}
	if !strings.Contains(highlighted, ansiYellow+`"hello $USER"`+ansiReset) {
		t.Fatalf("expected string yellow in %q", highlighted)
	}
	if !strings.Contains(highlighted, ansiYellow+`'raw'`+ansiReset) {
		t.Fatalf("expected single-quoted string yellow in %q", highlighted)
	}
	if !strings.Contains(highlighted, ansiGray+"# note"+ansiReset) {
		t.Fatalf("expected comment gray in %q", highlighted)
	}

	// Variable outside quotes is magenta.
	varLine := "echo $HOME ${USER} $?"
	varHL := hl.Highlight(varLine)
	if !strings.Contains(varHL, ansiMagenta+"$HOME"+ansiReset) || !strings.Contains(varHL, ansiMagenta+"$?"+ansiReset) {
		t.Fatalf("expected magenta variables in %q", varHL)
	}
}

func TestCompleter(t *testing.T) {
	workDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(workDir, "alpha.txt"), []byte("a"), 0o644)
	_ = os.MkdirAll(filepath.Join(workDir, "subdir"), 0o755)

	origWD, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	_ = os.Chdir(workDir)

	comp := &Completer{
		Builtins:        []string{"cd", "echo", "grep", "ls", "pwd", "dialect"},
		DialectCommands: []string{"dir", "Get-ChildItem", "pbcopy"},
		BuiltinFlags:    DefaultBuiltinFlags(),
		ListPathExecutables: func() []string {
			return []string{"git", "go", "lsblk"}
		},
		ListFiles: CompleteFilePaths,
	}

	t.Run("command position includes builtins, PATH executables, and dialect commands", func(t *testing.T) {
		prefix, cands := comp.Complete("g", 1)
		if prefix != "g" {
			t.Fatalf("prefix = %q, want g", prefix)
		}
		vals := candValues(cands)
		for _, want := range []string{"Get-ChildItem", "git", "go", "grep"} {
			if !contains(vals, want) {
				t.Fatalf("candidates %v missing %q", vals, want)
			}
		}
	})

	t.Run("completes after pipe in command position", func(t *testing.T) {
		_, cands := comp.Complete("ls | gr", 7)
		if !contains(candValues(cands), "grep") {
			t.Fatalf("expected grep after pipe, got %v", candValues(cands))
		}
	})

	t.Run("completes flags for builtins and dialect commands", func(t *testing.T) {
		_, lsFlags := comp.Complete("ls -", 4)
		if !contains(candValues(lsFlags), "-l") || !contains(candValues(lsFlags), "--help") {
			t.Fatalf("unexpected ls flags: %v", candValues(lsFlags))
		}

		_, dirFlags := comp.Complete("dir /", 5)
		if !contains(candValues(dirFlags), "/a") || !contains(candValues(dirFlags), "/w") {
			t.Fatalf("unexpected dir flags: %v", candValues(dirFlags))
		}

		_, psFlags := comp.Complete("Get-ChildItem -R", 16)
		if !contains(candValues(psFlags), "-Recurse") {
			t.Fatalf("unexpected Get-ChildItem flags: %v", candValues(psFlags))
		}
	})

	t.Run("completes dialect command options", func(t *testing.T) {
		_, cands := comp.Complete("dialect p", 9)
		if !contains(candValues(cands), "powershell") {
			t.Fatalf("expected powershell, got %v", candValues(cands))
		}
	})

	t.Run("completes file and directory paths", func(t *testing.T) {
		_, cands := comp.Complete("cat ", 4)
		vals := candValues(cands)
		if !contains(vals, "alpha.txt") || !contains(vals, "subdir/") {
			t.Fatalf("expected alpha.txt and subdir/, got %v", vals)
		}
	})
}

func TestRunPlainFallbackMultiline(t *testing.T) {
	var out, errBuf bytes.Buffer
	exec := executor.New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())

	input := "echo 'hello\nworld'\necho one |\nwc -l\n"
	code := Run(context.Background(), Config{
		Executor:   exec,
		In:         strings.NewReader(input),
		Out:        &out,
		Err:        &errBuf,
		ForcePlain: true,
	})
	if code != 0 || errBuf.Len() != 0 {
		t.Fatalf("Run plain failed: code=%d err=%q", code, errBuf.String())
	}
	want := "hello\nworld\n1\n"
	if out.String() != want {
		t.Fatalf("stdout = %q, want %q", out.String(), want)
	}
}

func candValues(cands []Candidate) []string {
	out := make([]string, len(cands))
	for i, c := range cands {
		out[i] = c.Value
	}
	return out
}

func contains(items []string, target string) bool {
	for _, it := range items {
		if it == target {
			return true
		}
	}
	return false
}
