package builtins

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func wantsHelp(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--help" {
			return true
		}
	}
	return false
}

func printHelp(w io.Writer, usage, desc string, flags, unsupported []string) {
	fmt.Fprintf(w, "Usage: %s\n\n%s\n", usage, desc)
	if len(flags) > 0 {
		fmt.Fprintln(w, "\nOptions:")
		for _, f := range flags {
			fmt.Fprintf(w, "  %s\n", f)
		}
	}
	if len(unsupported) > 0 {
		fmt.Fprintf(w, "\nUnsupported flags: %s\n", strings.Join(unsupported, ", "))
	}
}

func toSlash(p string) string {
	return filepath.ToSlash(p)
}

func normalizeLines(data []byte) string {
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// splitLines splits text into lines without a trailing empty element after a final \n.
func splitLines(s string) ([]string, bool) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if s == "" {
		return nil, false
	}
	endsWithNL := strings.HasSuffix(s, "\n")
	if endsWithNL {
		s = strings.TrimSuffix(s, "\n")
	}
	if s == "" && endsWithNL {
		return []string{""}, true
	}
	return strings.Split(s, "\n"), endsWithNL
}

// readInputSources reads each path (treating "-" as streams.In), or streams.In when paths is empty.
func readInputSources(paths []string, streams IO, fn func(name string, data []byte) error) int {
	if len(paths) == 0 {
		data, err := io.ReadAll(streams.In)
		if err != nil {
			fmt.Fprintf(streams.Err, "read error: %v\n", err)
			return 1
		}
		if err := fn("", data); err != nil {
			fmt.Fprintf(streams.Err, "%v\n", err)
			return 1
		}
		return 0
	}

	exitCode := 0
	for _, p := range paths {
		var data []byte
		var err error
		if p == "-" {
			data, err = io.ReadAll(streams.In)
		} else {
			data, err = os.ReadFile(p)
		}
		if err != nil {
			fmt.Fprintf(streams.Err, "%s: %v\n", toSlash(p), err)
			exitCode = 1
			continue
		}
		if err := fn(p, data); err != nil {
			fmt.Fprintf(streams.Err, "%s: %v\n", toSlash(p), err)
			exitCode = 1
		}
	}
	return exitCode
}

// formatMode produces consistent Unix-style permission strings across OSes.
// On Windows, Go's os.FileInfo already synthesizes 0777/0666/0444 bits; masking
// and formatting uniformly yields deterministic output across Linux, macOS, and Windows.
func formatMode(mode os.FileMode) string {
	var b [10]byte
	switch {
	case mode.IsDir():
		b[0] = 'd'
	case mode&os.ModeSymlink != 0:
		b[0] = 'l'
	default:
		b[0] = '-'
	}
	perm := mode.Perm()
	const rwx = "rwxrwxrwx"
	for i := 0; i < 9; i++ {
		if perm&(1<<uint(8-i)) != 0 {
			b[1+i] = rwx[i]
		} else {
			b[1+i] = '-'
		}
	}
	return string(b[:])
}

func formatHumanSize(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%dB", size)
	}
	units := []string{"K", "M", "G", "T"}
	val := float64(size)
	for _, u := range units {
		val /= 1024
		if val < 1024 || u == "T" {
			if val >= 10 {
				return fmt.Sprintf("%.0f%s", val, u)
			}
			return fmt.Sprintf("%.1f%s", val, u)
		}
	}
	return fmt.Sprintf("%dB", size)
}
