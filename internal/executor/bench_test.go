package executor

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ram02krishna/unishell/internal/builtins"
)

func BenchmarkPipelineThroughput(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "pipe.txt")
	var sb strings.Builder
	sb.Grow(20000 * 64)
	for i := 0; i < 20000; i++ {
		if i%10 == 0 {
			sb.WriteString("2026-12-18 ERROR pipeline stage timeout\n")
		} else {
			sb.WriteString("2026-12-18 INFO pipeline heartbeat ok\n")
		}
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		b.Fatalf("WriteFile: %v", err)
	}

	ex := New(builtins.NewDefaultRegistry(), builtins.NewEnv(nil))
	ex.InteractiveTTY = false
	script := "cat " + filepath.ToSlash(path) + " | grep ERROR | wc -l"
	var out bytes.Buffer
	streams := builtins.IO{In: strings.NewReader(""), Out: &out, Err: io.Discard}

	b.SetBytes(int64(sb.Len()))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out.Reset()
		code, err := ex.Eval(context.Background(), script, streams)
		if err != nil || code != 0 {
			b.Fatalf("Eval failed: code=%d err=%v", code, err)
		}
	}
}
