package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/BBDXF/wow-llm-ac-bot/internal/llm"
)

type fakeLLM struct {
	toolName string
	toolArgs string
	err      error
	calls    int
	lastSys  string
}

func (f *fakeLLM) ChooseTool(ctx context.Context, systemPrompt, userMessage string, tools []llm.Tool) (llm.ToolCall, error) {
	f.calls++
	f.lastSys = systemPrompt
	if f.err != nil {
		return llm.ToolCall{}, f.err
	}
	return llm.ToolCall{Name: f.toolName, Arguments: json.RawMessage(f.toolArgs)}, nil
}

type fakeBridge struct {
	notified  []map[string]any
	profile   json.RawMessage
	profileEr error
	calls     int
}

func (f *fakeBridge) Notify(method string, params any) error {
	m := map[string]any{"method": method}
	b, _ := json.Marshal(params)
	var p map[string]any
	_ = json.Unmarshal(b, &p)
	m["params"] = p
	f.notified = append(f.notified, m)
	return nil
}

func (f *fakeBridge) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	f.calls++
	if f.profileEr != nil {
		return nil, f.profileEr
	}
	if f.profile != nil {
		return f.profile, nil
	}
	return json.RawMessage(`{}`), nil
}

type fakeRand struct{ values []float64 }

func (f *fakeRand) Float64() float64 {
	v := f.values[0]
	f.values = f.values[1:]
	return v
}

func TestDecideChatBotSayForwardsSanitizedText(t *testing.T) {
	fl := &fakeLLM{toolName: "bot_say", toolArgs: `{"text":"**Hi there!**"}`}
	fb := &fakeBridge{}
	a := New(fl, fb, 0)

	err := a.DecideChat(context.Background(), ChatEvent{BotGuid: 1, From: "Tester", Text: "hello"})
	if err != nil {
		t.Fatalf("DecideChat: %v", err)
	}
	if len(fb.notified) != 1 {
		t.Fatalf("expected one notification, got %d", len(fb.notified))
	}
	if fb.notified[0]["method"] != "bot.say" {
		t.Fatalf("expected bot.say, got %v", fb.notified[0]["method"])
	}
	params := fb.notified[0]["params"].(map[string]any)
	if params["text"] == "**Hi there!**" {
		t.Fatalf("expected sanitized text, markdown leaked through: %v", params["text"])
	}
}

func TestDecideChatNoActionSendsNothing(t *testing.T) {
	fl := &fakeLLM{toolName: "no_action"}
	fb := &fakeBridge{}
	a := New(fl, fb, 0)

	if err := a.DecideChat(context.Background(), ChatEvent{BotGuid: 1, From: "Tester", Text: "random ambient event"}); err != nil {
		t.Fatalf("DecideChat: %v", err)
	}
	if len(fb.notified) != 0 {
		t.Fatalf("expected no notification, got %v", fb.notified)
	}
}

func TestDecideChatUnexpectedToolIsError(t *testing.T) {
	fl := &fakeLLM{toolName: "something_else"}
	fb := &fakeBridge{}
	a := New(fl, fb, 0)

	if err := a.DecideChat(context.Background(), ChatEvent{BotGuid: 1}); err == nil {
		t.Fatal("expected error for unexpected tool choice")
	}
}

func TestDecideChatPropagatesLLMError(t *testing.T) {
	fl := &fakeLLM{err: errors.New("llm unavailable")}
	fb := &fakeBridge{}
	a := New(fl, fb, 0)

	if err := a.DecideChat(context.Background(), ChatEvent{BotGuid: 1}); err == nil {
		t.Fatal("expected error to propagate")
	}
}

func TestCooldownSkipsCallingTheModel(t *testing.T) {
	fl := &fakeLLM{toolName: "bot_say", toolArgs: `{"text":"hi"}`}
	fb := &fakeBridge{}
	a := New(fl, fb, time.Hour)

	ev := ChatEvent{BotGuid: 1, From: "Tester", Text: "hello"}
	if err := a.DecideChat(context.Background(), ev); err != nil {
		t.Fatalf("first DecideChat: %v", err)
	}
	if fl.calls != 1 {
		t.Fatalf("expected 1 model call, got %d", fl.calls)
	}

	if err := a.DecideChat(context.Background(), ev); err != nil {
		t.Fatalf("second DecideChat: %v", err)
	}
	if fl.calls != 1 {
		t.Fatalf("expected cooldown to prevent a second model call, got %d calls", fl.calls)
	}
	if len(fb.notified) != 1 {
		t.Fatalf("expected only the first reply to go out, got %d", len(fb.notified))
	}
}

func TestHandleChatEventMalformedPayloadDoesNotPanic(t *testing.T) {
	fl := &fakeLLM{toolName: "no_action"}
	fb := &fakeBridge{}
	a := New(fl, fb, 0)

	a.HandleChatEvent(json.RawMessage(`not json`))
	if len(fb.notified) != 0 {
		t.Fatalf("expected no notification for malformed payload")
	}
}

func TestPersonaIsTemplatedIntoSystemPrompt(t *testing.T) {
	fl := &fakeLLM{toolName: "no_action"}
	fb := &fakeBridge{profile: json.RawMessage(`{"name":"Thrainsdottir","class":1,"isTank":true}`)}
	a := New(fl, fb, 0)

	if err := a.DecideChat(context.Background(), ChatEvent{BotGuid: 1, From: "Tester", Text: "hi"}); err != nil {
		t.Fatalf("DecideChat: %v", err)
	}
	if fl.lastSys == "" {
		t.Fatal("expected system prompt to be recorded")
	}
	if !containsAll(fl.lastSys, "Thrainsdottir", "Warrior", "tank") {
		t.Fatalf("expected persona fields in system prompt, got: %s", fl.lastSys)
	}
}

func TestPersonaFailureFallsBackToGeneric(t *testing.T) {
	fl := &fakeLLM{toolName: "no_action"}
	fb := &fakeBridge{profileEr: errors.New("rpc timeout")}
	a := New(fl, fb, 0)

	if err := a.DecideChat(context.Background(), ChatEvent{BotGuid: 1, From: "Tester", Text: "hi"}); err != nil {
		t.Fatalf("DecideChat: %v", err)
	}
	if fl.lastSys == "" {
		t.Fatal("expected system prompt to still be built despite profile failure")
	}
}

func TestAmbientEventProbabilityGateSkipsBelowThreshold(t *testing.T) {
	fl := &fakeLLM{toolName: "bot_say", toolArgs: `{"text":"nice"}`}
	fb := &fakeBridge{}
	a := New(fl, fb, 0)
	a.SetAmbientReplyProbability(0.1)
	a.rand = &fakeRand{values: []float64{0.5}} // 0.5 >= 0.1, should skip

	a.HandleAmbientEvent(mustJSON(t, AmbientEvent{BotGuid: 1, Kind: "kill", Detail: "Wolf"}))

	if fl.calls != 0 {
		t.Fatalf("expected model not to be called, got %d calls", fl.calls)
	}
}

func TestAmbientEventProbabilityGateProceedsBelowThreshold(t *testing.T) {
	fl := &fakeLLM{toolName: "bot_say", toolArgs: `{"text":"nice"}`}
	fb := &fakeBridge{}
	a := New(fl, fb, 0)
	a.SetAmbientReplyProbability(0.5)
	a.rand = &fakeRand{values: []float64{0.1}} // 0.1 < 0.5, should proceed

	a.HandleAmbientEvent(mustJSON(t, AmbientEvent{BotGuid: 1, Kind: "kill", Detail: "Wolf"}))

	if fl.calls != 1 {
		t.Fatalf("expected model to be called once, got %d calls", fl.calls)
	}
	if len(fb.notified) != 1 {
		t.Fatalf("expected a bot.say notification, got %v", fb.notified)
	}
}

func TestAmbientEventZeroProbabilityNeverCallsModel(t *testing.T) {
	fl := &fakeLLM{toolName: "bot_say", toolArgs: `{"text":"nice"}`}
	fb := &fakeBridge{}
	a := New(fl, fb, 0)
	// AmbientReplyProbability left at zero value.

	a.HandleAmbientEvent(mustJSON(t, AmbientEvent{BotGuid: 1, Kind: "loot", Detail: "6948"}))

	if fl.calls != 0 {
		t.Fatalf("expected model not to be called with zero probability, got %d calls", fl.calls)
	}
}

func TestDecideAmbientBypassesProbabilityGate(t *testing.T) {
	fl := &fakeLLM{toolName: "no_action"}
	fb := &fakeBridge{}
	a := New(fl, fb, 0) // AmbientReplyProbability still zero

	if err := a.DecideAmbient(context.Background(), AmbientEvent{BotGuid: 1, Kind: "zone_change", Detail: "12"}); err != nil {
		t.Fatalf("DecideAmbient: %v", err)
	}
	if fl.calls != 1 {
		t.Fatalf("expected DecideAmbient to always call the model (gate only applies to HandleAmbientEvent), got %d", fl.calls)
	}
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}

func TestPartyAddressedAlwaysEvaluatedAndRepliesInParty(t *testing.T) {
	fl := &fakeLLM{toolName: "bot_say", toolArgs: `{"text":"on it"}`}
	fb := &fakeBridge{}
	a := New(fl, fb, 0) // unaddressed probability zero: must not matter

	a.HandlePartyEvent(mustJSON(t, PartyEvent{BotGuid: 1, From: "Bob", Text: "Alice, ready?", Addressed: true, GroupID: "g"}))

	if fl.calls != 1 || len(fb.notified) != 1 {
		t.Fatalf("expected 1 model call and 1 notification, got %d/%d", fl.calls, len(fb.notified))
	}
	if fb.notified[0]["params"].(map[string]any)["channel"] != "party" {
		t.Fatalf("expected party channel, got %v", fb.notified[0])
	}
}

func TestPartyUnaddressedSilentByDefault(t *testing.T) {
	fl := &fakeLLM{toolName: "bot_say", toolArgs: `{"text":"hi"}`}
	a := New(fl, &fakeBridge{}, 0)

	a.HandlePartyEvent(mustJSON(t, PartyEvent{BotGuid: 1, From: "Bob", Text: "nice weather", GroupID: "g"}))

	if fl.calls != 0 {
		t.Fatalf("unaddressed party chat must not call the model by default, got %d", fl.calls)
	}
}

func TestPartyUnaddressedGroupThrottleAllowsOneBot(t *testing.T) {
	fl := &fakeLLM{toolName: "no_action"}
	a := New(fl, &fakeBridge{}, 0)
	a.PartyUnaddressedProbability = 0.5
	a.PartyGroupCooldown = time.Minute
	a.rand = &fakeRand{values: []float64{0.1, 0.1, 0.1}}

	for bot := uint32(1); bot <= 3; bot++ {
		a.HandlePartyEvent(mustJSON(t, PartyEvent{BotGuid: bot, From: "Bob", Text: "anyone seen the boss?", GroupID: "g"}))
	}
	if fl.calls != 1 {
		t.Fatalf("expected only one bot per group to evaluate, got %d", fl.calls)
	}
}

func TestPartyUnaddressedCommandLookingLinesDropped(t *testing.T) {
	fl := &fakeLLM{toolName: "no_action"}
	a := New(fl, &fakeBridge{}, 0)
	a.PartyUnaddressedProbability = 1
	a.rand = &fakeRand{values: []float64{0}}

	a.HandlePartyEvent(mustJSON(t, PartyEvent{BotGuid: 1, From: "Bob", Text: "+tank", GroupID: "g"}))
	if fl.calls != 0 {
		t.Fatalf("command-looking line should not reach the model")
	}
}
