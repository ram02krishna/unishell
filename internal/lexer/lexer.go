// Package lexer tokenizes shell input into words, operators, quotes, escapes,
// comments, and variable references for the bash-style dialect.
package lexer

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// TokenKind identifies the lexical category of a Token.
type TokenKind int

const (
	TokenEOF TokenKind = iota
	TokenNewline
	TokenWord
	TokenPipe        // |
	TokenOr          // ||
	TokenAmp         // &
	TokenAnd         // &&
	TokenSemi        // ;
	TokenRedirOut    // >
	TokenRedirAppend // >>
	TokenRedirIn       // <
	TokenRedirErr      // 2>
	TokenRedirErrToOut // 2>&1
	TokenLParen        // (
	TokenRParen        // )
)

// String returns a human-readable name for the TokenKind.
func (k TokenKind) String() string {
	switch k {
	case TokenEOF:
		return "EOF"
	case TokenNewline:
		return "NEWLINE"
	case TokenWord:
		return "WORD"
	case TokenPipe:
		return "|"
	case TokenOr:
		return "||"
	case TokenAmp:
		return "&"
	case TokenAnd:
		return "&&"
	case TokenSemi:
		return ";"
	case TokenRedirOut:
		return ">"
	case TokenRedirAppend:
		return ">>"
	case TokenRedirIn:
		return "<"
	case TokenRedirErr:
		return "2>"
	case TokenRedirErrToOut:
		return "2>&1"
	case TokenLParen:
		return "("
	case TokenRParen:
		return ")"
	default:
		return fmt.Sprintf("TokenKind(%d)", int(k))
	}
}

// PartKind identifies how a segment within a TokenWord was quoted or escaped.
type PartKind int

const (
	PartLiteral      PartKind = iota // Unquoted text; eligible for globbing in executor
	PartSingleQuoted                 // Text inside '...'; no variable or glob expansion
	PartDoubleQuoted                 // Text inside "..."; no glob expansion
	PartEscaped                      // Backslash-escaped character; literal, no glob expansion
	PartVar                          // Variable reference ($VAR, ${VAR}, $?)
	PartCmdSub                       // Command substitution $(...)
	PartArith                        // Arithmetic expansion $((...))
)

// String returns a readable name for PartKind.
func (k PartKind) String() string {
	switch k {
	case PartLiteral:
		return "literal"
	case PartSingleQuoted:
		return "single"
	case PartDoubleQuoted:
		return "double"
	case PartEscaped:
		return "escaped"
	case PartVar:
		return "var"
	case PartCmdSub:
		return "cmdsub"
	case PartArith:
		return "arith"
	default:
		return fmt.Sprintf("PartKind(%d)", int(k))
	}
}

// WordPart represents one segment of a shell word.
type WordPart struct {
	Kind   PartKind
	Value  string // Text content for literal/quoted/escaped parts, or variable name for PartVar
	Quoted bool   // True if PartVar appeared inside double quotes
	Braced bool   // True if PartVar used ${VAR} syntax
}

// Token represents a single lexical token with 1-based source coordinates.
type Token struct {
	Kind   TokenKind
	Raw    string
	Parts  []WordPart
	Line   int
	Column int
}

// LexError describes a lexical error with its 1-based line and column.
type LexError struct {
	Line    int
	Column  int
	Message string
}

func (e *LexError) Error() string {
	return fmt.Sprintf("line %d, column %d: %s", e.Line, e.Column, e.Message)
}

// Lex tokenizes input into a slice of Tokens ending with TokenEOF.
func Lex(input string) ([]Token, error) {
	l := &scanner{
		src:  input,
		line: 1,
		col:  1,
	}
	return l.scanAll()
}

type scanner struct {
	src  string
	pos  int
	line int
	col  int
}

func (s *scanner) atEOF() bool {
	return s.pos >= len(s.src)
}

func (s *scanner) peek() (rune, int) {
	if s.atEOF() {
		return 0, 0
	}
	return utf8.DecodeRuneInString(s.src[s.pos:])
}

func (s *scanner) peekByteAt(offset int) (byte, bool) {
	idx := s.pos + offset
	if idx < 0 || idx >= len(s.src) {
		return 0, false
	}
	return s.src[idx], true
}

func (s *scanner) next() rune {
	r, size := s.peek()
	if size == 0 {
		return 0
	}
	s.pos += size
	if r == '\n' {
		s.line++
		s.col = 1
	} else {
		s.col++
	}
	return r
}

func (s *scanner) scanAll() ([]Token, error) {
	var tokens []Token

	for !s.atEOF() {
		s.skipInlineWhitespace()
		if s.atEOF() {
			break
		}

		r, _ := s.peek()

		// Line continuation outside quotes: \<newline>
		if r == '\\' {
			if nextB, ok := s.peekByteAt(1); ok && nextB == '\n' {
				s.next()
				s.next()
				continue
			}
			if b1, ok1 := s.peekByteAt(1); ok1 && b1 == '\r' {
				if b2, ok2 := s.peekByteAt(2); ok2 && b2 == '\n' {
					s.next()
					s.next()
					s.next()
					continue
				}
			}
		}

		if r == '\n' {
			tokLine, tokCol := s.line, s.col
			s.next()
			tokens = append(tokens, Token{
				Kind:   TokenNewline,
				Raw:    "\n",
				Line:   tokLine,
				Column: tokCol,
			})
			continue
		}

		if r == '#' {
			s.skipComment()
			continue
		}

		if tok, ok := s.scanOperator(); ok {
			tokens = append(tokens, tok)
			continue
		}

		tok, err := s.scanWord()
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, tok)
	}

	tokens = append(tokens, Token{
		Kind:   TokenEOF,
		Line:   s.line,
		Column: s.col,
	})
	return tokens, nil
}

func (s *scanner) skipInlineWhitespace() {
	for !s.atEOF() {
		r, _ := s.peek()
		if r == ' ' || r == '\t' || r == '\r' {
			s.next()
			continue
		}
		break
	}
}

func (s *scanner) skipComment() {
	for !s.atEOF() {
		r, _ := s.peek()
		if r == '\n' {
			return
		}
		s.next()
	}
}

func (s *scanner) scanOperator() (Token, bool) {
	tokLine, tokCol := s.line, s.col
	r, _ := s.peek()

	switch r {
	case '|':
		s.next()
		if nr, _ := s.peek(); nr == '|' {
			s.next()
			return Token{Kind: TokenOr, Raw: "||", Line: tokLine, Column: tokCol}, true
		}
		return Token{Kind: TokenPipe, Raw: "|", Line: tokLine, Column: tokCol}, true
	case '&':
		s.next()
		if nr, _ := s.peek(); nr == '&' {
			s.next()
			return Token{Kind: TokenAnd, Raw: "&&", Line: tokLine, Column: tokCol}, true
		}
		return Token{Kind: TokenAmp, Raw: "&", Line: tokLine, Column: tokCol}, true
	case ';':
		s.next()
		return Token{Kind: TokenSemi, Raw: ";", Line: tokLine, Column: tokCol}, true
	case '>':
		s.next()
		if nr, _ := s.peek(); nr == '>' {
			s.next()
			return Token{Kind: TokenRedirAppend, Raw: ">>", Line: tokLine, Column: tokCol}, true
		}
		return Token{Kind: TokenRedirOut, Raw: ">", Line: tokLine, Column: tokCol}, true
	case '<':
		s.next()
		return Token{Kind: TokenRedirIn, Raw: "<", Line: tokLine, Column: tokCol}, true
	case '(':
		s.next()
		return Token{Kind: TokenLParen, Raw: "(", Line: tokLine, Column: tokCol}, true
	case ')':
		s.next()
		return Token{Kind: TokenRParen, Raw: ")", Line: tokLine, Column: tokCol}, true
	case '2':
		if nextB, ok := s.peekByteAt(1); ok && nextB == '>' {
			if b2, ok2 := s.peekByteAt(2); ok2 && b2 == '&' {
				if b3, ok3 := s.peekByteAt(3); ok3 && b3 == '1' {
					s.next()
					s.next()
					s.next()
					s.next()
					return Token{Kind: TokenRedirErrToOut, Raw: "2>&1", Line: tokLine, Column: tokCol}, true
				}
			}
			s.next()
			s.next()
			return Token{Kind: TokenRedirErr, Raw: "2>", Line: tokLine, Column: tokCol}, true
		}
	}
	return Token{}, false
}

func (s *scanner) scanWord() (Token, error) {
	startPos := s.pos
	tokLine, tokCol := s.line, s.col
	var parts []WordPart
	var litBuf strings.Builder

	flushLiteral := func() {
		if litBuf.Len() > 0 {
			parts = append(parts, WordPart{
				Kind:  PartLiteral,
				Value: litBuf.String(),
			})
			litBuf.Reset()
		}
	}

	for !s.atEOF() {
		r, _ := s.peek()
		if isWordTerminator(r) {
			break
		}

		switch r {
		case '\'':
			flushLiteral()
			part, err := s.scanSingleQuoted()
			if err != nil {
				return Token{}, err
			}
			parts = append(parts, part)

		case '"':
			flushLiteral()
			dqParts, err := s.scanDoubleQuoted()
			if err != nil {
				return Token{}, err
			}
			parts = append(parts, dqParts...)

		case '\\':
			s.next()
			if s.atEOF() {
				litBuf.WriteRune('\\')
				break
			}
			nr, _ := s.peek()
			if nr == '\n' {
				s.next()
				continue
			}
			if nr == '\r' {
				if b2, ok := s.peekByteAt(1); ok && b2 == '\n' {
					s.next()
					s.next()
					continue
				}
			}
			flushLiteral()
			parts = append(parts, WordPart{
				Kind:  PartEscaped,
				Value: string(s.next()),
			})

		case '$':
			part, consumedVar, err := s.scanDollar(false)
			if err != nil {
				return Token{}, err
			}
			if consumedVar {
				flushLiteral()
				parts = append(parts, part)
			} else {
				litBuf.WriteRune('$')
			}

		default:
			litBuf.WriteRune(s.next())
		}
	}

	flushLiteral()

	return Token{
		Kind:   TokenWord,
		Raw:    s.src[startPos:s.pos],
		Parts:  parts,
		Line:   tokLine,
		Column: tokCol,
	}, nil
}

func (s *scanner) scanSingleQuoted() (WordPart, error) {
	openLine, openCol := s.line, s.col
	s.next() // consume opening '

	var buf strings.Builder
	for !s.atEOF() {
		r := s.next()
		if r == '\'' {
			return WordPart{
				Kind:  PartSingleQuoted,
				Value: buf.String(),
			}, nil
		}
		buf.WriteRune(r)
	}

	return WordPart{}, &LexError{
		Line:    openLine,
		Column:  openCol,
		Message: "unterminated single quote",
	}
}

func (s *scanner) scanDoubleQuoted() ([]WordPart, error) {
	openLine, openCol := s.line, s.col
	s.next() // consume opening "

	var parts []WordPart
	var buf strings.Builder

	flush := func() {
		if buf.Len() > 0 {
			parts = append(parts, WordPart{
				Kind:  PartDoubleQuoted,
				Value: buf.String(),
			})
			buf.Reset()
		}
	}

	for !s.atEOF() {
		r, _ := s.peek()
		if r == '"' {
			s.next()
			flush()
			if len(parts) == 0 {
				parts = append(parts, WordPart{Kind: PartDoubleQuoted, Value: ""})
			}
			return parts, nil
		}

		if r == '\\' {
			s.next()
			if s.atEOF() {
				return nil, &LexError{
					Line:    openLine,
					Column:  openCol,
					Message: "unterminated double quote",
				}
			}
			nr, _ := s.peek()
			switch nr {
			case '\n':
				s.next()
			case '\r':
				if b2, ok := s.peekByteAt(1); ok && b2 == '\n' {
					s.next()
					s.next()
				} else {
					buf.WriteRune('\\')
					buf.WriteRune(s.next())
				}
			case '"', '\\', '$', '`':
				buf.WriteRune(s.next())
			default:
				buf.WriteRune('\\')
				buf.WriteRune(s.next())
			}
			continue
		}

		if r == '$' {
			part, consumedVar, err := s.scanDollar(true)
			if err != nil {
				return nil, err
			}
			if consumedVar {
				flush()
				parts = append(parts, part)
			} else {
				buf.WriteRune('$')
			}
			continue
		}

		buf.WriteRune(s.next())
	}

	return nil, &LexError{
		Line:    openLine,
		Column:  openCol,
		Message: "unterminated double quote",
	}
}

func (s *scanner) scanDollar(quoted bool) (WordPart, bool, error) {
	dollarLine, dollarCol := s.line, s.col
	s.next() // consume '$'

	if s.atEOF() {
		return WordPart{}, false, nil
	}

	r, _ := s.peek()
	if r == '?' || r == '#' || r == '@' || (r >= '0' && r <= '9') {
		s.next()
		return WordPart{
			Kind:   PartVar,
			Value:  string(r),
			Quoted: quoted,
		}, true, nil
	}

	if r == '(' {
		if b1, ok := s.peekByteAt(1); ok && b1 == '(' {
			exprStr, err := s.scanArith(dollarLine, dollarCol)
			if err != nil {
				return WordPart{}, false, err
			}
			return WordPart{
				Kind:   PartArith,
				Value:  exprStr,
				Quoted: quoted,
			}, true, nil
		}
		cmdStr, err := s.scanCmdSub(dollarLine, dollarCol)
		if err != nil {
			return WordPart{}, false, err
		}
		return WordPart{
			Kind:   PartCmdSub,
			Value:  cmdStr,
			Quoted: quoted,
		}, true, nil
	}

	if r == '{' {
		s.next() // consume '{'
		var nameBuf strings.Builder
		closed := false
		for !s.atEOF() {
			ch := s.next()
			if ch == '}' {
				closed = true
				break
			}
			nameBuf.WriteRune(ch)
		}
		if !closed {
			return WordPart{}, false, &LexError{
				Line:    dollarLine,
				Column:  dollarCol,
				Message: "unterminated ${...} variable reference",
			}
		}
		name := nameBuf.String()
		if !isSpecialVarName(name) && !isValidVarName(name) {
			return WordPart{}, false, &LexError{
				Line:    dollarLine,
				Column:  dollarCol,
				Message: fmt.Sprintf("bad substitution ${%s}", name),
			}
		}
		return WordPart{
			Kind:   PartVar,
			Value:  name,
			Quoted: quoted,
			Braced: true,
		}, true, nil
	}

	if isVarStart(r) {
		var nameBuf strings.Builder
		nameBuf.WriteRune(s.next())
		for !s.atEOF() {
			nr, _ := s.peek()
			if !isVarContinue(nr) {
				break
			}
			nameBuf.WriteRune(s.next())
		}
		return WordPart{
			Kind:   PartVar,
			Value:  nameBuf.String(),
			Quoted: quoted,
		}, true, nil
	}

	return WordPart{}, false, nil
}

func (s *scanner) scanArith(startLine, startCol int) (string, error) {
	s.next() // consume first '('
	s.next() // consume second '('
	var buf strings.Builder
	parenDepth := 0

	for !s.atEOF() {
		ch := s.next()
		switch ch {
		case '(':
			parenDepth++
			buf.WriteRune(ch)
		case ')':
			if parenDepth == 0 {
				if nr, _ := s.peek(); nr == ')' {
					s.next()
					return buf.String(), nil
				}
			}
			if parenDepth > 0 {
				parenDepth--
			}
			buf.WriteRune(ch)
		default:
			buf.WriteRune(ch)
		}
	}

	return "", &LexError{
		Line:    startLine,
		Column:  startCol,
		Message: "unterminated $((...)) arithmetic expansion",
	}
}

func (s *scanner) scanCmdSub(startLine, startCol int) (string, error) {
	s.next() // consume '('
	var buf strings.Builder
	depth := 1
	inSingle := false
	inDouble := false

	for !s.atEOF() {
		ch := s.next()
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			buf.WriteRune(ch)
			continue
		}

		if ch == '\\' {
			buf.WriteRune(ch)
			if !s.atEOF() {
				buf.WriteRune(s.next())
			}
			continue
		}

		if inDouble {
			if ch == '"' {
				inDouble = false
			}
			buf.WriteRune(ch)
			continue
		}

		switch ch {
		case '\'':
			inSingle = true
			buf.WriteRune(ch)
		case '"':
			inDouble = true
			buf.WriteRune(ch)
		case '(':
			depth++
			buf.WriteRune(ch)
		case ')':
			depth--
			if depth == 0 {
				return buf.String(), nil
			}
			buf.WriteRune(ch)
		default:
			buf.WriteRune(ch)
		}
	}

	return "", &LexError{
		Line:    startLine,
		Column:  startCol,
		Message: "unterminated $(...) command substitution",
	}
}

func isWordTerminator(r rune) bool {
	switch r {
	case ' ', '\t', '\r', '\n', '|', '&', ';', '>', '<', '(', ')':
		return true
	default:
		return false
	}
}

func isSpecialVarName(name string) bool {
	if len(name) != 1 {
		return false
	}
	ch := name[0]
	return ch == '?' || ch == '#' || ch == '@' || (ch >= '0' && ch <= '9')
}

func isVarStart(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_'
}

func isVarContinue(r rune) bool {
	return isVarStart(r) || (r >= '0' && r <= '9')
}

func isValidVarName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if !isVarStart(r) {
				return false
			}
			continue
		}
		if !isVarContinue(r) {
			return false
		}
	}
	return true
}
