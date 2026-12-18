// Command unishell-hello is a sample out-of-process UniShell plugin speaking
// JSON-RPC 2.0 over stdin/stdout (supporting "describe" and "run").
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type runParams struct {
	Args    []string          `json:"args"`
	Stdin   string            `json:"stdin"`
	Cwd     string            `json:"cwd"`
	Dialect string            `json:"dialect"`
	Env     map[string]string `json:"env"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      int       `json:"id"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

func main() {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 16*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			writeResp(rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32700, Message: fmt.Sprintf("parse error: %v", err)},
			})
			continue
		}
		writeResp(handleRequest(req))
	}
}

func handleRequest(req rpcRequest) rpcResponse {
	switch req.Method {
	case "describe":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]string{
				"name":        "hello",
				"version":     "1.0.0",
				"description": "Sample JSON-RPC UniShell plugin demonstrating describe and run",
				"usage":       "hello [--upper] [--exit N] [name ...]",
			},
		}
	case "run":
		var params runParams
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &params); err != nil {
				return rpcResponse{
					JSONRPC: "2.0",
					ID:      req.ID,
					Error:   &rpcError{Code: -32602, Message: fmt.Sprintf("invalid params: %v", err)},
				}
			}
		}

		upper := false
		exitCode := 0
		var names []string
		for i := 0; i < len(params.Args); i++ {
			arg := params.Args[i]
			switch arg {
			case "--upper":
				upper = true
			case "--exit":
				if i+1 < len(params.Args) {
					if parsed, err := strconv.Atoi(params.Args[i+1]); err == nil {
						exitCode = parsed
					}
					i++
				}
			default:
				names = append(names, arg)
			}
		}

		target := "world"
		if len(names) > 0 {
			target = strings.Join(names, " ")
		}
		msg := fmt.Sprintf("hello from plugin, %s!", target)
		if params.Stdin != "" {
			msg += " stdin=" + strings.TrimSpace(params.Stdin)
		}
		if upper {
			msg = strings.ToUpper(msg)
		}

		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"stdout":    msg + "\n",
				"stderr":    "",
				"exit_code": exitCode,
			},
		}
	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method %q not found", req.Method)},
		}
	}
}

func writeResp(resp rpcResponse) {
	data, _ := json.Marshal(resp)
	fmt.Println(string(data))
}
