package builtins

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRegistryLookup(t *testing.T) {
	reg := NewDefaultRegistry()

	tests := []struct {
		name string
		want bool
	}{
		{name: "cd", want: true},
		{name: "pwd", want: true},
		{name: "exit", want: true},
		{name: "export", want: true},
		{name: "ast", want: true},
		{name: "echo", want: true},
		{name: "ls", want: true},
		{name: "grep", want: true},
		{name: "xargs", want: true},
		{name: "nonexistent-builtin", want: false},
		{name: "", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, got := reg.Lookup(tc.name)
			if got != tc.want {
				t.Fatalf("Lookup(%q) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestRunPWD(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}

	tmp := t.TempDir()
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	resolvedTmp, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		resolvedTmp = tmp
	}
	if err := os.Chdir(resolvedTmp); err != nil {
		t.Fatalf("Chdir: %v", err)
	}

	reg := NewDefaultRegistry()
	cmd, _ := reg.Lookup("pwd")

	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
		wantErr  string
	}{
		{
			name:     "prints working directory",
			args:     nil,
			wantCode: 0,
			wantOut:  filepath.ToSlash(resolvedTmp),
		},
		{
			name:     "rejects extra arguments",
			args:     []string{"extra"},
			wantCode: 1,
			wantErr:  "too many arguments",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := cmd.Run(context.Background(), NewEnv(nil), Invocation{Cmd: "pwd", Args: tc.args}, IO{Out: &out, Err: &errBuf})
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d", code, tc.wantCode)
			}
			if tc.wantOut != "" && strings.TrimSpace(out.String()) != tc.wantOut {
				t.Fatalf("stdout = %q, want %q", strings.TrimSpace(out.String()), tc.wantOut)
			}
			if tc.wantErr != "" && !strings.Contains(errBuf.String(), tc.wantErr) {
				t.Fatalf("stderr = %q, want substring %q", errBuf.String(), tc.wantErr)
			}
		})
	}
}

func TestRunCD(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}

	targetDir := t.TempDir()
	resolvedTarget, err := filepath.EvalSymlinks(targetDir)
	if err != nil {
		resolvedTarget = targetDir
	}

	homeDir := t.TempDir()
	resolvedHome, err := filepath.EvalSymlinks(homeDir)
	if err != nil {
		resolvedHome = homeDir
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	reg := NewDefaultRegistry()
	cmd, _ := reg.Lookup("cd")

	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantWD   string
		wantErr  string
	}{
		{
			name:     "cd to explicit path",
			args:     []string{resolvedTarget},
			wantCode: 0,
			wantWD:   resolvedTarget,
		},
		{
			name:     "cd with no arguments goes home",
			args:     nil,
			wantCode: 0,
			wantWD:   resolvedHome,
		},
		{
			name:     "cd to nonexistent directory fails",
			args:     []string{filepath.Join(resolvedTarget, "does-not-exist")},
			wantCode: 1,
			wantErr:  "cd:",
		},
		{
			name:     "cd with too many arguments fails",
			args:     []string{resolvedTarget, resolvedHome},
			wantCode: 1,
			wantErr:  "too many arguments",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			env := NewEnv(map[string]string{"HOME": resolvedHome})
			code := cmd.Run(context.Background(), env, Invocation{Cmd: "cd", Args: tc.args}, IO{Out: &out, Err: &errBuf})
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stderr: %s)", code, tc.wantCode, errBuf.String())
			}
			if tc.wantWD != "" {
				wd, err := os.Getwd()
				if err != nil {
					t.Fatalf("Getwd: %v", err)
				}
				if wd != tc.wantWD {
					t.Fatalf("cwd = %q, want %q", wd, tc.wantWD)
				}
			}
			if tc.wantErr != "" && !strings.Contains(errBuf.String(), tc.wantErr) {
				t.Fatalf("stderr = %q, want substring %q", errBuf.String(), tc.wantErr)
			}
		})
	}
}

func TestRunExit(t *testing.T) {
	reg := NewDefaultRegistry()
	cmd, _ := reg.Lookup("exit")

	tests := []struct {
		name          string
		initialLast   int
		args          []string
		wantCode      int
		wantExit      bool
		wantExitCode  int
		wantErrSubstr string
	}{
		{
			name:         "exit without args uses last exit code",
			initialLast:  7,
			args:         nil,
			wantCode:     7,
			wantExit:     true,
			wantExitCode: 7,
		},
		{
			name:         "exit with explicit code",
			initialLast:  0,
			args:         []string{"42"},
			wantCode:     42,
			wantExit:     true,
			wantExitCode: 42,
		},
		{
			name:          "exit with non-numeric arg",
			initialLast:   0,
			args:          []string{"abc"},
			wantCode:      2,
			wantExit:      true,
			wantExitCode:  2,
			wantErrSubstr: "numeric argument required",
		},
		{
			name:          "exit with too many args does not exit",
			initialLast:   0,
			args:          []string{"1", "2"},
			wantCode:      1,
			wantExit:      false,
			wantErrSubstr: "too many arguments",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			env := NewEnv(nil)
			env.SetLastExitCode(tc.initialLast)

			code := cmd.Run(context.Background(), env, Invocation{Cmd: "exit", Args: tc.args}, IO{Out: &out, Err: &errBuf})
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d", code, tc.wantCode)
			}
			gotExitCode, gotExit := env.ExitStatus()
			if gotExit != tc.wantExit {
				t.Fatalf("ExitRequested = %v, want %v", gotExit, tc.wantExit)
			}
			if tc.wantExit && gotExitCode != tc.wantExitCode {
				t.Fatalf("ExitCode = %d, want %d", gotExitCode, tc.wantExitCode)
			}
			if tc.wantErrSubstr != "" && !strings.Contains(errBuf.String(), tc.wantErrSubstr) {
				t.Fatalf("stderr = %q, want substring %q", errBuf.String(), tc.wantErrSubstr)
			}
		})
	}
}

func TestRunExport(t *testing.T) {
	reg := NewDefaultRegistry()
	cmd, _ := reg.Lookup("export")

	tests := []struct {
		name     string
		args     []string
		wantCode int
		checkEnv map[string]string
		wantOut  string
		wantErr  string
	}{
		{
			name:     "set variable",
			args:     []string{"UNISHELL_TEST_VAR=world"},
			wantCode: 0,
			checkEnv: map[string]string{"UNISHELL_TEST_VAR": "world"},
		},
		{
			name:     "set value containing equals sign",
			args:     []string{"UNISHELL_TEST_EQ=a=b=c"},
			wantCode: 0,
			checkEnv: map[string]string{"UNISHELL_TEST_EQ": "a=b=c"},
		},
		{
			name:     "list environment",
			args:     nil,
			wantCode: 0,
			wantOut:  "UNISHELL_TEST_EXISTING=hello",
		},
		{
			name:     "invalid key fails",
			args:     []string{"1INVALID=bad"},
			wantCode: 1,
			wantErr:  "not a valid identifier",
		},
		{
			name:     "empty key fails",
			args:     []string{"=bad"},
			wantCode: 1,
			wantErr:  "not a valid identifier",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			env := NewEnv(map[string]string{"UNISHELL_TEST_EXISTING": "hello"})
			code := cmd.Run(context.Background(), env, Invocation{Cmd: "export", Args: tc.args}, IO{Out: &out, Err: &errBuf})
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d", code, tc.wantCode)
			}
			for k, v := range tc.checkEnv {
				if got, _ := env.Get(k); got != v {
					t.Fatalf("env.Get(%q) = %q, want %q", k, got, v)
				}
			}
			if tc.wantOut != "" && !strings.Contains(out.String(), tc.wantOut) {
				t.Fatalf("stdout missing %q in:\n%s", tc.wantOut, out.String())
			}
			if tc.wantErr != "" && !strings.Contains(errBuf.String(), tc.wantErr) {
				t.Fatalf("stderr = %q, want substring %q", errBuf.String(), tc.wantErr)
			}
		})
	}
}

func TestRunAST(t *testing.T) {
	reg := NewDefaultRegistry()
	cmd, _ := reg.Lookup("ast")

	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantOutSub string
		wantErrSub string
	}{
		{
			name:       "prints pipeline AST",
			args:       []string{`echo "hi $USER" | grep '$x' > out.txt`},
			wantCode:   0,
			wantOutSub: "Pipeline (2 stage(s))",
		},
		{
			name:       "missing input prints usage",
			args:       nil,
			wantCode:   1,
			wantErrSub: "usage: ast",
		},
		{
			name:       "syntax error prints line and column",
			args:       []string{"ls |"},
			wantCode:   1,
			wantErrSub: "syntax error at line 1",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := cmd.Run(context.Background(), NewEnv(nil), Invocation{Cmd: "ast", Args: tc.args}, IO{Out: &out, Err: &errBuf})
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stderr=%q)", code, tc.wantCode, errBuf.String())
			}
			if tc.wantOutSub != "" && !strings.Contains(out.String(), tc.wantOutSub) {
				t.Fatalf("stdout = %q, want substring %q", out.String(), tc.wantOutSub)
			}
			if tc.wantErrSub != "" && !strings.Contains(errBuf.String(), tc.wantErrSub) {
				t.Fatalf("stderr = %q, want substring %q", errBuf.String(), tc.wantErrSub)
			}
		})
	}
}

func TestRunEcho(t *testing.T) {
	reg := NewDefaultRegistry()
	cmd, _ := reg.Lookup("echo")

	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "no args", args: nil, want: "\n"},
		{name: "single arg", args: []string{"hello"}, want: "hello\n"},
		{name: "multiple args", args: []string{"hello", "world", "123"}, want: "hello world 123\n"},
		{name: "suppress newline with -n", args: []string{"-n", "hello", "world"}, want: "hello world"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := cmd.Run(context.Background(), NewEnv(nil), Invocation{Cmd: "echo", Args: tc.args}, IO{Out: &out, Err: &errBuf})
			if code != 0 {
				t.Fatalf("exit code = %d, want 0", code)
			}
			if out.String() != tc.want {
				t.Fatalf("stdout = %q, want %q", out.String(), tc.want)
			}
		})
	}
}
