package dialect

import "testing"

func TestParse(t *testing.T) {
	tests := []struct {
		input   string
		want    Dialect
		wantErr bool
	}{
		{input: "bash", want: Bash},
		{input: "GNU", want: Bash},
		{input: "mac", want: Mac},
		{input: "bsd", want: Mac},
		{input: "cmd", want: Cmd},
		{input: "PowerShell", want: PowerShell},
		{input: "ps", want: PowerShell},
		{input: "auto", want: Auto},
		{input: "", want: Auto},
		{input: "fish", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			got, err := Parse(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Parse(%q) expected error, got %q", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("Parse(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestDetect(t *testing.T) {
	tests := []struct {
		name      string
		firstWord string
		hostOS    string
		want      Dialect
	}{
		{name: "dir detects cmd on linux", firstWord: "dir", hostOS: "linux", want: Cmd},
		{name: "type detects cmd on darwin", firstWord: "TYPE", hostOS: "darwin", want: Cmd},
		{name: "copy detects cmd", firstWord: "copy", hostOS: "linux", want: Cmd},
		{name: "del detects cmd", firstWord: "del", hostOS: "linux", want: Cmd},
		{name: "findstr detects cmd", firstWord: "findstr", hostOS: "darwin", want: Cmd},
		{name: "cls detects cmd", firstWord: "cls", hostOS: "linux", want: Cmd},
		{name: "Get-ChildItem detects powershell", firstWord: "Get-ChildItem", hostOS: "linux", want: PowerShell},
		{name: "get-content case-insensitive detects powershell", firstWord: "get-content", hostOS: "darwin", want: PowerShell},
		{name: "Select-String detects powershell", firstWord: "Select-String", hostOS: "windows", want: PowerShell},
		{name: "open detects mac on linux", firstWord: "open", hostOS: "linux", want: Mac},
		{name: "pbcopy detects mac on windows", firstWord: "pbcopy", hostOS: "windows", want: Mac},
		{name: "sw_vers detects mac", firstWord: "sw_vers", hostOS: "linux", want: Mac},
		{name: "diskutil detects mac", firstWord: "diskutil", hostOS: "windows", want: Mac},
		{name: "osascript detects mac", firstWord: "osascript", hostOS: "linux", want: Mac},
		{name: "ambiguous ls uses linux native", firstWord: "ls", hostOS: "linux", want: Bash},
		{name: "ambiguous ls uses darwin native", firstWord: "ls", hostOS: "darwin", want: Mac},
		{name: "ambiguous cat uses windows native", firstWord: "cat", hostOS: "windows", want: Bash},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Detect(tc.firstWord, tc.hostOS); got != tc.want {
				t.Fatalf("Detect(%q, %q) = %q, want %q", tc.firstWord, tc.hostOS, got, tc.want)
			}
		})
	}
}
