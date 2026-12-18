package translate

import (
	"strings"
	"testing"

	"github.com/ram02krishna/unishell/internal/dialect"
)

func FuzzTranslateAndExplain(f *testing.F) {
	seeds := []struct {
		dial string
		line string
	}{
		{"bash", "ls -la /tmp"},
		{"cmd", "dir /w /a"},
		{"powershell", "Get-ChildItem -Recurse -Force"},
		{"mac", "pbcopy"},
		{"auto", "grep -inr error src"},
		{"cmd", "findstr /i /n /v /s pat a.txt"},
		{"powershell", "New-Item -ItemType Directory -Force out"},
		{"mac", "diskutil list"},
		{"bash", "ip addr"},
		{"cmd", "taskkill /pid 123 /f"},
	}
	for _, s := range seeds {
		f.Add(s.dial, s.line)
	}

	dialects := []dialect.Dialect{
		dialect.Bash,
		dialect.Mac,
		dialect.Cmd,
		dialect.PowerShell,
		dialect.Auto,
	}

	f.Fuzz(func(t *testing.T, rawDial, line string) {
		args := strings.Fields(line)
		_, _ = Translate(dialect.Dialect(rawDial), args)
		for _, d := range dialects {
			_, _ = Translate(d, args)
		}
		if len(args) > 0 && len(args) <= 8 {
			_, _ = Explain(args, "linux")
			_, _ = Explain(args, "darwin")
			_, _ = Explain(args, "windows")
		}
	})
}
