package translate

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ram02krishna/unishell/internal/dialect"
)

func TestTranslateAllMappingsAndErrors(t *testing.T) {
	tests := []struct {
		name     string
		dialect  dialect.Dialect
		args     []string
		wantCmd  string
		wantArgs []string
		wantErr  string
	}{
		// ls / dir / Get-ChildItem
		{name: "bash ls passthrough", dialect: dialect.Bash, args: []string{"ls", "-la"}, wantCmd: "ls", wantArgs: []string{"-la"}},
		{name: "cmd dir /w /a", dialect: dialect.Cmd, args: []string{"dir", "/w", "/a"}, wantCmd: "ls", wantArgs: []string{"-a"}},
		{name: "cmd dir /s /a src", dialect: dialect.Cmd, args: []string{"dir", "/s", "/a", "src"}, wantCmd: "ls", wantArgs: []string{"-R", "-a", "src"}},
		{name: "cmd dir unix path preserved", dialect: dialect.Cmd, args: []string{"dir", "/w", "/tmp/work/001"}, wantCmd: "ls", wantArgs: []string{"/tmp/work/001"}},
		{name: "cmd dir unknown flag", dialect: dialect.Cmd, args: []string{"dir", "/z"}, wantErr: "unknown flag"},
		{name: "ps Get-ChildItem -Recurse -Force", dialect: dialect.PowerShell, args: []string{"Get-ChildItem", "-Recurse", "-Force"}, wantCmd: "ls", wantArgs: []string{"-R", "-a"}},
		{name: "ps Get-ChildItem unknown flag", dialect: dialect.PowerShell, args: []string{"Get-ChildItem", "-Bogus"}, wantErr: "unknown flag"},

		// cat / type / Get-Content
		{name: "cmd type", dialect: dialect.Cmd, args: []string{"type", "a.txt"}, wantCmd: "cat", wantArgs: []string{"a.txt"}},
		{name: "cmd type unknown flag", dialect: dialect.Cmd, args: []string{"type", "/z"}, wantErr: "unknown flag"},
		{name: "ps Get-Content", dialect: dialect.PowerShell, args: []string{"Get-Content", "-Path", "a.txt"}, wantCmd: "cat", wantArgs: []string{"a.txt"}},
		{name: "ps Get-Content unknown flag", dialect: dialect.PowerShell, args: []string{"Get-Content", "-Raw"}, wantErr: "unknown flag"},

		// cp / copy / Copy-Item
		{name: "cmd copy /y", dialect: dialect.Cmd, args: []string{"copy", "/y", "a", "b"}, wantCmd: "cp", wantArgs: []string{"a", "b"}},
		{name: "cmd copy unknown flag", dialect: dialect.Cmd, args: []string{"copy", "/bad"}, wantErr: "unknown flag"},
		{name: "ps Copy-Item -Recurse", dialect: dialect.PowerShell, args: []string{"Copy-Item", "-Recurse", "src", "dst"}, wantCmd: "cp", wantArgs: []string{"-r", "src", "dst"}},
		{name: "ps Copy-Item unknown flag", dialect: dialect.PowerShell, args: []string{"Copy-Item", "-Foo"}, wantErr: "unknown flag"},

		// mv / move / Move-Item
		{name: "cmd move /y", dialect: dialect.Cmd, args: []string{"move", "/y", "a", "b"}, wantCmd: "mv", wantArgs: []string{"a", "b"}},
		{name: "cmd move unknown flag", dialect: dialect.Cmd, args: []string{"move", "/bad"}, wantErr: "unknown flag"},
		{name: "ps Move-Item", dialect: dialect.PowerShell, args: []string{"Move-Item", "-Force", "a", "b"}, wantCmd: "mv", wantArgs: []string{"a", "b"}},
		{name: "ps Move-Item rejects -Recurse", dialect: dialect.PowerShell, args: []string{"Move-Item", "-Recurse"}, wantErr: "unknown flag"},

		// rm / del / Remove-Item
		{name: "cmd del /s /q", dialect: dialect.Cmd, args: []string{"del", "/s", "/q", "tmp"}, wantCmd: "rm", wantArgs: []string{"-r", "-f", "tmp"}},
		{name: "cmd del unknown flag", dialect: dialect.Cmd, args: []string{"del", "/z"}, wantErr: "unknown flag"},
		{name: "ps Remove-Item -Recurse -Force", dialect: dialect.PowerShell, args: []string{"Remove-Item", "-Recurse", "-Force", "tmp"}, wantCmd: "rm", wantArgs: []string{"-r", "-f", "tmp"}},
		{name: "ps Remove-Item unknown flag", dialect: dialect.PowerShell, args: []string{"Remove-Item", "-WhatIf"}, wantErr: "unknown flag"},

		// mkdir / md / New-Item -ItemType Directory
		{name: "cmd md", dialect: dialect.Cmd, args: []string{"md", "a/b"}, wantCmd: "mkdir", wantArgs: []string{"-p", "a/b"}},
		{name: "cmd md unknown flag", dialect: dialect.Cmd, args: []string{"md", "/bad"}, wantErr: "unknown flag"},
		{name: "ps New-Item -ItemType Directory", dialect: dialect.PowerShell, args: []string{"New-Item", "-ItemType", "Directory", "a/b"}, wantCmd: "mkdir", wantArgs: []string{"a/b"}},
		{name: "ps New-Item -ItemType Directory -Force", dialect: dialect.PowerShell, args: []string{"New-Item", "-ItemType", "Directory", "-Force", "a/b"}, wantCmd: "mkdir", wantArgs: []string{"-p", "a/b"}},
		{name: "ps New-Item -ItemType File", dialect: dialect.PowerShell, args: []string{"New-Item", "-ItemType", "File", "x.txt"}, wantCmd: "touch", wantArgs: []string{"x.txt"}},
		{name: "ps New-Item unknown flag", dialect: dialect.PowerShell, args: []string{"New-Item", "-Bogus"}, wantErr: "unknown flag"},

		// grep / findstr / Select-String
		{name: "cmd findstr /i /n /v /s", dialect: dialect.Cmd, args: []string{"findstr", "/i", "/n", "/v", "/s", "err", "logs"}, wantCmd: "grep", wantArgs: []string{"-i", "-n", "-v", "-r", "err", "logs"}},
		{name: "cmd findstr unix path preserved", dialect: dialect.Cmd, args: []string{"findstr", "/i", "err", "/var/log/app.log"}, wantCmd: "grep", wantArgs: []string{"-i", "err", "/var/log/app.log"}},
		{name: "cmd findstr unknown flag", dialect: dialect.Cmd, args: []string{"findstr", "/q", "err"}, wantErr: "unknown flag"},
		{name: "ps Select-String default case-insensitive", dialect: dialect.PowerShell, args: []string{"Select-String", "-Pattern", "err", "-Path", "a.log"}, wantCmd: "grep", wantArgs: []string{"-i", "err", "a.log"}},
		{name: "ps Select-String -CaseSensitive -NotMatch", dialect: dialect.PowerShell, args: []string{"Select-String", "-CaseSensitive", "-NotMatch", "err", "a.log"}, wantCmd: "grep", wantArgs: []string{"-v", "err", "a.log"}},
		{name: "ps Select-String unknown flag", dialect: dialect.PowerShell, args: []string{"Select-String", "-AllMatches"}, wantErr: "unknown flag"},

		// pwd / cd (no args) / Get-Location
		{name: "cmd cd no args maps to pwd", dialect: dialect.Cmd, args: []string{"cd"}, wantCmd: "pwd"},
		{name: "cmd cd with dir stays cd", dialect: dialect.Cmd, args: []string{"cd", "sub"}, wantCmd: "cd", wantArgs: []string{"sub"}},
		{name: "ps Get-Location maps to pwd", dialect: dialect.PowerShell, args: []string{"Get-Location"}, wantCmd: "pwd"},
		{name: "ps Get-Location unknown flag", dialect: dialect.PowerShell, args: []string{"Get-Location", "-Bad"}, wantErr: "unknown flag"},

		// echo / Write-Output
		{name: "cmd echo.", dialect: dialect.Cmd, args: []string{"echo."}, wantCmd: "echo"},
		{name: "ps Write-Output", dialect: dialect.PowerShell, args: []string{"Write-Output", "-NoNewline", "hi"}, wantCmd: "echo", wantArgs: []string{"-n", "hi"}},
		{name: "ps Write-Output unknown flag", dialect: dialect.PowerShell, args: []string{"Write-Output", "-Bad"}, wantErr: "unknown flag"},

		// clear / cls / Clear-Host
		{name: "cmd cls", dialect: dialect.Cmd, args: []string{"cls"}, wantCmd: "clear"},
		{name: "cmd cls unknown flag", dialect: dialect.Cmd, args: []string{"cls", "/x"}, wantErr: "unknown flag"},
		{name: "ps Clear-Host", dialect: dialect.PowerShell, args: []string{"Clear-Host"}, wantCmd: "clear"},
		{name: "ps Clear-Host unknown flag", dialect: dialect.PowerShell, args: []string{"Clear-Host", "-Bad"}, wantErr: "unknown flag"},

		// Week 6 system & network mappings
		{name: "cmd tasklist", dialect: dialect.Cmd, args: []string{"tasklist"}, wantCmd: "ps"},
		{name: "cmd tasklist /fi", dialect: dialect.Cmd, args: []string{"tasklist", "/fi", "helper"}, wantCmd: "ps", wantArgs: []string{"helper"}},
		{name: "cmd tasklist unknown flag", dialect: dialect.Cmd, args: []string{"tasklist", "/z"}, wantErr: "unknown flag"},
		{name: "cmd taskkill /pid /f", dialect: dialect.Cmd, args: []string{"taskkill", "/pid", "123", "/f"}, wantCmd: "kill", wantArgs: []string{"-9", "123"}},
		{name: "cmd taskkill /im", dialect: dialect.Cmd, args: []string{"taskkill", "/im", "helper"}, wantCmd: "kill", wantArgs: []string{"helper"}},
		{name: "cmd taskkill unknown flag", dialect: dialect.Cmd, args: []string{"taskkill", "/bad"}, wantErr: "unknown flag"},
		{name: "cmd ipconfig", dialect: dialect.Cmd, args: []string{"ipconfig", "/all"}, wantCmd: "netinfo"},
		{name: "cmd ipconfig unknown flag", dialect: dialect.Cmd, args: []string{"ipconfig", "/bad"}, wantErr: "unknown flag"},
		{name: "cmd set no args", dialect: dialect.Cmd, args: []string{"set"}, wantCmd: "env"},
		{name: "cmd set assignment", dialect: dialect.Cmd, args: []string{"set", "FOO=bar"}, wantCmd: "export", wantArgs: []string{"FOO=bar"}},
		{name: "cmd whoami", dialect: dialect.Cmd, args: []string{"whoami"}, wantCmd: "whoami"},
		{name: "cmd hostname", dialect: dialect.Cmd, args: []string{"hostname"}, wantCmd: "hostname"},

		{name: "ps Get-Process", dialect: dialect.PowerShell, args: []string{"Get-Process", "-Name", "helper"}, wantCmd: "ps", wantArgs: []string{"helper"}},
		{name: "ps Get-Process unknown flag", dialect: dialect.PowerShell, args: []string{"Get-Process", "-Bad"}, wantErr: "unknown flag"},
		{name: "ps Stop-Process -Id -Force", dialect: dialect.PowerShell, args: []string{"Stop-Process", "-Id", "99", "-Force"}, wantCmd: "kill", wantArgs: []string{"-9", "99"}},
		{name: "ps Stop-Process -Name", dialect: dialect.PowerShell, args: []string{"Stop-Process", "-Name", "helper"}, wantCmd: "kill", wantArgs: []string{"helper"}},
		{name: "ps Stop-Process unknown flag", dialect: dialect.PowerShell, args: []string{"Stop-Process", "-Bad"}, wantErr: "unknown flag"},
		{name: "ps Get-NetIPConfiguration", dialect: dialect.PowerShell, args: []string{"Get-NetIPConfiguration"}, wantCmd: "netinfo"},
		{name: "ps Get-PSDrive", dialect: dialect.PowerShell, args: []string{"Get-PSDrive"}, wantCmd: "df", wantArgs: []string{"-h"}},

		{name: "bash ifconfig", dialect: dialect.Bash, args: []string{"ifconfig"}, wantCmd: "netinfo"},
		{name: "bash ip addr", dialect: dialect.Bash, args: []string{"ip", "addr"}, wantCmd: "netinfo"},
		{name: "mac ifconfig BSD output", dialect: dialect.Mac, args: []string{"ifconfig"}, wantCmd: "netinfo", wantArgs: []string{"--bsd"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inv, err := Translate(tc.dialect, tc.args)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil (%#v)", tc.wantErr, inv)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if inv.Cmd != tc.wantCmd {
				t.Fatalf("Cmd = %q, want %q", inv.Cmd, tc.wantCmd)
			}
			if !reflect.DeepEqual(inv.Args, tc.wantArgs) {
				t.Fatalf("Args = %#v, want %#v", inv.Args, tc.wantArgs)
			}
		})
	}
}

func TestExplainGolden(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		golden string
	}{
		{name: "dir /a", args: []string{"dir", "/a"}, golden: "explain_dir.golden"},
		{name: "Get-ChildItem", args: []string{"Get-ChildItem", "-Recurse", "-Force", "src"}, golden: "explain_gci.golden"},
		{name: "pbcopy", args: []string{"pbcopy"}, golden: "explain_pbcopy.golden"},
		{name: "osascript", args: []string{"osascript", "-e", "beep"}, golden: "explain_osascript.golden"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Explain(tc.args, "linux")
			if err != nil {
				t.Fatalf("Explain error: %v", err)
			}
			data, err := os.ReadFile(filepath.Join("testdata", tc.golden))
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			want := strings.ReplaceAll(string(data), "\r\n", "\n")
			if got != want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}
