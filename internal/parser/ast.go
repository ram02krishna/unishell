package parser

import (
	"fmt"
	"strings"

	"github.com/ram02krishna/unishell/internal/lexer"
)

// Word represents a single command argument or redirection target, retaining
// its lexical parts so the executor can enforce quoting and glob rules.
type Word struct {
	Raw    string
	Parts  []lexer.WordPart
	Line   int
	Column int
}

// HasGlob reports whether the word contains an unquoted, unescaped glob
// metacharacter (* or ?).
func (w Word) HasGlob() bool {
	for _, p := range w.Parts {
		if p.Kind == lexer.PartLiteral && strings.ContainsAny(p.Value, "*?") {
			return true
		}
	}
	return false
}

// Redir represents an I/O redirection attached to a Simple command.
type Redir struct {
	Op     string // ">", ">>", "<", "2>", or "2>&1"
	Target Word
	Line   int
	Column int
}

// Simple represents a single command invocation with arguments and redirections.
type Simple struct {
	Args   []Word
	Redirs []Redir
	Line   int
	Column int
}

// Pipeline represents one or more Simple commands connected by pipes (|).
type Pipeline struct {
	Commands []*Simple
	Line     int
	Column   int
}

// AndOrBranch pairs a conditional operator ("&&" or "||") with the next Pipeline.
type AndOrBranch struct {
	Op       string // "&&" or "||"
	Pipeline *Pipeline
}

// AndOr represents a pipeline optionally chained with && and || operators.
type AndOr struct {
	First  *Pipeline
	Rest   []AndOrBranch
	Line   int
	Column int
}

// ListItem represents one AndOr entry inside a List, optionally backgrounded (&).
type ListItem struct {
	Cmd        *AndOr
	Background bool
}

// List is the top-level AST node representing a sequence of commands.
type List struct {
	Items []ListItem
}

// Format renders a human-readable tree representation of a parsed List AST.
func Format(list *List) string {
	if list == nil || len(list.Items) == 0 {
		return "List (empty)\n"
	}

	var b strings.Builder
	b.WriteString("List\n")
	for i, item := range list.Items {
		bg := ""
		if item.Background {
			bg = " [background]"
		}
		fmt.Fprintf(&b, "  Item[%d]%s\n", i, bg)
		formatAndOr(&b, item.Cmd, "    ")
	}
	return b.String()
}

func formatAndOr(b *strings.Builder, ao *AndOr, indent string) {
	if ao == nil {
		return
	}
	fmt.Fprintf(b, "%sAndOr\n", indent)
	formatPipeline(b, ao.First, indent+"  ", "")
	for _, branch := range ao.Rest {
		formatPipeline(b, branch.Pipeline, indent+"  ", branch.Op+" ")
	}
}

func formatPipeline(b *strings.Builder, p *Pipeline, indent, prefix string) {
	if p == nil {
		return
	}
	fmt.Fprintf(b, "%s%sPipeline (%d stage(s))\n", indent, prefix, len(p.Commands))
	for i, cmd := range p.Commands {
		formatSimple(b, cmd, indent+"  ", i)
	}
}

func formatSimple(b *strings.Builder, s *Simple, indent string, idx int) {
	if s == nil {
		return
	}
	fmt.Fprintf(b, "%sSimple[%d] (line %d, col %d)\n", indent, idx, s.Line, s.Column)
	for _, arg := range s.Args {
		fmt.Fprintf(b, "%s  Arg: %s\n", indent, formatWord(arg))
	}
	for _, r := range s.Redirs {
		if r.Op == "2>&1" {
			fmt.Fprintf(b, "%s  Redir(%s)\n", indent, r.Op)
			continue
		}
		fmt.Fprintf(b, "%s  Redir(%s): %s\n", indent, r.Op, formatWord(r.Target))
	}
}

func formatWord(w Word) string {
	var parts []string
	for _, p := range w.Parts {
		switch p.Kind {
		case lexer.PartVar:
			if p.Braced {
				parts = append(parts, fmt.Sprintf("var(${%s}, quoted=%t)", p.Value, p.Quoted))
			} else {
				parts = append(parts, fmt.Sprintf("var($%s, quoted=%t)", p.Value, p.Quoted))
			}
		default:
			parts = append(parts, fmt.Sprintf("%s(%q)", p.Kind, p.Value))
		}
	}
	if w.HasGlob() {
		return fmt.Sprintf("%q [%s] <glob>", w.Raw, strings.Join(parts, " + "))
	}
	return fmt.Sprintf("%q [%s]", w.Raw, strings.Join(parts, " + "))
}
