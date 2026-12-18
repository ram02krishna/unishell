package executor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/lexer"
	"github.com/ram02krishna/unishell/internal/parser"
)

type wordSegment struct {
	text string
	glob bool
}

func (e *Executor) expandArgs(ctx context.Context, words []parser.Word, errOut io.Writer) ([]string, error) {
	var out []string
	for _, w := range words {
		expanded, err := e.expandWord(ctx, w, errOut)
		if err != nil {
			return nil, err
		}
		out = append(out, expanded...)
	}
	return out, nil
}

func (e *Executor) expandRedirTarget(ctx context.Context, w parser.Word, errOut io.Writer) (string, error) {
	expanded, err := e.expandWord(ctx, w, errOut)
	if err != nil {
		return "", err
	}
	if len(expanded) == 0 {
		return "", fmt.Errorf("ambiguous or empty redirect target %q", w.Raw)
	}
	if len(expanded) > 1 {
		return "", fmt.Errorf("ambiguous redirect target %q (%d matches)", w.Raw, len(expanded))
	}
	return expanded[0], nil
}

func (e *Executor) expandWord(ctx context.Context, w parser.Word, errOut io.Writer) ([]string, error) {
	// "$@" expands each positional parameter as its own field without globbing,
	// yielding zero arguments when $# == 0.
	if len(w.Parts) == 1 && w.Parts[0].Kind == lexer.PartVar && w.Parts[0].Value == "@" {
		pos := e.Env.PositionalArgs()
		if len(pos) == 0 {
			return nil, nil
		}
		if w.Parts[0].Quoted {
			return pos, nil
		}
		var out []string
		for _, p := range pos {
			for _, f := range strings.Fields(p) {
				out = append(out, expandGlobSegments([]wordSegment{{text: f, glob: true}})...)
			}
		}
		return out, nil
	}

	// Pure unquoted command substitution performs field splitting on whitespace,
	// while double-quoted "$(...)" preserves spaces as a single argument.
	if len(w.Parts) == 1 && w.Parts[0].Kind == lexer.PartCmdSub && !w.Parts[0].Quoted {
		captured, err := e.evalCmdSub(ctx, w.Parts[0].Value, errOut)
		if err != nil {
			return nil, err
		}
		fields := strings.Fields(captured)
		if len(fields) == 0 {
			return nil, nil
		}
		var out []string
		for _, f := range fields {
			out = append(out, expandGlobSegments([]wordSegment{{text: f, glob: true}})...)
		}
		return out, nil
	}

	segs := make([]wordSegment, 0, len(w.Parts))
	for i, p := range w.Parts {
		switch p.Kind {
		case lexer.PartLiteral:
			val := p.Value
			if i == 0 && (val == "~" || strings.HasPrefix(val, "~/") || strings.HasPrefix(val, `~\`)) && (val == "~" || len(w.Parts) >= 1) {
				// Only expand standalone "~" if there are no remaining segments or it starts with ~/ or ~\
				if val != "~" || len(w.Parts) == 1 {
					home := e.resolveHomeDir()
					if home != "" {
						segs = append(segs, wordSegment{text: home, glob: false})
						val = val[1:]
						if val == "" {
							continue
						}
					}
				}
			}
			segs = append(segs, wordSegment{text: val, glob: true})

		case lexer.PartSingleQuoted, lexer.PartDoubleQuoted, lexer.PartEscaped:
			segs = append(segs, wordSegment{text: p.Value, glob: false})

		case lexer.PartVar:
			val := e.resolveVar(p.Value)
			segs = append(segs, wordSegment{text: val, glob: !p.Quoted})

		case lexer.PartCmdSub:
			captured, err := e.evalCmdSub(ctx, p.Value, errOut)
			if err != nil {
				return nil, err
			}
			segs = append(segs, wordSegment{text: captured, glob: !p.Quoted})

		case lexer.PartArith:
			val, err := e.evalArith(p.Value)
			if err != nil {
				return nil, err
			}
			segs = append(segs, wordSegment{text: strconv.FormatInt(val, 10), glob: false})
		}
	}

	return expandGlobSegments(segs), nil
}

func (e *Executor) resolveVar(name string) string {
	switch name {
	case "?":
		return strconv.Itoa(e.Env.LastExitCode())
	case "#":
		return strconv.Itoa(e.Env.ArgCount())
	case "@":
		return strings.Join(e.Env.PositionalArgs(), " ")
	}
	if len(name) >= 1 && name[0] >= '0' && name[0] <= '9' {
		if idx, err := strconv.Atoi(name); err == nil {
			v, _ := e.Env.GetPositional(idx)
			return v
		}
	}
	val, _ := e.Env.Get(name)
	return val
}

func (e *Executor) evalCmdSub(ctx context.Context, script string, errOut io.Writer) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	tree, err := parser.Parse(script)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	subExec := &Executor{
		Registry: e.Registry,
		Env:      e.Env.Clone(),
	}
	subExec.Execute(ctx, tree, builtins.IO{
		In:  strings.NewReader(""),
		Out: &buf,
		Err: errOut,
	})
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return strings.TrimRight(buf.String(), "\r\n"), nil
}

func (e *Executor) resolveHomeDir() string {
	if home, ok := e.Env.Get("HOME"); ok && home != "" {
		return home
	}
	if home, ok := e.Env.Get("USERPROFILE"); ok && home != "" {
		return home
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

func expandGlobSegments(segs []wordSegment) []string {
	var literal strings.Builder
	hasGlob := false
	for _, s := range segs {
		literal.WriteString(s.text)
		if s.glob && strings.ContainsAny(s.text, "*?[") {
			hasGlob = true
		}
	}

	if !hasGlob {
		return []string{literal.String()}
	}

	var pattern strings.Builder
	for _, s := range segs {
		if s.glob {
			pattern.WriteString(s.text)
			continue
		}
		// Bracket-escape metacharacters so quoted/escaped literals match
		// identically across Unix and Windows (where '\' is a path separator).
		for _, r := range s.text {
			switch r {
			case '*', '?', '[':
				pattern.WriteByte('[')
				pattern.WriteRune(r)
				pattern.WriteByte(']')
			default:
				pattern.WriteRune(r)
			}
		}
	}

	matches, err := filepath.Glob(pattern.String())
	if err != nil || len(matches) == 0 {
		return []string{literal.String()}
	}
	sort.Strings(matches)
	return matches
}
