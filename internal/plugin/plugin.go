package plugin

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const jsonRPCVersion = "2.0"

// PluginInfo describes metadata returned by a plugin's JSON-RPC `describe` method.
type PluginInfo struct {
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	Usage       string `json:"usage,omitempty"`
}

// Discovered represents a plugin executable located in the plugin directory.
type Discovered struct {
	Name string
	Path string
}

// RunRequest holds parameters sent to a plugin's JSON-RPC `run` method.
type RunRequest struct {
	Args    []string          `json:"args"`
	Stdin   string            `json:"stdin,omitempty"`
	Cwd     string            `json:"cwd,omitempty"`
	Dialect string            `json:"dialect,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// RunResult represents the structured output returned by a plugin's `run` method.
type RunResult struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exit_code"`
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// DefaultPluginDir returns $UNISHELL_PLUGINS_DIR if set, or ~/.config/unishell/plugins.
func DefaultPluginDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv("UNISHELL_PLUGINS_DIR")); override != "" {
		return override, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("cannot determine home directory for plugins: %w", err)
	}
	return filepath.Join(home, ".config", "unishell", "plugins"), nil
}

// Discover scans dir for executable files named unishell-<name>.
// Missing directories return nil, nil rather than an error.
func Discover(dir string) ([]Discovered, error) {
	if dir == "" {
		var err error
		dir, err = DefaultPluginDir()
		if err != nil {
			return nil, err
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var plugins []Discovered
	seen := make(map[string]bool)

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		fileName := entry.Name()
		if !strings.HasPrefix(fileName, "unishell-") {
			continue
		}

		fullPath := filepath.Join(dir, fileName)
		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() {
			continue
		}

		cmdName, ok := parsePluginCommandName(fileName, info)
		if !ok || cmdName == "" || seen[cmdName] {
			continue
		}
		seen[cmdName] = true
		plugins = append(plugins, Discovered{
			Name: cmdName,
			Path: fullPath,
		})
	}

	sort.Slice(plugins, func(i, j int) bool {
		return plugins[i].Name < plugins[j].Name
	})
	return plugins, nil
}

func parsePluginCommandName(fileName string, info os.FileInfo) (string, bool) {
	raw := strings.TrimPrefix(fileName, "unishell-")
	if raw == "" {
		return "", false
	}

	if runtime.GOOS == "windows" {
		ext := strings.ToLower(filepath.Ext(raw))
		switch ext {
		case ".exe", ".bat", ".cmd":
			return strings.TrimSuffix(raw, filepath.Ext(raw)), true
		case "":
			return raw, true
		default:
			return "", false
		}
	}

	if info.Mode().Perm()&0o111 == 0 {
		return "", false
	}
	return raw, true
}

// Lookup searches dir for a single plugin matching name (or nil, false if absent).
func Lookup(dir, name string) (Discovered, bool, error) {
	if name == "" || strings.ContainsAny(name, `/\`) {
		return Discovered{}, false, nil
	}
	items, err := Discover(dir)
	if err != nil {
		return Discovered{}, false, err
	}
	for _, p := range items {
		if p.Name == name {
			return p, true, nil
		}
	}
	return Discovered{}, false, nil
}

// Describe invokes the plugin's JSON-RPC `describe` method over stdin/stdout.
func Describe(ctx context.Context, pluginPath string) (PluginInfo, error) {
	rawResult, err := callRPC(ctx, pluginPath, "describe", struct{}{})
	if err != nil {
		return PluginInfo{}, err
	}
	var info PluginInfo
	if err := json.Unmarshal(rawResult, &info); err != nil {
		return PluginInfo{}, fmt.Errorf("invalid describe response from %s: %w", filepath.Base(pluginPath), err)
	}
	return info, nil
}

// Run invokes the plugin's JSON-RPC `run` method over stdin/stdout, stripping
// secret-like environment keys so credentials are never forwarded implicitly.
func Run(ctx context.Context, pluginPath string, req RunRequest) (RunResult, error) {
	req.Env = sanitizeEnvMap(req.Env)
	rawResult, err := callRPC(ctx, pluginPath, "run", req)
	if err != nil {
		return RunResult{ExitCode: 1}, err
	}
	var res RunResult
	if err := json.Unmarshal(rawResult, &res); err != nil {
		return RunResult{ExitCode: 1}, fmt.Errorf("invalid run response from %s: %w", filepath.Base(pluginPath), err)
	}
	return res, nil
}

func callRPC(ctx context.Context, pluginPath, method string, params any) (json.RawMessage, error) {
	payload, err := json.Marshal(rpcRequest{
		JSONRPC: jsonRPCVersion,
		ID:      1,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return nil, err
	}
	payload = append(payload, '\n')

	cmd := exec.CommandContext(ctx, pluginPath)
	cmd.Stdin = bytes.NewReader(payload)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return nil, fmt.Errorf("plugin %s failed (%w): %s", filepath.Base(pluginPath), err, errMsg)
		}
		return nil, fmt.Errorf("plugin %s failed: %w", filepath.Base(pluginPath), err)
	}

	respLine, err := readFirstNonEmptyLine(&stdout)
	if err != nil {
		return nil, fmt.Errorf("plugin %s produced no JSON-RPC response: %w", filepath.Base(pluginPath), err)
	}

	var resp rpcResponse
	if err := json.Unmarshal([]byte(respLine), &resp); err != nil {
		return nil, fmt.Errorf("plugin %s returned invalid JSON-RPC: %w", filepath.Base(pluginPath), err)
	}
	if resp.Error != nil {
		return nil, fmt.Errorf("plugin error (%d): %s", resp.Error.Code, resp.Error.Message)
	}
	return resp.Result, nil
}

func readFirstNonEmptyLine(r io.Reader) (string, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 16*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" {
			return line, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", io.EOF
}

// SanitizeEnvMap drops environment keys whose names look like secrets, tokens,
// passwords, or private keys before passing metadata to out-of-process plugins.
func sanitizeEnvMap(env map[string]string) map[string]string {
	if len(env) == 0 {
		return nil
	}
	clean := make(map[string]string, len(env))
	for k, v := range env {
		if isSensitiveEnvKey(k) {
			continue
		}
		clean[k] = v
	}
	return clean
}

func isSensitiveEnvKey(key string) bool {
	upper := strings.ToUpper(key)
	for _, needle := range []string{"SECRET", "TOKEN", "PASSWORD", "PASSWD", "PRIVATE_KEY", "API_KEY", "CREDENTIAL", "AUTH"} {
		if strings.Contains(upper, needle) {
			return true
		}
	}
	return false
}
