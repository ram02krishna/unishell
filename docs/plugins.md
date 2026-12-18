# UniShell Out-of-Process Plugins

UniShell discovers external plugin executables rather than using Go's `plugin` package because `package plugin` is unsupported on Windows (and brittle across mismatched Go toolchains on Linux/macOS). Out-of-process plugins work uniformly on Linux, macOS, and Windows and can be written in any language.

## Discovery

UniShell scans `~/.config/unishell/plugins` (or `$UNISHELL_PLUGINS_DIR` when set) for executables named:

- **Linux / macOS:** `unishell-<name>` with execute permission (`chmod +x`)
- **Windows:** `unishell-<name>.exe` (or `.bat` / `.cmd`)

Typing `<name> [args...]` when `<name>` is not a shell function or builtin invokes `unishell-<name>`. You can also list discovered plugins with the `plugins` builtin.

## JSON-RPC 2.0 Protocol (stdin / stdout)

For each request, UniShell starts the plugin process, writes one newline-delimited JSON-RPC 2.0 object to `stdin`, and reads one JSON-RPC 2.0 response line from `stdout`.

### 1. `describe`

**Request:**
```json
{"jsonrpc":"2.0","id":1,"method":"describe","params":{}}
```

**Response:**
```json
{"jsonrpc":"2.0","id":1,"result":{"name":"hello","version":"1.0.0","description":"Sample JSON-RPC plugin","usage":"hello [--upper] [name ...]"}}
```

### 2. `run`

**Request:**
```json
{"jsonrpc":"2.0","id":1,"method":"run","params":{"args":["--upper","Ada"],"stdin":"","cwd":"/work","dialect":"auto","env":{"UNISHELL_OS":"linux"}}}
```

> Secret-like environment variable keys (`SECRET`, `TOKEN`, `PASSWORD`, `PRIVATE_KEY`, `API_KEY`, `CREDENTIAL`, `AUTH`) are automatically stripped before invoking plugins.

**Response:**
```json
{"jsonrpc":"2.0","id":1,"result":{"stdout":"HELLO FROM PLUGIN, ADA!\n","stderr":"","exit_code":0}}
```

## Building the Sample Plugin

```bash
# Linux / macOS
mkdir -p ~/.config/unishell/plugins
go build -o ~/.config/unishell/plugins/unishell-hello ./examples/plugins/unishell-hello

# Windows (PowerShell)
New-Item -ItemType Directory -Force "$HOME\.config\unishell\plugins" | Out-Null
go build -o "$HOME\.config\unishell\plugins\unishell-hello.exe" .\examples\plugins\unishell-hello
```

Then run inside UniShell:

```text
hello Ada
plugins
```
