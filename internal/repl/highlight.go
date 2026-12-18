package repl

import (
	"os/exec"
	"strings"
)

const (
	ansiReset   = "\x1b[0m"
	ansiGreen   = "\x1b[32m"
	ansiRed     = "\x1b[31m"
	ansiYellow  = "\x1b[33m"
	ansiCyan    = "\x1b[36m"
	ansiMagenta = "\x1b[35m"
	ansiGray    = "\x1b[90m"
)

// Highlighter applies ANSI syntax colors to shell input while preserving exact
// character positions for the interactive line editor.
type Highlighter struct {
	IsKnownCommand func(name string) bool
}

// NewDefaultCommandLookup builds a command-existence predicate checking
// builtins, dialect command names, "explain", and PATH executables.
func NewDefaultCommandLookup(builtinNames, dialectNames []string) func(string) bool {
	known := make(map[string]bool, len(builtinNames)+len(dialectNames)+1)
	for _, b := range builtinNames {
		known[b] = true
	}
	for _, d := range dialectNames {
		known[strings.ToLower(d)] = true
	}
	known["explain"] = true
	known["remote"] = true
	for _, kw := range []string{"if", "then", "elif", "else", "fi", "for", "in", "do", "done", "while", "function", "{", "}"} {
		known[kw] = true
	}

	return func(cmd string) bool {
		if cmd == "" {
			return false
		}
		if known[cmd] || known[strings.ToLower(cmd)] {
			return true
		}
		_, err := exec.LookPath(cmd)
		return err == nil
	}
}

// Highlight renders line with ANSI colors for valid commands, unknown commands,
// strings, operators, variable references, and comments.
func (h *Highlighter) Highlight(line string) string {
	if line == "" {
		return ""
	}

	var out strings.Builder
	atCmdPos := true
	n := len(line)

	for i := 0; i < n; {
		ch := line[i]

		// Preserve inline whitespace verbatim.
		if ch == ' ' || ch == '\t' || ch == '\r' {
			out.WriteByte(ch)
			i++
			continue
		}
		if ch == '\n' {
			out.WriteByte(ch)
			atCmdPos = true
			i++
			continue
		}

		// Comment at start of a token runs to end of line.
		if ch == '#' {
			end := strings.IndexByte(line[i:], '\n')
			if end < 0 {
				end = n - i
			}
			out.WriteString(ansiGray)
			out.WriteString(line[i : i+end])
			out.WriteString(ansiReset)
			i += end
			continue
		}

		// Operators.
		if opLen, isSep := matchOperator(line[i:]); opLen > 0 {
			out.WriteString(ansiCyan)
			out.WriteString(line[i : i+opLen])
			out.WriteString(ansiReset)
			if isSep {
				atCmdPos = true
			} else {
				atCmdPos = false
			}
			i += opLen
			continue
		}

		// Scan a word (possibly containing mixed quotes, escapes, or variables).
		end := scanWordEnd(line, i)
		word := line[i:end]

		if atCmdPos && !strings.HasPrefix(word, "'") && !strings.HasPrefix(word, `"`) {
			color := ansiRed
			if h != nil && h.IsKnownCommand != nil && h.IsKnownCommand(word) {
				color = ansiGreen
			}
			out.WriteString(color)
			out.WriteString(word)
			out.WriteString(ansiReset)
			atCmdPos = false
		} else {
			out.WriteString(highlightWordSegments(word))
			atCmdPos = false
		}

		i = end
	}

	return out.String()
}

func matchOperator(s string) (length int, resetsCmd bool) {
	if strings.HasPrefix(s, "2>&1") {
		return 4, false
	}
	if strings.HasPrefix(s, "||") || strings.HasPrefix(s, "&&") {
		return 2, true
	}
	if strings.HasPrefix(s, ">>") || strings.HasPrefix(s, "2>") {
		return 2, false
	}
	switch s[0] {
	case '|', '&', ';':
		return 1, true
	case '>', '<':
		return 1, false
	}
	return 0, false
}

func scanWordEnd(line string, start int) int {
	n := len(line)
	inSingle := false
	inDouble := false
	i := start

	for i < n {
		ch := line[i]
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			i++
			continue
		}
		if ch == '\\' && i+1 < n {
			i += 2
			continue
		}
		if inDouble {
			if ch == '"' {
				inDouble = false
			}
			i++
			continue
		}
		if ch == '\'' {
			inSingle = true
			i++
			continue
		}
		if ch == '"' {
			inDouble = true
			i++
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			break
		}
		if opLen, _ := matchOperator(line[i:]); opLen > 0 {
			break
		}
		i++
	}
	return i
}

func highlightWordSegments(word string) string {
	var out strings.Builder
	n := len(word)

	for i := 0; i < n; {
		ch := word[i]
		switch ch {
		case '\'':
			end := strings.IndexByte(word[i+1:], '\'')
			if end < 0 {
				end = n - (i + 1)
			} else {
				end++ // include closing quote
			}
			out.WriteString(ansiYellow)
			out.WriteString(word[i : i+1+end])
			out.WriteString(ansiReset)
			i += 1 + end

		case '"':
			j := i + 1
			for j < n {
				if word[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if word[j] == '"' {
					j++
					break
				}
				j++
			}
			out.WriteString(ansiYellow)
			out.WriteString(word[i:j])
			out.WriteString(ansiReset)
			i = j

		case '$':
			j := i + 1
			if j < n && word[j] == '?' {
				j++
			} else if j < n && word[j] == '{' {
				if closeIdx := strings.IndexByte(word[j+1:], '}'); closeIdx >= 0 {
					j += 2 + closeIdx
				} else {
					j = n
				}
			} else if j < n && isIdentStart(word[j]) {
				j++
				for j < n && isIdentPart(word[j]) {
					j++
				}
			}
			if j > i+1 {
				out.WriteString(ansiMagenta)
				out.WriteString(word[i:j])
				out.WriteString(ansiReset)
				i = j
				continue
			}
			out.WriteByte(ch)
			i++

		default:
			if ch == '\\' && i+1 < n {
				out.WriteString(word[i : i+2])
				i += 2
				continue
			}
			out.WriteByte(ch)
			i++
		}
	}
	return out.String()
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}
