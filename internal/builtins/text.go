package builtins

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// --- head ---

type headCommand struct{}

func (headCommand) Name() string { return "head" }

// Unsupported flags: -c, -q, -v, -z.
func (headCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "head [-n COUNT] [file ...]",
			"Output the first COUNT lines of each file (default 10; negative counts are GNU-only).",
			[]string{"-n COUNT  print the first COUNT lines (GNU also allows -K to omit last K lines)"},
			[]string{"-c", "-q", "-v", "-z"})
		return 0
	}

	count := 10
	var files []string
	isBSD := env.IsBSD()

	for i := 0; i < len(inv.Args); i++ {
		a := inv.Args[i]
		switch {
		case a == "-n" || (strings.HasPrefix(a, "-n") && len(a) > 2):
			valStr := strings.TrimPrefix(a, "-n")
			if valStr == "" {
				if i+1 >= len(inv.Args) {
					fmt.Fprintln(streams.Err, "head: option requires an argument -- n")
					return 2
				}
				i++
				valStr = inv.Args[i]
			}
			n, err := strconv.Atoi(valStr)
			if err != nil {
				fmt.Fprintf(streams.Err, "head: invalid line count %q\n", valStr)
				return 2
			}
			count = n
		case strings.HasPrefix(a, "-") && len(a) > 1 && isAllDigits(a[1:]):
			n, _ := strconv.Atoi(a[1:])
			count = n
		case strings.HasPrefix(a, "-") && a != "-":
			fmt.Fprintf(streams.Err, "head: invalid option %q\n", a)
			return 2
		default:
			files = append(files, a)
		}
	}

	if count < 0 && isBSD {
		fmt.Fprintf(streams.Err, "head: illegal line count -- %d (negative counts are GNU-only)\n", count)
		return 2
	}

	multi := len(files) > 1
	idx := 0
	return readInputSources(files, streams, func(name string, data []byte) error {
		if multi {
			if idx > 0 {
				fmt.Fprintln(streams.Out)
			}
			fmt.Fprintf(streams.Out, "==> %s <==\n", toSlash(name))
		}
		idx++

		lines, endsWithNL := splitLines(string(data))
		if len(lines) == 0 {
			return nil
		}

		var limit int
		if count >= 0 {
			limit = count
			if limit > len(lines) {
				limit = len(lines)
			}
		} else {
			limit = len(lines) + count
			if limit < 0 {
				limit = 0
			}
		}

		for j := 0; j < limit; j++ {
			if j == len(lines)-1 && !endsWithNL {
				_, _ = fmt.Fprint(streams.Out, lines[j])
			} else {
				fmt.Fprintln(streams.Out, lines[j])
			}
		}
		return nil
	})
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// --- tail ---

type tailCommand struct{}

func (tailCommand) Name() string { return "tail" }

// Unsupported flags: -c, -q, -v, -F, -s.
func (tailCommand) Run(ctx context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "tail [-n COUNT] [-f] [file ...]",
			"Output the last COUNT lines of each file (default 10).",
			[]string{
				"-n COUNT  output the last COUNT lines (or +K to start at line K)",
				"-f        output appended data as the file grows until cancelled",
			},
			[]string{"-c", "-q", "-v", "-F", "-s"})
		return 0
	}

	count := 10
	fromLine := false
	follow := false
	var files []string

	for i := 0; i < len(inv.Args); i++ {
		a := inv.Args[i]
		switch {
		case a == "-f":
			follow = true
		case a == "-n" || (strings.HasPrefix(a, "-n") && len(a) > 2):
			valStr := strings.TrimPrefix(a, "-n")
			if valStr == "" {
				if i+1 >= len(inv.Args) {
					fmt.Fprintln(streams.Err, "tail: option requires an argument -- n")
					return 2
				}
				i++
				valStr = inv.Args[i]
			}
			if strings.HasPrefix(valStr, "+") {
				fromLine = true
				valStr = valStr[1:]
			}
			n, err := strconv.Atoi(valStr)
			if err != nil || n < 0 {
				fmt.Fprintf(streams.Err, "tail: invalid line count %q\n", valStr)
				return 2
			}
			count = n
		case strings.HasPrefix(a, "-") && len(a) > 1 && isAllDigits(a[1:]):
			count, _ = strconv.Atoi(a[1:])
		case strings.HasPrefix(a, "-") && a != "-":
			fmt.Fprintf(streams.Err, "tail: invalid option %q\n", a)
			return 2
		default:
			files = append(files, a)
		}
	}

	multi := len(files) > 1
	idx := 0
	var lastOffset int64
	var followFile string

	code := readInputSources(files, streams, func(name string, data []byte) error {
		if multi {
			if idx > 0 {
				fmt.Fprintln(streams.Out)
			}
			fmt.Fprintf(streams.Out, "==> %s <==\n", toSlash(name))
		}
		idx++

		lines, endsWithNL := splitLines(string(data))
		if len(lines) > 0 {
			start := 0
			if fromLine {
				if count > 1 {
					start = count - 1
				}
				if start > len(lines) {
					start = len(lines)
				}
			} else {
				start = len(lines) - count
				if start < 0 {
					start = 0
				}
			}

			for j := start; j < len(lines); j++ {
				if j == len(lines)-1 && !endsWithNL {
					_, _ = fmt.Fprint(streams.Out, lines[j])
				} else {
					fmt.Fprintln(streams.Out, lines[j])
				}
			}
		}

		if follow && name != "" && name != "-" {
			followFile = name
			lastOffset = int64(len(data))
		}
		return nil
	})

	if code != 0 || !follow || followFile == "" {
		return code
	}

	return followTail(ctx, followFile, lastOffset, streams)
}

func followTail(ctx context.Context, path string, offset int64, streams IO) int {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return 0
		case <-ticker.C:
			f, err := os.Open(path)
			if err != nil {
				fmt.Fprintf(streams.Err, "tail: %s: %v\n", toSlash(path), err)
				return 1
			}
			info, statErr := f.Stat()
			if statErr != nil {
				_ = f.Close()
				fmt.Fprintf(streams.Err, "tail: %s: %v\n", toSlash(path), statErr)
				return 1
			}
			if info.Size() < offset {
				offset = 0 // file was truncated
			}
			if info.Size() > offset {
				if _, err := f.Seek(offset, io.SeekStart); err == nil {
					chunk, readErr := io.ReadAll(f)
					if readErr == nil && len(chunk) > 0 {
						offset += int64(len(chunk))
						_, _ = fmt.Fprint(streams.Out, normalizeLines(chunk))
					}
				}
			}
			_ = f.Close()
		}
	}
}

// --- wc ---

type wcCommand struct{}

func (wcCommand) Name() string { return "wc" }

type wcCounts struct {
	lines int
	words int
	bytes int
}

// Unsupported flags: -m, -L, --files0-from.
func (wcCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "wc [-lwc] [file ...]",
			"Print newline, word, and byte counts (normalized line endings).",
			[]string{
				"-l  print the newline counts",
				"-w  print the word counts",
				"-c  print the byte counts",
			},
			[]string{"-m", "-L", "--files0-from"})
		return 0
	}

	var showL, showW, showC bool
	var files []string
	for _, a := range inv.Args {
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			for _, ch := range a[1:] {
				switch ch {
				case 'l':
					showL = true
				case 'w':
					showW = true
				case 'c':
					showC = true
				default:
					fmt.Fprintf(streams.Err, "wc: invalid option -- %q\n", ch)
					return 2
				}
			}
			continue
		}
		files = append(files, a)
	}

	if !showL && !showW && !showC {
		showL, showW, showC = true, true, true
	}

	var total wcCounts
	fileCount := 0
	code := streamInputSources(files, streams, func(name string, r io.Reader) error {
		c, err := countStreamWC(r)
		if err != nil {
			return err
		}
		total.lines += c.lines
		total.words += c.words
		total.bytes += c.bytes
		fileCount++
		printWCRow(streams.Out, c, toSlash(name), showL, showW, showC)
		return nil
	})

	if fileCount > 1 {
		printWCRow(streams.Out, total, "total", showL, showW, showC)
	}
	return code
}

func printWCRow(out io.Writer, c wcCounts, label string, showL, showW, showC bool) {
	var cols []string
	if showL {
		cols = append(cols, strconv.Itoa(c.lines))
	}
	if showW {
		cols = append(cols, strconv.Itoa(c.words))
	}
	if showC {
		cols = append(cols, strconv.Itoa(c.bytes))
	}
	if label != "" {
		cols = append(cols, label)
	}
	fmt.Fprintln(out, strings.Join(cols, " "))
}

var asciiSpaceTable = [256]bool{
	' ':  true,
	'\t': true,
	'\n': true,
	'\r': true,
	'\v': true,
	'\f': true,
}

// countStreamWC computes line, word, and CRLF-normalized byte counts in a single
// streaming pass without loading entire files or allocating word slices.
func countStreamWC(r io.Reader) (wcCounts, error) {
	bp := acquireChunkBuf()
	defer releaseChunkBuf(bp)
	buf := *bp

	var lines, words, byteCount int
	inWord := false
	prevCR := false
	var carry [utf8.UTFMax]byte
	carryLen := 0

	for {
		n, err := r.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			i := 0
			if prevCR {
				if chunk[0] == '\n' {
					lines++
					byteCount++
					inWord = false
					i = 1
				} else {
					byteCount++
					inWord = false
				}
				prevCR = false
			}

			if carryLen > 0 && i < len(chunk) {
				for carryLen < len(carry) && i < len(chunk) {
					carry[carryLen] = chunk[i]
					carryLen++
					i++
					if utf8.FullRune(carry[:carryLen]) {
						break
					}
				}
				if utf8.FullRune(carry[:carryLen]) {
					ru, _ := utf8.DecodeRune(carry[:carryLen])
					byteCount += carryLen
					if ru == '\n' {
						lines++
					}
					if unicode.IsSpace(ru) {
						inWord = false
					} else if !inWord {
						inWord = true
						words++
					}
					carryLen = 0
				}
			}

			for i < len(chunk) {
				b := chunk[i]
				if b < utf8.RuneSelf {
					if b == '\r' {
						if i+1 >= len(chunk) {
							prevCR = true
							break
						}
						if chunk[i+1] == '\n' {
							// Pair '\r\n' counts as a single '\n' normalized byte.
							lines++
							byteCount++
							inWord = false
							i += 2
							continue
						}
					}
					byteCount++
					if b == '\n' {
						lines++
					}
					if asciiSpaceTable[b] {
						inWord = false
					} else if !inWord {
						inWord = true
						words++
					}
					i++
					continue
				}

				// Multi-byte UTF-8 rune path (carryLen handles chunk splits cleanly).
				if !utf8.FullRune(chunk[i:]) {
					carryLen = copy(carry[:], chunk[i:])
					break
				}
				ru, size := utf8.DecodeRune(chunk[i:])
				byteCount += size
				if ru == '\n' {
					lines++
				}
				if unicode.IsSpace(ru) {
					inWord = false
				} else if !inWord {
					inWord = true
					words++
				}
				i += size
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return wcCounts{lines: lines, words: words, bytes: byteCount}, err
		}
	}

	if prevCR {
		byteCount++
	}
	if carryLen > 0 {
		byteCount += carryLen
		if !inWord {
			words++
		}
	}
	return wcCounts{lines: lines, words: words, bytes: byteCount}, nil
}

// --- grep ---

type grepCommand struct{}

func (grepCommand) Name() string { return "grep" }

type grepOpts struct {
	ignoreCase bool
	lineNum    bool
	invert     bool
	recursive  bool
}

// Unsupported flags: -E, -F, -w, -x, -c, -l, -o, -A, -B, -C.
func (grepCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "grep [-invr] PATTERN [path ...]",
			"Search for regexp PATTERN in files or standard input (exit 1 if no match, 2 on error).",
			[]string{
				"-i      ignore case distinctions",
				"-n      prefix each line with its 1-based line number",
				"-v      select non-matching lines",
				"-r, -R  recursively search directories",
			},
			[]string{"-E", "-F", "-w", "-x", "-c", "-l", "-o", "-A", "-B", "-C"})
		return 0
	}

	var opts grepOpts
	var pos []string
	endFlags := false

	for _, a := range inv.Args {
		if !endFlags && a == "--" {
			endFlags = true
			continue
		}
		if !endFlags && strings.HasPrefix(a, "-") && len(a) > 1 {
			for _, ch := range a[1:] {
				switch ch {
				case 'i':
					opts.ignoreCase = true
				case 'n':
					opts.lineNum = true
				case 'v':
					opts.invert = true
				case 'r', 'R':
					opts.recursive = true
				default:
					fmt.Fprintf(streams.Err, "grep: invalid option -- %q\n", ch)
					return 2
				}
			}
			continue
		}
		pos = append(pos, a)
	}

	if len(pos) == 0 {
		fmt.Fprintln(streams.Err, "grep: missing pattern")
		return 2
	}

	pat := pos[0]
	if opts.ignoreCase {
		pat = "(?i)" + pat
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		fmt.Fprintf(streams.Err, "grep: invalid regex %q: %v\n", pos[0], err)
		return 2
	}

	targets := pos[1:]
	if len(targets) == 0 && opts.recursive {
		targets = []string{"."}
	}

	if len(targets) == 0 {
		ok, matchErr := matchReader(streams.Out, "", streams.In, re, opts, false)
		if matchErr != nil {
			fmt.Fprintf(streams.Err, "grep: %v\n", matchErr)
			return 2
		}
		if ok {
			return 0
		}
		return 1
	}

	var files []string
	hasErr := false
	for _, t := range targets {
		info, statErr := os.Stat(t)
		if statErr != nil {
			fmt.Fprintf(streams.Err, "grep: %s: %v\n", toSlash(t), statErr)
			hasErr = true
			continue
		}
		if info.IsDir() {
			if !opts.recursive {
				fmt.Fprintf(streams.Err, "grep: %s: is a directory\n", toSlash(t))
				hasErr = true
				continue
			}
			walkErr := filepath.WalkDir(t, func(p string, d fs.DirEntry, wErr error) error {
				if wErr != nil {
					return wErr
				}
				if !d.IsDir() {
					files = append(files, p)
				}
				return nil
			})
			if walkErr != nil {
				fmt.Fprintf(streams.Err, "grep: %s: %v\n", toSlash(t), walkErr)
				hasErr = true
			}
			continue
		}
		files = append(files, t)
	}

	sort.Slice(files, func(i, j int) bool {
		return toSlash(files[i]) < toSlash(files[j])
	})

	showPrefix := opts.recursive || len(files) > 1
	matched := false
	for _, f := range files {
		fh, openErr := os.Open(f)
		if openErr != nil {
			fmt.Fprintf(streams.Err, "grep: %s: %v\n", toSlash(f), openErr)
			hasErr = true
			continue
		}
		ok, matchErr := matchReader(streams.Out, toSlash(f), fh, re, opts, showPrefix)
		_ = fh.Close()
		if matchErr != nil {
			fmt.Fprintf(streams.Err, "grep: %s: %v\n", toSlash(f), matchErr)
			hasErr = true
			continue
		}
		if ok {
			matched = true
		}
	}

	if hasErr {
		return 2
	}
	if matched {
		return 0
	}
	return 1
}

// matchReader streams lines directly from r without loading the whole file or
// allocating per-line strings, eliminating GC pressure on large files.
func matchReader(out io.Writer, label string, r io.Reader, re *regexp.Regexp, opts grepOpts, showPrefix bool) (bool, error) {
	br := bufio.NewReaderSize(r, streamBufSize)
	bw := bufio.NewWriterSize(out, streamBufSize)

	matched := false
	lineNum := 0
	var outScratch []byte

	for {
		line, err := br.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			var full []byte
			full = append(full, line...)
			for errors.Is(err, bufio.ErrBufferFull) {
				line, err = br.ReadSlice('\n')
				full = append(full, line...)
			}
			line = full
		}

		if len(line) == 0 && err == io.EOF {
			break
		}

		hasNL := len(line) > 0 && line[len(line)-1] == '\n'
		if hasNL {
			line = line[:len(line)-1]
			if len(line) > 0 && line[len(line)-1] == '\r' {
				line = line[:len(line)-1]
			}
		}

		lineNum++
		ok := re.Match(line)
		if opts.invert {
			ok = !ok
		}
		if ok {
			matched = true
			outScratch = outScratch[:0]
			if showPrefix && label != "" {
				outScratch = append(outScratch, label...)
				outScratch = append(outScratch, ':')
			}
			if opts.lineNum {
				outScratch = strconv.AppendInt(outScratch, int64(lineNum), 10)
				outScratch = append(outScratch, ':')
			}
			outScratch = append(outScratch, line...)
			outScratch = append(outScratch, '\n')
			if _, wErr := bw.Write(outScratch); wErr != nil {
				return matched, wErr
			}
		}

		if err == io.EOF {
			break
		}
		if err != nil {
			_ = bw.Flush()
			return matched, err
		}
	}

	if flushErr := bw.Flush(); flushErr != nil {
		return matched, flushErr
	}
	return matched, nil
}

// --- find ---

type findCommand struct{}

func (findCommand) Name() string { return "find" }

// Unsupported flags: -maxdepth, -mindepth, -exec, -delete, -o, -not, -size, -mtime.
func (findCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "find [path ...] [-name PATTERN] [-type f|d]",
			"Walk directory trees with basic -name and -type filters (BSD requires an explicit path).",
			[]string{
				"-name PATTERN  match base filename against glob PATTERN",
				"-type f|d      match regular files (f) or directories (d)",
			},
			[]string{"-maxdepth", "-mindepth", "-exec", "-delete", "-o", "-not", "-size", "-mtime"})
		return 0
	}

	var roots []string
	i := 0
	for i < len(inv.Args) {
		a := inv.Args[i]
		if strings.HasPrefix(a, "-") {
			break
		}
		roots = append(roots, a)
		i++
	}

	if len(roots) == 0 {
		if env.IsBSD() {
			fmt.Fprintln(streams.Err, "find: path required before expression in BSD mode")
			return 2
		}
		roots = []string{"."}
	}

	namePattern := ""
	typeFilter := ""
	for i < len(inv.Args) {
		switch inv.Args[i] {
		case "-name":
			if i+1 >= len(inv.Args) {
				fmt.Fprintln(streams.Err, "find: missing argument to -name")
				return 2
			}
			namePattern = inv.Args[i+1]
			i += 2
		case "-type":
			if i+1 >= len(inv.Args) {
				fmt.Fprintln(streams.Err, "find: missing argument to -type")
				return 2
			}
			tf := inv.Args[i+1]
			if tf != "f" && tf != "d" {
				fmt.Fprintf(streams.Err, "find: unknown argument to -type: %q\n", tf)
				return 2
			}
			typeFilter = tf
			i += 2
		default:
			fmt.Fprintf(streams.Err, "find: unknown predicate %q\n", inv.Args[i])
			return 2
		}
	}

	exitCode := 0
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				fmt.Fprintf(streams.Err, "find: %s: %v\n", toSlash(path), wErr)
				exitCode = 1
				return nil
			}
			if typeFilter == "f" && d.IsDir() {
				return nil
			}
			if typeFilter == "d" && !d.IsDir() {
				return nil
			}
			if namePattern != "" {
				ok, mErr := filepath.Match(namePattern, d.Name())
				if mErr != nil {
					return mErr
				}
				if !ok {
					return nil
				}
			}
			fmt.Fprintln(streams.Out, toSlash(path))
			return nil
		})
		if err != nil {
			fmt.Fprintf(streams.Err, "find: %s: %v\n", toSlash(root), err)
			exitCode = 1
		}
	}
	return exitCode
}

// --- sort ---

type sortCommand struct{}

func (sortCommand) Name() string { return "sort" }

// Unsupported flags: -k, -t, -M, -V, -c, -o.
func (sortCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "sort [-rnuf] [file ...]",
			"Sort lines of text files or standard input.",
			[]string{
				"-r  reverse the result of comparisons",
				"-n  compare according to string numerical value",
				"-u  output only unique lines",
				"-f  fold lower case to upper case characters",
			},
			[]string{"-k", "-t", "-M", "-V", "-c", "-o"})
		return 0
	}

	var reverse, numeric, unique, ignoreCase bool
	var files []string
	for _, a := range inv.Args {
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			for _, ch := range a[1:] {
				switch ch {
				case 'r':
					reverse = true
				case 'n':
					numeric = true
				case 'u':
					unique = true
				case 'f':
					ignoreCase = true
				default:
					fmt.Fprintf(streams.Err, "sort: invalid option -- %q\n", ch)
					return 2
				}
			}
			continue
		}
		files = append(files, a)
	}

	var allLines []string
	code := readInputSources(files, streams, func(_ string, data []byte) error {
		lines, _ := splitLines(string(data))
		allLines = append(allLines, lines...)
		return nil
	})
	if code != 0 {
		return code
	}

	key := func(s string) string {
		if ignoreCase {
			return strings.ToLower(s)
		}
		return s
	}

	sort.SliceStable(allLines, func(i, j int) bool {
		a, b := allLines[i], allLines[j]
		var less bool
		if numeric {
			na, okA := parseLeadingNumber(a)
			nb, okB := parseLeadingNumber(b)
			if na != nb {
				less = na < nb
			} else if okA != okB {
				less = !okA && okB
			} else {
				less = key(a) < key(b)
			}
		} else {
			less = key(a) < key(b)
		}
		if reverse {
			if numeric {
				na, _ := parseLeadingNumber(a)
				nb, _ := parseLeadingNumber(b)
				if na != nb {
					return na > nb
				}
			}
			return key(a) > key(b)
		}
		return less
	})

	if unique {
		var deduped []string
		for _, l := range allLines {
			if len(deduped) == 0 || key(deduped[len(deduped)-1]) != key(l) {
				deduped = append(deduped, l)
			}
		}
		allLines = deduped
	}

	for _, l := range allLines {
		fmt.Fprintln(streams.Out, l)
	}
	return 0
}

func parseLeadingNumber(s string) (float64, bool) {
	trimmed := strings.TrimSpace(s)
	end := 0
	for end < len(trimmed) {
		ch := trimmed[end]
		if (ch >= '0' && ch <= '9') || ch == '.' || (end == 0 && (ch == '-' || ch == '+')) {
			end++
			continue
		}
		break
	}
	if end == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(trimmed[:end], 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// --- uniq ---

type uniqCommand struct{}

func (uniqCommand) Name() string { return "uniq" }

// Unsupported flags: -f, -s, -w, -D.
func (uniqCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "uniq [-cdu i] [input [output]]",
			"Filter adjacent matching lines from input.",
			[]string{
				"-c  prefix lines by the number of occurrences",
				"-d  only print duplicate lines, one for each group",
				"-u  only print unique lines",
				"-i  ignore differences in case when comparing",
			},
			[]string{"-f", "-s", "-w", "-D"})
		return 0
	}

	var count, onlyDup, onlyUniq, ignoreCase bool
	var files []string
	for _, a := range inv.Args {
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			for _, ch := range a[1:] {
				switch ch {
				case 'c':
					count = true
				case 'd':
					onlyDup = true
				case 'u':
					onlyUniq = true
				case 'i':
					ignoreCase = true
				default:
					fmt.Fprintf(streams.Err, "uniq: invalid option -- %q\n", ch)
					return 2
				}
			}
			continue
		}
		files = append(files, a)
	}

	if len(files) > 2 {
		fmt.Fprintln(streams.Err, "uniq: too many operands")
		return 2
	}

	var data []byte
	var err error
	if len(files) >= 1 && files[0] != "-" {
		data, err = os.ReadFile(files[0])
	} else {
		data, err = io.ReadAll(streams.In)
	}
	if err != nil {
		fmt.Fprintf(streams.Err, "uniq: %v\n", err)
		return 1
	}

	out := streams.Out
	if len(files) == 2 && files[1] != "-" {
		f, openErr := os.Create(files[1])
		if openErr != nil {
			fmt.Fprintf(streams.Err, "uniq: %v\n", openErr)
			return 1
		}
		defer func() { _ = f.Close() }()
		out = f
	}

	lines, _ := splitLines(string(data))
	if len(lines) == 0 {
		return 0
	}

	type group struct {
		line  string
		count int
	}
	key := func(s string) string {
		if ignoreCase {
			return strings.ToLower(s)
		}
		return s
	}

	var groups []group
	for _, l := range lines {
		if len(groups) > 0 && key(groups[len(groups)-1].line) == key(l) {
			groups[len(groups)-1].count++
		} else {
			groups = append(groups, group{line: l, count: 1})
		}
	}

	for _, g := range groups {
		if onlyDup && g.count < 2 {
			continue
		}
		if onlyUniq && g.count > 1 {
			continue
		}
		if count {
			fmt.Fprintf(out, "%4d %s\n", g.count, g.line)
		} else {
			fmt.Fprintln(out, g.line)
		}
	}
	return 0
}

// --- date ---

type dateCommand struct{}

func (dateCommand) Name() string { return "date" }

// Unsupported flags: -s, -r, -I, -R.
func (dateCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "date [-u] [-d STR | -v ADJUST] [+FORMAT]",
			"Display date and time (uses -d in GNU mode and -v in BSD mode).",
			[]string{
				"-u         use UTC instead of local time",
				"-d STRING  display time described by STRING (GNU mode)",
				"-v ADJUST  adjust date by +/-N{y,m,d,H,M,S} (BSD mode)",
				"+FORMAT    strftime subset (%Y %m %d %H %M %S %F %T %Z %%)",
			},
			[]string{"-s", "-r", "-I", "-R"})
		return 0
	}

	isBSD := env.IsBSD()
	useUTC := false
	now := time.Now()
	hasBase := false
	var adjustments []string
	format := ""

	for i := 0; i < len(inv.Args); i++ {
		a := inv.Args[i]
		switch {
		case a == "-u":
			useUTC = true
		case a == "-d" || strings.HasPrefix(a, "-d"):
			if isBSD {
				fmt.Fprintln(streams.Err, "date: -d is GNU-only (use -v in BSD mode)")
				return 2
			}
			val := strings.TrimPrefix(a, "-d")
			if val == "" {
				if i+1 >= len(inv.Args) {
					fmt.Fprintln(streams.Err, "date: option requires an argument -- d")
					return 2
				}
				i++
				val = inv.Args[i]
			}
			parsed, err := parseGNUDate(val, now)
			if err != nil {
				fmt.Fprintf(streams.Err, "date: invalid date %q: %v\n", val, err)
				return 1
			}
			now = parsed
			hasBase = true
		case a == "-v" || strings.HasPrefix(a, "-v"):
			if !isBSD {
				fmt.Fprintln(streams.Err, "date: invalid option -- v (use -d in GNU mode)")
				return 2
			}
			val := strings.TrimPrefix(a, "-v")
			if val == "" {
				if i+1 >= len(inv.Args) {
					fmt.Fprintln(streams.Err, "date: option requires an argument -- v")
					return 2
				}
				i++
				val = inv.Args[i]
			}
			adjustments = append(adjustments, val)
		case strings.HasPrefix(a, "+"):
			format = a[1:]
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(streams.Err, "date: invalid option %q\n", a)
			return 2
		default:
			fmt.Fprintf(streams.Err, "date: unexpected operand %q\n", a)
			return 2
		}
	}

	if useUTC {
		now = now.UTC()
	} else if !hasBase {
		now = time.Now()
	}

	for _, adj := range adjustments {
		updated, err := applyBSDDateAdjust(now, adj)
		if err != nil {
			fmt.Fprintf(streams.Err, "date: %v\n", err)
			return 2
		}
		now = updated
	}

	if format == "" {
		fmt.Fprintln(streams.Out, now.Format("2006-01-02 15:04:05 MST"))
	} else {
		fmt.Fprintln(streams.Out, formatStrftime(now, format))
	}
	return 0
}

func parseGNUDate(spec string, ref time.Time) (time.Time, error) {
	s := strings.TrimSpace(strings.ToLower(spec))
	switch s {
	case "now":
		return ref, nil
	case "today":
		return ref, nil
	case "tomorrow":
		return ref.AddDate(0, 0, 1), nil
	case "yesterday":
		return ref.AddDate(0, 0, -1), nil
	}

	fields := strings.Fields(s)
	if len(fields) == 2 {
		if delta, err := strconv.Atoi(fields[0]); err == nil {
			switch strings.TrimSuffix(fields[1], "s") {
			case "day":
				return ref.AddDate(0, 0, delta), nil
			case "month":
				return ref.AddDate(0, delta, 0), nil
			case "year":
				return ref.AddDate(delta, 0, 0), nil
			case "hour":
				return ref.Add(time.Duration(delta) * time.Hour), nil
			case "minute":
				return ref.Add(time.Duration(delta) * time.Minute), nil
			case "second":
				return ref.Add(time.Duration(delta) * time.Second), nil
			}
		}
	}

	layouts := []string{
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, spec); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported date string")
}

func applyBSDDateAdjust(base time.Time, adj string) (time.Time, error) {
	if len(adj) < 3 || (adj[0] != '+' && adj[0] != '-') {
		return time.Time{}, fmt.Errorf("invalid -v adjustment %q", adj)
	}
	unit := adj[len(adj)-1]
	val, err := strconv.Atoi(adj[:len(adj)-1])
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid -v adjustment %q", adj)
	}
	switch unit {
	case 'y':
		return base.AddDate(val, 0, 0), nil
	case 'm':
		return base.AddDate(0, val, 0), nil
	case 'd':
		return base.AddDate(0, 0, val), nil
	case 'H':
		return base.Add(time.Duration(val) * time.Hour), nil
	case 'M':
		return base.Add(time.Duration(val) * time.Minute), nil
	case 'S':
		return base.Add(time.Duration(val) * time.Second), nil
	default:
		return time.Time{}, fmt.Errorf("unsupported -v unit %q", unit)
	}
}

func formatStrftime(t time.Time, format string) string {
	var b strings.Builder
	for i := 0; i < len(format); i++ {
		if format[i] != '%' || i+1 >= len(format) {
			b.WriteByte(format[i])
			continue
		}
		i++
		switch format[i] {
		case 'Y':
			b.WriteString(t.Format("2006"))
		case 'm':
			b.WriteString(t.Format("01"))
		case 'd':
			b.WriteString(t.Format("02"))
		case 'H':
			b.WriteString(t.Format("15"))
		case 'M':
			b.WriteString(t.Format("04"))
		case 'S':
			b.WriteString(t.Format("05"))
		case 'F':
			b.WriteString(t.Format("2006-01-02"))
		case 'T':
			b.WriteString(t.Format("15:04:05"))
		case 'Z':
			b.WriteString(t.Format("MST"))
		case '%':
			b.WriteByte('%')
		default:
			b.WriteByte('%')
			b.WriteByte(format[i])
		}
	}
	return b.String()
}

// --- sed ---

type sedCommand struct{}

func (sedCommand) Name() string { return "sed" }

type sedSub struct {
	re     *regexp.Regexp
	repl   string
	global bool
}

// Unsupported flags: -e, -f, -n, -E, -r, and non-substitution commands.
func (sedCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "sed [-i[SUFFIX]] s/PAT/REPL/[gi] [file ...]",
			"Stream substitution editor (supports s/// and -i only; BSD requires -i suffix argument).",
			[]string{"-i[SUFFIX]  edit files in place (GNU: optional attached suffix; BSD: requires suffix arg, e.g. -i '')"},
			[]string{"-e", "-f", "-n", "-E", "-r"})
		return 0
	}

	isBSD := env.IsBSD()
	inPlace := false
	backupSuffix := ""
	var rest []string

	for i := 0; i < len(inv.Args); i++ {
		a := inv.Args[i]
		if a == "-i" {
			inPlace = true
			if isBSD {
				if i+1 >= len(inv.Args) {
					fmt.Fprintln(streams.Err, "sed: -i requires a suffix argument in BSD mode (e.g. -i '')")
					return 2
				}
				i++
				backupSuffix = inv.Args[i]
			}
			continue
		}
		if strings.HasPrefix(a, "-i") {
			inPlace = true
			backupSuffix = strings.TrimPrefix(a, "-i")
			continue
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			fmt.Fprintf(streams.Err, "sed: unsupported option %q\n", a)
			return 2
		}
		rest = append(rest, a)
	}

	if len(rest) == 0 {
		fmt.Fprintln(streams.Err, "sed: missing substitution script")
		return 2
	}

	sub, err := parseSedSub(rest[0])
	if err != nil {
		if isBSD && inPlace && backupSuffix != "" && len(rest) >= 1 {
			fmt.Fprintf(streams.Err, "sed: %v (in BSD mode, pass explicit suffix like -i '' before the script)\n", err)
			return 2
		}
		fmt.Fprintf(streams.Err, "sed: %v\n", err)
		return 2
	}

	files := rest[1:]
	if inPlace {
		if len(files) == 0 {
			fmt.Fprintln(streams.Err, "sed: -i requires at least one file")
			return 2
		}
		exitCode := 0
		for _, f := range files {
			data, readErr := os.ReadFile(f)
			if readErr != nil {
				fmt.Fprintf(streams.Err, "sed: %s: %v\n", toSlash(f), readErr)
				exitCode = 1
				continue
			}
			if backupSuffix != "" {
				if writeErr := os.WriteFile(f+backupSuffix, data, 0o644); writeErr != nil {
					fmt.Fprintf(streams.Err, "sed: backup %s: %v\n", toSlash(f+backupSuffix), writeErr)
					exitCode = 1
					continue
				}
			}
			updated := applySedSub(data, sub)
			info, statErr := os.Stat(f)
			mode := fs.FileMode(0o644)
			if statErr == nil {
				mode = info.Mode().Perm()
			}
			if writeErr := os.WriteFile(f, []byte(updated), mode); writeErr != nil {
				fmt.Fprintf(streams.Err, "sed: %s: %v\n", toSlash(f), writeErr)
				exitCode = 1
			}
		}
		return exitCode
	}

	return readInputSources(files, streams, func(_ string, data []byte) error {
		_, writeErr := io.WriteString(streams.Out, applySedSub(data, sub))
		return writeErr
	})
}

func parseSedSub(script string) (sedSub, error) {
	if !strings.HasPrefix(script, "s") || len(script) < 4 {
		return sedSub{}, fmt.Errorf("invalid command %q (only s/// is supported)", script)
	}
	delim := script[1]
	var fields []string
	var cur strings.Builder
	escaped := false

	for i := 2; i < len(script); i++ {
		ch := script[i]
		if escaped {
			if ch != delim {
				cur.WriteByte('\\')
			}
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == delim {
			fields = append(fields, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	fields = append(fields, cur.String())

	if len(fields) != 3 {
		return sedSub{}, fmt.Errorf("unterminated substitution %q", script)
	}

	pat, repl, flags := fields[0], fields[1], fields[2]
	var global, ignoreCase bool
	for _, f := range flags {
		switch f {
		case 'g':
			global = true
		case 'i', 'I':
			ignoreCase = true
		default:
			return sedSub{}, fmt.Errorf("unsupported flag %q in %q", f, script)
		}
	}

	if ignoreCase {
		pat = "(?i)" + pat
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return sedSub{}, fmt.Errorf("invalid regex %q: %v", fields[0], err)
	}
	return sedSub{re: re, repl: repl, global: global}, nil
}

func applySedSub(data []byte, sub sedSub) string {
	norm := normalizeLines(data)
	lines, endsWithNL := splitLines(norm)
	if len(lines) == 0 {
		return ""
	}

	var out strings.Builder
	for i, line := range lines {
		var replaced string
		if sub.global {
			replaced = sub.re.ReplaceAllString(line, sub.repl)
		} else {
			loc := sub.re.FindStringIndex(line)
			if loc == nil {
				replaced = line
			} else {
				expanded := sub.re.ExpandString(nil, sub.repl, line, loc)
				replaced = line[:loc[0]] + string(expanded) + line[loc[1]:]
			}
		}
		out.WriteString(replaced)
		if i < len(lines)-1 || endsWithNL {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

// --- xargs ---

type xargsCommand struct {
	reg *Registry
}

func (xargsCommand) Name() string { return "xargs" }

// Unsupported flags: -I, -0, -P, -d, -p, -t.
func (x xargsCommand) Run(ctx context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "xargs [-r] [-n MAX] [command [initial-args...]]",
			"Build and execute command lines from standard input (-r is GNU-only).",
			[]string{
				"-r      do not run command if standard input is empty (GNU-only)",
				"-n MAX  use at most MAX arguments per command line",
			},
			[]string{"-I", "-0", "-P", "-d", "-p", "-t"})
		return 0
	}

	isBSD := env.IsBSD()
	noRunIfEmpty := false
	maxArgs := 0
	var cmdParts []string

	for i := 0; i < len(inv.Args); i++ {
		a := inv.Args[i]
		if len(cmdParts) == 0 && strings.HasPrefix(a, "-") && a != "-" {
			switch {
			case a == "-r":
				if isBSD {
					fmt.Fprintln(streams.Err, "xargs: illegal option -- r (-r is GNU-only)")
					return 2
				}
				noRunIfEmpty = true
			case a == "-n" || strings.HasPrefix(a, "-n"):
				valStr := strings.TrimPrefix(a, "-n")
				if valStr == "" {
					if i+1 >= len(inv.Args) {
						fmt.Fprintln(streams.Err, "xargs: option requires an argument -- n")
						return 2
					}
					i++
					valStr = inv.Args[i]
				}
				n, err := strconv.Atoi(valStr)
				if err != nil || n <= 0 {
					fmt.Fprintf(streams.Err, "xargs: invalid max args %q\n", valStr)
					return 2
				}
				maxArgs = n
			default:
				fmt.Fprintf(streams.Err, "xargs: invalid option %q\n", a)
				return 2
			}
			continue
		}
		cmdParts = append(cmdParts, a)
	}

	if len(cmdParts) == 0 {
		cmdParts = []string{"echo"}
	}

	inputData, err := io.ReadAll(streams.In)
	if err != nil {
		fmt.Fprintf(streams.Err, "xargs: %v\n", err)
		return 1
	}

	items := strings.Fields(normalizeLines(inputData))
	if len(items) == 0 {
		if noRunIfEmpty || isBSD {
			return 0
		}
		return x.invoke(ctx, env, cmdParts[0], cmdParts[1:], streams)
	}

	if maxArgs <= 0 {
		maxArgs = len(items)
	}

	lastCode := 0
	for start := 0; start < len(items); start += maxArgs {
		end := start + maxArgs
		if end > len(items) {
			end = len(items)
		}
		batch := append(append([]string(nil), cmdParts[1:]...), items[start:end]...)
		code := x.invoke(ctx, env, cmdParts[0], batch, streams)
		if code != 0 {
			lastCode = code
		}
	}
	return lastCode
}

func (x xargsCommand) invoke(ctx context.Context, env *Env, name string, args []string, streams IO) int {
	if x.reg != nil {
		if cmd, ok := x.reg.Lookup(name); ok {
			return cmd.Run(ctx, env, Invocation{Cmd: name, Args: args}, IO{
				In:  strings.NewReader(""),
				Out: streams.Out,
				Err: streams.Err,
			})
		}
	}

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader("")
	cmd.Stdout = streams.Out
	cmd.Stderr = streams.Err
	if env != nil {
		cmd.Env = env.Environ()
	}

	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		fmt.Fprintf(streams.Err, "xargs: %v\n", err)
		return 127
	}
	return 0
}
