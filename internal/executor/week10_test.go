package executor

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ram02krishna/unishell/internal/builtins"
)

func TestExecuteOutOfProcessPluginAndPluginsBuiltin(t *testing.T) {
	pluginDir := t.TempDir()
	binName := "unishell-hello"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	pluginBin := filepath.Join(pluginDir, binName)
	srcDir := filepath.Join("..", "..", "examples", "plugins", "unishell-hello")

	build := exec.Command("go", "build", "-o", pluginBin, srcDir)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("failed to build sample plugin: %v\n%s", err, string(out))
	}

	t.Setenv("UNISHELL_PLUGINS_DIR", pluginDir)

	ex, _ := newTestExecutor(t, map[string]string{
		"SECRET_API_KEY": "should-be-stripped",
	})

	// List discovered plugins via `plugins` builtin.
	var out, errBuf bytes.Buffer
	code, err := ex.Eval(context.Background(), "plugins", builtins.IO{
		In:  strings.NewReader(""),
		Out: &out,
		Err: &errBuf,
	})
	if err != nil || code != 0 || errBuf.Len() != 0 {
		t.Fatalf("plugins builtin failed: code=%d err=%v stderr=%q", code, err, errBuf.String())
	}
	if !strings.Contains(out.String(), "hello\t") {
		t.Fatalf("plugins output missing hello: %q", out.String())
	}

	// Execute `hello` plugin inside a pipeline with stdin forwarded via JSON-RPC.
	out.Reset()
	errBuf.Reset()
	code, err = ex.Eval(context.Background(), `echo world-pipe | hello --upper UniShell`, builtins.IO{
		In:  strings.NewReader(""),
		Out: &out,
		Err: &errBuf,
	})
	if err != nil || code != 0 || errBuf.Len() != 0 {
		t.Fatalf("plugin run failed: code=%d err=%v stderr=%q", code, err, errBuf.String())
	}
	if !strings.Contains(out.String(), "HELLO FROM PLUGIN, UNISHELL!") || !strings.Contains(out.String(), "WORLD-PIPE") {
		t.Fatalf("unexpected plugin output: %q", out.String())
	}
}
