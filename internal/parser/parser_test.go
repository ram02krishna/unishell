package parser

import (
	"strings"
	"testing"

	"github.com/ram02krishna/unishell/internal/lexer"
)

func TestParseTableDriven(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr string
		check   func(t *testing.T, list *List)
	}{
		// --- Valid inputs (30+) ---
		{
			name:  "01 empty input",
			input: "",
			check: func(t *testing.T, l *List) {
				if len(l.Items) != 0 {
					t.Fatalf("got %d items, want 0", len(l.Items))
				}
			},
		},
		{
			name:  "02 whitespace and newlines only",
			input: "  \n\t\n  ",
			check: func(t *testing.T, l *List) {
				if len(l.Items) != 0 {
					t.Fatalf("got %d items, want 0", len(l.Items))
				}
			},
		},
		{
			name:  "03 comment only",
			input: "# just a comment\n   # another",
			check: func(t *testing.T, l *List) {
				if len(l.Items) != 0 {
					t.Fatalf("got %d items, want 0", len(l.Items))
				}
			},
		},
		{
			name:  "04 single word command",
			input: "pwd",
			check: func(t *testing.T, l *List) {
				if len(l.Items) != 1 || len(l.Items[0].Cmd.First.Commands[0].Args) != 1 {
					t.Fatalf("unexpected AST: %s", Format(l))
				}
			},
		},
		{
			name:  "05 simple command with flags and args",
			input: "ls -la /var/log",
			check: func(t *testing.T, l *List) {
				args := l.Items[0].Cmd.First.Commands[0].Args
				if len(args) != 3 || args[1].Raw != "-la" || args[2].Raw != "/var/log" {
					t.Fatalf("unexpected args: %#v", args)
				}
			},
		},
		{
			name:  "06 two stage pipeline",
			input: "cat file.txt | grep error",
			check: func(t *testing.T, l *List) {
				cmds := l.Items[0].Cmd.First.Commands
				if len(cmds) != 2 || cmds[0].Args[0].Raw != "cat" || cmds[1].Args[0].Raw != "grep" {
					t.Fatalf("unexpected pipeline: %s", Format(l))
				}
			},
		},
		{
			name:  "07 multi stage pipeline",
			input: "ls -l | grep go | sort | uniq | wc -l",
			check: func(t *testing.T, l *List) {
				if got := len(l.Items[0].Cmd.First.Commands); got != 5 {
					t.Fatalf("got %d stages, want 5", got)
				}
			},
		},
		{
			name:  "08 multiline pipeline after pipe",
			input: "cat data.txt |\n  grep foo |\n  wc -l",
			check: func(t *testing.T, l *List) {
				if got := len(l.Items[0].Cmd.First.Commands); got != 3 {
					t.Fatalf("got %d stages, want 3", got)
				}
			},
		},
		{
			name:  "09 and-or chain",
			input: "mkdir build && go build ./... || echo failed",
			check: func(t *testing.T, l *List) {
				ao := l.Items[0].Cmd
				if len(ao.Rest) != 2 || ao.Rest[0].Op != "&&" || ao.Rest[1].Op != "||" {
					t.Fatalf("unexpected AndOr: %s", Format(l))
				}
			},
		},
		{
			name:  "10 multiline and-or",
			input: "go vet ./... &&\ngo test ./...",
			check: func(t *testing.T, l *List) {
				if len(l.Items[0].Cmd.Rest) != 1 || l.Items[0].Cmd.Rest[0].Op != "&&" {
					t.Fatalf("unexpected AST: %s", Format(l))
				}
			},
		},
		{
			name:  "11 semicolon list with trailing semicolon",
			input: "cd /tmp; pwd; ls;",
			check: func(t *testing.T, l *List) {
				if len(l.Items) != 3 {
					t.Fatalf("got %d items, want 3", len(l.Items))
				}
			},
		},
		{
			name:  "12 background operator",
			input: "sleep 5 & echo next",
			check: func(t *testing.T, l *List) {
				if len(l.Items) != 2 || !l.Items[0].Background || l.Items[1].Background {
					t.Fatalf("unexpected background flags: %#v", l.Items)
				}
			},
		},
		{
			name:  "13 trailing background operator",
			input: "long_task &",
			check: func(t *testing.T, l *List) {
				if len(l.Items) != 1 || !l.Items[0].Background {
					t.Fatalf("expected single background item")
				}
			},
		},
		{
			name:  "14 newline separated commands",
			input: "echo one\necho two\necho three",
			check: func(t *testing.T, l *List) {
				if len(l.Items) != 3 {
					t.Fatalf("got %d items, want 3", len(l.Items))
				}
			},
		},
		{
			name:  "15 stdout redirect",
			input: "echo hello > out.txt",
			check: func(t *testing.T, l *List) {
				redirs := l.Items[0].Cmd.First.Commands[0].Redirs
				if len(redirs) != 1 || redirs[0].Op != ">" || redirs[0].Target.Raw != "out.txt" {
					t.Fatalf("unexpected redirs: %#v", redirs)
				}
			},
		},
		{
			name:  "16 append redirect",
			input: "echo more >> out.txt",
			check: func(t *testing.T, l *List) {
				redirs := l.Items[0].Cmd.First.Commands[0].Redirs
				if len(redirs) != 1 || redirs[0].Op != ">>" {
					t.Fatalf("unexpected redirs: %#v", redirs)
				}
			},
		},
		{
			name:  "17 stdin redirect",
			input: "wc -l < input.txt",
			check: func(t *testing.T, l *List) {
				redirs := l.Items[0].Cmd.First.Commands[0].Redirs
				if len(redirs) != 1 || redirs[0].Op != "<" {
					t.Fatalf("unexpected redirs: %#v", redirs)
				}
			},
		},
		{
			name:  "18 stderr redirect",
			input: "go test ./... 2> err.log",
			check: func(t *testing.T, l *List) {
				redirs := l.Items[0].Cmd.First.Commands[0].Redirs
				if len(redirs) != 1 || redirs[0].Op != "2>" || redirs[0].Target.Raw != "err.log" {
					t.Fatalf("unexpected redirs: %#v", redirs)
				}
			},
		},
		{
			name:  "19 prefix redirection before command",
			input: "< in.txt grep pattern > out.txt",
			check: func(t *testing.T, l *List) {
				cmd := l.Items[0].Cmd.First.Commands[0]
				if len(cmd.Args) != 2 || len(cmd.Redirs) != 2 {
					t.Fatalf("unexpected simple cmd: %#v", cmd)
				}
			},
		},
		{
			name:  "20 redirection only command",
			input: "> touch.txt",
			check: func(t *testing.T, l *List) {
				cmd := l.Items[0].Cmd.First.Commands[0]
				if len(cmd.Args) != 0 || len(cmd.Redirs) != 1 {
					t.Fatalf("unexpected redir-only cmd: %#v", cmd)
				}
			},
		},
		{
			name:  "21 single quotes keep everything literal",
			input: `echo '$VAR ${HOME} $? | && > * ?'`,
			check: func(t *testing.T, l *List) {
				arg := l.Items[0].Cmd.First.Commands[0].Args[1]
				if len(arg.Parts) != 1 || arg.Parts[0].Kind != lexer.PartSingleQuoted {
					t.Fatalf("expected single quoted part: %#v", arg.Parts)
				}
				if arg.HasGlob() {
					t.Fatal("single-quoted glob must not report HasGlob=true")
				}
			},
		},
		{
			name:  "22 double quotes expand variables but not globs",
			input: `echo "$HOME/*.go $?"`,
			check: func(t *testing.T, l *List) {
				arg := l.Items[0].Cmd.First.Commands[0].Args[1]
				if arg.HasGlob() {
					t.Fatal("double-quoted glob must not report HasGlob=true")
				}
				if arg.Parts[0].Kind != lexer.PartVar || arg.Parts[0].Value != "HOME" || !arg.Parts[0].Quoted {
					t.Fatalf("expected quoted var HOME, got %#v", arg.Parts[0])
				}
				if arg.Parts[2].Kind != lexer.PartVar || arg.Parts[2].Value != "?" {
					t.Fatalf("expected var ?, got %#v", arg.Parts[2])
				}
			},
		},
		{
			name:  "23 unquoted glob kept unexpanded for executor",
			input: "ls *.go cmd/?.go",
			check: func(t *testing.T, l *List) {
				args := l.Items[0].Cmd.First.Commands[0].Args
				if !args[1].HasGlob() || args[1].Parts[0].Value != "*.go" {
					t.Fatalf("expected *.go unexpanded glob, got %#v", args[1])
				}
				if !args[2].HasGlob() || args[2].Parts[0].Value != "cmd/?.go" {
					t.Fatalf("expected cmd/?.go unexpanded glob, got %#v", args[2])
				}
			},
		},
		{
			name:  "24 escaped glob is not a glob",
			input: `echo \* \?`,
			check: func(t *testing.T, l *List) {
				args := l.Items[0].Cmd.First.Commands[0].Args
				if args[1].HasGlob() || args[2].HasGlob() {
					t.Fatal("escaped glob must not report HasGlob=true")
				}
			},
		},
		{
			name:  "25 escaped spaces and operators stay in single arg",
			input: `echo hello\ world\|ok`,
			check: func(t *testing.T, l *List) {
				args := l.Items[0].Cmd.First.Commands[0].Args
				if len(args) != 2 {
					t.Fatalf("got %d args, want 2: %#v", len(args), args)
				}
			},
		},
		{
			name:  "26 tricky nested quotes inside quotes",
			input: `echo "it's ok" 'say "hi"'`,
			check: func(t *testing.T, l *List) {
				args := l.Items[0].Cmd.First.Commands[0].Args
				if len(args) != 3 || args[1].Parts[0].Value != "it's ok" || args[2].Parts[0].Value != `say "hi"` {
					t.Fatalf("unexpected args: %#v", args)
				}
			},
		},
		{
			name:  "27 concatenated quote segments in one arg",
			input: `echo 'a'"b"c$X`,
			check: func(t *testing.T, l *List) {
				args := l.Items[0].Cmd.First.Commands[0].Args
				if len(args) != 2 || len(args[1].Parts) != 4 {
					t.Fatalf("unexpected parts: %#v", args)
				}
			},
		},
		{
			name:  "28 empty quotes preserved as argument",
			input: `grep "" file.txt`,
			check: func(t *testing.T, l *List) {
				args := l.Items[0].Cmd.First.Commands[0].Args
				if len(args) != 3 || args[1].Parts[0].Value != "" {
					t.Fatalf("unexpected args: %#v", args)
				}
			},
		},
		{
			name:  "29 backslash line continuation",
			input: "echo a \\\n  b | wc -c",
			check: func(t *testing.T, l *List) {
				cmds := l.Items[0].Cmd.First.Commands
				if len(cmds) != 2 || len(cmds[0].Args) != 3 {
					t.Fatalf("unexpected AST: %s", Format(l))
				}
			},
		},
		{
			name:  "30 operators without spaces",
			input: "echo a|grep a&&echo b>out.txt",
			check: func(t *testing.T, l *List) {
				ao := l.Items[0].Cmd
				if len(ao.First.Commands) != 2 || len(ao.Rest) != 1 {
					t.Fatalf("unexpected AST: %s", Format(l))
				}
				last := ao.Rest[0].Pipeline.Commands[0]
				if len(last.Redirs) != 1 || last.Redirs[0].Target.Raw != "out.txt" {
					t.Fatalf("unexpected redirs: %#v", last.Redirs)
				}
			},
		},
		{
			name:  "31 comment after pipeline",
			input: "ls | wc -l # count lines",
			check: func(t *testing.T, l *List) {
				if len(l.Items[0].Cmd.First.Commands) != 2 {
					t.Fatalf("unexpected AST: %s", Format(l))
				}
			},
		},
		{
			name:  "32 braced variable inside word",
			input: "echo ${PREFIX}_suffix",
			check: func(t *testing.T, l *List) {
				parts := l.Items[0].Cmd.First.Commands[0].Args[1].Parts
				if len(parts) != 2 || parts[0].Value != "PREFIX" || !parts[0].Braced || parts[1].Value != "_suffix" {
					t.Fatalf("unexpected parts: %#v", parts)
				}
			},
		},

		// --- Error cases (10+) ---
		{
			name:    "33 leading pipe",
			input:   "| cat",
			wantErr: "line 1, column 1",
		},
		{
			name:    "34 trailing pipe",
			input:   "ls |",
			wantErr: "line 1, column 5",
		},
		{
			name:    "35 double pipe syntax error",
			input:   "ls | | wc",
			wantErr: "line 1, column 6",
		},
		{
			name:    "36 leading and-and",
			input:   "&& echo hi",
			wantErr: "line 1, column 1",
		},
		{
			name:    "37 trailing and-and",
			input:   "echo hi &&",
			wantErr: "line 1, column 11",
		},
		{
			name:    "38 trailing or-or",
			input:   "echo hi ||",
			wantErr: "line 1, column 11",
		},
		{
			name:    "39 leading semicolon",
			input:   "; echo hi",
			wantErr: "line 1, column 1",
		},
		{
			name:    "40 double semicolon",
			input:   "echo a ;; echo b",
			wantErr: "line 1, column 9",
		},
		{
			name:    "41 missing redirect target at EOF",
			input:   "echo hi >",
			wantErr: "expected redirection target",
		},
		{
			name:    "42 redirect target is operator",
			input:   "echo hi > | wc",
			wantErr: "expected redirection target",
		},
		{
			name:    "43 missing 2> redirect target",
			input:   "cmd 2> ; pwd",
			wantErr: "line 1, column 8",
		},
		{
			name:    "44 unterminated single quote",
			input:   "echo 'oops\npwd",
			wantErr: "line 1, column 6",
		},
		{
			name:    "45 unterminated double quote on line 2",
			input:   "echo ok\necho \"oops",
			wantErr: "line 2, column 6",
		},
		{
			name:    "46 bad variable substitution",
			input:   "echo ${}",
			wantErr: "line 1, column 6",
		},
		{
			name:  "47 stderr to stdout redirection 2>&1",
			input: "cmd > out.txt 2>&1",
			check: func(t *testing.T, l *List) {
				redirs := l.Items[0].Cmd.First.Commands[0].Redirs
				if len(redirs) != 2 || redirs[0].Op != ">" || redirs[1].Op != "2>&1" {
					t.Fatalf("unexpected redirs: %#v", redirs)
				}
			},
		},
		{
			name:  "48 command substitution in word",
			input: `echo "dir=$(pwd)"`,
			check: func(t *testing.T, l *List) {
				parts := l.Items[0].Cmd.First.Commands[0].Args[1].Parts
				if len(parts) != 2 || parts[1].Kind != lexer.PartCmdSub || parts[1].Value != "pwd" || !parts[1].Quoted {
					t.Fatalf("unexpected parts: %#v", parts)
				}
			},
		},
	}

	if len(tests) < 40 {
		t.Fatalf("expected at least 40 test cases, got %d", len(tests))
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			list, err := Parse(tc.input)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil (AST:\n%s)", tc.wantErr, Format(list))
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.check != nil {
				tc.check(t, list)
			}
			_ = Format(list)
		})
	}
}

func FuzzParse(f *testing.F) {
	seeds := []string{
		"",
		"ls -la",
		"cat foo | grep 'bar' > out.txt 2> err.txt",
		`echo "hello $USER ${HOME} $?" && pwd || ls *.go`,
		`echo 'unquoted $VAR' "quoted \" \\ \$"`,
		"sleep 10 & echo done; true\nfalse",
		"# comment\ncmd \\\narg",
		"|",
		"echo 'unterminated",
		`echo "unterminated \`,
		"echo ${bad-var}",
		"cmd 2>> out",
		"\xff\xfe\x00",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, input string) {
		list, err := Parse(input)
		if err == nil {
			_ = Format(list)
		}
	})
}
