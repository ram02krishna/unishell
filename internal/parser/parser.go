/*
Package parser implements a recursive-descent parser for UniShell's bash-style
dialect, turning a token stream from internal/lexer into an AST.

Grammar:

	list       = NEWLINE* ( and_or ( list_sep and_or )* list_sep? )? EOF
	list_sep   = ( ";" | "&" | NEWLINE ) NEWLINE*
	and_or     = pipeline ( ( "&&" | "||" ) NEWLINE* pipeline )*
	pipeline   = command ( "|" NEWLINE* command )*
	command    = if_clause | for_clause | while_clause | func_def | brace_group | simple
	if_clause  = "if" list "then" list ( "elif" list "then" list )* ( "else" list )? "fi" redir*
	for_clause = "for" WORD ( "in" WORD* )? ( ";" | NEWLINE ) NEWLINE* "do" list "done" redir*
	while_cmd  = "while" list "do" list "done" redir*
	func_def   = ( WORD "(" ")" | "function" WORD ( "(" ")" )? ) NEWLINE* brace_group
	brace_grp  = "{" list "}" redir*
	simple     = ( word | redir )+
	redir      = ( ">" | ">>" | "<" | "2>" ) word | "2>&1"
*/
package parser

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/ram02krishna/unishell/internal/lexer"
)

// ParseError describes a syntax or lexical error with 1-based line, column,
// and the offending source text.
type ParseError struct {
	Line      int
	Column    int
	Offending string
	Message   string
}

func (e *ParseError) Error() string {
	if e.Offending != "" {
		return fmt.Sprintf("syntax error at line %d, column %d: %s (near %q)", e.Line, e.Column, e.Message, e.Offending)
	}
	return fmt.Sprintf("syntax error at line %d, column %d: %s", e.Line, e.Column, e.Message)
}

// Parse tokenizes input and parses it into a List AST.
func Parse(input string) (*List, error) {
	tokens, err := lexer.Lex(input)
	if err != nil {
		var le *lexer.LexError
		if errors.As(err, &le) {
			return nil, attachOffendingText(input, &ParseError{
				Line:    le.Line,
				Column:  le.Column,
				Message: le.Message,
			})
		}
		return nil, attachOffendingText(input, &ParseError{Line: 1, Column: 1, Message: err.Error()})
	}

	p := &parser{tokens: tokens}
	list, err := p.parseListUntil()
	if err != nil {
		var pe *ParseError
		if errors.As(err, &pe) {
			return nil, attachOffendingText(input, pe)
		}
		return nil, err
	}
	return list, nil
}

func attachOffendingText(input string, pe *ParseError) *ParseError {
	if pe == nil || pe.Offending != "" {
		return pe
	}
	lines := strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n")
	if pe.Line >= 1 && pe.Line <= len(lines) {
		lineText := strings.TrimSpace(lines[pe.Line-1])
		if len(lineText) > 80 {
			lineText = lineText[:80] + "..."
		}
		pe.Offending = lineText
	}
	return pe
}

type parser struct {
	tokens []lexer.Token
	pos    int
}

func (p *parser) peek() lexer.Token {
	return p.peekAt(0)
}

func (p *parser) peekAt(offset int) lexer.Token {
	idx := p.pos + offset
	if idx < 0 || idx >= len(p.tokens) {
		return lexer.Token{Kind: lexer.TokenEOF}
	}
	return p.tokens[idx]
}

func (p *parser) advance() lexer.Token {
	tok := p.peek()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return tok
}

func (p *parser) skipNewlines() {
	for p.peek().Kind == lexer.TokenNewline {
		p.advance()
	}
}

func (p *parser) parseListUntil(stopWords ...string) (*List, error) {
	list := &List{}
	p.skipNewlines()

	for p.peek().Kind != lexer.TokenEOF {
		if matchesAnyKeyword(p.peek(), stopWords...) {
			return list, nil
		}

		ao, err := p.parseAndOr()
		if err != nil {
			return nil, err
		}

		item := ListItem{Cmd: ao}
		tok := p.peek()
		switch tok.Kind {
		case lexer.TokenEOF:
			list.Items = append(list.Items, item)
			return list, nil
		case lexer.TokenSemi:
			p.advance()
			p.skipNewlines()
		case lexer.TokenAmp:
			item.Background = true
			p.advance()
			p.skipNewlines()
		case lexer.TokenNewline:
			p.skipNewlines()
		default:
			if matchesAnyKeyword(tok, stopWords...) {
				list.Items = append(list.Items, item)
				return list, nil
			}
			return nil, &ParseError{
				Line:      tok.Line,
				Column:    tok.Column,
				Offending: tokenOffending(tok),
				Message:   fmt.Sprintf("unexpected token %q", tok.Kind),
			}
		}

		list.Items = append(list.Items, item)
	}

	return list, nil
}

func (p *parser) parseAndOr() (*AndOr, error) {
	first, err := p.parsePipeline()
	if err != nil {
		return nil, err
	}

	ao := &AndOr{
		First:  first,
		Line:   first.Line,
		Column: first.Column,
	}

	for p.peek().Kind == lexer.TokenAnd || p.peek().Kind == lexer.TokenOr {
		opTok := p.advance()
		p.skipNewlines()

		nextPipe, err := p.parsePipeline()
		if err != nil {
			return nil, err
		}
		ao.Rest = append(ao.Rest, AndOrBranch{
			Op:       opTok.Raw,
			Pipeline: nextPipe,
		})
	}

	return ao, nil
}

func (p *parser) parsePipeline() (*Pipeline, error) {
	first, err := p.parseCommand()
	if err != nil {
		return nil, err
	}

	pipe := &Pipeline{
		Commands: []*Simple{first},
		Line:     first.Line,
		Column:   first.Column,
	}

	for p.peek().Kind == lexer.TokenPipe {
		p.advance()
		p.skipNewlines()

		nextCmd, err := p.parseCommand()
		if err != nil {
			return nil, err
		}
		pipe.Commands = append(pipe.Commands, nextCmd)
	}

	return pipe, nil
}

func (p *parser) parseCommand() (*Simple, error) {
	tok := p.peek()
	if isKeyword(tok, "if") {
		return p.parseIf()
	}
	if isKeyword(tok, "for") {
		return p.parseFor()
	}
	if isKeyword(tok, "while") {
		return p.parseWhile()
	}
	if isKeyword(tok, "function") {
		return p.parseFunctionKeyword()
	}
	if isKeyword(tok, "{") {
		return p.parseBraceCommand()
	}
	if tok.Kind == lexer.TokenWord && p.peekAt(1).Kind == lexer.TokenLParen {
		return p.parseFuncParenDef()
	}
	return p.parseSimple()
}

func (p *parser) parseIf() (*Simple, error) {
	ifTok := p.advance() // "if"
	cond, err := p.parseListUntil("then", "elif", "else", "fi")
	if err != nil {
		return nil, err
	}
	if len(cond.Items) == 0 {
		return nil, &ParseError{
			Line:      ifTok.Line,
			Column:    ifTok.Column,
			Offending: tokenOffending(p.peek()),
			Message:   "expected condition after 'if'",
		}
	}
	if _, err := p.expectKeyword("then", "expected 'then' after 'if' condition"); err != nil {
		return nil, err
	}

	thenList, err := p.parseListUntil("elif", "else", "fi")
	if err != nil {
		return nil, err
	}

	clause := &IfClause{
		Cond:   cond,
		Then:   thenList,
		Line:   ifTok.Line,
		Column: ifTok.Column,
	}

	for isKeyword(p.peek(), "elif") {
		elifTok := p.advance()
		elifCond, err := p.parseListUntil("then", "elif", "else", "fi")
		if err != nil {
			return nil, err
		}
		if len(elifCond.Items) == 0 {
			return nil, &ParseError{
				Line:      elifTok.Line,
				Column:    elifTok.Column,
				Offending: tokenOffending(p.peek()),
				Message:   "expected condition after 'elif'",
			}
		}
		if _, err := p.expectKeyword("then", "expected 'then' after 'elif' condition"); err != nil {
			return nil, err
		}
		elifBody, err := p.parseListUntil("elif", "else", "fi")
		if err != nil {
			return nil, err
		}
		clause.Elifs = append(clause.Elifs, ElifBranch{
			Cond:   elifCond,
			Body:   elifBody,
			Line:   elifTok.Line,
			Column: elifTok.Column,
		})
	}

	if isKeyword(p.peek(), "else") {
		p.advance()
		elseList, err := p.parseListUntil("fi")
		if err != nil {
			return nil, err
		}
		clause.Else = elseList
	}

	if _, err := p.expectKeyword("fi", "expected 'fi' to close 'if'"); err != nil {
		return nil, err
	}

	redirs, err := p.parseRedirs()
	if err != nil {
		return nil, err
	}
	return &Simple{
		Compound: clause,
		Redirs:   redirs,
		Line:     ifTok.Line,
		Column:   ifTok.Column,
	}, nil
}

func (p *parser) parseWhile() (*Simple, error) {
	whileTok := p.advance() // "while"
	cond, err := p.parseListUntil("do", "done")
	if err != nil {
		return nil, err
	}
	if len(cond.Items) == 0 {
		return nil, &ParseError{
			Line:      whileTok.Line,
			Column:    whileTok.Column,
			Offending: tokenOffending(p.peek()),
			Message:   "expected condition after 'while'",
		}
	}
	if _, err := p.expectKeyword("do", "expected 'do' after 'while' condition"); err != nil {
		return nil, err
	}
	body, err := p.parseListUntil("done")
	if err != nil {
		return nil, err
	}
	if _, err := p.expectKeyword("done", "expected 'done' to close 'while'"); err != nil {
		return nil, err
	}
	redirs, err := p.parseRedirs()
	if err != nil {
		return nil, err
	}
	return &Simple{
		Compound: &WhileClause{
			Cond:   cond,
			Body:   body,
			Line:   whileTok.Line,
			Column: whileTok.Column,
		},
		Redirs: redirs,
		Line:   whileTok.Line,
		Column: whileTok.Column,
	}, nil
}

func (p *parser) parseFor() (*Simple, error) {
	forTok := p.advance() // "for"
	varTok := p.peek()
	if varTok.Kind != lexer.TokenWord || !isValidIdent(varTok.Raw) {
		return nil, &ParseError{
			Line:      varTok.Line,
			Column:    varTok.Column,
			Offending: tokenOffending(varTok),
			Message:   "expected valid loop variable name after 'for'",
		}
	}
	p.advance()

	clause := &ForClause{
		Var:    varTok.Raw,
		Line:   forTok.Line,
		Column: forTok.Column,
	}

	p.skipNewlines()
	if isKeyword(p.peek(), "in") {
		p.advance()
		clause.HasIn = true
		for p.peek().Kind == lexer.TokenWord {
			clause.Items = append(clause.Items, tokenToWord(p.advance()))
		}
	}

	sepTok := p.peek()
	switch sepTok.Kind {
	case lexer.TokenSemi, lexer.TokenNewline:
		p.advance()
		p.skipNewlines()
	default:
		if !isKeyword(sepTok, "do") {
			return nil, &ParseError{
				Line:      sepTok.Line,
				Column:    sepTok.Column,
				Offending: tokenOffending(sepTok),
				Message:   "expected ';' or newline before 'do' in 'for' loop",
			}
		}
	}

	if _, err := p.expectKeyword("do", "expected 'do' in 'for' loop"); err != nil {
		return nil, err
	}
	body, err := p.parseListUntil("done")
	if err != nil {
		return nil, err
	}
	clause.Body = body

	if _, err := p.expectKeyword("done", "expected 'done' to close 'for' loop"); err != nil {
		return nil, err
	}
	redirs, err := p.parseRedirs()
	if err != nil {
		return nil, err
	}
	return &Simple{
		Compound: clause,
		Redirs:   redirs,
		Line:     forTok.Line,
		Column:   forTok.Column,
	}, nil
}

func (p *parser) parseFuncParenDef() (*Simple, error) {
	nameTok := p.advance()
	if !isValidIdent(nameTok.Raw) {
		return nil, &ParseError{
			Line:      nameTok.Line,
			Column:    nameTok.Column,
			Offending: tokenOffending(nameTok),
			Message:   fmt.Sprintf("invalid function name %q", nameTok.Raw),
		}
	}
	p.advance() // consume "("
	if rp := p.peek(); rp.Kind != lexer.TokenRParen {
		return nil, &ParseError{
			Line:      rp.Line,
			Column:    rp.Column,
			Offending: tokenOffending(rp),
			Message:   "expected ')' in function definition",
		}
	}
	p.advance()
	p.skipNewlines()

	body, err := p.parseBraceBody()
	if err != nil {
		return nil, err
	}
	redirs, err := p.parseRedirs()
	if err != nil {
		return nil, err
	}
	return &Simple{
		Compound: &FuncDef{
			Name:   nameTok.Raw,
			Body:   body,
			Line:   nameTok.Line,
			Column: nameTok.Column,
		},
		Redirs: redirs,
		Line:   nameTok.Line,
		Column: nameTok.Column,
	}, nil
}

func (p *parser) parseFunctionKeyword() (*Simple, error) {
	fnTok := p.advance() // "function"
	nameTok := p.peek()
	if nameTok.Kind != lexer.TokenWord || !isValidIdent(nameTok.Raw) {
		return nil, &ParseError{
			Line:      nameTok.Line,
			Column:    nameTok.Column,
			Offending: tokenOffending(nameTok),
			Message:   "expected valid function name after 'function'",
		}
	}
	p.advance()
	if p.peek().Kind == lexer.TokenLParen {
		p.advance()
		if rp := p.peek(); rp.Kind != lexer.TokenRParen {
			return nil, &ParseError{
				Line:      rp.Line,
				Column:    rp.Column,
				Offending: tokenOffending(rp),
				Message:   "expected ')' in function definition",
			}
		}
		p.advance()
	}
	p.skipNewlines()

	body, err := p.parseBraceBody()
	if err != nil {
		return nil, err
	}
	redirs, err := p.parseRedirs()
	if err != nil {
		return nil, err
	}
	return &Simple{
		Compound: &FuncDef{
			Name:   nameTok.Raw,
			Body:   body,
			Line:   fnTok.Line,
			Column: fnTok.Column,
		},
		Redirs: redirs,
		Line:   fnTok.Line,
		Column: fnTok.Column,
	}, nil
}

func (p *parser) parseBraceCommand() (*Simple, error) {
	openTok := p.peek()
	body, err := p.parseBraceBody()
	if err != nil {
		return nil, err
	}
	redirs, err := p.parseRedirs()
	if err != nil {
		return nil, err
	}
	return &Simple{
		Compound: &BraceGroup{
			Body:   body,
			Line:   openTok.Line,
			Column: openTok.Column,
		},
		Redirs: redirs,
		Line:   openTok.Line,
		Column: openTok.Column,
	}, nil
}

func (p *parser) parseBraceBody() (*List, error) {
	if _, err := p.expectKeyword("{", "expected '{' to start block"); err != nil {
		return nil, err
	}
	body, err := p.parseListUntil("}")
	if err != nil {
		return nil, err
	}
	if _, err := p.expectKeyword("}", "expected '}' to close block"); err != nil {
		return nil, err
	}
	return body, nil
}

func (p *parser) expectKeyword(kw, msg string) (lexer.Token, error) {
	tok := p.peek()
	if !isKeyword(tok, kw) {
		return lexer.Token{}, &ParseError{
			Line:      tok.Line,
			Column:    tok.Column,
			Offending: tokenOffending(tok),
			Message:   msg,
		}
	}
	return p.advance(), nil
}

func (p *parser) parseRedirs() ([]Redir, error) {
	var redirs []Redir
	for isRedirOp(p.peek().Kind) {
		r, err := p.parseOneRedir()
		if err != nil {
			return nil, err
		}
		redirs = append(redirs, r)
	}
	return redirs, nil
}

func (p *parser) parseOneRedir() (Redir, error) {
	opTok := p.advance()
	if opTok.Kind == lexer.TokenRedirErrToOut {
		return Redir{
			Op:     opTok.Raw,
			Line:   opTok.Line,
			Column: opTok.Column,
		}, nil
	}
	targetTok := p.peek()
	if targetTok.Kind != lexer.TokenWord {
		msg := fmt.Sprintf("expected redirection target after %q, got %q", opTok.Raw, targetTok.Kind)
		if targetTok.Kind == lexer.TokenEOF {
			msg = fmt.Sprintf("expected redirection target after %q, got end of input", opTok.Raw)
		}
		return Redir{}, &ParseError{
			Line:      targetTok.Line,
			Column:    targetTok.Column,
			Offending: tokenOffending(targetTok),
			Message:   msg,
		}
	}
	p.advance()
	return Redir{
		Op:     opTok.Raw,
		Target: tokenToWord(targetTok),
		Line:   opTok.Line,
		Column: opTok.Column,
	}, nil
}

func (p *parser) parseSimple() (*Simple, error) {
	tok := p.peek()
	if isUnexpectedClosingKeyword(tok) {
		return nil, &ParseError{
			Line:      tok.Line,
			Column:    tok.Column,
			Offending: tokenOffending(tok),
			Message:   fmt.Sprintf("unexpected keyword %q", tok.Raw),
		}
	}
	if !isSimpleStart(tok.Kind) {
		if tok.Kind == lexer.TokenEOF {
			return nil, &ParseError{
				Line:    tok.Line,
				Column:  tok.Column,
				Message: "unexpected end of input; expected command",
			}
		}
		return nil, &ParseError{
			Line:      tok.Line,
			Column:    tok.Column,
			Offending: tokenOffending(tok),
			Message:   fmt.Sprintf("unexpected token %q; expected command", tok.Kind),
		}
	}

	cmd := &Simple{
		Line:   tok.Line,
		Column: tok.Column,
	}

	for isSimpleStart(p.peek().Kind) {
		cur := p.peek()
		if isRedirOp(cur.Kind) {
			r, err := p.parseOneRedir()
			if err != nil {
				return nil, err
			}
			cmd.Redirs = append(cmd.Redirs, r)
			continue
		}

		wordTok := p.advance()
		cmd.Args = append(cmd.Args, tokenToWord(wordTok))
	}

	return cmd, nil
}

func tokenToWord(tok lexer.Token) Word {
	return Word{
		Raw:    tok.Raw,
		Parts:  tok.Parts,
		Line:   tok.Line,
		Column: tok.Column,
	}
}

func tokenOffending(tok lexer.Token) string {
	if tok.Kind == lexer.TokenEOF || tok.Kind == lexer.TokenNewline {
		return ""
	}
	if tok.Raw != "" {
		return tok.Raw
	}
	return tok.Kind.String()
}

func isKeyword(tok lexer.Token, kw string) bool {
	return tok.Kind == lexer.TokenWord &&
		len(tok.Parts) == 1 &&
		tok.Parts[0].Kind == lexer.PartLiteral &&
		tok.Parts[0].Value == kw
}

func matchesAnyKeyword(tok lexer.Token, keywords ...string) bool {
	for _, kw := range keywords {
		if isKeyword(tok, kw) {
			return true
		}
	}
	return false
}

func isUnexpectedClosingKeyword(tok lexer.Token) bool {
	return matchesAnyKeyword(tok, "then", "elif", "else", "fi", "do", "done", "}")
}

func isValidIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 {
			if !unicode.IsLetter(r) && r != '_' {
				return false
			}
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return false
		}
	}
	return true
}

func isSimpleStart(k lexer.TokenKind) bool {
	return k == lexer.TokenWord || isRedirOp(k)
}

func isRedirOp(k lexer.TokenKind) bool {
	switch k {
	case lexer.TokenRedirOut, lexer.TokenRedirAppend, lexer.TokenRedirIn, lexer.TokenRedirErr, lexer.TokenRedirErrToOut:
		return true
	default:
		return false
	}
}
