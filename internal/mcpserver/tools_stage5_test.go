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

type fakeWeb struct{}

func (fakeWeb) Get(ctx context.Context, u string) (string, error) { return "page:" + u, nil }
func (fakeWeb) Search(ctx context.Context, q, d string) (string, error) {
	return "hit for " + q + " @" + d, nil
}

func TestWebToolsRegisteredAndCallable(t *testing.T) {
	s := NewServer()
	RegisterWebTools(s, fakeWeb{})
	srv := httptest.NewServer(s)
	defer srv.Close()
	resp := postJSON(t, srv.URL, `{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"web_search","arguments":{"query":"治疗石","domain":"db.nfuwow.com"}}}`)
	if !jsonContains(resp, "db.nfuwow.com") {
		t.Fatalf("web_search not served: %s", resp)
	}
	resp = postJSON(t, srv.URL, `{"jsonrpc":"2.0","id":"2","method":"tools/call","params":{"name":"http_get","arguments":{"url":"https://x.test"}}}`)
	if !jsonContains(resp, "page:https://x.test") {
		t.Fatalf("http_get not served: %s", resp)
	}
}

func TestInProcessCallAndLLMToolsShareTheRegistry(t *testing.T) {
	s := NewServer()
	RegisterWebTools(s, fakeWeb{})
	tools := s.LLMTools([]string{"http_get", "missing", "web_search"})
	if len(tools) != 2 || tools[0].Name != "http_get" || tools[1].Name != "web_search" || len(tools[0].Parameters) == 0 {
		t.Fatalf("unexpected tools: %+v", tools)
	}
	out, err := s.Call(context.Background(), "http_get", []byte(`{"url":"https://x.test"}`))
	if err != nil || out != "page:https://x.test" {
		t.Fatalf("Call: %q %v", out, err)
	}
	if _, err := s.Call(context.Background(), "nope", nil); err == nil {
		t.Fatal("unknown tool must error")
	}
}
