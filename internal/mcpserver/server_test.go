package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/BBDXF/wow-llm-ac-bot/internal/worlddb"
)

func TestToolsListAndCall(t *testing.T) {
	s := NewServer()
	s.Register(Tool{
		Name:        "no_action",
		Description: "do nothing",
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			return map[string]any{"ok": true}, nil
		},
	})
	srv := httptest.NewServer(s)
	defer srv.Close()

	listResp := postJSON(t, srv.URL, `{"jsonrpc":"2.0","id":"1","method":"tools/list","params":{}}`)
	var listResult struct {
		Result struct {
			Tools []map[string]any `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listResp, &listResult); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(listResult.Result.Tools) != 1 || listResult.Result.Tools[0]["name"] != "no_action" {
		t.Fatalf("unexpected tools/list result: %+v", listResult)
	}

	callResp := postJSON(t, srv.URL, `{"jsonrpc":"2.0","id":"2","method":"tools/call","params":{"name":"no_action","arguments":{}}}`)
	var callResult struct {
		Result struct {
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal(callResp, &callResult); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if callResult.Result.IsError {
		t.Fatalf("expected success, got error result")
	}
}

func TestToolsCallUnknownTool(t *testing.T) {
	s := NewServer()
	srv := httptest.NewServer(s)
	defer srv.Close()

	resp := postJSON(t, srv.URL, `{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"nope","arguments":{}}}`)
	var m map[string]any
	if err := json.Unmarshal(resp, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if m["error"] == nil {
		t.Fatalf("expected JSON-RPC error for unknown tool, got %v", m)
	}
}

func TestToolHandlerErrorBecomesIsError(t *testing.T) {
	s := NewServer()
	s.Register(Tool{
		Name: "always_fails",
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			return nil, errors.New("boom")
		},
	})
	srv := httptest.NewServer(s)
	defer srv.Close()

	resp := postJSON(t, srv.URL, `{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"always_fails","arguments":{}}}`)
	var m struct {
		Result struct {
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal(resp, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !m.Result.IsError {
		t.Fatalf("expected isError:true, got %+v", m)
	}
}

// fakeBridge satisfies BotBridge for tests without a real WebSocket.
type fakeBridge struct {
	notified []string
	notifyFn func(method string, params any) error
	callFn   func(ctx context.Context, method string, params any) (json.RawMessage, error)
}

func (f *fakeBridge) Notify(method string, params any) error {
	f.notified = append(f.notified, method)
	if f.notifyFn != nil {
		return f.notifyFn(method, params)
	}
	return nil
}

func (f *fakeBridge) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if f.callFn != nil {
		return f.callFn(ctx, method, params)
	}
	return json.RawMessage(`{}`), nil
}

func TestBotSayToolSanitizesAndForwards(t *testing.T) {
	s := NewServer()
	fb := &fakeBridge{}
	RegisterBotTools(s, fb)
	srv := httptest.NewServer(s)
	defer srv.Close()

	resp := postJSON(t, srv.URL, `{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"bot_say","arguments":{"botId":1,"text":"**hi there**"}}}`)
	var m struct {
		Result struct {
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal(resp, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if m.Result.IsError {
		t.Fatalf("expected success: %s", resp)
	}
	if len(fb.notified) != 1 || fb.notified[0] != "bot.say" {
		t.Fatalf("expected bot.say to be forwarded, got %v", fb.notified)
	}
}

// fakeWorldDB satisfies WorldDB for tests without a real MySQL connection.
type fakeWorldDB struct{}

func (fakeWorldDB) LookupQuest(ctx context.Context, questID uint32) (worlddb.Quest, error) {
	return worlddb.Quest{ID: questID, Title: "Test Quest"}, nil
}

func (fakeWorldDB) LookupItem(ctx context.Context, entry uint32) (worlddb.Item, error) {
	return worlddb.Item{Entry: entry, Name: "Test Item"}, nil
}

func TestLookupQuestTool(t *testing.T) {
	s := NewServer()
	RegisterGlobalTools(s, fakeWorldDB{})
	srv := httptest.NewServer(s)
	defer srv.Close()

	resp := postJSON(t, srv.URL, `{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"lookup_quest","arguments":{"questId":123}}}`)
	if !bytes.Contains(resp, []byte("Test Quest")) {
		t.Fatalf("expected quest title in response: %s", resp)
	}
}

func postJSON(t *testing.T, url string, body string) []byte {
	t.Helper()
	resp, err := http.Post(url, "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		t.Fatalf("reading response: %v", err)
	}
	return buf.Bytes()
}
