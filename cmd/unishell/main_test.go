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
