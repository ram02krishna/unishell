package executor

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ram02krishna/unishell/internal/builtins"
)

var helperBinPath string

func TestMain(m *testing.M) {
	tmpDir, err := os.MkdirTemp("", "unishell-exec-test-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "MkdirTemp: %v\n", err)
		os.Exit(1)
	}

	binName := "helper"
	if runtime.GOOS == "windows" {
		binName = "helper.exe"
	}
	helperBinPath = filepath.Join(tmpDir, binName)

	build := exec.Command("go", "build", "-o", helperBinPath, "./testdata/helper")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to build testdata/helper: %v\n%s\n", err, string(out))
		_ = os.RemoveAll(tmpDir)
		os.Exit(1)
	}

	code := m.Run()
	_ = os.RemoveAll(tmpDir)
	os.Exit(code)
}

func newTestExecutor(t *testing.T, extraEnv map[string]string) (*Executor, string) {
	t.Helper()
	workDir := t.TempDir()
	env := builtins.NewEnvFromOS()
	env.Set("HELPER", helperBinPath)
	for k, v := range extraEnv {
		env.Set(k, v)
	}
	return New(builtins.NewDefaultRegistry(), env), workDir
}

func TestExecutePipelines(t *testing.T) {
	ex, _ := newTestExecutor(t, nil)

	tests := []struct {
		name     string
		script   string
		wantCode int
		wantOut  string
		wantErr  string
	}{
		{
			name:     "builtin piped to external helper",
			script:   `echo hello world | $HELPER upper`,
			wantCode: 0,
			wantOut:  "HELLO WORLD\n",
		},
		{
			name:     "three stage pipeline",
			script:   `$HELPER emit alpha beta | $HELPER upper | $HELPER prefix "-> "`,
			wantCode: 0,
			wantOut:  "-> ALPHA\n-> BETA\n",
		},
		{
			name:     "external helper piped to builtin echo ignores stdin cleanly without hanging",
			script:   `$HELPER emit one two three | echo done`,
			wantCode: 0,
			wantOut:  "done\n",
		},
		{
			name:     "pipeline returns last stage exit code on failure",
			script:   `$HELPER emit ok | $HELPER exit 7`,
			wantCode: 7,
		},
		{
			name:     "pipeline returns last stage exit code on recovery",
			script:   `$HELPER exit 9 | $HELPER emit recovered`,
			wantCode: 0,
			wantOut:  "recovered\n",
		},
		{
			name:     "builtin ast works inside pipeline",
			script:   `ast "echo hi | pwd" | $HELPER count`,
			wantCode: 0,
			wantOut:  "9\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code, err := ex.Eval(context.Background(), tc.script, builtins.IO{
				In:  strings.NewReader(""),
				Out: &out,
				Err: &errBuf,
			})
			if err != nil {
				t.Fatalf("Eval error: %v", err)
			}
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (out=%q, err=%q)", code, tc.wantCode, out.String(), errBuf.String())
			}
			gotOut := strings.ReplaceAll(out.String(), "\r\n", "\n")
			if gotOut != tc.wantOut {
				t.Fatalf("stdout = %q, want %q", gotOut, tc.wantOut)
			}
			if tc.wantErr != "" && !strings.Contains(errBuf.String(), tc.wantErr) {
				t.Fatalf("stderr = %q, want substring %q", errBuf.String(), tc.wantErr)
			}
		})
	}
}

func TestExecuteRedirections(t *testing.T) {
	ex, workDir := newTestExecutor(t, nil)
	outFile := filepath.Join(workDir, "out.txt")
	errFile := filepath.Join(workDir, "err.txt")
	combFile := filepath.Join(workDir, "combined.txt")
	inFile := filepath.Join(workDir, "in.txt")

	if err := os.WriteFile(inFile, []byte("first\nsecond\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	t.Run("write and append redirections", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		cmd := fmt.Sprintf(`echo line1 > %q && echo line2 >> %q`, outFile, outFile)
		code, err := ex.Eval(context.Background(), cmd, builtins.IO{Out: &out, Err: &errBuf})
		if err != nil || code != 0 {
			t.Fatalf("Eval = (%d, %v), err=%q", code, err, errBuf.String())
		}
		data, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		got := strings.ReplaceAll(string(data), "\r\n", "\n")
		if got != "line1\nline2\n" {
			t.Fatalf("file contents = %q, want %q", got, "line1\nline2\n")
		}
	})

	t.Run("stdin redirection", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		cmd := fmt.Sprintf(`$HELPER upper < %q`, inFile)
		code, err := ex.Eval(context.Background(), cmd, builtins.IO{Out: &out, Err: &errBuf})
		if err != nil || code != 0 {
			t.Fatalf("Eval = (%d, %v), err=%q", code, err, errBuf.String())
		}
		got := strings.ReplaceAll(out.String(), "\r\n", "\n")
		if got != "FIRST\nSECOND\n" {
			t.Fatalf("stdout = %q, want %q", got, "FIRST\nSECOND\n")
		}
	})

	t.Run("stderr redirection 2>", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		cmd := fmt.Sprintf(`$HELPER emit-both stdout-msg stderr-msg 2> %q`, errFile)
		code, err := ex.Eval(context.Background(), cmd, builtins.IO{Out: &out, Err: &errBuf})
		if err != nil || code != 0 {
			t.Fatalf("Eval = (%d, %v)", code, err)
		}
		if strings.ReplaceAll(out.String(), "\r\n", "\n") != "stdout-msg\n" {
			t.Fatalf("stdout = %q, want stdout-msg", out.String())
		}
		data, err := os.ReadFile(errFile)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if strings.ReplaceAll(string(data), "\r\n", "\n") != "stderr-msg\n" {
			t.Fatalf("errFile = %q, want stderr-msg", string(data))
		}
	})

	t.Run("combined redirection > file 2>&1", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		cmd := fmt.Sprintf(`$HELPER emit-both out-part err-part > %q 2>&1`, combFile)
		code, err := ex.Eval(context.Background(), cmd, builtins.IO{Out: &out, Err: &errBuf})
		if err != nil || code != 0 {
			t.Fatalf("Eval = (%d, %v)", code, err)
		}
		data, err := os.ReadFile(combFile)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		text := string(data)
		if !strings.Contains(text, "out-part") || !strings.Contains(text, "err-part") {
			t.Fatalf("combined file = %q, expected both stdout and stderr", text)
		}
	})

	t.Run("2>&1 before > file sends stderr to original stdout", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		separateOut := filepath.Join(workDir, "only-out.txt")
		cmd := fmt.Sprintf(`$HELPER emit-both only-out err-to-orig 2>&1 > %q`, separateOut)
		code, err := ex.Eval(context.Background(), cmd, builtins.IO{Out: &out, Err: &errBuf})
		if err != nil || code != 0 {
			t.Fatalf("Eval = (%d, %v)", code, err)
		}
		if !strings.Contains(out.String(), "err-to-orig") {
			t.Fatalf("original stdout = %q, want err-to-orig", out.String())
		}
		data, _ := os.ReadFile(separateOut)
		if !strings.Contains(string(data), "only-out") || strings.Contains(string(data), "err-to-orig") {
			t.Fatalf("separateOut = %q, want only only-out", string(data))
		}
	})
}

func TestExecuteNativeBuiltinsInPipelines(t *testing.T) {
	workDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(workDir, "b.go"), []byte("beta\nalpha\nbeta\n"), 0o644)
	_ = os.WriteFile(filepath.Join(workDir, "a.go"), []byte("alpha\n"), 0o644)
	_ = os.WriteFile(filepath.Join(workDir, "notes.txt"), []byte("ignore\n"), 0o644)

	ex := New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())
	ex.Env.SetDialect(builtins.DialectGNU)

	dirArg := filepath.ToSlash(workDir)
	tests := []struct {
		name     string
		script   string
		wantCode int
		wantOut  string
	}{
		{
			name:     "ls piped to grep, sort, and wc -l",
			script:   fmt.Sprintf(`ls %q | grep '\.go$' | sort -r | wc -l`, dirArg),
			wantCode: 0,
			wantOut:  "2\n",
		},
		{
			name:     "cat piped to sed, sort, and uniq -c",
			script:   fmt.Sprintf(`cat %q | sed 's/beta/gamma/' | sort | uniq -c`, filepath.ToSlash(filepath.Join(workDir, "b.go"))),
			wantCode: 0,
			wantOut:  "   1 alpha\n   2 gamma\n",
		},
		{
			name:     "find piped to grep and head",
			script:   fmt.Sprintf(`find %q -type f | grep '\.go$' | sort | head -n 1`, dirArg),
			wantCode: 0,
			wantOut:  filepath.ToSlash(filepath.Join(workDir, "a.go")) + "\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code, err := ex.Eval(context.Background(), tc.script, builtins.IO{
				In:  strings.NewReader(""),
				Out: &out,
				Err: &errBuf,
			})
			if err != nil {
				t.Fatalf("Eval error: %v", err)
			}
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (err=%q)", code, tc.wantCode, errBuf.String())
			}
			if out.String() != tc.wantOut {
				t.Fatalf("stdout = %q, want %q", out.String(), tc.wantOut)
			}
		})
	}
}

func TestExecuteCrossDialectEquivalence(t *testing.T) {
	workDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(workDir, ".hidden"), []byte("secret\n"), 0o644)
	_ = os.WriteFile(filepath.Join(workDir, "alpha.txt"), []byte("Hello Error\nhello ok\n"), 0o644)
	_ = os.WriteFile(filepath.Join(workDir, "beta.go"), []byte("package beta\n"), 0o644)

	dirArg := filepath.ToSlash(workDir)
	fileArg := filepath.ToSlash(filepath.Join(workDir, "alpha.txt"))

	t.Run("same listing task across all four dialects produces identical output", func(t *testing.T) {
		commands := map[string]string{
			"bash":       fmt.Sprintf(`ls -a %q`, dirArg),
			"mac":        fmt.Sprintf(`ls -a %q`, dirArg),
			"cmd":        fmt.Sprintf(`dir /w /a %q`, dirArg),
			"powershell": fmt.Sprintf(`Get-ChildItem -Force %q`, dirArg),
		}

		var baseline string
		for dial, script := range commands {
			ex := New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())
			var out, errBuf bytes.Buffer
			code, err := ex.Eval(context.Background(), script, builtins.IO{Out: &out, Err: &errBuf})
			if err != nil || code != 0 {
				t.Fatalf("%s failed: code=%d err=%v stderr=%q", dial, code, err, errBuf.String())
			}
			if baseline == "" {
				baseline = out.String()
			} else if out.String() != baseline {
				t.Fatalf("%s output differed:\ngot:\n%s\nwant:\n%s", dial, out.String(), baseline)
			}
		}
	})

	t.Run("same search task across bash, mac, cmd, and powershell produces identical output", func(t *testing.T) {
		commands := map[string]string{
			"bash":       fmt.Sprintf(`grep -i error %q`, fileArg),
			"mac":        fmt.Sprintf(`grep -i error %q`, fileArg),
			"cmd":        fmt.Sprintf(`findstr /i error %q`, fileArg),
			"powershell": fmt.Sprintf(`Select-String -Pattern error -Path %q`, fileArg),
		}

		var baseline string
		for dial, script := range commands {
			ex := New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())
			var out, errBuf bytes.Buffer
			code, err := ex.Eval(context.Background(), script, builtins.IO{Out: &out, Err: &errBuf})
			if err != nil || code != 0 {
				t.Fatalf("%s failed: code=%d err=%v stderr=%q", dial, code, err, errBuf.String())
			}
			if baseline == "" {
				baseline = out.String()
			} else if out.String() != baseline {
				t.Fatalf("%s output differed:\ngot:\n%s\nwant:\n%s", dial, out.String(), baseline)
			}
		}
	})

	t.Run("dialect override and cmd cd with no args maps to pwd", func(t *testing.T) {
		ex := New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())
		var out, errBuf bytes.Buffer
		code, err := ex.Eval(context.Background(), "dialect cmd && cd", builtins.IO{Out: &out, Err: &errBuf})
		if err != nil || code != 0 {
			t.Fatalf("dialect cmd && cd failed: code=%d err=%v stderr=%q", code, err, errBuf.String())
		}
		if !strings.Contains(out.String(), "dialect: cmd") {
			t.Fatalf("expected dialect output, got %q", out.String())
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if len(lines) < 2 || lines[1] == "" {
			t.Fatalf("expected pwd output from cmd cd with no args, got %q", out.String())
		}
	})

	t.Run("explain and macOS-only unsupported failure", func(t *testing.T) {
		ex := New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())
		var out, errBuf bytes.Buffer
		code, err := ex.Eval(context.Background(), "explain dir /a", builtins.IO{Out: &out, Err: &errBuf})
		if err != nil || code != 0 {
			t.Fatalf("explain failed: code=%d err=%v stderr=%q", code, err, errBuf.String())
		}
		if !strings.Contains(out.String(), "Canonical:  ls -a") || !strings.Contains(out.String(), "powershell: Get-ChildItem -Force") {
			t.Fatalf("unexpected explain output:\n%s", out.String())
		}

		if runtime.GOOS != "darwin" {
			var macOut, macErr bytes.Buffer
			code, err = ex.Eval(context.Background(), "osascript -e beep", builtins.IO{Out: &macOut, Err: &macErr})
			if err != nil || code == 0 {
				t.Fatalf("expected non-zero exit for osascript on %s, got code=%d err=%v", runtime.GOOS, code, err)
			}
			if !strings.Contains(macErr.String(), "macOS only") {
				t.Fatalf("expected 'macOS only' error, got %q", macErr.String())
			}
		}
	})
}

func spawnReadyHelper(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(helperBinPath, "ready-sleep")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("Start helper: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.Contains(line, "ready") {
		t.Fatalf("helper did not signal ready: line=%q err=%v", line, err)
	}
	return cmd
}

func TestExecuteCrossDialectProcessCommands(t *testing.T) {
	t.Run("ps works across all four dialects on spawned helper", func(t *testing.T) {
		procCmd := spawnReadyHelper(t)
		pidStr := strconv.Itoa(procCmd.Process.Pid)

		cases := []struct {
			name    string
			dialect string
			script  string
		}{
			{name: "bash", dialect: "bash", script: "ps helper"},
			{name: "mac", dialect: "mac", script: "ps aux helper"},
			{name: "cmd", dialect: "cmd", script: "tasklist /fi helper"},
			{name: "powershell", dialect: "powershell", script: "Get-Process -Name helper"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				ex := New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())
				ex.Env.SetDialect(tc.dialect)
				var out, errBuf bytes.Buffer
				code, err := ex.Eval(context.Background(), tc.script, builtins.IO{Out: &out, Err: &errBuf})
				if err != nil || code != 0 {
					t.Fatalf("%s failed: code=%d err=%v stderr=%q", tc.name, code, err, errBuf.String())
				}
				if !strings.Contains(out.String(), pidStr) || !strings.Contains(out.String(), "helper") {
					t.Fatalf("%s output missing pid %s:\n%s", tc.name, pidStr, out.String())
				}
			})
		}
	})

	t.Run("kill works across all four dialects on spawned helper", func(t *testing.T) {
		cases := []struct {
			name    string
			dialect string
			makeCmd func(pid string) string
		}{
			{name: "bash", dialect: "bash", makeCmd: func(pid string) string { return "kill " + pid }},
			{name: "mac", dialect: "mac", makeCmd: func(pid string) string { return "kill -TERM " + pid }},
			{name: "cmd", dialect: "cmd", makeCmd: func(pid string) string { return "taskkill /pid " + pid + " /f" }},
			{name: "powershell", dialect: "powershell", makeCmd: func(pid string) string { return "Stop-Process -Id " + pid + " -Force" }},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				procCmd := spawnReadyHelper(t)
				pidStr := strconv.Itoa(procCmd.Process.Pid)

				ex := New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())
				ex.Env.SetDialect(tc.dialect)
				var out, errBuf bytes.Buffer
				code, err := ex.Eval(context.Background(), tc.makeCmd(pidStr), builtins.IO{Out: &out, Err: &errBuf})
				if err != nil || code != 0 {
					t.Fatalf("%s kill failed: code=%d err=%v stderr=%q", tc.name, code, err, errBuf.String())
				}
				_ = procCmd.Wait()
			})
		}
	})
}

func TestExecuteBackgroundJobAndFG(t *testing.T) {
	ex, _ := newTestExecutor(t, nil)
	t.Cleanup(func() { ex.Env.Jobs().KillAll() })

	var out, errBuf bytes.Buffer
	code, err := ex.Eval(context.Background(), `$HELPER sleep 150 &`, builtins.IO{Out: &out, Err: &errBuf})
	if err != nil || code != 0 {
		t.Fatalf("background start failed: code=%d err=%v stderr=%q", code, err, errBuf.String())
	}
	if !strings.Contains(out.String(), "[1]") {
		t.Fatalf("expected [1] job notification, got %q", out.String())
	}

	var jobsOut, jobsErr bytes.Buffer
	code, err = ex.Eval(context.Background(), `jobs`, builtins.IO{Out: &jobsOut, Err: &jobsErr})
	if err != nil || code != 0 {
		t.Fatalf("jobs failed: code=%d err=%v", code, err)
	}
	if !strings.Contains(jobsOut.String(), "[1]") {
		t.Fatalf("expected job [1] in jobs output, got %q", jobsOut.String())
	}

	var fgOut, fgErr bytes.Buffer
	code, err = ex.Eval(context.Background(), `fg %1`, builtins.IO{Out: &fgOut, Err: &fgErr})
	if err != nil || code != 0 {
		t.Fatalf("fg %%1 failed: code=%d err=%v stderr=%q", code, err, fgErr.String())
	}
}

func TestExecuteAndOrAndList(t *testing.T) {
	ex, _ := newTestExecutor(t, nil)

	tests := []struct {
		name     string
		script   string
		wantCode int
		wantOut  string
	}{
		{
			name:     "and short-circuits on failure",
			script:   `$HELPER exit 1 && echo skipped; echo after-$?`,
			wantCode: 0,
			wantOut:  "after-1\n",
		},
		{
			name:     "or runs fallback on failure",
			script:   `$HELPER exit 2 || echo fallback`,
			wantCode: 0,
			wantOut:  "fallback\n",
		},
		{
			name:     "or skips fallback on success",
			script:   `$HELPER exit 0 || echo skipped; echo ok-$?`,
			wantCode: 0,
			wantOut:  "ok-0\n",
		},
		{
			name:     "newline list runs sequentially",
			script:   "echo one\necho two",
			wantCode: 0,
			wantOut:  "one\ntwo\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code, err := ex.Eval(context.Background(), tc.script, builtins.IO{Out: &out, Err: &errBuf})
			if err != nil {
				t.Fatalf("Eval error: %v", err)
			}
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d", code, tc.wantCode)
			}
			got := strings.ReplaceAll(out.String(), "\r\n", "\n")
			if got != tc.wantOut {
				t.Fatalf("stdout = %q, want %q", got, tc.wantOut)
			}
		})
	}
}

func TestExecuteExpansions(t *testing.T) {
	homeDir := t.TempDir()
	workDir := t.TempDir()
	for _, f := range []string{"a.go", "b.go", "c.txt"} {
		if err := os.WriteFile(filepath.Join(workDir, f), []byte("x"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}

	ex := New(builtins.NewDefaultRegistry(), builtins.NewEnv(map[string]string{
		"HELPER":      helperBinPath,
		"HOME":        homeDir,
		"USERPROFILE": homeDir,
		"GREETING":    "hello",
	}))

	t.Run("variable and quoting expansion", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		script := `$HELPER echo-args "$GREETING" '$GREETING' ${GREETING}_world`
		code, err := ex.Eval(context.Background(), script, builtins.IO{Out: &out, Err: &errBuf})
		if err != nil || code != 0 {
			t.Fatalf("Eval = (%d, %v), err=%q", code, err, errBuf.String())
		}
		got := strings.ReplaceAll(out.String(), "\r\n", "\n")
		want := "0:hello\n1:$GREETING\n2:hello_world\n"
		if got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("tilde expansion unquoted vs quoted", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		script := `$HELPER echo-args ~ ~/sub "~" '~'`
		code, err := ex.Eval(context.Background(), script, builtins.IO{Out: &out, Err: &errBuf})
		if err != nil || code != 0 {
			t.Fatalf("Eval = (%d, %v), err=%q", code, err, errBuf.String())
		}
		got := strings.ReplaceAll(out.String(), "\r\n", "\n")
		want := fmt.Sprintf("0:%s\n1:%s/sub\n2:~\n3:~\n", homeDir, homeDir)
		if got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("glob expansion unquoted vs quoted", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		pattern := filepath.ToSlash(filepath.Join(workDir, "*.go"))
		quotedPat := filepath.ToSlash(filepath.Join(workDir, "*.go"))
		script := fmt.Sprintf(`$HELPER echo-args %s %q`, pattern, quotedPat)
		code, err := ex.Eval(context.Background(), script, builtins.IO{Out: &out, Err: &errBuf})
		if err != nil || code != 0 {
			t.Fatalf("Eval = (%d, %v), err=%q", code, err, errBuf.String())
		}
		got := strings.ReplaceAll(out.String(), "\r\n", "\n")
		want := fmt.Sprintf("0:%s\n1:%s\n2:%s\n",
			filepath.Join(workDir, "a.go"),
			filepath.Join(workDir, "b.go"),
			quotedPat,
		)
		if got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("command substitution unquoted, double-quoted, and single-quoted", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		script := `$HELPER echo-args $($HELPER emit one two) "$($HELPER emit 'spaced   text')" '$($HELPER emit literal)'`
		code, err := ex.Eval(context.Background(), script, builtins.IO{Out: &out, Err: &errBuf})
		if err != nil || code != 0 {
			t.Fatalf("Eval = (%d, %v), err=%q", code, err, errBuf.String())
		}
		got := strings.ReplaceAll(out.String(), "\r\n", "\n")
		want := "0:one\n1:two\n2:spaced   text\n3:$($HELPER emit literal)\n"
		if got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("export updates env for subsequent external commands", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		script := `export MY_VAR=abc123 && $HELPER getenv MY_VAR`
		code, err := ex.Eval(context.Background(), script, builtins.IO{Out: &out, Err: &errBuf})
		if err != nil || code != 0 {
			t.Fatalf("Eval = (%d, %v), err=%q", code, err, errBuf.String())
		}
		got := strings.ReplaceAll(out.String(), "\r\n", "\n")
		if got != "abc123\n" {
			t.Fatalf("stdout = %q, want %q", got, "abc123\n")
		}
	})
}

func TestExecuteCancellationAndNoGoroutineLeak(t *testing.T) {
	ex, _ := newTestExecutor(t, nil)

	// Warm up once before measuring baseline goroutines.
	var warmOut, warmErr bytes.Buffer
	_, _ = ex.Eval(context.Background(), `$HELPER emit warm | $HELPER count`, builtins.IO{Out: &warmOut, Err: &warmErr})
	runtime.GC()
	time.Sleep(20 * time.Millisecond)
	baseline := runtime.NumGoroutine()

	t.Run("context cancellation aborts long pipeline", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
		defer cancel()

		var out, errBuf bytes.Buffer
		start := time.Now()
		code, err := ex.Eval(ctx, `$HELPER sleep 3000 | $HELPER count`, builtins.IO{Out: &out, Err: &errBuf})
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("Eval error: %v", err)
		}
		if code == 0 {
			t.Fatalf("expected non-zero exit code on cancelled pipeline, got 0")
		}
		if elapsed > 2*time.Second {
			t.Fatalf("cancellation took too long: %v", elapsed)
		}
	})

	t.Run("multiple pipelines and error paths leave zero leaked goroutines", func(t *testing.T) {
		for i := 0; i < 10; i++ {
			var out, errBuf bytes.Buffer
			_, _ = ex.Eval(context.Background(), `$HELPER emit a b c | $HELPER upper | $HELPER count`, builtins.IO{Out: &out, Err: &errBuf})
			_, _ = ex.Eval(context.Background(), `unishell-nonexistent-bin | $HELPER count`, builtins.IO{Out: &out, Err: &errBuf})
		}

		// Allow runtime scheduler a brief window to reap exited goroutines.
		deadline := time.Now().Add(500 * time.Millisecond)
		for time.Now().Before(deadline) {
			runtime.GC()
			if runtime.NumGoroutine() <= baseline+1 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("goroutines leaked: baseline=%d, after=%d", baseline, runtime.NumGoroutine())
	})
}
