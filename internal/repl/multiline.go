package repl

import "strings"

// NeedsContinuation reports whether input has an unclosed quote, command
// substitution, trailing backslash escape, or trailing pipe/logical operator.
func NeedsContinuation(input string) bool {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return false
	}

	inSingle := false
	inDouble := false
	escaped := false
	cmdSubDepth := 0

	// Track the last significant non-whitespace, non-comment token boundary.
	lastOp := ""
	var curWord strings.Builder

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
		case '"':
			inDouble = true
			lastOp = ""
			curWord.Reset()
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
		case ' ', '\t', '\r', '\n':
			if curWord.Len() > 0 {
				lastOp = ""
				curWord.Reset()
			}
		case '|':
			curWord.Reset()
			if i+1 < len(input) && input[i+1] == '|' {
				lastOp = "||"
				i++
			} else {
				lastOp = "|"
			}
		case '&':
			curWord.Reset()
			if i+1 < len(input) && input[i+1] == '&' {
				lastOp = "&&"
				i++
			} else {
				lastOp = "&"
			}
		case ';':
			curWord.Reset()
			lastOp = ";"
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

	if inSingle || inDouble || escaped || cmdSubDepth > 0 {
		return true
	}

	switch lastOp {
	case "|", "||", "&&":
		return true
	default:
		return false
	}
}
