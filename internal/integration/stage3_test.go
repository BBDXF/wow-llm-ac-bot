// Package integration contains an in-process end-to-end test of the
// stage-3 closed loop (docs/design.md section 10): a fake AC client sends
// "bot.event.chat" the same way mod-llm-bridge's RpcEmit does, a fake LLM
// decides bot_say, and the fake AC client receives "bot.say" back the same
// way mod-llm-bridge's RpcRegisterNotification handler would.
//
// This exercises real internal/bridge + internal/agent wiring (the same
// construction cmd/gateway/main.go does) over a real WebSocket connection,
// without needing mod-llm-bridge, a real AzerothCore server, or a real LLM
// -- the AC-side wire format itself was already validated against the real
// C++ module in the mod-llm-bridge repo's own CI
// (test/run_ci_integration_test.sh); this test's job is only to prove this
// repo's Go side composes correctly on top of that same wire format.
package integration

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/BBDXF/wow-llm-ac-bot/internal/agent"
	"github.com/BBDXF/wow-llm-ac-bot/internal/bridge"
	"github.com/BBDXF/wow-llm-ac-bot/internal/llm"
)

type scriptedLLM struct {
	toolName string
	toolArgs string
}

func (s scriptedLLM) ChooseTool(ctx context.Context, systemPrompt, userMessage string, tools []llm.Tool) (llm.ToolCall, error) {
	return llm.ToolCall{Name: s.toolName, Arguments: json.RawMessage(s.toolArgs)}, nil
}

func TestStage3ClosedLoopBotSay(t *testing.T) {
	bridgeSrv := bridge.NewServer()
	fakeLLM := scriptedLLM{toolName: "bot_say", toolArgs: `{"text":"Sure, let's go!"}`}
	ag := agent.New(fakeLLM, bridgeSrv, 0)
	bridgeSrv.RegisterNotificationHandler("bot.event.chat", ag.HandleChatEvent)

	httpSrv := httptest.NewServer(bridgeSrv)
	defer httpSrv.Close()

	url := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/bridge"
	client, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	// Mirrors lua_scripts/llm_bridge_bot.lua's RpcEmit("bot.event.chat", ...)
	// when a player whispers the bot.
	event := []byte(`{"jsonrpc":"2.0","method":"bot.event.chat","params":{"botGuid":1,"from":"Tester","text":"are you free to help with this quest?"}}`)
	if err := client.WriteMessage(websocket.TextMessage, event); err != nil {
		t.Fatalf("write: %v", err)
	}

	client.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, data, err := client.ReadMessage()
	if err != nil {
		t.Fatalf("did not receive bot.say reply: %v", err)
	}

	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if m["method"] != "bot.say" {
		t.Fatalf("expected bot.say, got %#v", m)
	}
	params := m["params"].(map[string]any)
	if params["text"] != "Sure, let's go!" {
		t.Fatalf("unexpected reply text: %#v", params)
	}
}

func TestStage3ClosedLoopNoAction(t *testing.T) {
	bridgeSrv := bridge.NewServer()
	fakeLLM := scriptedLLM{toolName: "no_action"}
	ag := agent.New(fakeLLM, bridgeSrv, 0)
	bridgeSrv.RegisterNotificationHandler("bot.event.chat", ag.HandleChatEvent)

	httpSrv := httptest.NewServer(bridgeSrv)
	defer httpSrv.Close()

	url := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/bridge"
	client, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	event := []byte(`{"jsonrpc":"2.0","method":"bot.event.chat","params":{"botGuid":1,"from":"Tester","text":"just killed a wolf"}}`)
	if err := client.WriteMessage(websocket.TextMessage, event); err != nil {
		t.Fatalf("write: %v", err)
	}

	// Assert silence: no message arrives within a short window.
	client.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	_, _, err = client.ReadMessage()
	if err == nil {
		t.Fatal("expected no reply for no_action, but got one")
	}
}
