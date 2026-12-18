package executor

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ram02krishna/unishell/internal/builtins"
)

func FuzzParseAndExecute(f *testing.F) {
	seeds := []string{
		"echo hello world",
		`echo "a b" | wc -w`,
		"ls -la",
		"dir /a",
		"Get-ChildItem -Force",
		"if [ 1 -eq 1 ]; then echo ok; fi",
		"for x in a b; do echo $x; done",
		"export FOO=bar && echo $FOO",
		"echo out > sample.txt && cat sample.txt",
		"pwd | cat",
		"ast 'ls | grep go'",
		"false || echo fallback",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	// Build a safe subset of non-destructive in-process builtins with empty PATH
	// so fuzzed scripts never spawn arbitrary external binaries or touch OS state.
	safeNames := []string{
		"echo", "pwd", "export", "local", "return", "alias", "unalias",
		"true", "false", "[", "test", "dialect", "safety", "ast", "clear",
		"ls", "cat", "head", "tail", "wc", "grep", "sort", "uniq", "date", "sed",
	}
	fullReg := builtins.NewDefaultRegistry()
	safeReg := builtins.NewRegistry()
	for _, name := range safeNames {
		if cmd, ok := fullReg.Lookup(name); ok {
			safeReg.Register(cmd)
		}
	}

	f.Fuzz(func(t *testing.T, script string) {
		if len(script) > 1024 {
			return
		}
		// Avoid creating arbitrarily huge outputs via recursive aliases/loops/redirs on parent dirs.
		if strings.Contains(script, "..") || strings.Contains(script, "while") {
			return
		}

		origWD, err := os.Getwd()
		if err != nil {
			t.Fatalf("Getwd: %v", err)
		}
		sandbox := t.TempDir()
		if err := os.WriteFile(filepath.Join(sandbox, "sample.txt"), []byte("alpha\nbeta\n"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if err := os.Chdir(sandbox); err != nil {
			t.Fatalf("Chdir: %v", err)
		}
		defer func() { _ = os.Chdir(origWD) }()

		env := builtins.NewEnv(map[string]string{
			"HOME":               sandbox,
			"USERPROFILE":        sandbox,
			"PATH":               "",
			"UNISHELL_SAFE_MODE": "1",
		})
		ex := New(safeReg, env)
		ex.InteractiveTTY = false

		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()

		var out, errBuf bytes.Buffer
		_, _ = ex.Eval(ctx, script, builtins.IO{
			In:  strings.NewReader(""),
			Out: &out,
			Err: &errBuf,
		})
	})
}
