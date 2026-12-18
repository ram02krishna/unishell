package builtins

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWeek9BuiltinsAndEnv(t *testing.T) {
	reg := NewDefaultRegistry()

	t.Run("UNISHELL_OS is populated", func(t *testing.T) {
		env := NewEnv(nil)
		got, ok := env.Get("UNISHELL_OS")
		if !ok || got != runtime.GOOS {
			t.Fatalf("UNISHELL_OS = (%q, %t), want (%q, true)", got, ok, runtime.GOOS)
		}
	})

	t.Run("test and bracket expressions", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "sample.txt")
		if err := os.WriteFile(file, []byte("abc"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		emptyFile := filepath.Join(dir, "empty.txt")
		if err := os.WriteFile(emptyFile, nil, 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		env := NewEnv(nil)
		cases := []struct {
			name     string
			cmd      string
			args     []string
			wantCode int
			wantErr  string
		}{
			{name: "file exists -f", cmd: "[", args: []string{"-f", file, "]"}, wantCode: 0},
			{name: "dir exists -d", cmd: "[", args: []string{"-d", dir, "]"}, wantCode: 0},
			{name: "non-dir -d false", cmd: "[", args: []string{"-d", file, "]"}, wantCode: 1},
			{name: "non-empty -s", cmd: "[", args: []string{"-s", file, "]"}, wantCode: 0},
			{name: "empty file -s false", cmd: "[", args: []string{"-s", emptyFile, "]"}, wantCode: 1},
			{name: "readable -r", cmd: "test", args: []string{"-r", file}, wantCode: 0},
			{name: "string eq true", cmd: "[", args: []string{"linux", "=", "linux", "]"}, wantCode: 0},
			{name: "string ne true", cmd: "[", args: []string{"a", "!=", "b", "]"}, wantCode: 0},
			{name: "-z empty", cmd: "[", args: []string{"-z", "", "]"}, wantCode: 0},
			{name: "-n non-empty", cmd: "[", args: []string{"-n", "hi", "]"}, wantCode: 0},
			{name: "negation !", cmd: "[", args: []string{"!", "-d", file, "]"}, wantCode: 0},
			{name: "numeric -eq", cmd: "[", args: []string{"42", "-eq", "42", "]"}, wantCode: 0},
			{name: "numeric -lt", cmd: "[", args: []string{"3", "-lt", "10", "]"}, wantCode: 0},
			{name: "numeric -gt false", cmd: "[", args: []string{"2", "-gt", "9", "]"}, wantCode: 1},
			{name: "compound -a and -o", cmd: "test", args: []string{"-f", file, "-a", "5", "-ge", "5"}, wantCode: 0},
			{name: "missing closing bracket", cmd: "[", args: []string{"-f", file}, wantCode: 2, wantErr: "missing ']'"},
			{name: "non-integer numeric arg", cmd: "[", args: []string{"abc", "-eq", "1", "]"}, wantCode: 2, wantErr: "integer expression expected"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				code, _, errStr := runCmd(t, reg, env, tc.cmd, tc.args, "")
				if code != tc.wantCode {
					t.Fatalf("code = %d, want %d (err=%q)", code, tc.wantCode, errStr)
				}
				if tc.wantErr != "" && !strings.Contains(errStr, tc.wantErr) {
					t.Fatalf("err = %q, want %q", errStr, tc.wantErr)
				}
			})
		}
	})

	t.Run("local and return enforce function scope", func(t *testing.T) {
		env := NewEnv(map[string]string{"x": "outer"})

		if code, _, errStr := runCmd(t, reg, env, "local", []string{"x=1"}, ""); code != 1 || !strings.Contains(errStr, "function") {
			t.Fatalf("local outside function: code=%d err=%q", code, errStr)
		}
		if code, _, errStr := runCmd(t, reg, env, "return", []string{"3"}, ""); code != 1 || !strings.Contains(errStr, "function") {
			t.Fatalf("return outside function: code=%d err=%q", code, errStr)
		}

		env.PushScope()
		if code, _, _ := runCmd(t, reg, env, "local", []string{"x=inner", "onlyLocal=yes"}, ""); code != 0 {
			t.Fatal("local inside function failed")
		}
		if v, _ := env.Get("x"); v != "inner" {
			t.Fatalf("shadowed x = %q, want inner", v)
		}
		if code, _, _ := runCmd(t, reg, env, "return", []string{"7"}, ""); code != 7 {
			t.Fatalf("return code = %d, want 7", code)
		}
		if rc, ok := env.ReturnStatus(); !ok || rc != 7 {
			t.Fatalf("ReturnStatus = (%d, %t), want (7, true)", rc, ok)
		}
		env.PopScope()

		if v, _ := env.Get("x"); v != "outer" {
			t.Fatalf("restored x = %q, want outer", v)
		}
		if _, ok := env.Get("onlyLocal"); ok {
			t.Fatal("onlyLocal should be deleted after PopScope")
		}
	})

	t.Run("alias, unalias, true, and false", func(t *testing.T) {
		env := NewEnv(nil)
		if code, _, _ := runCmd(t, reg, env, "alias", []string{"ll=ls -l"}, ""); code != 0 {
			t.Fatal("alias set failed")
		}
		code, out, _ := runCmd(t, reg, env, "alias", nil, "")
		if code != 0 || !strings.Contains(out, "alias ll='ls -l'") {
			t.Fatalf("alias list = (%d, %q)", code, out)
		}
		if code, _, _ := runCmd(t, reg, env, "unalias", []string{"ll"}, ""); code != 0 {
			t.Fatal("unalias failed")
		}
		if code, _, _ := runCmd(t, reg, env, "alias", []string{"ll"}, ""); code != 1 {
			t.Fatal("expected removed alias lookup to fail")
		}
		if code, _, _ := runCmd(t, reg, env, "true", nil, ""); code != 0 {
			t.Fatal("true should return 0")
		}
		if code, _, _ := runCmd(t, reg, env, "false", nil, ""); code != 1 {
			t.Fatal("false should return 1")
		}
	})
}
