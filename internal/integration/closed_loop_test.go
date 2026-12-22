// Package integration contains an in-process end-to-end test of the
// stage-3/4 closed loop (docs/design.md section 10): a fake AC client
// sends "bot.event.chat"/"bot.event.ambient" the same way mod-llm-bridge's
// RpcEmit does, replies to "bot.query.profile" the same way
// lua_scripts/llm_bridge_bot.lua's RpcRegisterHandler would, a fake LLM
// decides bot_say or no_action, and the fake AC client receives "bot.say"
// back the same way mod-llm-bridge's RpcRegisterNotification handler
// would.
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
	"sync"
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

// testClient wraps one WebSocket connection to the bridge server, standing
// in for mod-llm-bridge's C++ client during tests. A background goroutine
// transparently answers "bot.query.profile" requests the same way
// lua_scripts/llm_bridge_bot.lua's RpcRegisterHandler would (so tests
// don't have to special-case that round trip every time); everything else
// (notifications like "bot.say") is delivered on the Notifications channel.
type testClient struct {
	ws            *websocket.Conn
	writeMu       sync.Mutex
	Notifications chan map[string]any
}

func dialTestClient(t *testing.T, httpURL string) *testClient {
	t.Helper()
	url := "ws" + strings.TrimPrefix(httpURL, "http") + "/bridge"
	ws, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { ws.Close() })

	tc := &testClient{ws: ws, Notifications: make(chan map[string]any, 8)}

	go func() {
		for {
			_, data, err := ws.ReadMessage()
			if err != nil {
				close(tc.Notifications)
				return
			}
			var m map[string]any
			if err := json.Unmarshal(data, &m); err != nil {
				continue
			}
			if m["method"] == "bot.query.state" {
				reply, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      m["id"],
					"result":  map[string]any{"level": 80, "gold": 1},
				})
				tc.writeMu.Lock()
				_ = ws.WriteMessage(websocket.TextMessage, reply)
				tc.writeMu.Unlock()
				continue
			}
			if m["method"] == "bot.query.profile" {
				reply, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      m["id"],
					"result":  map[string]any{"name": "TestBot", "class": 1, "isTank": true},
				})
				tc.writeMu.Lock()
				_ = ws.WriteMessage(websocket.TextMessage, reply)
				tc.writeMu.Unlock()
				continue
			}
			tc.Notifications <- m
		}
	}()

	return tc
}

func (tc *testClient) send(t *testing.T, raw string) {
	t.Helper()
	tc.writeMu.Lock()
	defer tc.writeMu.Unlock()
	if err := tc.ws.WriteMessage(websocket.TextMessage, []byte(raw)); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func (tc *testClient) expectNotification(t *testing.T, timeout time.Duration) map[string]any {
	t.Helper()
	select {
	case m, ok := <-tc.Notifications:
		if !ok {
			t.Fatal("connection closed before a notification arrived")
		}
		return m
	case <-time.After(timeout):
		t.Fatal("timed out waiting for a notification")
		return nil
	}
}

func (tc *testClient) expectSilence(t *testing.T, window time.Duration) {
	t.Helper()
	select {
	case m, ok := <-tc.Notifications:
		if ok {
			t.Fatalf("expected silence, got notification: %#v", m)
		}
	case <-time.After(window):
	}
}

func TestStage3ClosedLoopBotSay(t *testing.T) {
	bridgeSrv := bridge.NewServer()
	fakeLLM := scriptedLLM{toolName: "bot_say", toolArgs: `{"text":"Sure, let's go!"}`}
	ag := agent.New(fakeLLM, bridgeSrv, 0)
	bridgeSrv.RegisterNotificationHandler("bot.event.chat", ag.HandleChatEvent)

	httpSrv := httptest.NewServer(bridgeSrv)
	defer httpSrv.Close()

	client := dialTestClient(t, httpSrv.URL)

	// Mirrors lua_scripts/llm_bridge_bot.lua's RpcEmit("bot.event.chat", ...)
	// when a player whispers the bot.
	client.send(t, `{"jsonrpc":"2.0","method":"bot.event.chat","params":{"botGuid":1,"from":"Tester","text":"are you free to help with this quest?"}}`)

	m := client.expectNotification(t, 5*time.Second)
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

	client := dialTestClient(t, httpSrv.URL)

	client.send(t, `{"jsonrpc":"2.0","method":"bot.event.chat","params":{"botGuid":1,"from":"Tester","text":"just killed a wolf"}}`)

	client.expectSilence(t, 500*time.Millisecond)
}

// TestStage4AmbientEventClosedLoop proves the stage-4 ambient path wires up
// the same way: HandleAmbientEvent with AmbientReplyProbability=1 (always
// proceed) still runs through the same decide() pipeline and can produce a
// bot.say.
func TestStage4AmbientEventClosedLoop(t *testing.T) {
	bridgeSrv := bridge.NewServer()
	fakeLLM := scriptedLLM{toolName: "bot_say", toolArgs: `{"text":"Nice loot!"}`}
	ag := agent.New(fakeLLM, bridgeSrv, 0)
	ag.SetAmbientReplyProbability(1)
	bridgeSrv.RegisterNotificationHandler("bot.event.ambient", ag.HandleAmbientEvent)

	httpSrv := httptest.NewServer(bridgeSrv)
	defer httpSrv.Close()

	client := dialTestClient(t, httpSrv.URL)

	// Mirrors lua_scripts/llm_bridge_bot.lua's emitAmbient("loot", ...).
	client.send(t, `{"jsonrpc":"2.0","method":"bot.event.ambient","params":{"botGuid":1,"kind":"loot","detail":"6948"}}`)

	m := client.expectNotification(t, 5*time.Second)
	if m["method"] != "bot.say" {
		t.Fatalf("expected bot.say, got %#v", m)
	}
}

func TestStage4AmbientEventGatedOut(t *testing.T) {
	bridgeSrv := bridge.NewServer()
	fakeLLM := scriptedLLM{toolName: "bot_say", toolArgs: `{"text":"Nice loot!"}`}
	ag := agent.New(fakeLLM, bridgeSrv, 0)
	ag.SetAmbientReplyProbability(0) // default: never evaluate ambient events
	bridgeSrv.RegisterNotificationHandler("bot.event.ambient", ag.HandleAmbientEvent)

	httpSrv := httptest.NewServer(bridgeSrv)
	defer httpSrv.Close()

	client := dialTestClient(t, httpSrv.URL)

	client.send(t, `{"jsonrpc":"2.0","method":"bot.event.ambient","params":{"botGuid":1,"kind":"loot","detail":"6948"}}`)

	client.expectSilence(t, 500*time.Millisecond)
}
