# macOS Support and Command Mapping

UniShell treats macOS as its own dialect (`mac`) because macOS differs from Linux and Windows in two ways:

1. **BSD vs GNU userland**: Commands that macOS shares with Linux still behave differently:
   - `ls -G` (BSD) vs `ls --color` (GNU)
   - `sed -i ''` (BSD) vs `sed -i` (GNU)
   - `stat -f` (BSD) vs `stat -c` (GNU)
   - `date -v+1d` (BSD) vs `date -d tomorrow` (GNU)
   - `find` needing an explicit path (BSD)
   - `head -n -1` (GNU only)
   - `xargs -r` (GNU only)

2. **macOS-only commands** with no direct Linux or Windows counterpart:

| macOS | What it does | Linux | Windows (cmd / PowerShell) |
| --- | --- | --- | --- |
| `open` | Open a file, folder or URL in its default app | `xdg-open` | `start` / `Start-Process` |
| `pbcopy` / `pbpaste` | Copy to or paste from the clipboard | `xclip`, `xsel`, `wl-copy` | `clip` / `Set-Clipboard`, `Get-Clipboard` |
| `say` | Speak text aloud | `espeak`, `spd-say` | PowerShell `System.Speech` |
| `caffeinate` | Keep the machine awake | `systemd-inhibit` | `powercfg` / `SetThreadExecutionState` call |
| `sw_vers` | Show the OS version | `lsb_release -a`, `uname -a` | `ver` / `Get-ComputerInfo` |
| `system_profiler` | Hardware and software report | `lshw`, `lscpu` | `systeminfo` / `Get-ComputerInfo` |
| `diskutil list` | List disks and volumes | `lsblk` | `diskpart` / `Get-Disk`, `Get-Volume` |
| `launchctl list` | List launch services | `systemctl list-units` | `sc query` / `Get-Service` |
| `defaults read` | Read app and system preferences | `gsettings get`, `dconf read` | `reg query` / `Get-ItemProperty` |
| `networksetup -listallhardwareports` | List network interfaces | `nmcli device` | `netsh interface show interface` / `Get-NetAdapter` |
| `scutil --get ComputerName` | Show the computer name | `hostnamectl` | `hostname` / `$env:COMPUTERNAME` |
| `pmset -g batt` | Show battery status | `upower -i` | `powercfg /batteryreport` / `Get-CimInstance Win32_Battery` |
| `mdfind` | Spotlight file search | `locate`, `find` | `where /r` / `Get-ChildItem -Recurse` |
| `osascript` | Run AppleScript | none | none |

## How UniShell Handles Them

- **On macOS**: the real command runs natively.
- **On Linux or Windows (with a mapped equivalent)**: UniShell runs the equivalent and prints a one-line note, e.g., `pbcopy -> clip`.
- **With no equivalent (`osascript`, `hdiutil`, `codesign`)**: the command fails with `"macOS only"` and a hint.
- **Limit**: UniShell cannot run a macOS binary on Windows or Linux; it translates command syntax and runs native Go builtins or the host's equivalent tools.
