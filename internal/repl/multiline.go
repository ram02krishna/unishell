package repl

import "strings"

// NeedsContinuation reports whether input has an unclosed quote, command
// substitution, trailing backslash escape, trailing pipe/logical operator, or
// an unclosed control-flow block (if/fi, for/while/done, {/}).
func NeedsContinuation(input string) bool {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return false
	}

	inSingle := false
	inDouble := false
	escaped := false
	cmdSubDepth := 0

	// Track the last significant non-whitespace, non-comment token boundary
	// as well as control-flow block nesting depth.
	lastOp := ""
	expectCommandPos := true
	ifDepth := 0
	loopDepth := 0
	braceDepth := 0
	var curWord strings.Builder

	flushWord := func() {
		if curWord.Len() == 0 {
			return
		}
		w := curWord.String()
		curWord.Reset()
		lastOp = ""

		if cmdSubDepth > 0 {
			expectCommandPos = false
			return
		}

		if expectCommandPos {
			switch w {
			case "if":
				ifDepth++
			case "fi":
				if ifDepth > 0 {
					ifDepth--
				}
			case "for", "while":
				loopDepth++
			case "done":
				if loopDepth > 0 {
					loopDepth--
				}
			case "{":
				braceDepth++
			case "}":
				if braceDepth > 0 {
					braceDepth--
				}
			}
		}

		switch w {
		case "if", "then", "elif", "else", "do", "{":
			expectCommandPos = true
		default:
			expectCommandPos = false
		}
	}

	for i := 0; i < len(input); i++ {
		ch := input[i]

		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			continue
		}

		if escaped {
			escaped = false
			continue
		}

		if ch == '\\' {
			escaped = true
			continue
		}

		if inDouble {
			if ch == '"' {
				inDouble = false
			} else if ch == '$' && i+1 < len(input) && input[i+1] == '(' {
				cmdSubDepth++
				i++
			}
			continue
		}

		switch ch {
		case '\'':
			inSingle = true
			lastOp = ""
			curWord.Reset()
			expectCommandPos = false
		case '"':
			inDouble = true
			lastOp = ""
			curWord.Reset()
			expectCommandPos = false
		case '#':
			// Comment at token boundary runs to end of line.
			if curWord.Len() == 0 {
				nl := strings.IndexByte(input[i:], '\n')
				if nl < 0 {
					i = len(input)
				} else {
					i += nl - 1
				}
			} else {
				curWord.WriteByte(ch)
			}
		case ' ', '\t', '\r':
			flushWord()
		case '\n':
			flushWord()
			expectCommandPos = true
		case '|':
			flushWord()
			if i+1 < len(input) && input[i+1] == '|' {
				lastOp = "||"
				i++
			} else {
				lastOp = "|"
			}
			expectCommandPos = true
		case '&':
			flushWord()
			if i+1 < len(input) && input[i+1] == '&' {
				lastOp = "&&"
				i++
			} else {
				lastOp = "&"
			}
			expectCommandPos = true
		case ';':
			flushWord()
			lastOp = ";"
			expectCommandPos = true
		case '$':
			if i+1 < len(input) && input[i+1] == '(' {
				cmdSubDepth++
				i++
			}
			lastOp = ""
			curWord.WriteByte(ch)
		case ')':
			if cmdSubDepth > 0 {
				cmdSubDepth--
			}
			lastOp = ""
			curWord.WriteByte(ch)
		default:
			lastOp = ""
			curWord.WriteByte(ch)
		}
	}

	flushWord()

	if inSingle || inDouble || escaped || cmdSubDepth > 0 {
		return true
	}
	if ifDepth > 0 || loopDepth > 0 || braceDepth > 0 {
		return true
	}

	switch lastOp {
	case "|", "||", "&&":
		return true
	default:
		return false
	}
}
