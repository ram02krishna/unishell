package builtins

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func buildProcHelper(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	binName := "unishell-prochelper"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(dir, binName)
	cmd := exec.Command("go", "build", "-o", binPath, "./testdata/prochelper")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build prochelper: %v\n%s", err, string(out))
	}
	return binPath, binName
}

func startProcHelper(t *testing.T, binPath string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(binPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("Start prochelper: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.Contains(line, "ready") {
		t.Fatalf("prochelper did not signal ready: line=%q err=%v", line, err)
	}
	return cmd
}

func TestPSAndKillBuiltins(t *testing.T) {
	binPath, binName := buildProcHelper(t)
	reg := NewDefaultRegistry()
	env := NewEnv(nil)

	t.Run("ps lists PID, name, CPU%, and memory for spawned helper", func(t *testing.T) {
		procCmd := startProcHelper(t, binPath)
		pidStr := strconv.Itoa(procCmd.Process.Pid)

		code, out, errStr := runCmd(t, reg, env, "ps", []string{"unishell-prochelper"}, "")
		if code != 0 || errStr != "" {
			t.Fatalf("ps failed: code=%d err=%q", code, errStr)
		}
		if !strings.Contains(out, "PID") || !strings.Contains(out, "CPU%") || !strings.Contains(out, "MEM") {
			t.Fatalf("ps header missing expected fields:\n%s", out)
		}
		if !strings.Contains(out, pidStr) || !strings.Contains(out, "unishell-prochelper") {
			t.Fatalf("ps output missing spawned helper %s:\n%s", pidStr, out)
		}

		// Verify BSD `ps aux` output as well.
		bsdEnv := NewEnv(nil)
		bsdEnv.SetDialect(DialectBSD)
		code, bsdOut, errStr := runCmd(t, reg, bsdEnv, "ps", []string{"aux", "unishell-prochelper"}, "")
		if code != 0 || errStr != "" {
			t.Fatalf("ps aux failed: code=%d err=%q", code, errStr)
		}
		if !strings.Contains(bsdOut, "USER") || !strings.Contains(bsdOut, "RSS") || !strings.Contains(bsdOut, pidStr) {
			t.Fatalf("ps aux output missing expected fields:\n%s", bsdOut)
		}
	})

	t.Run("kill by PID terminates spawned helper", func(t *testing.T) {
		procCmd := startProcHelper(t, binPath)
		pidStr := strconv.Itoa(procCmd.Process.Pid)

		code, _, errStr := runCmd(t, reg, env, "kill", []string{pidStr}, "")
		if code != 0 || errStr != "" {
			t.Fatalf("kill %s failed: code=%d err=%q", pidStr, code, errStr)
		}
		_ = procCmd.Wait()
	})

	t.Run("kill by name asks confirmation and respects abort vs confirm", func(t *testing.T) {
		procCmd := startProcHelper(t, binPath)
		targetName := strings.TrimSuffix(binName, ".exe")

		// Declining confirmation must abort and leave process alive.
		code, out, errStr := runCmd(t, reg, env, "kill", []string{targetName}, "n\n")
		if code == 0 || !strings.Contains(out, "[y/N]") || !strings.Contains(errStr, "aborted") {
			t.Fatalf("expected confirmation prompt + abort, got code=%d out=%q err=%q", code, out, errStr)
		}

		// Confirming with y must terminate the spawned helper.
		code, out, errStr = runCmd(t, reg, env, "kill", []string{targetName}, "y\n")
		if code != 0 || !strings.Contains(out, "[y/N]") {
			t.Fatalf("expected confirmation + kill success, got code=%d out=%q err=%q", code, out, errStr)
		}
		_ = procCmd.Wait()
	})
}

func TestSystemInfoBuiltins(t *testing.T) {
	reg := NewDefaultRegistry()
	env := NewEnv(map[string]string{"UNISHELL_SYS_TEST": "yes", "USER": "tester"})

	t.Run("df -h", func(t *testing.T) {
		code, out, errStr := runCmd(t, reg, env, "df", []string{"-h"}, "")
		if code != 0 || errStr != "" {
			t.Fatalf("df failed: code=%d err=%q", code, errStr)
		}
		if !strings.Contains(out, "Filesystem") || !strings.Contains(out, "Mounted on") {
			t.Fatalf("unexpected df output:\n%s", out)
		}
	})

	t.Run("du -sh", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.WriteFile(filepath.Join(dir, "data.bin"), make([]byte, 2048), 0o644)
		code, out, errStr := runCmd(t, reg, env, "du", []string{"-sh", dir}, "")
		if code != 0 || errStr != "" {
			t.Fatalf("du failed: code=%d err=%q", code, errStr)
		}
		if !strings.Contains(out, "2.0K") || !strings.Contains(out, filepath.ToSlash(dir)) {
			t.Fatalf("unexpected du output: %q", out)
		}
	})

	t.Run("uptime, whoami, hostname, env", func(t *testing.T) {
		for _, tc := range []struct {
			cmd     string
			wantSub string
		}{
			{cmd: "uptime", wantSub: "up"},
			{cmd: "whoami", wantSub: ""},
			{cmd: "hostname", wantSub: ""},
			{cmd: "env", wantSub: "UNISHELL_SYS_TEST=yes"},
		} {
			code, out, errStr := runCmd(t, reg, env, tc.cmd, nil, "")
			if code != 0 || errStr != "" || strings.TrimSpace(out) == "" {
				t.Fatalf("%s failed: code=%d out=%q err=%q", tc.cmd, code, out, errStr)
			}
			if tc.wantSub != "" && !strings.Contains(out, tc.wantSub) {
				t.Fatalf("%s output = %q, want substring %q", tc.cmd, out, tc.wantSub)
			}
		}
	})

	t.Run("netinfo standard and --bsd", func(t *testing.T) {
		code, out, errStr := runCmd(t, reg, env, "netinfo", nil, "")
		if code != 0 || errStr != "" || !strings.Contains(out, "state=") {
			t.Fatalf("netinfo failed: code=%d out=%q err=%q", code, out, errStr)
		}

		var bsdOut, bsdErr bytes.Buffer
		cmd, _ := reg.Lookup("netinfo")
		code = cmd.Run(context.Background(), env, Invocation{Cmd: "netinfo", Args: []string{"--bsd"}}, IO{Out: &bsdOut, Err: &bsdErr})
		if code != 0 || !strings.Contains(bsdOut.String(), "flags=") || !strings.Contains(bsdOut.String(), "mtu ") {
			t.Fatalf("netinfo --bsd failed: code=%d out=%q err=%q", code, bsdOut.String(), bsdErr.String())
		}
	})
}
