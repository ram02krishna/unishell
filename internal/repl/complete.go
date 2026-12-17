package repl

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/reeflective/readline"
)

// Candidate represents one tab-completion suggestion.
type Candidate struct {
	Value       string
	Description string
	Category    string
}

// Completer provides context-aware completion for builtin names, PATH
// executables, builtin flags, dialect commands, and file paths.
type Completer struct {
	Builtins            []string
	DialectCommands     []string
	BuiltinFlags        map[string][]string
	ListPathExecutables func() []string
	ListFiles           func(prefix string) []string
}

// DefaultDialectCommands lists dialect-specific command names across cmd,
// PowerShell, bash, and macOS.
func DefaultDialectCommands() []string {
	return []string{
		// Cmd
		"dir", "type", "copy", "move", "del", "erase", "md", "cls", "findstr",
		"tasklist", "taskkill", "ipconfig", "set",
		// PowerShell
		"Get-ChildItem", "Get-Content", "Copy-Item", "Move-Item", "Remove-Item",
		"New-Item", "Select-String", "Get-Location", "Set-Location", "Write-Output",
		"Clear-Host", "Get-Process", "Stop-Process", "Get-NetIPConfiguration", "Get-PSDrive",
		// Bash network
		"ifconfig", "ip",
		// macOS-only
		"open", "pbcopy", "pbpaste", "say", "caffeinate", "sw_vers",
		"system_profiler", "diskutil", "launchctl", "defaults", "networksetup",
		"scutil", "pmset", "mdfind", "osascript", "hdiutil", "codesign", "vm_stat",
	}
}

// DefaultBuiltinFlags returns known flags for UniShell builtins and dialect commands.
func DefaultBuiltinFlags() map[string][]string {
	return map[string][]string{
		"ls":            {"-l", "-a", "-R", "-h", "-G", "--color", "--help"},
		"dir":           {"/w", "/a", "/s", "/b"},
		"Get-ChildItem": {"-Recurse", "-Force", "-Name", "-Path"},
		"cat":           {"--help"},
		"Get-Content":   {"-Path"},
		"cp":            {"-r", "-R", "--help"},
		"Copy-Item":     {"-Recurse", "-Force", "-Path", "-Destination"},
		"mv":            {"--help"},
		"Move-Item":     {"-Force", "-Path", "-Destination"},
		"rm":            {"-r", "-R", "-f", "--help"},
		"del":           {"/s", "/q", "/f"},
		"Remove-Item":   {"-Recurse", "-Force", "-Path"},
		"mkdir":         {"-p", "--help"},
		"New-Item":      {"-ItemType", "-Path", "-Force"},
		"touch":         {"--help"},
		"stat":          {"-c", "-f", "--help"},
		"head":          {"-n", "--help"},
		"tail":          {"-n", "-f", "--help"},
		"wc":            {"-l", "-w", "-c", "--help"},
		"grep":          {"-i", "-n", "-v", "-r", "--help"},
		"findstr":       {"/i", "/n", "/v", "/s", "/c:"},
		"Select-String": {"-Pattern", "-Path", "-CaseSensitive", "-NotMatch"},
		"find":          {"-name", "-type", "--help"},
		"sort":          {"-r", "-n", "-u", "-f", "--help"},
		"uniq":          {"-c", "-d", "-u", "-i", "--help"},
		"date":          {"-u", "-d", "-v", "--help"},
		"sed":           {"-i", "--help"},
		"xargs":         {"-r", "-n", "--help"},
		"echo":          {"-n", "--help"},
		"Write-Output":  {"-NoNewline", "-InputObject"},
		"ps":            {"aux", "-f", "--filter", "--help"},
		"Get-Process":   {"-Name"},
		"tasklist":      {"/fi", "/v", "/nh"},
		"kill":          {"-9", "-TERM", "-KILL", "-INT", "--help"},
		"taskkill":      {"/pid", "/im", "/f"},
		"Stop-Process":  {"-Id", "-Name", "-Force"},
		"df":            {"-h", "--help"},
		"du":            {"-s", "-h", "-a", "--help"},
		"netinfo":       {"--bsd", "--help"},
		"ipconfig":      {"/all"},
		"dialect":       {"bash", "mac", "cmd", "powershell", "auto", "--help"},
		"jobs":          {"--help"},
		"fg":            {"--help"},
		"bg":            {"--help"},
	}
}

// NewCompleter constructs a Completer configured with defaults for builtins,
// dialect commands, flags, PATH scanning, and filesystem paths.
func NewCompleter(builtinNames []string) *Completer {
	return &Completer{
		Builtins:            append([]string(nil), builtinNames...),
		DialectCommands:     DefaultDialectCommands(),
		BuiltinFlags:        DefaultBuiltinFlags(),
		ListPathExecutables: ScanPathExecutables,
		ListFiles:           CompleteFilePaths,
	}
}

// Complete computes completion candidates for line at byte/rune offset cursor.
func (c *Completer) Complete(line string, cursor int) (string, []Candidate) {
	if cursor > len(line) {
		cursor = len(line)
	}
	if cursor < 0 {
		cursor = 0
	}

	prefixLine := line[:cursor]
	segStart := lastCommandBoundary(prefixLine)
	segment := prefixLine[segStart:]

	tokens, currentWord := splitCompletionTokens(segment)
	hasPathSep := strings.ContainsAny(currentWord, `/\`)

	// Command position (first token of current pipeline/list stage).
	if len(tokens) == 0 && !hasPathSep {
		return currentWord, c.completeCommands(currentWord)
	}

	// Special argument completion for `dialect <mode>`.
	if len(tokens) == 1 && strings.EqualFold(tokens[0], "dialect") && !strings.HasPrefix(currentWord, "-") {
		return currentWord, filterCandidates(currentWord, []string{"bash", "mac", "cmd", "powershell", "auto"}, "dialect mode", "dialect")
	}

	// Flag completion for known builtins / dialect commands.
	if len(tokens) >= 1 && (strings.HasPrefix(currentWord, "-") || isCmdSlashCompletion(tokens[0], currentWord)) {
		if flags := c.lookupFlags(tokens[0]); len(flags) > 0 {
			return currentWord, filterCandidates(currentWord, flags, "flag", "flags")
		}
	}

	// Fallback: file path completion.
	if c.ListFiles != nil {
		files := c.ListFiles(currentWord)
		out := make([]Candidate, 0, len(files))
		for _, f := range files {
			desc := "file"
			if strings.HasSuffix(f, "/") {
				desc = "directory"
			}
			out = append(out, Candidate{Value: f, Description: desc, Category: "files"})
		}
		return currentWord, out
	}

	return currentWord, nil
}

// ReadlineCompleter adapts Complete to github.com/reeflective/readline.
func (c *Completer) ReadlineCompleter(line []rune, cursor int) readline.Completions {
	byteCursor := len(string(line[:minInt(cursor, len(line))]))
	prefix, candidates := c.Complete(string(line), byteCursor)
	if len(candidates) == 0 {
		return readline.Completions{}
	}

	byCat := map[string][]string{}
	var cats []string
	for _, cand := range candidates {
		if _, exists := byCat[cand.Category]; !exists {
			cats = append(cats, cand.Category)
		}
		byCat[cand.Category] = append(byCat[cand.Category], cand.Value, cand.Description)
	}

	var merged readline.Completions
	for i, cat := range cats {
		comp := readline.CompleteValuesDescribed(byCat[cat]...).Tag(cat)
		if cat == "files" {
			comp = comp.NoSpace('/')
		}
		if i == 0 {
			merged = comp
		} else {
			merged = merged.Merge(comp)
		}
	}
	return merged.Prefix(prefix)
}

func (c *Completer) completeCommands(prefix string) []Candidate {
	seen := map[string]bool{}
	var out []Candidate

	add := func(vals []string, desc, cat string) {
		for _, v := range vals {
			if seen[v] {
				continue
			}
			if matchPrefixFold(v, prefix) {
				seen[v] = true
				out = append(out, Candidate{Value: v, Description: desc, Category: cat})
			}
		}
	}

	add(c.Builtins, "builtin", "builtins")
	add([]string{"explain"}, "explain command across dialects", "builtins")
	add(c.DialectCommands, "dialect command", "dialects")
	if c.ListPathExecutables != nil {
		add(c.ListPathExecutables(), "executable", "commands")
	}

	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Value) < strings.ToLower(out[j].Value)
	})
	return out
}

func (c *Completer) lookupFlags(cmd string) []string {
	if flags, ok := c.BuiltinFlags[cmd]; ok {
		return flags
	}
	for k, flags := range c.BuiltinFlags {
		if strings.EqualFold(k, cmd) {
			return flags
		}
	}
	return nil
}

func filterCandidates(prefix string, items []string, desc, cat string) []Candidate {
	var out []Candidate
	for _, item := range items {
		if matchPrefixFold(item, prefix) {
			out = append(out, Candidate{Value: item, Description: desc, Category: cat})
		}
	}
	return out
}

func matchPrefixFold(candidate, prefix string) bool {
	if prefix == "" {
		return true
	}
	return strings.HasPrefix(strings.ToLower(candidate), strings.ToLower(prefix))
}

func isCmdSlashCompletion(cmd, word string) bool {
	if !strings.HasPrefix(word, "/") {
		return false
	}
	switch strings.ToLower(cmd) {
	case "dir", "del", "copy", "move", "findstr", "tasklist", "taskkill", "ipconfig":
		return true
	default:
		return false
	}
}

func lastCommandBoundary(s string) int {
	inSingle := false
	inDouble := false
	boundary := 0

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			continue
		}
		if ch == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if inDouble {
			if ch == '"' {
				inDouble = false
			}
			continue
		}
		switch ch {
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case '|', '&', ';', '\n':
			boundary = i + 1
		}
	}
	return boundary
}

func splitCompletionTokens(segment string) (completed []string, current string) {
	var cur strings.Builder
	inToken := false
	inSingle := false
	inDouble := false

	for i := 0; i < len(segment); i++ {
		ch := segment[i]
		if inSingle {
			inToken = true
			if ch == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		if ch == '\\' && i+1 < len(segment) {
			inToken = true
			i++
			cur.WriteByte(segment[i])
			continue
		}
		if inDouble {
			inToken = true
			if ch == '"' {
				inDouble = false
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		switch ch {
		case '\'':
			inToken = true
			inSingle = true
		case '"':
			inToken = true
			inDouble = true
		case ' ', '\t':
			if inToken {
				completed = append(completed, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			inToken = true
			cur.WriteByte(ch)
		}
	}

	if inToken {
		return completed, cur.String()
	}
	return completed, ""
}

// ScanPathExecutables returns sorted unique executable names found in PATH.
func ScanPathExecutables() []string {
	pathEnv := os.Getenv("PATH")
	if pathEnv == "" {
		return nil
	}
	seen := map[string]bool{}
	var out []string

	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if runtime.GOOS == "windows" {
				ext := strings.ToLower(filepath.Ext(name))
				switch ext {
				case ".exe", ".cmd", ".bat", ".com":
					name = strings.TrimSuffix(name, filepath.Ext(name))
				default:
					continue
				}
			} else {
				info, iErr := e.Info()
				if iErr != nil || info.Mode().Perm()&0o111 == 0 {
					continue
				}
			}
			if name != "" && !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	sort.Strings(out)
	return out
}

// CompleteFilePaths lists filesystem entries matching prefix using forward slashes.
func CompleteFilePaths(prefix string) []string {
	norm := filepath.ToSlash(prefix)
	dirPart := "."
	basePrefix := norm
	showPrefix := ""

	if idx := strings.LastIndex(norm, "/"); idx >= 0 {
		showPrefix = norm[:idx+1]
		dirPart = showPrefix
		if dirPart == "" {
			dirPart = "/"
		}
		basePrefix = norm[idx+1:]
	}

	entries, err := os.ReadDir(dirPart)
	if err != nil {
		return nil
	}

	var matches []string
	for _, e := range entries {
		name := e.Name()
		if basePrefix == "" && strings.HasPrefix(name, ".") {
			continue
		}
		if !matchPrefixFold(name, basePrefix) {
			continue
		}
		cand := showPrefix + name
		if e.IsDir() {
			cand += "/"
		}
		matches = append(matches, cand)
	}
	sort.Strings(matches)
	return matches
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
