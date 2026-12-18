package main

import (
	"encoding/json"
	"testing"
)

func TestHandleRequest(t *testing.T) {
	descResp := handleRequest(rpcRequest{JSONRPC: "2.0", ID: 1, Method: "describe"})
	if descResp.Error != nil {
		t.Fatalf("describe error = %+v", descResp.Error)
	}

	rawParams, _ := json.Marshal(runParams{
		Args:  []string{"--upper", "--exit", "3", "Alice", "Bob"},
		Stdin: "input-line\n",
	})
	runResp := handleRequest(rpcRequest{JSONRPC: "2.0", ID: 2, Method: "run", Params: rawParams})
	if runResp.Error != nil {
		t.Fatalf("run error = %+v", runResp.Error)
	}
	resMap, ok := runResp.Result.(map[string]any)
	if !ok {
		t.Fatalf("unexpected result type: %T", runResp.Result)
	}
	if resMap["exit_code"] != 3 {
		t.Fatalf("exit_code = %v, want 3", resMap["exit_code"])
	}

	badParamsResp := handleRequest(rpcRequest{JSONRPC: "2.0", ID: 3, Method: "run", Params: json.RawMessage(`{bad`)})
	if badParamsResp.Error == nil || badParamsResp.Error.Code != -32602 {
		t.Fatalf("expected invalid params error, got %+v", badParamsResp.Error)
	}

	unknownResp := handleRequest(rpcRequest{JSONRPC: "2.0", ID: 4, Method: "unknown"})
	if unknownResp.Error == nil || unknownResp.Error.Code != -32601 {
		t.Fatalf("expected method not found error, got %+v", unknownResp.Error)
	}
}
