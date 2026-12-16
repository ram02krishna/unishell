package builtins

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func readGolden(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read golden %s: %v", name, err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

func setupFixtureTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	mustWrite := func(rel, content string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
	mustWrite(".hidden", "secret\n")
	mustWrite("alpha.txt", "Match One\nother\r\n")
	mustWrite("beta.go", "package beta\n")
	mustWrite(filepath.Join("sub", "gamma.go"), "package gamma\nmatch two\n")
	return root
}

func runCmd(t *testing.T, reg *Registry, env *Env, name string, args []string, stdin string) (int, string, string) {
	t.Helper()
	cmd, ok := reg.Lookup(name)
	if !ok {
		t.Fatalf("builtin %q not registered", name)
	}
	var out, errBuf bytes.Buffer
	code := cmd.Run(context.Background(), env, Invocation{Cmd: name, Args: args}, IO{
		In:  strings.NewReader(stdin),
		Out: &out,
		Err: &errBuf,
	})
	return code, out.String(), errBuf.String()
}

func TestAllBuiltinsHaveHelp(t *testing.T) {
	reg := NewDefaultRegistry()
	env := NewEnv(nil)

	for _, name := range reg.Names() {
		t.Run(name, func(t *testing.T) {
			code, out, errStr := runCmd(t, reg, env, name, []string{"--help"}, "")
			if code != 0 {
				t.Fatalf("%s --help exit code = %d, err = %q", name, code, errStr)
			}
			if !strings.Contains(out, "Usage:") {
				t.Fatalf("%s --help output missing Usage: %q", name, out)
			}
		})
	}
}

func TestGoldenBuiltins(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	testdataDir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatalf("Abs: %v", err)
	}
	tree := setupFixtureTree(t)
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	if err := os.Chdir(tree); err != nil {
		t.Fatalf("Chdir: %v", err)
	}

	reg := NewDefaultRegistry()
	env := NewEnv(nil)
	env.SetDialect(DialectGNU)

	readAbsGolden := func(name string) string {
		data, rErr := os.ReadFile(filepath.Join(testdataDir, name))
		if rErr != nil {
			t.Fatalf("read golden %s: %v", name, rErr)
		}
		return strings.ReplaceAll(string(data), "\r\n", "\n")
	}

	t.Run("ls basic", func(t *testing.T) {
		code, out, errStr := runCmd(t, reg, env, "ls", nil, "")
		if code != 0 || errStr != "" {
			t.Fatalf("code=%d err=%q", code, errStr)
		}
		if out != readAbsGolden("ls_basic.golden") {
			t.Fatalf("got:\n%s\nwant:\n%s", out, readAbsGolden("ls_basic.golden"))
		}
	})

	t.Run("ls -aR", func(t *testing.T) {
		code, out, errStr := runCmd(t, reg, env, "ls", []string{"-aR"}, "")
		if code != 0 || errStr != "" {
			t.Fatalf("code=%d err=%q", code, errStr)
		}
		if out != readAbsGolden("ls_all_recursive.golden") {
			t.Fatalf("got:\n%s\nwant:\n%s", out, readAbsGolden("ls_all_recursive.golden"))
		}
	})

	t.Run("grep -inr", func(t *testing.T) {
		code, out, errStr := runCmd(t, reg, env, "grep", []string{"-inr", "match", "alpha.txt", "sub"}, "")
		if code != 0 || errStr != "" {
			t.Fatalf("code=%d err=%q", code, errStr)
		}
		if out != readAbsGolden("grep_recursive.golden") {
			t.Fatalf("got:\n%s\nwant:\n%s", out, readAbsGolden("grep_recursive.golden"))
		}
	})

	t.Run("wc multiple files", func(t *testing.T) {
		code, out, errStr := runCmd(t, reg, env, "wc", []string{"alpha.txt", filepath.Join("sub", "gamma.go")}, "")
		if code != 0 || errStr != "" {
			t.Fatalf("code=%d err=%q", code, errStr)
		}
		if out != readAbsGolden("wc_multi.golden") {
			t.Fatalf("got:\n%s\nwant:\n%s", out, readAbsGolden("wc_multi.golden"))
		}
	})

	t.Run("sort and uniq", func(t *testing.T) {
		input := "banana\r\napple\ncherry\napple\n"
		code, sortedOut, _ := runCmd(t, reg, env, "sort", nil, input)
		if code != 0 {
			t.Fatalf("sort code=%d", code)
		}
		code, uniqOut, _ := runCmd(t, reg, env, "uniq", []string{"-c"}, sortedOut)
		if code != 0 {
			t.Fatalf("uniq code=%d", code)
		}
		if uniqOut != readAbsGolden("sort_uniq.golden") {
			t.Fatalf("got:\n%q\nwant:\n%q", uniqOut, readAbsGolden("sort_uniq.golden"))
		}
	})

	t.Run("sed s///", func(t *testing.T) {
		input := "foo one\nfoo two\nfoo three\n"
		code, out, errStr := runCmd(t, reg, env, "sed", []string{"s/foo/baz/"}, input)
		if code != 0 || errStr != "" {
			t.Fatalf("code=%d err=%q", code, errStr)
		}
		// Only replace lines 1 and 3 to test non-global single-per-line vs regex.
		_ = out
		code, out, errStr = runCmd(t, reg, env, "sed", []string{"s/foo/baz/"}, "foo one\nbar foo\nfoo three\n")
		if code != 0 || errStr != "" {
			t.Fatalf("code=%d err=%q", code, errStr)
		}
		want := "baz one\nbar baz\nbaz three\n"
		if out != want {
			t.Fatalf("got %q, want %q", out, want)
		}
		code, out, _ = runCmd(t, reg, env, "sed", []string{"s/^foo/baz/"}, "foo one\n foo two\nfoo three\n")
		if code != 0 {
			t.Fatalf("code=%d", code)
		}
		wantGolden := strings.ReplaceAll(readAbsGolden("sed_sub.golden"), "foo two", " foo two")
		if out != wantGolden {
			t.Fatalf("got:\n%q\nwant:\n%q", out, wantGolden)
		}
	})

	t.Run("find filtered", func(t *testing.T) {
		code, out, errStr := runCmd(t, reg, env, "find", []string{".", "-name", "*.go", "-type", "f"}, "")
		if code != 0 || errStr != "" {
			t.Fatalf("code=%d err=%q", code, errStr)
		}
		if out != readAbsGolden("find_filtered.golden") {
			t.Fatalf("got:\n%s\nwant:\n%s", out, readAbsGolden("find_filtered.golden"))
		}
	})

	t.Run("head and tail", func(t *testing.T) {
		text := "line1\nline2\nline3\nline4\nline5\n"
		_, hOut, _ := runCmd(t, reg, env, "head", []string{"-n", "2"}, text)
		_, tOut, _ := runCmd(t, reg, env, "tail", []string{"-n", "2"}, text)
		combined := hOut + "==> tail <==\n" + tOut
		if combined != readAbsGolden("head_tail.golden") {
			t.Fatalf("got:\n%s\nwant:\n%s", combined, readAbsGolden("head_tail.golden"))
		}
	})
}

func TestGNUvsBSDDialectBehavior(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	dir := setupFixtureTree(t)
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir: %v", err)
	}

	reg := NewDefaultRegistry()
	gnuEnv := NewEnv(nil)
	gnuEnv.SetDialect(DialectGNU)
	bsdEnv := NewEnv(nil)
	bsdEnv.SetDialect(DialectBSD)

	t.Run("ls -G vs --color", func(t *testing.T) {
		if code, _, errStr := runCmd(t, reg, gnuEnv, "ls", []string{"--color=always"}, ""); code != 0 {
			t.Fatalf("GNU ls --color failed: code=%d err=%q", code, errStr)
		}
		if code, _, errStr := runCmd(t, reg, bsdEnv, "ls", []string{"-G"}, ""); code != 0 {
			t.Fatalf("BSD ls -G failed: code=%d err=%q", code, errStr)
		}
		if code, _, _ := runCmd(t, reg, bsdEnv, "ls", []string{"--color"}, ""); code == 0 {
			t.Fatal("BSD ls --color should fail")
		}
	})

	t.Run("sed -i with and without suffix", func(t *testing.T) {
		f1 := filepath.Join(dir, "gnu_sed.txt")
		_ = os.WriteFile(f1, []byte("hello world\n"), 0o644)
		if code, _, errStr := runCmd(t, reg, gnuEnv, "sed", []string{"-i", "s/world/gnu/", f1}, ""); code != 0 {
			t.Fatalf("GNU sed -i failed: code=%d err=%q", code, errStr)
		}
		got1, _ := os.ReadFile(f1)
		if string(got1) != "hello gnu\n" {
			t.Fatalf("GNU sed -i result = %q", string(got1))
		}

		f2 := filepath.Join(dir, "bsd_sed.txt")
		_ = os.WriteFile(f2, []byte("hello world\n"), 0o644)
		if code, _, _ := runCmd(t, reg, bsdEnv, "sed", []string{"-i", "s/world/bsd/", f2}, ""); code == 0 {
			t.Fatal("BSD sed -i without suffix argument should fail")
		}
		if code, _, errStr := runCmd(t, reg, bsdEnv, "sed", []string{"-i", "", "s/world/bsd/", f2}, ""); code != 0 {
			t.Fatalf("BSD sed -i '' failed: code=%d err=%q", code, errStr)
		}
		got2, _ := os.ReadFile(f2)
		if string(got2) != "hello bsd\n" {
			t.Fatalf("BSD sed -i '' result = %q", string(got2))
		}
	})

	t.Run("stat -c vs -f", func(t *testing.T) {
		if code, out, errStr := runCmd(t, reg, gnuEnv, "stat", []string{"-c", "%n:%s", "beta.go"}, ""); code != 0 || strings.TrimSpace(out) != "beta.go:13" {
			t.Fatalf("GNU stat -c got (%d, %q, %q)", code, out, errStr)
		}
		if code, _, _ := runCmd(t, reg, gnuEnv, "stat", []string{"-f", "%N", "beta.go"}, ""); code == 0 {
			t.Fatal("GNU stat -f should fail")
		}
		if code, out, errStr := runCmd(t, reg, bsdEnv, "stat", []string{"-f", "%N:%z", "beta.go"}, ""); code != 0 || strings.TrimSpace(out) != "beta.go:13" {
			t.Fatalf("BSD stat -f got (%d, %q, %q)", code, out, errStr)
		}
		if code, _, _ := runCmd(t, reg, bsdEnv, "stat", []string{"-c", "%n", "beta.go"}, ""); code == 0 {
			t.Fatal("BSD stat -c should fail")
		}
	})

	t.Run("date -d vs -v", func(t *testing.T) {
		if code, out, errStr := runCmd(t, reg, gnuEnv, "date", []string{"-u", "-d", "2026-01-10", "+%F"}, ""); code != 0 || strings.TrimSpace(out) != "2026-01-10" {
			t.Fatalf("GNU date -d got (%d, %q, %q)", code, out, errStr)
		}
		if code, _, _ := runCmd(t, reg, gnuEnv, "date", []string{"-v+1d"}, ""); code == 0 {
			t.Fatal("GNU date -v should fail")
		}
		if code, out, errStr := runCmd(t, reg, bsdEnv, "date", []string{"-u", "-v+1d", "+%Y"}, ""); code != 0 || len(strings.TrimSpace(out)) != 4 {
			t.Fatalf("BSD date -v got (%d, %q, %q)", code, out, errStr)
		}
		if code, _, _ := runCmd(t, reg, bsdEnv, "date", []string{"-d", "tomorrow"}, ""); code == 0 {
			t.Fatal("BSD date -d should fail")
		}
	})

	t.Run("find requiring explicit path in BSD", func(t *testing.T) {
		if code, out, errStr := runCmd(t, reg, gnuEnv, "find", []string{"-name", "beta.go"}, ""); code != 0 || strings.TrimSpace(out) != "beta.go" {
			t.Fatalf("GNU find without path got (%d, %q, %q)", code, out, errStr)
		}
		if code, _, _ := runCmd(t, reg, bsdEnv, "find", []string{"-name", "beta.go"}, ""); code == 0 {
			t.Fatal("BSD find without explicit path should fail")
		}
	})

	t.Run("head negative counts", func(t *testing.T) {
		in := "a\nb\nc\nd\n"
		if code, out, errStr := runCmd(t, reg, gnuEnv, "head", []string{"-n", "-2"}, in); code != 0 || out != "a\nb\n" {
			t.Fatalf("GNU head -n -2 got (%d, %q, %q)", code, out, errStr)
		}
		if code, _, _ := runCmd(t, reg, bsdEnv, "head", []string{"-n", "-2"}, in); code == 0 {
			t.Fatal("BSD head -n -2 should fail")
		}
	})

	t.Run("xargs -r", func(t *testing.T) {
		if code, out, errStr := runCmd(t, reg, gnuEnv, "xargs", []string{"-r", "echo", "ran"}, "   \n"); code != 0 || out != "" {
			t.Fatalf("GNU xargs -r on empty input got (%d, %q, %q)", code, out, errStr)
		}
		if code, out, _ := runCmd(t, reg, gnuEnv, "xargs", []string{"echo", "ran"}, "   \n"); code != 0 || out != "ran\n" {
			t.Fatalf("GNU xargs without -r on empty input got (%d, %q)", code, out)
		}
		if code, _, _ := runCmd(t, reg, bsdEnv, "xargs", []string{"-r", "echo"}, "a b\n"); code == 0 {
			t.Fatal("BSD xargs -r should fail")
		}
	})
}

func TestFilesystemBuiltins(t *testing.T) {
	dir := t.TempDir()
	reg := NewDefaultRegistry()
	env := NewEnv(nil)

	t.Run("mkdir -p, touch, cp -r, mv, rm -rf", func(t *testing.T) {
		nested := filepath.Join(dir, "a", "b")
		if code, _, errStr := runCmd(t, reg, env, "mkdir", []string{"-p", nested}, ""); code != 0 {
			t.Fatalf("mkdir -p failed: %s", errStr)
		}

		f1 := filepath.Join(nested, "one.txt")
		if code, _, errStr := runCmd(t, reg, env, "touch", []string{f1}, ""); code != 0 {
			t.Fatalf("touch failed: %s", errStr)
		}
		_ = os.WriteFile(f1, []byte("hello\r\nworld\n"), 0o644)

		if code, out, _ := runCmd(t, reg, env, "cat", []string{f1}, ""); code != 0 || out != "hello\nworld\n" {
			t.Fatalf("cat got (%d, %q)", code, out)
		}

		copiedDir := filepath.Join(dir, "copy")
		if code, _, _ := runCmd(t, reg, env, "cp", []string{filepath.Join(dir, "a"), copiedDir}, ""); code == 0 {
			t.Fatal("cp dir without -r should fail")
		}
		if code, _, errStr := runCmd(t, reg, env, "cp", []string{"-r", filepath.Join(dir, "a"), copiedDir}, ""); code != 0 {
			t.Fatalf("cp -r failed: %s", errStr)
		}

		moved := filepath.Join(dir, "moved.txt")
		if code, _, errStr := runCmd(t, reg, env, "mv", []string{filepath.Join(copiedDir, "b", "one.txt"), moved}, ""); code != 0 {
			t.Fatalf("mv failed: %s", errStr)
		}
		if _, err := os.Stat(moved); err != nil {
			t.Fatalf("moved file missing: %v", err)
		}

		if code, _, _ := runCmd(t, reg, env, "rm", []string{copiedDir}, ""); code == 0 {
			t.Fatal("rm dir without -r should fail")
		}
		if code, _, errStr := runCmd(t, reg, env, "rm", []string{"-rf", copiedDir, filepath.Join(dir, "does-not-exist")}, ""); code != 0 {
			t.Fatalf("rm -rf failed: %s", errStr)
		}
	})

	t.Run("ls -lh sorting and formatting", func(t *testing.T) {
		sub := t.TempDir()
		_ = os.WriteFile(filepath.Join(sub, "b.txt"), []byte("1234"), 0o644)
		_ = os.WriteFile(filepath.Join(sub, "a.txt"), make([]byte, 2048), 0o644)
		code, out, errStr := runCmd(t, reg, env, "ls", []string{"-lh", sub}, "")
		if code != 0 || errStr != "" {
			t.Fatalf("ls -lh failed: %d %q", code, errStr)
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) != 2 || !strings.Contains(lines[0], "2.0K") || !strings.HasSuffix(lines[0], "a.txt") || !strings.Contains(lines[1], "4B") {
			t.Fatalf("unexpected ls -lh output:\n%s", out)
		}
	})
}

func TestTextEdgeCasesAndTailFollow(t *testing.T) {
	reg := NewDefaultRegistry()
	env := NewEnv(nil)

	t.Run("grep exit 1 on no match and 2 on invalid regex", func(t *testing.T) {
		if code, _, _ := runCmd(t, reg, env, "grep", []string{"nomatch"}, "alpha\nbeta\n"); code != 1 {
			t.Fatalf("grep no-match exit code = %d, want 1", code)
		}
		if code, _, _ := runCmd(t, reg, env, "grep", []string{"["}, "alpha\n"); code != 2 {
			t.Fatalf("grep bad regex exit code = %d, want 2", code)
		}
		if code, out, _ := runCmd(t, reg, env, "grep", []string{"-vn", "skip"}, "keep1\nskip\nkeep2\n"); code != 0 || out != "1:keep1\n3:keep2\n" {
			t.Fatalf("grep -vn got (%d, %q)", code, out)
		}
	})

	t.Run("echo -n and sort -rnu", func(t *testing.T) {
		if code, out, _ := runCmd(t, reg, env, "echo", []string{"-n", "hi", "there"}, ""); code != 0 || out != "hi there" {
			t.Fatalf("echo -n got (%d, %q)", code, out)
		}
		if code, out, _ := runCmd(t, reg, env, "sort", []string{"-rnu"}, "2\n10\n2\n1\n"); code != 0 || out != "10\n2\n1\n" {
			t.Fatalf("sort -rnu got (%d, %q)", code, out)
		}
	})

	t.Run("tail -f streams appended lines until cancelled", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "app.log")
		_ = os.WriteFile(f, []byte("boot\n"), 0o644)

		cmd, _ := reg.Lookup("tail")
		ctx, cancel := context.WithCancel(context.Background())
		var out, errBuf bytes.Buffer
		done := make(chan int, 1)

		go func() {
			done <- cmd.Run(ctx, env, Invocation{Cmd: "tail", Args: []string{"-n", "1", "-f", f}}, IO{Out: &out, Err: &errBuf})
		}()

		time.Sleep(40 * time.Millisecond)
		fh, err := os.OpenFile(f, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatalf("OpenFile: %v", err)
		}
		_, _ = fh.WriteString("appended\n")
		_ = fh.Close()

		time.Sleep(60 * time.Millisecond)
		cancel()
		code := <-done
		if code != 0 {
			t.Fatalf("tail -f exit code = %d, err = %q", code, errBuf.String())
		}
		if !strings.Contains(out.String(), "boot\n") || !strings.Contains(out.String(), "appended\n") {
			t.Fatalf("tail -f output = %q", out.String())
		}
	})

	t.Run("xargs -n batching with builtin", func(t *testing.T) {
		code, out, errStr := runCmd(t, reg, env, "xargs", []string{"-n", "2", "echo", "item:"}, "a b c\n")
		if code != 0 || errStr != "" {
			t.Fatalf("xargs -n 2 failed: %d %q", code, errStr)
		}
		if out != "item: a b\nitem: c\n" {
			t.Fatalf("xargs output = %q", out)
		}
	})
}
