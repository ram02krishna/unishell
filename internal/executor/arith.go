package executor

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

func (e *Executor) evalArith(expr string) (int64, error) {
	p := &arithParser{
		src: strings.TrimSpace(expr),
		env: e,
	}
	if p.src == "" {
		return 0, nil
	}
	val, err := p.parseAddSub()
	if err != nil {
		return 0, err
	}
	p.skipSpace()
	if p.pos < len(p.src) {
		return 0, fmt.Errorf("unexpected arithmetic token near %q", p.src[p.pos:])
	}
	return val, nil
}

type arithParser struct {
	src string
	pos int
	env *Executor
}

func (p *arithParser) skipSpace() {
	for p.pos < len(p.src) && unicode.IsSpace(rune(p.src[p.pos])) {
		p.pos++
	}
}

func (p *arithParser) parseAddSub() (int64, error) {
	left, err := p.parseMulDiv()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpace()
		if p.pos >= len(p.src) {
			return left, nil
		}
		op := p.src[p.pos]
		if op != '+' && op != '-' {
			return left, nil
		}
		p.pos++
		right, err := p.parseMulDiv()
		if err != nil {
			return 0, err
		}
		if op == '+' {
			left += right
		} else {
			left -= right
		}
	}
}

func (p *arithParser) parseMulDiv() (int64, error) {
	left, err := p.parseUnary()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpace()
		if p.pos >= len(p.src) {
			return left, nil
		}
		op := p.src[p.pos]
		if op != '*' && op != '/' && op != '%' {
			return left, nil
		}
		p.pos++
		right, err := p.parseUnary()
		if err != nil {
			return 0, err
		}
		switch op {
		case '*':
			left *= right
		case '/':
			if right == 0 {
				return 0, fmt.Errorf("division by zero in arithmetic expansion")
			}
			left /= right
		case '%':
			if right == 0 {
				return 0, fmt.Errorf("modulo by zero in arithmetic expansion")
			}
			left %= right
		}
	}
}

func (p *arithParser) parseUnary() (int64, error) {
	p.skipSpace()
	if p.pos < len(p.src) {
		switch p.src[p.pos] {
		case '+':
			p.pos++
			return p.parseUnary()
		case '-':
			p.pos++
			v, err := p.parseUnary()
			return -v, err
		}
	}
	return p.parsePrimary()
}

func (p *arithParser) parsePrimary() (int64, error) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return 0, fmt.Errorf("unexpected end of arithmetic expression")
	}

	if p.src[p.pos] == '(' {
		p.pos++
		v, err := p.parseAddSub()
		if err != nil {
			return 0, err
		}
		p.skipSpace()
		if p.pos >= len(p.src) || p.src[p.pos] != ')' {
			return 0, fmt.Errorf("missing ')' in arithmetic expression")
		}
		p.pos++
		return v, nil
	}

	if p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
		start := p.pos
		for p.pos < len(p.src) && (unicode.IsDigit(rune(p.src[p.pos])) || p.src[p.pos] == 'x' || p.src[p.pos] == 'X' || (p.src[p.pos] >= 'a' && p.src[p.pos] <= 'f') || (p.src[p.pos] >= 'A' && p.src[p.pos] <= 'F')) {
			p.pos++
		}
		v, err := strconv.ParseInt(p.src[start:p.pos], 0, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid number %q in arithmetic expression", p.src[start:p.pos])
		}
		return v, nil
	}

	if p.src[p.pos] == '$' {
		p.pos++
		if p.pos < len(p.src) && (p.src[p.pos] == '?' || p.src[p.pos] == '#' || (p.src[p.pos] >= '0' && p.src[p.pos] <= '9')) {
			name := string(p.src[p.pos])
			p.pos++
			return p.varAsInt(name)
		}
	}

	if isIdentStartByte(p.src[p.pos]) {
		start := p.pos
		for p.pos < len(p.src) && isIdentContByte(p.src[p.pos]) {
			p.pos++
		}
		return p.varAsInt(p.src[start:p.pos])
	}

	return 0, fmt.Errorf("invalid character %q in arithmetic expression", p.src[p.pos])
}

func (p *arithParser) varAsInt(name string) (int64, error) {
	raw := strings.TrimSpace(p.env.resolveVar(name))
	if raw == "" {
		return 0, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("variable %q (%q) is not an integer", name, raw)
	}
	return v, nil
}

func isIdentStartByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentContByte(b byte) bool {
	return isIdentStartByte(b) || (b >= '0' && b <= '9')
}
