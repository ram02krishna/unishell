package pty

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func TestShouldUsePTY(t *testing.T) {
	tests := []struct {
		cmd   string
		isTTY bool
		want  bool
	}{
		{cmd: "vim", isTTY: true, want: true},
		{cmd: "/usr/bin/ssh", isTTY: true, want: true},
		{cmd: "top", isTTY: true, want: true},
		{cmd: "python3", isTTY: true, want: true},
		{cmd: "python.exe", isTTY: true, want: true},
		{cmd: "vim", isTTY: false, want: false},
		{cmd: "ls", isTTY: true, want: false},
		{cmd: "echo", isTTY: true, want: false},
	}

	for _, tc := range tests {
		t.Run(tc.cmd, func(t *testing.T) {
			if got := ShouldUsePTY(tc.cmd, tc.isTTY); got != tc.want {
				t.Fatalf("ShouldUsePTY(%q, %v) = %v, want %v", tc.cmd, tc.isTTY, got, tc.want)
			}
		})
	}
}

func TestRunPTYSmoke(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var out bytes.Buffer
	code, err := Run(ctx, "go", []string{"version"}, nil, strings.NewReader(""), &out)
	if err != nil {
		t.Fatalf("pty.Run(go version) error: %v", err)
	}
	if code != 0 {
		t.Fatalf("pty.Run(go version) exit code = %d, out=%q", code, out.String())
	}
	if !strings.Contains(out.String(), "go version") {
		t.Fatalf("pty.Run(go version) output = %q, want 'go version'", out.String())
	}
}
