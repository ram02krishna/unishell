package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/executor"
)

func readGoldenFile(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "examples", rel))
	if err != nil {
		t.Fatalf("read golden %s: %v", rel, err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

func TestExampleScriptsGolden(t *testing.T) {
	examplesDir := filepath.Join("..", "..", "examples")

	t.Run("01_control_flow.ush", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := runCLI(context.Background(), []string{filepath.Join(examplesDir, "01_control_flow.ush")}, "", "", strings.NewReader(""), &out, &errBuf, true)
		if code != 0 || errBuf.Len() != 0 {
			t.Fatalf("code=%d stderr=%q", code, errBuf.String())
		}
		got := strings.ReplaceAll(out.String(), "\r\n", "\n")
		want := readGoldenFile(t, "01_control_flow.golden")
		if got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("02_functions_and_tests.ush", func(t *testing.T) {
		workDir := t.TempDir()
		var out, errBuf bytes.Buffer
		code := runCLI(context.Background(), []string{filepath.Join(examplesDir, "02_functions_and_tests.ush"), workDir}, "", "", strings.NewReader(""), &out, &errBuf, true)
		if code != 0 || errBuf.Len() != 0 {
			t.Fatalf("code=%d stderr=%q", code, errBuf.String())
		}
		got := strings.ReplaceAll(out.String(), "\r\n", "\n")
		want := readGoldenFile(t, "02_functions_and_tests.golden")
		if got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("03_cross_platform_os.ush on host OS", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := runCLI(context.Background(), []string{
			filepath.Join(examplesDir, "03_cross_platform_os.ush"),
			"alpha",
			"beta gamma",
		}, "", "", strings.NewReader(""), &out, &errBuf, true)
		if code != 0 || errBuf.Len() != 0 {
			t.Fatalf("code=%d stderr=%q", code, errBuf.String())
		}
		got := strings.ReplaceAll(out.String(), "\r\n", "\n")
		want := readGoldenFile(t, "03_cross_platform_os."+runtime.GOOS+".golden")
		if got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	for _, targetOS := range []string{"linux", "darwin", "windows"} {
		t.Run("03_cross_platform_os.ush explicit "+targetOS, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			ex := executor.New(builtins.NewDefaultRegistry(), builtins.NewEnv(map[string]string{
				"UNISHELL_OS": targetOS,
			}))
			code := executor.RunScriptFile(
				context.Background(),
				ex,
				filepath.Join(examplesDir, "03_cross_platform_os.ush"),
				[]string{"alpha", "beta gamma"},
				builtins.IO{In: strings.NewReader(""), Out: &out, Err: &errBuf},
			)
			if code != 0 || errBuf.Len() != 0 {
				t.Fatalf("code=%d stderr=%q", code, errBuf.String())
			}
			got := strings.ReplaceAll(out.String(), "\r\n", "\n")
			want := readGoldenFile(t, "03_cross_platform_os."+targetOS+".golden")
			if got != want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestCLIStartupRCLoading(t *testing.T) {
	homeDir := t.TempDir()
	rcPath := filepath.Join(homeDir, ".unishrc")
	rc := "alias hi='echo from_rc'\nexport RC_LOADED=yes\ndialect bash\n"
	if err := os.WriteFile(rcPath, []byte(rc), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	var out, errBuf bytes.Buffer
	code := runCLI(
		context.Background(),
		nil,
		homeDir,
		"",
		strings.NewReader("hi $RC_LOADED\ndialect\n"),
		&out,
		&errBuf,
		true,
	)
	if code != 0 || errBuf.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, errBuf.String())
	}
	got := strings.ReplaceAll(out.String(), "\r\n", "\n")
	want := "dialect: bash\nfrom_rc yes\ndialect: bash\n"
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}
