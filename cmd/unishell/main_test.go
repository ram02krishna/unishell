package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/executor"
	"github.com/ram02krishna/unishell/internal/repl"
)

func TestRunREPL(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}

	tmpDir := t.TempDir()
	resolvedTmp, err := filepath.EvalSymlinks(tmpDir)
	if err != nil {
		resolvedTmp = tmpDir
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	tests := []struct {
		name         string
		input        string
		wantExitCode int
		wantOutSub   string
		wantErrSub   string
	}{
		{
			name:         "runs external command go version",
			input:        "go version\n",
			wantExitCode: 0,
			wantOutSub:   "go version",
		},
		{
			name:         "ignores empty lines and exits on EOF",
			input:        "\n   \t  \npwd\n",
			wantExitCode: 0,
			wantOutSub:   filepath.ToSlash(origWD),
		},
		{
			name:         "cd and pwd builtin in session",
			input:        "cd '" + resolvedTmp + "'\npwd\n",
			wantExitCode: 0,
			wantOutSub:   filepath.ToSlash(resolvedTmp),
		},
		{
			name:         "tracks last exit code across failed and empty lines",
			input:        "unishell-definitely-missing-cmd-xyz\n\nexit $?\n",
			wantExitCode: 127,
			wantErrSub:   "unishell:",
		},
		{
			name:         "explicit exit code",
			input:        "exit 5\npwd\n",
			wantExitCode: 5,
		},
		{
			name:         "export persists across commands",
			input:        "export UNISHELL_REPL_TEST=ok\nexport\n",
			wantExitCode: 0,
			wantOutSub:   "UNISHELL_REPL_TEST=ok",
		},
		{
			name:         "echo and and-or chain",
			input:        "echo first && echo second\n",
			wantExitCode: 0,
			wantOutSub:   "first\nsecond",
		},
		{
			name:         "ast debug builtin preserves quoted pipeline",
			input:        "ast 'echo \"hello $USER\" | grep \"*.go\" > out.txt'\n",
			wantExitCode: 0,
			wantOutSub:   "Pipeline (2 stage(s))",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(func() { _ = os.Chdir(origWD) })

			var out, errBuf bytes.Buffer
			exec := executor.New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())
			code := repl.Run(context.Background(), repl.Config{
				Executor:   exec,
				In:         strings.NewReader(tc.input),
				Out:        &out,
				Err:        &errBuf,
				ForcePlain: true,
			})

			if code != tc.wantExitCode {
				t.Fatalf("exit code = %d, want %d (out=%q, err=%q)", code, tc.wantExitCode, out.String(), errBuf.String())
			}
			gotOut := strings.ReplaceAll(out.String(), "\r\n", "\n")
			if tc.wantOutSub != "" && !strings.Contains(gotOut, tc.wantOutSub) {
				t.Fatalf("stdout = %q, want substring %q", gotOut, tc.wantOutSub)
			}
			if tc.wantErrSub != "" && !strings.Contains(errBuf.String(), tc.wantErrSub) {
				t.Fatalf("stderr = %q, want substring %q", errBuf.String(), tc.wantErrSub)
			}
		})
	}
}

func TestCLIModesAndErrors(t *testing.T) {
	t.Run("--explain mode succeeds and fails cleanly", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := runCLI(context.Background(), []string{"--explain", "dir", "/a"}, "", "", strings.NewReader(""), &out, &errBuf, true)
		if code != 0 || errBuf.Len() != 0 {
			t.Fatalf("--explain code=%d stderr=%q", code, errBuf.String())
		}
		if !strings.Contains(out.String(), "ls -a") {
			t.Fatalf("--explain output = %q, want 'ls -a'", out.String())
		}

		out.Reset()
		errBuf.Reset()
		code = runCLI(context.Background(), []string{"--explain"}, "", "", strings.NewReader(""), &out, &errBuf, true)
		if code != 2 || errBuf.Len() == 0 {
			t.Fatalf("--explain with no args code=%d stderr=%q", code, errBuf.String())
		}
	})

	t.Run("missing script and broken script report clean exit codes", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := runCLI(context.Background(), []string{filepath.Join(t.TempDir(), "missing.ush")}, "", "", strings.NewReader(""), &out, &errBuf, true)
		if code != 127 || !strings.Contains(errBuf.String(), "unishell:") {
			t.Fatalf("missing script code=%d stderr=%q", code, errBuf.String())
		}

		badScript := filepath.Join(t.TempDir(), "bad.ush")
		if err := os.WriteFile(badScript, []byte("if true; then\n  echo oops\n"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		out.Reset()
		errBuf.Reset()
		code = runCLI(context.Background(), []string{badScript}, "", "", strings.NewReader(""), &out, &errBuf, true)
		if code != 2 || !strings.Contains(errBuf.String(), "expected 'fi'") {
			t.Fatalf("bad script code=%d stderr=%q", code, errBuf.String())
		}
	})

	t.Run("broken .unishrc prints rc error without aborting REPL", func(t *testing.T) {
		homeDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(homeDir, ".unishrc"), []byte("if true; then\n"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		var out, errBuf bytes.Buffer
		code := runCLI(context.Background(), nil, homeDir, "", strings.NewReader("echo alive\n"), &out, &errBuf, true)
		if code != 0 || !strings.Contains(errBuf.String(), "rc error") || !strings.Contains(out.String(), "alive") {
			t.Fatalf("code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}
	})
}
