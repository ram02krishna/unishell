package builtins

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeLargeBenchmarkFile(b *testing.B, lines int) (string, int64) {
	b.Helper()
	dir := b.TempDir()
	path := filepath.Join(dir, "large.txt")
	var sb strings.Builder
	sb.Grow(lines * 64)
	for i := 0; i < lines; i++ {
		if i%20 == 0 {
			sb.WriteString("2026-12-18 ERROR worker timeout on shard-04 retry=3\n")
		} else {
			sb.WriteString("2026-12-18 INFO request completed status=200 latency=12ms\n")
		}
	}
	content := sb.String()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		b.Fatalf("WriteFile: %v", err)
	}
	return path, int64(len(content))
}

func BenchmarkBuiltinCatLargeFile(b *testing.B) {
	path, size := makeLargeBenchmarkFile(b, 40000)
	reg := NewDefaultRegistry()
	env := NewEnv(nil)
	cmd, _ := reg.Lookup("cat")
	inv := Invocation{Cmd: "cat", Args: []string{path}}
	streams := IO{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}

	b.SetBytes(size)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if code := cmd.Run(context.Background(), env, inv, streams); code != 0 {
			b.Fatalf("cat exit code = %d", code)
		}
	}
}

func BenchmarkBuiltinGrepLargeFile(b *testing.B) {
	path, size := makeLargeBenchmarkFile(b, 40000)
	reg := NewDefaultRegistry()
	env := NewEnv(nil)
	cmd, _ := reg.Lookup("grep")
	inv := Invocation{Cmd: "grep", Args: []string{"-n", "ERROR", path}}
	streams := IO{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}

	b.SetBytes(size)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if code := cmd.Run(context.Background(), env, inv, streams); code != 0 {
			b.Fatalf("grep exit code = %d", code)
		}
	}
}

func BenchmarkBuiltinWCLargeFile(b *testing.B) {
	path, size := makeLargeBenchmarkFile(b, 40000)
	reg := NewDefaultRegistry()
	env := NewEnv(nil)
	cmd, _ := reg.Lookup("wc")
	inv := Invocation{Cmd: "wc", Args: []string{path}}
	var out bytes.Buffer
	streams := IO{In: strings.NewReader(""), Out: &out, Err: io.Discard}

	b.SetBytes(size)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out.Reset()
		if code := cmd.Run(context.Background(), env, inv, streams); code != 0 {
			b.Fatalf("wc exit code = %d", code)
		}
	}
}
