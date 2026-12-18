package executor

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/dialect"
	"github.com/ram02krishna/unishell/internal/translate"
)

func TestDetectDestructive(t *testing.T) {
	home := filepath.Join(t.TempDir(), "testuser")
	env := builtins.NewEnv(map[string]string{
		"HOME":        home,
		"USERPROFILE": home,
	})

	tests := []struct {
		name            string
		dialect         dialect.Dialect
		args            []string
		wantDestructive bool
	}{
		// Destructive commands (must trigger)
		{name: "01 rm -rf root", dialect: dialect.Bash, args: []string{"rm", "-rf", "/"}, wantDestructive: true},
		{name: "02 rm -rf root glob", dialect: dialect.Bash, args: []string{"rm", "-rf", "/*"}, wantDestructive: true},
		{name: "03 rm -fr tilde", dialect: dialect.Bash, args: []string{"rm", "-fr", "~"}, wantDestructive: true},
		{name: "04 rm -rf $HOME literal", dialect: dialect.Bash, args: []string{"rm", "-rf", "$HOME"}, wantDestructive: true},
		{name: "05 rm -rf resolved home dir", dialect: dialect.Bash, args: []string{"rm", "-rf", home}, wantDestructive: true},
		{name: "06 rm -rf /Users", dialect: dialect.Mac, args: []string{"rm", "-rf", "/Users"}, wantDestructive: true},
		{name: "07 rm -rf Windows C drive root", dialect: dialect.Bash, args: []string{"rm", "-rf", `C:\`}, wantDestructive: true},
		{name: "08 sudo rm -rf local path", dialect: dialect.Bash, args: []string{"sudo", "rm", "-rf", "/tmp/anything"}, wantDestructive: true},
		{name: "09 sudo rm -rf root", dialect: dialect.Mac, args: []string{"sudo", "rm", "-rf", "/"}, wantDestructive: true},
		{name: "10 cmd del /s /q C:\\", dialect: dialect.Cmd, args: []string{"del", "/s", "/q", `C:\`}, wantDestructive: true},
		{name: "11 cmd del /s /q home", dialect: dialect.Cmd, args: []string{"del", "/s", "/q", "%USERPROFILE%"}, wantDestructive: true},
		{name: "12 cmd rd /s /q D:\\", dialect: dialect.Cmd, args: []string{"rd", "/s", "/q", `D:\`}, wantDestructive: true},
		{name: "13 PowerShell Remove-Item C:\\", dialect: dialect.PowerShell, args: []string{"Remove-Item", "-Recurse", "-Force", `C:\`}, wantDestructive: true},
		{name: "14 PowerShell Remove-Item ~", dialect: dialect.PowerShell, args: []string{"Remove-Item", "-Recurse", "-Force", "~"}, wantDestructive: true},
		{name: "15 PowerShell ri short alias home", dialect: dialect.PowerShell, args: []string{"ri", "-r", "-fo", home}, wantDestructive: true},
		{name: "16 macOS diskutil eraseDisk", dialect: dialect.Mac, args: []string{"diskutil", "eraseDisk", "APFS", "Test", "disk2"}, wantDestructive: true},
		{name: "17 macOS diskutil apfs deleteContainer", dialect: dialect.Mac, args: []string{"diskutil", "apfs", "deleteContainer", "disk3"}, wantDestructive: true},
		{name: "18 macOS tmutil delete", dialect: dialect.Mac, args: []string{"tmutil", "delete", "/Volumes/Backup"}, wantDestructive: true},
		{name: "19 Linux mkfs.ext4", dialect: dialect.Bash, args: []string{"mkfs.ext4", "/dev/sda1"}, wantDestructive: true},
		{name: "20 dd to block device", dialect: dialect.Bash, args: []string{"dd", "if=/dev/zero", "of=/dev/sda"}, wantDestructive: true},
		{name: "21 Windows format C:", dialect: dialect.Cmd, args: []string{"format", "C:"}, wantDestructive: true},

		// Safe commands (must NOT trigger false positives)
		{name: "22 rm -rf local build dir", dialect: dialect.Bash, args: []string{"rm", "-rf", "./build"}, wantDestructive: false},
		{name: "23 rm -rf /tmp/subdir", dialect: dialect.Bash, args: []string{"rm", "-rf", "/tmp/unishell-scratch"}, wantDestructive: false},
		{name: "24 del /s /q local folder", dialect: dialect.Cmd, args: []string{"del", "/s", "/q", `.\dist`}, wantDestructive: false},
		{name: "25 PowerShell Remove-Item local dir", dialect: dialect.PowerShell, args: []string{"Remove-Item", "-Recurse", "-Force", "./target"}, wantDestructive: false},
		{name: "26 macOS diskutil list is read-only", dialect: dialect.Mac, args: []string{"diskutil", "list"}, wantDestructive: false},
		{name: "27 macOS tmutil listbackups is read-only", dialect: dialect.Mac, args: []string{"tmutil", "listbackups"}, wantDestructive: false},
	}

	if len(tests) < 20 {
		t.Fatalf("expected at least 20 safety test cases, got %d", len(tests))
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inv, _ := translate.Translate(tc.dialect, tc.args)
			res := DetectDestructive(tc.args, inv, env)
			if res.Destructive != tc.wantDestructive {
				t.Fatalf("DetectDestructive(%v) = %+v, want %t", tc.args, res, tc.wantDestructive)
			}
		})
	}
}

func TestSafetyConfirmationAndConfigToggle(t *testing.T) {
	dir := t.TempDir()
	fakeHome := filepath.Join(dir, "fakehome")
	keepFile := filepath.Join(fakeHome, "important.txt")
	if err := os.MkdirAll(fakeHome, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(keepFile, []byte("precious\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	ex, _ := newTestExecutor(t, map[string]string{"HOME": fakeHome})

	// Abort on "n"
	var out, errBuf bytes.Buffer
	code, err := ex.Eval(context.Background(), `rm -rf "`+filepath.ToSlash(fakeHome)+`"`, builtins.IO{
		In:  strings.NewReader("n\n"),
		Out: &out,
		Err: &errBuf,
	})
	if err != nil {
		t.Fatalf("Eval error: %v", err)
	}
	if code == 0 {
		t.Fatal("expected destructive command to abort cleanly on 'n'")
	}
	if !strings.Contains(errBuf.String(), "WARNING") {
		t.Fatalf("expected safety warning in stderr, got %q", errBuf.String())
	}
	if _, statErr := os.Stat(keepFile); statErr != nil {
		t.Fatalf("keepFile should still exist after abort: %v", statErr)
	}

	// Disable safety via `safety off` and delete target without prompt
	out.Reset()
	errBuf.Reset()
	code, err = ex.Eval(context.Background(), "safety off", builtins.IO{
		In:  strings.NewReader(""),
		Out: &out,
		Err: &errBuf,
	})
	if err != nil || code != 0 || ex.Env.SafeMode() {
		t.Fatalf("safety off failed: code=%d err=%v safeMode=%t", code, err, ex.Env.SafeMode())
	}

	out.Reset()
	errBuf.Reset()
	code, err = ex.Eval(context.Background(), `rm -rf "`+filepath.ToSlash(fakeHome)+`"`, builtins.IO{
		In:  strings.NewReader(""),
		Out: &out,
		Err: &errBuf,
	})
	if err != nil || code != 0 {
		t.Fatalf("expected execution when SafeMode disabled: code=%d err=%v stderr=%q", code, err, errBuf.String())
	}
	if _, statErr := os.Stat(fakeHome); !os.IsNotExist(statErr) {
		t.Fatalf("expected fakeHome removed when SafeMode disabled")
	}
}
