package lexer

import (
	"strings"
	"testing"
)

func TestLexWeek9ScriptingTokens(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantKinds []TokenKind
		wantParts [][]WordPart
		wantErr   string
	}{
		{
			name:      "parens for function header",
			input:     "greet() { echo hi; }",
			wantKinds: []TokenKind{TokenWord, TokenLParen, TokenRParen, TokenWord, TokenWord, TokenWord, TokenSemi, TokenWord, TokenEOF},
		},
		{
			name:      "positional and special script vars",
			input:     `echo $0 $1 ${9} $# "$@"`,
			wantKinds: []TokenKind{TokenWord, TokenWord, TokenWord, TokenWord, TokenWord, TokenWord, TokenEOF},
			wantParts: [][]WordPart{
				{{Kind: PartLiteral, Value: "echo"}},
				{{Kind: PartVar, Value: "0"}},
				{{Kind: PartVar, Value: "1"}},
				{{Kind: PartVar, Value: "9", Braced: true}},
				{{Kind: PartVar, Value: "#"}},
				{{Kind: PartVar, Value: "@", Quoted: true}},
			},
		},
		{
			name:      "arithmetic expansion",
			input:     `count=$((count + (2 * 3)))`,
			wantKinds: []TokenKind{TokenWord, TokenEOF},
			wantParts: [][]WordPart{
				{
					{Kind: PartLiteral, Value: "count="},
					{Kind: PartArith, Value: "count + (2 * 3)"},
				},
			},
		},
		{
			name:    "unterminated arithmetic expansion",
			input:   "echo $((1 + 2)",
			wantErr: "unterminated $((...))",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tokens, err := Lex(tc.input)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if len(tokens) != len(tc.wantKinds) {
				t.Fatalf("got %d tokens, want %d: %#v", len(tokens), len(tc.wantKinds), tokens)
			}
			for i, wk := range tc.wantKinds {
				if tokens[i].Kind != wk {
					t.Fatalf("token[%d] = %v, want %v", i, tokens[i].Kind, wk)
				}
			}
			for i, wp := range tc.wantParts {
				if len(tokens[i].Parts) != len(wp) {
					t.Fatalf("token[%d].Parts len = %d, want %d (%#v)", i, len(tokens[i].Parts), len(wp), tokens[i].Parts)
				}
				for j := range wp {
					if tokens[i].Parts[j] != wp[j] {
						t.Fatalf("token[%d].Parts[%d] = %#v, want %#v", i, j, tokens[i].Parts[j], wp[j])
					}
				}
			}
		})
	}
}
