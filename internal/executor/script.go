package executor

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/ram02krishna/unishell/internal/builtins"
	"github.com/ram02krishna/unishell/internal/lexer"
	"github.com/ram02krishna/unishell/internal/parser"
)

const maxAliasExpansionDepth = 8

func (e *Executor) execCompound(ctx context.Context, node parser.CompoundNode, streams builtins.IO) int {
	switch c := node.(type) {
	case *parser.IfClause:
		return e.execIf(ctx, c, streams)
	case *parser.ForClause:
		return e.execFor(ctx, c, streams)
	case *parser.WhileClause:
		return e.execWhile(ctx, c, streams)
	case *parser.FuncDef:
		e.Env.SetFunc(c.Name, c.Body)
		return 0
	case *parser.BraceGroup:
		return e.Execute(ctx, c.Body, streams)
	default:
		fmt.Fprintf(streams.Err, "unishell: unsupported compound node %T\n", node)
		return 1
	}
}

func (e *Executor) execIf(ctx context.Context, c *parser.IfClause, streams builtins.IO) int {
	if e.Execute(ctx, c.Cond, streams) == 0 {
		return e.Execute(ctx, c.Then, streams)
	}
	for _, el := range c.Elifs {
		if ctx.Err() != nil {
			return contextExitCode(ctx.Err())
		}
		if _, requested := e.Env.ExitStatus(); requested {
			return e.Env.LastExitCode()
		}
		if _, returned := e.Env.ReturnStatus(); returned && e.Env.FuncDepth() > 0 {
			return e.Env.LastExitCode()
		}
		if e.Execute(ctx, el.Cond, streams) == 0 {
			return e.Execute(ctx, el.Body, streams)
		}
	}
	if c.Else != nil {
		return e.Execute(ctx, c.Else, streams)
	}
	return 0
}

func (e *Executor) execWhile(ctx context.Context, w *parser.WhileClause, streams builtins.IO) int {
	lastCode := 0
	for {
		if ctx.Err() != nil {
			return contextExitCode(ctx.Err())
		}
		if exitCode, requested := e.Env.ExitStatus(); requested {
			return exitCode
		}
		if retCode, returned := e.Env.ReturnStatus(); returned && e.Env.FuncDepth() > 0 {
			return retCode
		}

		condCode := e.Execute(ctx, w.Cond, streams)
		if exitCode, requested := e.Env.ExitStatus(); requested {
			return exitCode
		}
		if retCode, returned := e.Env.ReturnStatus(); returned && e.Env.FuncDepth() > 0 {
			return retCode
		}
		if condCode != 0 {
			break
		}

		lastCode = e.Execute(ctx, w.Body, streams)
		e.Env.SetLastExitCode(lastCode)
	}
	return lastCode
}

func (e *Executor) execFor(ctx context.Context, f *parser.ForClause, streams builtins.IO) int {
	var items []string
	if f.HasIn {
		var err error
		items, err = e.expandArgs(ctx, f.Items, streams.Err)
		if err != nil {
			fmt.Fprintf(streams.Err, "unishell: %v\n", err)
			return 1
		}
	} else {
		items = e.Env.PositionalArgs()
	}

	if len(items) == 0 {
		return 0
	}

	lastCode := 0
	for _, val := range items {
		if ctx.Err() != nil {
			return contextExitCode(ctx.Err())
		}
		if exitCode, requested := e.Env.ExitStatus(); requested {
			return exitCode
		}
		if retCode, returned := e.Env.ReturnStatus(); returned && e.Env.FuncDepth() > 0 {
			return retCode
		}

		e.Env.Set(f.Var, val)
		lastCode = e.Execute(ctx, f.Body, streams)
		e.Env.SetLastExitCode(lastCode)
	}
	return lastCode
}

func (e *Executor) execFunction(ctx context.Context, body *parser.List, args []string, streams builtins.IO) int {
	e.Env.PushScope()
	defer e.Env.PopScope()
	restorePos := e.Env.PushPositional(args)
	defer restorePos()

	code := e.Execute(ctx, body, streams)
	if retCode, returned := e.Env.ReturnStatus(); returned {
		return retCode
	}
	return code
}

func (e *Executor) expandLeadingAlias(words []parser.Word) []parser.Word {
	if len(words) == 0 || e.Env == nil {
		return words
	}
	cur := append([]parser.Word(nil), words...)
	seen := make(map[string]bool)

	for depth := 0; depth < maxAliasExpansionDepth && len(cur) > 0; depth++ {
		first := cur[0]
		if len(first.Parts) != 1 || first.Parts[0].Kind != lexer.PartLiteral {
			break
		}
		name := first.Parts[0].Value
		if seen[name] {
			break
		}
		val, ok := e.Env.GetAlias(name)
		if !ok {
			break
		}
		seen[name] = true

		aliasTokens, err := lexer.Lex(val)
		if err != nil {
			break
		}
		var replacement []parser.Word
		validWordsOnly := true
		for _, tok := range aliasTokens {
			if tok.Kind == lexer.TokenEOF {
				break
			}
			if tok.Kind != lexer.TokenWord {
				validWordsOnly = false
				break
			}
			replacement = append(replacement, parser.Word{
				Raw:    tok.Raw,
				Parts:  tok.Parts,
				Line:   first.Line,
				Column: first.Column,
			})
		}
		if !validWordsOnly || len(replacement) == 0 {
			break
		}
		cur = append(replacement, cur[1:]...)
	}
	return cur
}

func (e *Executor) tryPureAssignments(ctx context.Context, words []parser.Word, errOut io.Writer) (bool, int) {
	if len(words) == 0 {
		return false, 0
	}
	for _, w := range words {
		if !hasLiteralAssignmentPrefix(w) {
			return false, 0
		}
	}

	for _, w := range words {
		expanded, err := e.expandWord(ctx, w, errOut)
		if err != nil {
			fmt.Fprintf(errOut, "unishell: %v\n", err)
			return true, 1
		}
		joined := strings.Join(expanded, " ")
		key, val, ok := strings.Cut(joined, "=")
		if !ok || !isValidAssignmentKey(key) {
			return false, 0
		}
		e.Env.Set(key, val)
	}
	return true, 0
}

func hasLiteralAssignmentPrefix(w parser.Word) bool {
	if len(w.Parts) == 0 || w.Parts[0].Kind != lexer.PartLiteral {
		return false
	}
	key, _, ok := strings.Cut(w.Parts[0].Value, "=")
	return ok && isValidAssignmentKey(key)
}

func isValidAssignmentKey(key string) bool {
	if key == "" {
		return false
	}
	for i, r := range key {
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

func summarizeCompound(node parser.CompoundNode) string {
	switch c := node.(type) {
	case *parser.IfClause:
		return "if ... fi"
	case *parser.ForClause:
		return "for " + c.Var + " ... done"
	case *parser.WhileClause:
		return "while ... done"
	case *parser.FuncDef:
		return c.Name + "() { ... }"
	case *parser.BraceGroup:
		return "{ ... }"
	default:
		return "compound"
	}
}

// LoadStartupRC runs rcPath (or filepath.Join(homeDir, ".unishrc") when rcPath is empty)
// if it exists, applying aliases, exports, prompt settings, and dialect overrides.
func LoadStartupRC(ctx context.Context, exec *Executor, homeDir, rcPath string, streams builtins.IO) (bool, error) {
	streams = streams.Normalize()
	if rcPath == "" {
		if homeDir == "" {
			var err error
			homeDir, err = os.UserHomeDir()
			if err != nil {
				return false, nil
			}
		}
		rcPath = filepath.Join(homeDir, ".unishrc")
	}

	data, err := os.ReadFile(rcPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}

	src := strings.TrimPrefix(string(data), "\xef\xbb\xbf")
	tree, parseErr := parser.Parse(src)
	if parseErr != nil {
		return true, fmt.Errorf("%s: %w", filepath.ToSlash(rcPath), parseErr)
	}
	exec.Execute(ctx, tree, streams)
	return true, nil
}

// RunScriptFile loads and executes a UniShell script file (.ush) with positional
// parameters ($0 script path, $1..$9 args, $#, $@) and shebang support.
func RunScriptFile(ctx context.Context, exec *Executor, scriptPath string, args []string, streams builtins.IO) int {
	streams = streams.Normalize()
	if exec == nil {
		exec = New(builtins.NewDefaultRegistry(), builtins.NewEnvFromOS())
	}

	data, err := os.ReadFile(scriptPath)
	if err != nil {
		fmt.Fprintf(streams.Err, "unishell: %s: %v\n", filepath.ToSlash(scriptPath), err)
		if os.IsNotExist(err) {
			return 127
		}
		return 1
	}

	src := strings.TrimPrefix(string(data), "\xef\xbb\xbf")
	tree, parseErr := parser.Parse(src)
	if parseErr != nil {
		fmt.Fprintf(streams.Err, "unishell: %s: %v\n", filepath.ToSlash(scriptPath), parseErr)
		return 2
	}

	prevScript := exec.Env.ScriptName()
	exec.Env.SetScriptName(scriptPath)
	defer exec.Env.SetScriptName(prevScript)

	restorePos := exec.Env.PushPositional(args)
	defer restorePos()

	code := exec.Execute(ctx, tree, streams)
	if exitCode, requested := exec.Env.ExitStatus(); requested {
		return exitCode
	}
	return code
}
