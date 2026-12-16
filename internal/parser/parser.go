/*
Package parser implements a recursive-descent parser for UniShell's bash-style
dialect, turning a token stream from internal/lexer into an AST.

Grammar:

	list       = NEWLINE* ( and_or ( list_sep and_or )* list_sep? )? EOF
	list_sep   = ( ";" | "&" | NEWLINE ) NEWLINE*
	and_or     = pipeline ( ( "&&" | "||" ) NEWLINE* pipeline )*
	pipeline   = simple ( "|" NEWLINE* simple )*
	simple     = ( word | redir )+
	redir      = ( ">" | ">>" | "<" | "2>" ) word | "2>&1"
*/
package parser

import (
	"errors"
	"fmt"

	"github.com/ram02krishna/unishell/internal/lexer"
)

// ParseError describes a syntax or lexical error with 1-based line and column.
type ParseError struct {
	Line    int
	Column  int
	Message string
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("syntax error at line %d, column %d: %s", e.Line, e.Column, e.Message)
}

// Parse tokenizes input and parses it into a List AST.
func Parse(input string) (*List, error) {
	tokens, err := lexer.Lex(input)
	if err != nil {
		var le *lexer.LexError
		if errors.As(err, &le) {
			return nil, &ParseError{
				Line:    le.Line,
				Column:  le.Column,
				Message: le.Message,
			}
		}
		return nil, &ParseError{Line: 1, Column: 1, Message: err.Error()}
	}

	p := &parser{tokens: tokens}
	return p.parseList()
}

type parser struct {
	tokens []lexer.Token
	pos    int
}

func (p *parser) peek() lexer.Token {
	if p.pos >= len(p.tokens) {
		return lexer.Token{Kind: lexer.TokenEOF}
	}
	return p.tokens[p.pos]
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

func (p *parser) parseList() (*List, error) {
	list := &List{}
	p.skipNewlines()

	if p.peek().Kind == lexer.TokenEOF {
		return list, nil
	}

	for p.peek().Kind != lexer.TokenEOF {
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
			return nil, &ParseError{
				Line:    tok.Line,
				Column:  tok.Column,
				Message: fmt.Sprintf("unexpected token %q", tok.Kind),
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
	first, err := p.parseSimple()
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

		nextCmd, err := p.parseSimple()
		if err != nil {
			return nil, err
		}
		pipe.Commands = append(pipe.Commands, nextCmd)
	}

	return pipe, nil
}

func (p *parser) parseSimple() (*Simple, error) {
	tok := p.peek()
	if !isSimpleStart(tok.Kind) {
		if tok.Kind == lexer.TokenEOF {
			return nil, &ParseError{
				Line:    tok.Line,
				Column:  tok.Column,
				Message: "unexpected end of input; expected command",
			}
		}
		return nil, &ParseError{
			Line:    tok.Line,
			Column:  tok.Column,
			Message: fmt.Sprintf("unexpected token %q; expected command", tok.Kind),
		}
	}

	cmd := &Simple{
		Line:   tok.Line,
		Column: tok.Column,
	}

	for isSimpleStart(p.peek().Kind) {
		cur := p.peek()
		if isRedirOp(cur.Kind) {
			opTok := p.advance()
			if opTok.Kind == lexer.TokenRedirErrToOut {
				cmd.Redirs = append(cmd.Redirs, Redir{
					Op:     opTok.Raw,
					Line:   opTok.Line,
					Column: opTok.Column,
				})
				continue
			}
			targetTok := p.peek()
			if targetTok.Kind != lexer.TokenWord {
				msg := fmt.Sprintf("expected redirection target after %q, got %q", opTok.Raw, targetTok.Kind)
				if targetTok.Kind == lexer.TokenEOF {
					msg = fmt.Sprintf("expected redirection target after %q, got end of input", opTok.Raw)
				}
				return nil, &ParseError{
					Line:    targetTok.Line,
					Column:  targetTok.Column,
					Message: msg,
				}
			}
			p.advance()
			cmd.Redirs = append(cmd.Redirs, Redir{
				Op:     opTok.Raw,
				Target: tokenToWord(targetTok),
				Line:   opTok.Line,
				Column: opTok.Column,
			})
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
