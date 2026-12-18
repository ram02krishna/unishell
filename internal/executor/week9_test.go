package executor

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ram02krishna/unishell/internal/builtins"
)

func TestExecuteWeek9Scripting(t *testing.T) {
	t.Run("control flow if elif else for while and assignments", func(t *testing.T) {
		ex, _ := newTestExecutor(t, nil)
		script := `
sum=0
for n in 2 4 6; do
  if [ "$n" -eq 4 ]; then
    echo "skip=$n"
  elif [ "$n" -gt 4 ]; then
    echo "big=$n"
  else
    echo "small=$n"
  fi
  sum=$((sum + n))
done
echo "sum=$sum"

i=0
while [ $i -lt 3 ]; do
  echo "w=$i"
  i=$((i + 1))
done
`
		var out, errBuf bytes.Buffer
		code, err := ex.Eval(context.Background(), script, builtins.IO{
			In:  strings.NewReader(""),
			Out: &out,
			Err: &errBuf,
		})
		if err != nil {
			t.Fatalf("Eval error: %v", err)
		}
		if code != 0 || errBuf.Len() != 0 {
			t.Fatalf("code=%d err=%q", code, errBuf.String())
		}
		want := "small=2\nskip=4\nbig=6\nsum=12\nw=0\nw=1\nw=2\n"
		if out.String() != want {
			t.Fatalf("got:\n%s\nwant:\n%s", out.String(), want)
		}
	})

	t.Run("functions local scope recursion and return", func(t *testing.T) {
		ex, _ := newTestExecutor(t, nil)
		script := `
val="global"
add_pair() {
  local val=$(( $1 + $2 ))
  echo "inner=$val"
  if [ $val -gt 5 ]; then
    return 4
  fi
  return 0
}

add_pair 1 2
echo "r1=$? val=$val"
add_pair 4 5
echo "r2=$? val=$val"
`
		var out, errBuf bytes.Buffer
		code, err := ex.Eval(context.Background(), script, builtins.IO{
			In:  strings.NewReader(""),
			Out: &out,
			Err: &errBuf,
		})
		if err != nil || code != 0 || errBuf.Len() != 0 {
			t.Fatalf("code=%d err=%v stderr=%q", code, err, errBuf.String())
		}
		want := "inner=3\nr1=0 val=global\ninner=9\nr2=4 val=global\n"
		if out.String() != want {
			t.Fatalf("got:\n%s\nwant:\n%s", out.String(), want)
		}
	})

	t.Run("aliases expand cleanly without self-recursion loop", func(t *testing.T) {
		ex, _ := newTestExecutor(t, nil)
		var out, errBuf bytes.Buffer
		code, err := ex.Eval(context.Background(), `alias say="echo hi"; say world`, builtins.IO{
			In:  strings.NewReader(""),
			Out: &out,
			Err: &errBuf,
		})
		if err != nil || code != 0 {
			t.Fatalf("alias failed: code=%d err=%v stderr=%q", code, err, errBuf.String())
		}
		if out.String() != "hi world\n" {
			t.Fatalf("got %q, want %q", out.String(), "hi world\n")
		}
	})

	t.Run("RunScriptFile runs shebang script with positional args and UNISHELL_OS", func(t *testing.T) {
		ex, workDir := newTestExecutor(t, nil)
		scriptPath := filepath.Join(workDir, "hello.ush")
		content := "#!/usr/bin/env unishell\necho \"$UNISHELL_OS|$#|arg1=$1|arg2=$2\"\nexit 9\n"
		if err := os.WriteFile(scriptPath, []byte(content), 0o755); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		var out, errBuf bytes.Buffer
		code := RunScriptFile(context.Background(), ex, scriptPath, []string{"first", "two words"}, builtins.IO{
			In:  strings.NewReader(""),
			Out: &out,
			Err: &errBuf,
		})
		if code != 9 {
			t.Fatalf("exit code = %d, want 9 (stderr=%q)", code, errBuf.String())
		}
		want := runtime.GOOS + "|2|arg1=first|arg2=two words\n"
		if out.String() != want {
			t.Fatalf("got %q, want %q", out.String(), want)
		}
	})

	t.Run("LoadStartupRC loads .unishrc settings cleanly", func(t *testing.T) {
		ex, homeDir := newTestExecutor(t, nil)
		rcPath := filepath.Join(homeDir, ".unishrc")
		rcBody := "alias say='echo ready'\nexport GREETING=namaste\nexport UNISHELL_PROMPT='{cwd}$ '\ndialect bash\n"
		if err := os.WriteFile(rcPath, []byte(rcBody), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		var out, errBuf bytes.Buffer
		loaded, err := LoadStartupRC(context.Background(), ex, homeDir, "", builtins.IO{
			In:  strings.NewReader(""),
			Out: &out,
			Err: &errBuf,
		})
		if err != nil || !loaded {
			t.Fatalf("LoadStartupRC loaded=%t err=%v", loaded, err)
		}
		if g, _ := ex.Env.Get("GREETING"); g != "namaste" {
			t.Fatalf("GREETING = %q, want namaste", g)
		}
		if p, _ := ex.Env.Get("UNISHELL_PROMPT"); p != "{cwd}$ " {
			t.Fatalf("UNISHELL_PROMPT = %q", p)
		}
		if ex.Env.RawDialect() != "bash" {
			t.Fatalf("dialect = %q, want bash", ex.Env.RawDialect())
		}
	})
}
