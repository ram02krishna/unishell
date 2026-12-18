package parser

import (
	"strings"
	"testing"
)

func TestParseWeek9ScriptingAndErrorContext(t *testing.T) {
	tests := []struct {
		name         string
		input        string
		check        func(t *testing.T, l *List)
		wantErrParts []string
	}{
		{
			name: "if elif else fi",
			input: `if [ "$x" = "1" ]; then
  echo one
elif [ "$x" = "2" ]; then
  echo two
else
  echo other
fi`,
			check: func(t *testing.T, l *List) {
				c, ok := l.Items[0].Cmd.First.Commands[0].Compound.(*IfClause)
				if !ok {
					t.Fatalf("expected *IfClause, got %T", l.Items[0].Cmd.First.Commands[0].Compound)
				}
				if len(c.Elifs) != 1 || c.Else == nil {
					t.Fatalf("unexpected if structure: elifs=%d else=%v", len(c.Elifs), c.Else != nil)
				}
			},
		},
		{
			name: "for in loop with redirection",
			input: `for item in alpha beta gamma; do
  echo $item
done > out.txt`,
			check: func(t *testing.T, l *List) {
				s := l.Items[0].Cmd.First.Commands[0]
				fc, ok := s.Compound.(*ForClause)
				if !ok {
					t.Fatalf("expected *ForClause, got %T", s.Compound)
				}
				if fc.Var != "item" || !fc.HasIn || len(fc.Items) != 3 || len(s.Redirs) != 1 {
					t.Fatalf("unexpected for clause: %#v redirs=%#v", fc, s.Redirs)
				}
			},
		},
		{
			name:  "for over positional args without in",
			input: "for arg; do echo $arg; done",
			check: func(t *testing.T, l *List) {
				fc, ok := l.Items[0].Cmd.First.Commands[0].Compound.(*ForClause)
				if !ok || fc.HasIn || fc.Var != "arg" {
					t.Fatalf("unexpected for clause: %#v", l.Items[0].Cmd.First.Commands[0].Compound)
				}
			},
		},
		{
			name: "while loop",
			input: `while [ $i -lt 3 ]; do
  echo $i
done`,
			check: func(t *testing.T, l *List) {
				if _, ok := l.Items[0].Cmd.First.Commands[0].Compound.(*WhileClause); !ok {
					t.Fatalf("expected *WhileClause")
				}
			},
		},
		{
			name:  "function parens and keyword forms",
			input: "greet() { echo $1; }\nfunction bye { echo bye; }",
			check: func(t *testing.T, l *List) {
				if len(l.Items) != 2 {
					t.Fatalf("got %d items, want 2", len(l.Items))
				}
				f1, ok1 := l.Items[0].Cmd.First.Commands[0].Compound.(*FuncDef)
				f2, ok2 := l.Items[1].Cmd.First.Commands[0].Compound.(*FuncDef)
				if !ok1 || !ok2 || f1.Name != "greet" || f2.Name != "bye" {
					t.Fatalf("unexpected functions: %#v %#v", f1, f2)
				}
			},
		},
		{
			name:  "quoted keyword passed as echo argument stays literal",
			input: `echo if then fi done`,
			check: func(t *testing.T, l *List) {
				s := l.Items[0].Cmd.First.Commands[0]
				if s.Compound != nil || len(s.Args) != 5 {
					t.Fatalf("expected simple 5-arg echo, got %#v", s)
				}
			},
		},
		{
			name: "missing fi shows line number and offending text",
			input: "echo start\nif true; then\n  echo inside",
			wantErrParts: []string{"line 3", "expected 'fi'", "echo inside"},
		},
		{
			name: "missing done shows line number and offending text",
			input: "while true; do\n  echo loop",
			wantErrParts: []string{"line 2", "expected 'done'", "echo loop"},
		},
		{
			name: "unexpected stray fi shows line and offending token",
			input: "echo ok\nfi",
			wantErrParts: []string{"line 2", `near "fi"`},
		},
		{
			name: "bad for variable shows line and offending text",
			input: "for 123bad in a b; do echo x; done",
			wantErrParts: []string{"line 1", "123bad"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			list, err := Parse(tc.input)
			if len(tc.wantErrParts) > 0 {
				if err == nil {
					t.Fatalf("expected parse error, got nil (AST:\n%s)", Format(list))
				}
				for _, part := range tc.wantErrParts {
					if !strings.Contains(err.Error(), part) {
						t.Fatalf("error = %q, want substring %q", err.Error(), part)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected parse error: %v", err)
			}
			if tc.check != nil {
				tc.check(t, list)
			}
			if formatted := Format(list); formatted == "" {
				t.Fatal("Format returned empty string")
			}
		})
	}
}
