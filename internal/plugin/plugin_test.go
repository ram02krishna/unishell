package plugin

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var samplePluginPath string

func TestMain(m *testing.M) {
	tmpDir, err := os.MkdirTemp("", "unishell-plugin-test-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "MkdirTemp: %v\n", err)
		os.Exit(1)
	}

	binName := "unishell-hello"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	samplePluginPath = filepath.Join(tmpDir, binName)

	srcDir := filepath.Join("..", "..", "examples", "plugins", "unishell-hello")
	build := exec.Command("go", "build", "-o", samplePluginPath, srcDir)
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to build sample plugin: %v\n%s\n", err, string(out))
		_ = os.RemoveAll(tmpDir)
		os.Exit(1)
	}

	code := m.Run()
	_ = os.RemoveAll(tmpDir)
	os.Exit(code)
}

func TestDiscoverDescribeAndRunPlugin(t *testing.T) {
	pluginDir := filepath.Dir(samplePluginPath)

	items, err := Discover(pluginDir)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(items) != 1 || items[0].Name != "hello" {
		t.Fatalf("Discover = %#v, want [hello]", items)
	}

	found, ok, err := Lookup(pluginDir, "hello")
	if err != nil || !ok || found.Path != samplePluginPath {
		t.Fatalf("Lookup(hello) = (%#v, %t, %v)", found, ok, err)
	}

	info, err := Describe(context.Background(), samplePluginPath)
	if err != nil {
		t.Fatalf("Describe: %v", err)
	}
	if info.Name != "hello" || info.Version == "" {
		t.Fatalf("unexpected PluginInfo: %#v", info)
	}

	res, err := Run(context.Background(), samplePluginPath, RunRequest{
		Args:  []string{"--upper", "UniShell"},
		Stdin: "piped-data",
		Env: map[string]string{
			"UNISHELL_OS": runtime.GOOS,
			"API_TOKEN":   "do-not-leak",
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0", res.ExitCode)
	}
	if !strings.Contains(res.Stdout, "HELLO FROM PLUGIN, UNISHELL!") || !strings.Contains(res.Stdout, "PIPED-DATA") {
		t.Fatalf("unexpected stdout: %q", res.Stdout)
	}

	failRes, err := Run(context.Background(), samplePluginPath, RunRequest{
		Args: []string{"--exit", "7", "oops"},
	})
	if err != nil {
		t.Fatalf("Run failRes: %v", err)
	}
	if failRes.ExitCode != 7 {
		t.Fatalf("failRes.ExitCode = %d, want 7", failRes.ExitCode)
	}

	sanitized := sanitizeEnvMap(map[string]string{
		"PUBLIC_VAR": "ok",
		"SSH_TOKEN":  "secret",
		"DB_PASSWORD": "pw",
	})
	if _, leaked := sanitized["SSH_TOKEN"]; leaked {
		t.Fatal("expected SSH_TOKEN to be stripped")
	}
	if _, leaked := sanitized["DB_PASSWORD"]; leaked {
		t.Fatal("expected DB_PASSWORD to be stripped")
	}
	if sanitized["PUBLIC_VAR"] != "ok" {
		t.Fatal("expected PUBLIC_VAR to remain")
	}
}

func TestDiscoverMissingDir(t *testing.T) {
	items, err := Discover(filepath.Join(t.TempDir(), "does-not-exist"))
	if err != nil || len(items) != 0 {
		t.Fatalf("Discover missing = (%#v, %v), want empty nil", items, err)
	}
}
