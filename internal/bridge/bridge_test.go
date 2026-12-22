package bridge

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// newTestClient dials the given httptest server as a WS client, standing in
// for mod-llm-bridge's C++ WebSocket client during tests.
func newTestClient(t *testing.T, srv *httptest.Server) *websocket.Conn {
	t.Helper()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/bridge"
	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestNotificationRoundTrip(t *testing.T) {
	s := NewServer()

	received := make(chan map[string]any, 1)
	s.RegisterNotificationHandler("bot.event.chat", func(params json.RawMessage) {
		var m map[string]any
		_ = json.Unmarshal(params, &m)
		received <- m
	})

	httpSrv := httptest.NewServer(s)
	defer httpSrv.Close()

	client := newTestClient(t, httpSrv)

	// Mirrors lua_scripts/llm_bridge_echo_test.lua's RpcEmit("bot.event.chat", ...)
	payload := []byte(`{"jsonrpc":"2.0","method":"bot.event.chat","params":{"botGuid":1,"text":"hello"}}`)
	if err := client.WriteMessage(websocket.TextMessage, payload); err != nil {
		t.Fatalf("write: %v", err)
	}

	select {
	case m := <-received:
		if m["text"] != "hello" {
			t.Fatalf("unexpected params: %#v", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for notification to be dispatched")
	}
}

func TestServerNotifyReachesClient(t *testing.T) {
	s := NewServer()
	httpSrv := httptest.NewServer(s)
	defer httpSrv.Close()

	client := newTestClient(t, httpSrv)

	// give the server a moment to register the connection
	time.Sleep(100 * time.Millisecond)

	if err := s.Notify("bot.say", map[string]any{"botGuid": 1, "text": "hi there"}); err != nil {
		t.Fatalf("Notify: %v", err)
	}

	_, data, err := client.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}

	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if m["method"] != "bot.say" {
		t.Fatalf("unexpected message: %#v", m)
	}
}

func TestRequestHandlerReplies(t *testing.T) {
	s := NewServer()
	s.RegisterRequestHandler("game.ping", func(params json.RawMessage) (any, error) {
		var p struct {
			Nonce int `json:"nonce"`
		}
		_ = json.Unmarshal(params, &p)
		return map[string]any{"pong": true, "nonce": p.Nonce}, nil
	})

	httpSrv := httptest.NewServer(s)
	defer httpSrv.Close()

	client := newTestClient(t, httpSrv)

	req := []byte(`{"jsonrpc":"2.0","id":"1","method":"game.ping","params":{"nonce":123}}`)
	if err := client.WriteMessage(websocket.TextMessage, req); err != nil {
		t.Fatalf("write: %v", err)
	}

	_, data, err := client.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}

	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	result, ok := m["result"].(map[string]any)
	if !ok {
		t.Fatalf("unexpected response shape: %#v", m)
	}
	if result["nonce"] != float64(123) {
		t.Fatalf("unexpected nonce: %#v", result)
	}
}

func TestCallAwaitsClientReply(t *testing.T) {
	s := NewServer()
	httpSrv := httptest.NewServer(s)
	defer httpSrv.Close()

	client := newTestClient(t, httpSrv)

	// Act as AC: whatever request we receive, reply with its params echoed back.
	go func() {
		_, data, err := client.ReadMessage()
		if err != nil {
			return
		}
		var m map[string]any
		_ = json.Unmarshal(data, &m)
		reply, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      m["id"],
			"result":  m["params"],
		})
		_ = client.WriteMessage(websocket.TextMessage, reply)
	}()

	time.Sleep(100 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), DefaultCallTimeout)
	defer cancel()

	result, err := s.Call(ctx, "echo.call", map[string]any{"value": 42})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}

	var m map[string]any
	if err := json.Unmarshal(result, &m); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
	if m["value"] != float64(42) {
		t.Fatalf("unexpected result: %#v", m)
	}
}

func TestNotifyWithoutConnectionFails(t *testing.T) {
	s := NewServer()
	if err := s.Notify("bot.say", map[string]any{}); err != ErrNotConnected {
		t.Fatalf("expected ErrNotConnected, got %v", err)
	}
}

// TestNotificationHandlerCanCallBackWithoutDeadlock is a regression test:
// a notification handler that itself calls Server.Call and blocks on the
// reply must not deadlock the read loop that would deliver that reply
// (see the "go" in Server.readLoop's dispatch -- this test fails in ~10s
// instead of completing in milliseconds if that goroutine is removed).
func TestNotificationHandlerCanCallBackWithoutDeadlock(t *testing.T) {
	s := NewServer()

	done := make(chan struct{})
	s.RegisterNotificationHandler("needs.callback", func(params json.RawMessage) {
		defer close(done)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if _, err := s.Call(ctx, "ping.me", map[string]any{}); err != nil {
			t.Errorf("Call from within notification handler failed: %v", err)
		}
	})

	httpSrv := httptest.NewServer(s)
	defer httpSrv.Close()

	client := newTestClient(t, httpSrv)

	notif := []byte(`{"jsonrpc":"2.0","method":"needs.callback","params":{}}`)
	if err := client.WriteMessage(websocket.TextMessage, notif); err != nil {
		t.Fatalf("write: %v", err)
	}

	// Act as AC: whatever request we receive, reply immediately. Started
	// strictly after our own write above completes, so the two writes on
	// this connection are never concurrent (the server's request won't
	// arrive until after it has processed our notification anyway).
	go func() {
		_, data, err := client.ReadMessage()
		if err != nil {
			return
		}
		var m map[string]any
		_ = json.Unmarshal(data, &m)
		reply, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m["id"], "result": map[string]any{}})
		_ = client.WriteMessage(websocket.TextMessage, reply)
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("deadlocked: notification handler's Call() never completed")
	}
}
