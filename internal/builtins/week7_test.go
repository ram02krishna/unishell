package builtins

import (
	"runtime"
	"strings"
	"testing"

	"github.com/ram02krishna/unishell/internal/jobs"
)

func TestJobsFgBgBuiltins(t *testing.T) {
	reg := NewDefaultRegistry()
	env := NewEnv(nil)

	t.Run("jobs lists tracked entries", func(t *testing.T) {
		osData, _ := jobs.NewOSJobData(0)
		defer jobs.CloseOSData(osData)
		env.Jobs().Add("sleep 5", 4242, 4242, jobs.StateRunning, nil, osData)
		code, out, errStr := runCmd(t, reg, env, "jobs", nil, "")
		if code != 0 || errStr != "" {
			t.Fatalf("jobs failed: code=%d err=%q", code, errStr)
		}
		if !strings.Contains(out, "[1]") || !strings.Contains(out, "running") || !strings.Contains(out, "sleep 5") {
			t.Fatalf("unexpected jobs output:\n%s", out)
		}
	})

	t.Run("fg and bg fail cleanly when no jobs exist", func(t *testing.T) {
		emptyEnv := NewEnv(nil)
		if code, _, errStr := runCmd(t, reg, emptyEnv, "fg", nil, ""); code == 0 || !strings.Contains(errStr, "no current job") {
			t.Fatalf("expected fg error on empty table, got code=%d err=%q", code, errStr)
		}
		if code, _, errStr := runCmd(t, reg, emptyEnv, "bg", nil, ""); code == 0 || !strings.Contains(errStr, "no current job") {
			t.Fatalf("expected bg error on empty table, got code=%d err=%q", code, errStr)
		}
	})

	t.Run("bg on stopped job explains Windows limitation", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("Windows-specific limitation check")
		}
		wEnv := NewEnv(nil)
		osData, _ := jobs.NewOSJobData(0)
		defer jobs.CloseOSData(osData)
		wEnv.Jobs().Add("top", 123, 123, jobs.StateStopped, nil, osData)
		code, _, errStr := runCmd(t, reg, wEnv, "bg", nil, "")
		if code == 0 || !strings.Contains(errStr, "not supported on Windows") {
			t.Fatalf("expected Windows bg error, got code=%d err=%q", code, errStr)
		}
	})
}
