package proc

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var sleeperBin string

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "unishell-proc-test-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "MkdirTemp: %v\n", err)
		os.Exit(1)
	}
	name := "unishell-sleeper"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	sleeperBin = filepath.Join(tmp, name)
	build := exec.Command("go", "build", "-o", sleeperBin, "./testdata/sleeper")
	if out, bErr := build.CombinedOutput(); bErr != nil {
		fmt.Fprintf(os.Stderr, "build sleeper: %v\n%s\n", bErr, string(out))
		_ = os.RemoveAll(tmp)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(tmp)
	os.Exit(code)
}

func spawnSleeper(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(sleeperBin)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("Start sleeper: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.Contains(line, "ready") {
		t.Fatalf("sleeper did not signal ready: line=%q err=%v", line, err)
	}
	return cmd
}

func TestListAndKillSpawnedProcess(t *testing.T) {
	cmd := spawnSleeper(t)
	pid := int32(cmd.Process.Pid)

	procs, err := ListProcesses("unishell-sleeper")
	if err != nil {
		t.Fatalf("ListProcesses: %v", err)
	}

	var found *ProcessInfo
	for i := range procs {
		if procs[i].PID == pid {
			found = &procs[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("spawned sleeper pid %d not found in ListProcesses (%d matches)", pid, len(procs))
	}
	if found.Name == "" || found.Name == "?" {
		t.Fatalf("expected non-empty process name, got %q", found.Name)
	}
	if found.MemBytes == 0 {
		t.Fatalf("expected non-zero MemBytes for sleeper pid %d", pid)
	}
	if found.CPUPercent < 0 {
		t.Fatalf("expected non-negative CPUPercent, got %f", found.CPUPercent)
	}

	byName, err := FindProcessesByName("unishell-sleeper")
	if err != nil || len(byName) == 0 {
		t.Fatalf("FindProcessesByName = (%d matches, %v)", len(byName), err)
	}

	if err := KillPID(pid, SigTerm); err != nil {
		t.Fatalf("KillPID(%d): %v", pid, err)
	}
	if err := cmd.Wait(); err == nil && runtime.GOOS != "windows" {
		// On Unix SIGTERM causes non-nil ExitError; on Windows Kill() also causes non-nil ExitError.
		t.Log("sleeper exited")
	}
}

func TestSystemQueries(t *testing.T) {
	disks, err := ListDisks()
	if err != nil || len(disks) == 0 {
		t.Fatalf("ListDisks = (%d, %v)", len(disks), err)
	}
	ifaces, err := ListInterfaces()
	if err != nil || len(ifaces) == 0 {
		t.Fatalf("ListInterfaces = (%d, %v)", len(ifaces), err)
	}
	up, err := GetUptime()
	if err != nil || up.Uptime <= 0 {
		t.Fatalf("GetUptime = (%+v, %v)", up, err)
	}
}
