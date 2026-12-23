package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"
)

type fakeSOAP struct {
	lastCommand string
	result      string
	err         error
}

func (f *fakeSOAP) ExecuteCommand(ctx context.Context, command string) (string, error) {
	f.lastCommand = command
	if f.err != nil {
		return "", f.err
	}
	return f.result, nil
}

func TestBotExecCommandBuildsPlayerbotsSyntax(t *testing.T) {
	s := NewServer()
	fs := &fakeSOAP{result: "ok"}
	RegisterSOAPTools(s, fs)
	srv := httptest.NewServer(s)
	defer srv.Close()

	resp := postJSON(t, srv.URL, `{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"bot_exec_command","arguments":{"botName":"Bob","command":"follow"}}}`)
	if fs.lastCommand != ".playerbots exec Bob follow" {
		t.Fatalf("unexpected command sent via SOAP: %q", fs.lastCommand)
	}
	var m struct {
		Result struct {
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	mustDecode(t, resp, &m)
	if m.Result.IsError {
		t.Fatalf("expected success: %s", resp)
	}
}

func TestBotInspectBuildsPlayerbotsSyntax(t *testing.T) {
	s := NewServer()
	fs := &fakeSOAP{result: "state=idle"}
	RegisterSOAPTools(s, fs)
	srv := httptest.NewServer(s)
	defer srv.Close()

	postJSON(t, srv.URL, `{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"bot_inspect","arguments":{"botName":"Bob","query":"state"}}}`)
	if fs.lastCommand != ".playerbots inspect Bob state" {
		t.Fatalf("unexpected command sent via SOAP: %q", fs.lastCommand)
	}
}

func TestBotExecCommandSOAPFailureBecomesIsError(t *testing.T) {
	s := NewServer()
	fs := &fakeSOAP{err: errors.New("connection refused")}
	RegisterSOAPTools(s, fs)
	srv := httptest.NewServer(s)
	defer srv.Close()

	resp := postJSON(t, srv.URL, `{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"bot_exec_command","arguments":{"botName":"Bob","command":"follow"}}}`)
	var m struct {
		Result struct {
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	mustDecode(t, resp, &m)
	if !m.Result.IsError {
		t.Fatalf("expected isError:true, got %s", resp)
	}
}

func jsonContains(data []byte, s string) bool {
	for i := 0; i+len(s) <= len(data); i++ {
		if string(data[i:i+len(s)]) == s {
			return true
		}
	}
	return false
}

func mustDecode(t *testing.T, data []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("unmarshal %s: %v", data, err)
	}
}
