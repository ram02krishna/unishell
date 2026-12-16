package lexer

import (
	"reflect"
	"strings"
	"testing"
)

func TestLex(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantKinds []TokenKind
		wantParts [][]WordPart // optional per-token Parts check (matched by index)
		wantErr   string
	}{
		{
			name:      "empty input",
			input:     "",
			wantKinds: []TokenKind{TokenEOF},
		},
		{
			name:      "whitespace only",
			input:     "   \t\r  ",
			wantKinds: []TokenKind{TokenEOF},
		},
		{
			name:      "simple words",
			input:     "ls -la /tmp",
			wantKinds: []TokenKind{TokenWord, TokenWord, TokenWord, TokenEOF},
		},
		{
			name:      "all operators",
			input:     "a | b || c & d && e ; f > g >> h < i 2> j",
			wantKinds: []TokenKind{TokenWord, TokenPipe, TokenWord, TokenOr, TokenWord, TokenAmp, TokenWord, TokenAnd, TokenWord, TokenSemi, TokenWord, TokenRedirOut, TokenWord, TokenRedirAppend, TokenWord, TokenRedirIn, TokenWord, TokenRedirErr, TokenWord, TokenEOF},
		},
		{
			name:      "2> at boundary vs inside word",
			input:     "cmd 2>err.log echo2>out.log",
			wantKinds: []TokenKind{TokenWord, TokenRedirErr, TokenWord, TokenWord, TokenRedirOut, TokenWord, TokenEOF},
		},
		{
			name:      "comments ignored to newline",
			input:     "echo hi # trailing comment\npwd",
			wantKinds: []TokenKind{TokenWord, TokenWord, TokenNewline, TokenWord, TokenEOF},
		},
		{
			name:      "hash inside word is literal",
			input:     "echo foo#bar",
			wantKinds: []TokenKind{TokenWord, TokenWord, TokenEOF},
			wantParts: [][]WordPart{
				{{Kind: PartLiteral, Value: "echo"}},
				{{Kind: PartLiteral, Value: "foo#bar"}},
			},
		},
		{
			name:      "single quotes suppress var and escape",
			input:     `echo '$HOME \n *.go'`,
			wantKinds: []TokenKind{TokenWord, TokenWord, TokenEOF},
			wantParts: [][]WordPart{
				{{Kind: PartLiteral, Value: "echo"}},
				{{Kind: PartSingleQuoted, Value: `$HOME \n *.go`}},
			},
		},
		{
			name:      "double quotes expand vars and specific escapes",
			input:     `echo "hi $USER ${HOME} $? \" \\ \$ \q"`,
			wantKinds: []TokenKind{TokenWord, TokenWord, TokenEOF},
			wantParts: [][]WordPart{
				{{Kind: PartLiteral, Value: "echo"}},
				{
					{Kind: PartDoubleQuoted, Value: "hi "},
					{Kind: PartVar, Value: "USER", Quoted: true},
					{Kind: PartDoubleQuoted, Value: " "},
					{Kind: PartVar, Value: "HOME", Quoted: true, Braced: true},
					{Kind: PartDoubleQuoted, Value: " "},
					{Kind: PartVar, Value: "?", Quoted: true},
					{Kind: PartDoubleQuoted, Value: ` " \ $ \q`},
				},
			},
		},
		{
			name:      "adjacent mixed quotes in one word",
			input:     `pre"mid"'end'$VAR`,
			wantKinds: []TokenKind{TokenWord, TokenEOF},
			wantParts: [][]WordPart{
				{
					{Kind: PartLiteral, Value: "pre"},
					{Kind: PartDoubleQuoted, Value: "mid"},
					{Kind: PartSingleQuoted, Value: "end"},
					{Kind: PartVar, Value: "VAR"},
				},
			},
		},
		{
			name:      "empty quotes produce empty word part",
			input:     `echo "" ''`,
			wantKinds: []TokenKind{TokenWord, TokenWord, TokenWord, TokenEOF},
			wantParts: [][]WordPart{
				{{Kind: PartLiteral, Value: "echo"}},
				{{Kind: PartDoubleQuoted, Value: ""}},
				{{Kind: PartSingleQuoted, Value: ""}},
			},
		},
		{
			name:      "backslash escapes operators and globs",
			input:     `echo \| \* \?`,
			wantKinds: []TokenKind{TokenWord, TokenWord, TokenWord, TokenWord, TokenEOF},
			wantParts: [][]WordPart{
				{{Kind: PartLiteral, Value: "echo"}},
				{{Kind: PartEscaped, Value: "|"}},
				{{Kind: PartEscaped, Value: "*"}},
				{{Kind: PartEscaped, Value: "?"}},
			},
		},
		{
			name:      "line continuation outside quotes",
			input:     "echo a \\\nb",
			wantKinds: []TokenKind{TokenWord, TokenWord, TokenWord, TokenEOF},
		},
		{
			name:      "lone dollar is literal",
			input:     `echo $ "$ "`,
			wantKinds: []TokenKind{TokenWord, TokenWord, TokenWord, TokenEOF},
			wantParts: [][]WordPart{
				{{Kind: PartLiteral, Value: "echo"}},
				{{Kind: PartLiteral, Value: "$"}},
				{{Kind: PartDoubleQuoted, Value: "$ "}},
			},
		},
		{
			name:    "unterminated single quote",
			input:   "echo 'hello",
			wantErr: "line 1, column 6: unterminated single quote",
		},
		{
			name:    "unterminated double quote",
			input:   "echo\n\"hello",
			wantErr: "line 2, column 1: unterminated double quote",
		},
		{
			name:    "unterminated braced variable",
			input:   "echo ${HOME",
			wantErr: "line 1, column 6: unterminated ${...} variable reference",
		},
		{
			name:    "bad braced variable",
			input:   "echo ${1BAD}",
			wantErr: "line 1, column 6: bad substitution",
		},
		{
			name:      "2>&1 operator",
			input:     "cmd > out.log 2>&1",
			wantKinds: []TokenKind{TokenWord, TokenRedirOut, TokenWord, TokenRedirErrToOut, TokenEOF},
		},
		{
			name:      "command substitution unquoted and double quoted",
			input:     `echo $(pwd) "$(echo 'a)b' $(whoami))"`,
			wantKinds: []TokenKind{TokenWord, TokenWord, TokenWord, TokenEOF},
			wantParts: [][]WordPart{
				{{Kind: PartLiteral, Value: "echo"}},
				{{Kind: PartCmdSub, Value: "pwd", Quoted: false}},
				{{Kind: PartCmdSub, Value: "echo 'a)b' $(whoami)", Quoted: true}},
			},
		},
		{
			name:    "unterminated command substitution",
			input:   "echo $(pwd",
			wantErr: "line 1, column 6: unterminated $(...) command substitution",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tokens, err := Lex(tc.input)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error %q, got nil (tokens=%v)", tc.wantErr, tokens)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			var gotKinds []TokenKind
			for _, tok := range tokens {
				gotKinds = append(gotKinds, tok.Kind)
			}
			if !reflect.DeepEqual(gotKinds, tc.wantKinds) {
				t.Fatalf("kinds = %v, want %v", gotKinds, tc.wantKinds)
			}

			for i, wantP := range tc.wantParts {
				if !reflect.DeepEqual(tokens[i].Parts, wantP) {
					t.Fatalf("token[%d].Parts = %#v, want %#v", i, tokens[i].Parts, wantP)
				}
			}
		})
	}
}
