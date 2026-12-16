package builtins

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// --- ls ---

type lsCommand struct{}

func (lsCommand) Name() string { return "ls" }

type lsOpts struct {
	long      bool
	all       bool
	recursive bool
	human     bool
}

// Unsupported flags: -i, -S, -t, -r, -1, -d.
func (lsCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "ls [-laRh] [-G | --color] [path ...]",
			"List directory contents with deterministic sorting and forward slashes.",
			[]string{
				"-l        use a long listing format",
				"-a        include entries starting with .",
				"-R        list subdirectories recursively",
				"-h        with -l, print human-readable sizes",
				"-G        color flag in BSD mode / no-group in GNU mode",
				"--color   colorize output (GNU mode only)",
			},
			[]string{"-i", "-S", "-t", "-r", "-1", "-d"})
		return 0
	}

	opts, paths, err := parseLSArgs(inv.Args, env.IsBSD())
	if err != nil {
		fmt.Fprintf(streams.Err, "ls: %v\n", err)
		return 2
	}
	if len(paths) == 0 {
		paths = []string{"."}
	}

	var files []string
	var dirs []string
	exitCode := 0

	for _, p := range paths {
		info, statErr := os.Stat(p)
		if statErr != nil {
			fmt.Fprintf(streams.Err, "ls: %s: %v\n", toSlash(p), statErr)
			exitCode = 1
			continue
		}
		if info.IsDir() {
			dirs = append(dirs, p)
		} else {
			files = append(files, p)
		}
	}

	sort.Strings(files)
	sort.Strings(dirs)

	for _, f := range files {
		info, _ := os.Stat(f)
		printLSEntry(streams.Out, toSlash(f), info, opts)
	}

	multipleTargets := len(files)+len(dirs) > 1
	for i, d := range dirs {
		if len(files) > 0 || i > 0 {
			fmt.Fprintln(streams.Out)
		}
		if err := listDir(streams.Out, d, opts, multipleTargets || opts.recursive); err != nil {
			fmt.Fprintf(streams.Err, "ls: %s: %v\n", toSlash(d), err)
			exitCode = 1
		}
	}
	return exitCode
}

func parseLSArgs(args []string, isBSD bool) (lsOpts, []string, error) {
	var opts lsOpts
	var paths []string
	endFlags := false

	for _, a := range args {
		if !endFlags && a == "--" {
			endFlags = true
			continue
		}
		if !endFlags && strings.HasPrefix(a, "--") {
			if a == "--color" || strings.HasPrefix(a, "--color=") {
				if isBSD {
					return opts, nil, fmt.Errorf("illegal option %s (use -G in BSD mode)", a)
				}
				continue
			}
			return opts, nil, fmt.Errorf("unrecognized option %q", a)
		}
		if !endFlags && strings.HasPrefix(a, "-") && len(a) > 1 {
			for _, ch := range a[1:] {
				switch ch {
				case 'l':
					opts.long = true
				case 'a':
					opts.all = true
				case 'R':
					opts.recursive = true
				case 'h':
					opts.human = true
				case 'G':
					// Accepted in both dialects: color in BSD, --no-group in GNU.
				default:
					return opts, nil, fmt.Errorf("invalid option -- %q", ch)
				}
			}
			continue
		}
		paths = append(paths, a)
	}
	return opts, paths, nil
}

func listDir(out io.Writer, dir string, opts lsOpts, showHeader bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	var filtered []fs.DirEntry
	for _, e := range entries {
		if !opts.all && strings.HasPrefix(e.Name(), ".") {
			continue
		}
		filtered = append(filtered, e)
	}
	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].Name() < filtered[j].Name()
	})

	if showHeader {
		fmt.Fprintf(out, "%s:\n", toSlash(dir))
	}

	var subdirs []string
	for _, e := range filtered {
		if opts.long {
			info, infoErr := e.Info()
			if infoErr != nil {
				return infoErr
			}
			printLSEntry(out, e.Name(), info, opts)
		} else {
			fmt.Fprintln(out, e.Name())
		}
		if opts.recursive && e.IsDir() {
			subdirs = append(subdirs, filepath.Join(dir, e.Name()))
		}
	}

	for _, sub := range subdirs {
		fmt.Fprintln(out)
		if err := listDir(out, sub, opts, true); err != nil {
			return err
		}
	}
	return nil
}

func printLSEntry(out io.Writer, name string, info fs.FileInfo, opts lsOpts) {
	if !opts.long {
		fmt.Fprintln(out, name)
		return
	}
	sizeStr := strconv.FormatInt(info.Size(), 10)
	if opts.human {
		sizeStr = formatHumanSize(info.Size())
	}
	fmt.Fprintf(out, "%s %8s %s %s\n",
		formatMode(info.Mode()),
		sizeStr,
		info.ModTime().UTC().Format("2006-01-02 15:04"),
		name,
	)
}

// --- cat ---

type catCommand struct{}

func (catCommand) Name() string { return "cat" }

// Unsupported flags: -n, -b, -E, -T, -s.
func (catCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "cat [file ...]", "Concatenate files (or stdin) to standard output with normalized line endings.",
			nil, []string{"-n", "-b", "-E", "-T", "-s"})
		return 0
	}

	for _, a := range inv.Args {
		if a != "-" && strings.HasPrefix(a, "-") {
			fmt.Fprintf(streams.Err, "cat: unsupported flag %q\n", a)
			return 2
		}
	}

	return readInputSources(inv.Args, streams, func(_ string, data []byte) error {
		_, err := io.WriteString(streams.Out, normalizeLines(data))
		return err
	})
}

// --- cp ---

type cpCommand struct{}

func (cpCommand) Name() string { return "cp" }

// Unsupported flags: -a, -i, -p, -u, -v.
func (cpCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "cp [-r] src... dst", "Copy files and directories.",
			[]string{"-r, -R  copy directories recursively"},
			[]string{"-a", "-i", "-p", "-u", "-v"})
		return 0
	}

	recursive := false
	var paths []string
	for _, a := range inv.Args {
		switch a {
		case "-r", "-R":
			recursive = true
		default:
			if strings.HasPrefix(a, "-") && a != "-" {
				fmt.Fprintf(streams.Err, "cp: invalid option %q\n", a)
				return 2
			}
			paths = append(paths, a)
		}
	}

	if len(paths) < 2 {
		fmt.Fprintln(streams.Err, "cp: missing file operand")
		return 1
	}

	dst := paths[len(paths)-1]
	srcs := paths[:len(paths)-1]

	dstInfo, dstErr := os.Stat(dst)
	dstIsDir := dstErr == nil && dstInfo.IsDir()
	if len(srcs) > 1 && !dstIsDir {
		fmt.Fprintf(streams.Err, "cp: target %q is not a directory\n", toSlash(dst))
		return 1
	}

	exitCode := 0
	for _, src := range srcs {
		target := dst
		if dstIsDir {
			target = filepath.Join(dst, filepath.Base(src))
		}
		if err := copyPath(src, target, recursive); err != nil {
			fmt.Fprintf(streams.Err, "cp: %v\n", err)
			exitCode = 1
		}
	}
	return exitCode
}

func copyPath(src, dst string, recursive bool) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		if !recursive {
			return fmt.Errorf("omitting directory %q (use -r)", toSlash(src))
		}
		if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyPath(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()), true); err != nil {
				return err
			}
		}
		return nil
	}

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// --- mv ---

type mvCommand struct{}

func (mvCommand) Name() string { return "mv" }

// Unsupported flags: -f, -i, -n, -u, -v.
func (mvCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "mv src... dst", "Move or rename files and directories.",
			nil, []string{"-f", "-i", "-n", "-u", "-v"})
		return 0
	}

	var paths []string
	for _, a := range inv.Args {
		if strings.HasPrefix(a, "-") && a != "-" {
			fmt.Fprintf(streams.Err, "mv: invalid option %q\n", a)
			return 2
		}
		paths = append(paths, a)
	}

	if len(paths) < 2 {
		fmt.Fprintln(streams.Err, "mv: missing file operand")
		return 1
	}

	dst := paths[len(paths)-1]
	srcs := paths[:len(paths)-1]

	dstInfo, dstErr := os.Stat(dst)
	dstIsDir := dstErr == nil && dstInfo.IsDir()
	if len(srcs) > 1 && !dstIsDir {
		fmt.Fprintf(streams.Err, "mv: target %q is not a directory\n", toSlash(dst))
		return 1
	}

	exitCode := 0
	for _, src := range srcs {
		target := dst
		if dstIsDir {
			target = filepath.Join(dst, filepath.Base(src))
		}
		if err := os.Rename(src, target); err != nil {
			fmt.Fprintf(streams.Err, "mv: %v\n", err)
			exitCode = 1
		}
	}
	return exitCode
}

// --- rm ---

type rmCommand struct{}

func (rmCommand) Name() string { return "rm" }

// Unsupported flags: -i, -I, -v, -d.
func (rmCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "rm [-rf] path ...", "Remove files or directories.",
			[]string{
				"-r, -R  remove directories and their contents recursively",
				"-f      ignore nonexistent files and never prompt",
			},
			[]string{"-i", "-I", "-v", "-d"})
		return 0
	}

	var recursive, force bool
	var paths []string
	endFlags := false

	for _, a := range inv.Args {
		if !endFlags && a == "--" {
			endFlags = true
			continue
		}
		if !endFlags && strings.HasPrefix(a, "-") && len(a) > 1 {
			for _, ch := range a[1:] {
				switch ch {
				case 'r', 'R':
					recursive = true
				case 'f':
					force = true
				default:
					fmt.Fprintf(streams.Err, "rm: invalid option -- %q\n", ch)
					return 2
				}
			}
			continue
		}
		paths = append(paths, a)
	}

	if len(paths) == 0 {
		if force {
			return 0
		}
		fmt.Fprintln(streams.Err, "rm: missing operand")
		return 1
	}

	exitCode := 0
	for _, p := range paths {
		info, err := os.Lstat(p)
		if err != nil {
			if force && errors.Is(err, os.ErrNotExist) {
				continue
			}
			fmt.Fprintf(streams.Err, "rm: %s: %v\n", toSlash(p), err)
			exitCode = 1
			continue
		}

		if info.IsDir() {
			if !recursive {
				fmt.Fprintf(streams.Err, "rm: cannot remove %q: is a directory\n", toSlash(p))
				exitCode = 1
				continue
			}
			if err := os.RemoveAll(p); err != nil {
				fmt.Fprintf(streams.Err, "rm: %s: %v\n", toSlash(p), err)
				exitCode = 1
			}
			continue
		}

		if err := os.Remove(p); err != nil {
			if force && errors.Is(err, os.ErrNotExist) {
				continue
			}
			fmt.Fprintf(streams.Err, "rm: %s: %v\n", toSlash(p), err)
			exitCode = 1
		}
	}
	return exitCode
}

// --- mkdir ---

type mkdirCommand struct{}

func (mkdirCommand) Name() string { return "mkdir" }

// Unsupported flags: -m, -v, -Z.
func (mkdirCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "mkdir [-p] dir ...", "Create directories.",
			[]string{"-p  no error if existing, make parent directories as needed"},
			[]string{"-m", "-v", "-Z"})
		return 0
	}

	parents := false
	var dirs []string
	for _, a := range inv.Args {
		if a == "-p" {
			parents = true
			continue
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			fmt.Fprintf(streams.Err, "mkdir: invalid option %q\n", a)
			return 2
		}
		dirs = append(dirs, a)
	}

	if len(dirs) == 0 {
		fmt.Fprintln(streams.Err, "mkdir: missing operand")
		return 1
	}

	exitCode := 0
	for _, d := range dirs {
		var err error
		if parents {
			err = os.MkdirAll(d, 0o755)
		} else {
			err = os.Mkdir(d, 0o755)
		}
		if err != nil {
			fmt.Fprintf(streams.Err, "mkdir: %s: %v\n", toSlash(d), err)
			exitCode = 1
		}
	}
	return exitCode
}

// --- touch ---

type touchCommand struct{}

func (touchCommand) Name() string { return "touch" }

// Unsupported flags: -a, -c, -d, -m, -r, -t.
func (touchCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "touch file ...", "Update file timestamps or create empty files.",
			nil, []string{"-a", "-c", "-d", "-m", "-r", "-t"})
		return 0
	}

	var files []string
	for _, a := range inv.Args {
		if strings.HasPrefix(a, "-") && a != "-" {
			fmt.Fprintf(streams.Err, "touch: invalid option %q\n", a)
			return 2
		}
		files = append(files, a)
	}

	if len(files) == 0 {
		fmt.Fprintln(streams.Err, "touch: missing file operand")
		return 1
	}

	now := time.Now()
	exitCode := 0
	for _, f := range files {
		if _, err := os.Stat(f); errors.Is(err, os.ErrNotExist) {
			created, createErr := os.OpenFile(f, os.O_CREATE|os.O_WRONLY, 0o644)
			if createErr != nil {
				fmt.Fprintf(streams.Err, "touch: %s: %v\n", toSlash(f), createErr)
				exitCode = 1
				continue
			}
			_ = created.Close()
		}
		if err := os.Chtimes(f, now, now); err != nil {
			fmt.Fprintf(streams.Err, "touch: %s: %v\n", toSlash(f), err)
			exitCode = 1
		}
	}
	return exitCode
}

// --- stat ---

type statCommand struct{}

func (statCommand) Name() string { return "stat" }

// Unsupported flags: -L, -t, -x.
func (statCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "stat [-c FORMAT | -f FORMAT] file ...",
			"Display file status (uses -c in GNU mode and -f in BSD mode).",
			[]string{
				"-c FORMAT  format output using GNU directives (%n, %s, %F, %a, %A)",
				"-f FORMAT  format output using BSD directives (%N, %z, %HT, %Lp, %Sp)",
			},
			[]string{"-L", "-t", "-x"})
		return 0
	}

	isBSD := env.IsBSD()
	format := ""
	var files []string

	for i := 0; i < len(inv.Args); i++ {
		a := inv.Args[i]
		switch {
		case a == "-c" || strings.HasPrefix(a, "-c"):
			if isBSD {
				fmt.Fprintln(streams.Err, "stat: illegal option -- c (use -f in BSD mode)")
				return 2
			}
			val := strings.TrimPrefix(a, "-c")
			if val == "" {
				if i+1 >= len(inv.Args) {
					fmt.Fprintln(streams.Err, "stat: option requires an argument -- c")
					return 2
				}
				i++
				val = inv.Args[i]
			}
			format = val
		case a == "-f" || strings.HasPrefix(a, "-f"):
			if !isBSD {
				fmt.Fprintln(streams.Err, "stat: -f filesystem mode is unsupported (use -c in GNU mode)")
				return 2
			}
			val := strings.TrimPrefix(a, "-f")
			if val == "" {
				if i+1 >= len(inv.Args) {
					fmt.Fprintln(streams.Err, "stat: option requires an argument -- f")
					return 2
				}
				i++
				val = inv.Args[i]
			}
			format = val
		case strings.HasPrefix(a, "-") && a != "-":
			fmt.Fprintf(streams.Err, "stat: invalid option %q\n", a)
			return 2
		default:
			files = append(files, a)
		}
	}

	if len(files) == 0 {
		fmt.Fprintln(streams.Err, "stat: missing operand")
		return 1
	}

	exitCode := 0
	for _, f := range files {
		info, err := os.Lstat(f)
		if err != nil {
			fmt.Fprintf(streams.Err, "stat: %s: %v\n", toSlash(f), err)
			exitCode = 1
			continue
		}

		if format == "" {
			fmt.Fprintf(streams.Out, "File: %s\nSize: %d\nType: %s\nMode: %s\n",
				toSlash(f), info.Size(), statTypeGNU(info.Mode()), formatMode(info.Mode()))
			continue
		}

		if isBSD {
			fmt.Fprintln(streams.Out, formatStatBSD(format, f, info))
		} else {
			fmt.Fprintln(streams.Out, formatStatGNU(format, f, info))
		}
	}
	return exitCode
}

func statTypeGNU(m fs.FileMode) string {
	switch {
	case m.IsDir():
		return "directory"
	case m&os.ModeSymlink != 0:
		return "symbolic link"
	default:
		return "regular file"
	}
}

func statTypeBSD(m fs.FileMode) string {
	switch {
	case m.IsDir():
		return "Directory"
	case m&os.ModeSymlink != 0:
		return "Symbolic Link"
	default:
		return "Regular File"
	}
}

func formatStatGNU(format, path string, info fs.FileInfo) string {
	r := strings.NewReplacer(
		"%n", toSlash(path),
		"%s", strconv.FormatInt(info.Size(), 10),
		"%F", statTypeGNU(info.Mode()),
		"%a", fmt.Sprintf("%o", info.Mode().Perm()),
		"%A", formatMode(info.Mode()),
	)
	return r.Replace(format)
}

func formatStatBSD(format, path string, info fs.FileInfo) string {
	r := strings.NewReplacer(
		"%N", toSlash(path),
		"%z", strconv.FormatInt(info.Size(), 10),
		"%HT", statTypeBSD(info.Mode()),
		"%Lp", fmt.Sprintf("%o", info.Mode().Perm()),
		"%Sp", formatMode(info.Mode()),
	)
	return r.Replace(format)
}
