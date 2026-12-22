package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/BBDXF/wow-llm-ac-bot/internal/eventlog"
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

func TestCooldownOnlyGatesAmbientNotDirectChat(t *testing.T) {
	fl := &fakeLLM{toolName: "bot_say", toolArgs: `{"text":"hi"}`}
	fb := &fakeBridge{}
	a := New(fl, fb, time.Hour)
	a.EventLog = eventlog.New(20)

	chat := ChatEvent{BotGuid: 1, From: "Tester", Text: "hello"}
	amb := AmbientEvent{BotGuid: 1, Kind: "kill", Detail: "a wolf"}
	if err := a.DecideChat(context.Background(), chat); err != nil {
		t.Fatal(err)
	}
	// A person talking to the bot is never cooled down.
	if err := a.DecideChat(context.Background(), chat); err != nil {
		t.Fatal(err)
	}
	if fl.calls != 2 {
		t.Fatalf("direct chat must always reach the model, got %d calls", fl.calls)
	}
	// Self-initiated ambient remarks are cooled down, and visibly so.
	if err := a.DecideAmbient(context.Background(), amb); err != nil {
		t.Fatal(err)
	}
	if fl.calls != 2 {
		t.Fatalf("ambient within cooldown must not call the model, got %d calls", fl.calls)
	}
	found := false
	for _, e := range a.EventLog.Recent(0) {
		if e.Kind == eventlog.KindCooldownSkip {
			found = true
		}
	}
	if !found {
		t.Fatal("cooldown skip must be recorded on the event log")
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

func TestPartyUnaddressedAlsoReachesModel(t *testing.T) {
	fl := &fakeLLM{toolName: "no_action"}
	a := New(fl, &fakeBridge{}, 0)

	for bot := uint32(1); bot <= 3; bot++ {
		a.HandlePartyEvent(mustJSON(t, PartyEvent{BotGuid: bot, From: "Bob", Text: "anyone seen the boss?", GroupID: "g"}))
	}
	if fl.calls != 3 {
		t.Fatalf("expected every bot's model to see the line (no gateway-side gating), got %d calls", fl.calls)
	}
}

func TestPartyHistorySinceJoinAndResetOnLeave(t *testing.T) {
	var gotUser []string
	fl := &captureLLM{toolName: "no_action", users: &gotUser}
	a := New(fl, &fakeBridge{}, 0)
	a.HistoryLines = 20

	a.HandlePartyEvent(mustJSON(t, PartyEvent{BotGuid: 1, From: "Bob", Text: "first", GroupID: "g"}))
	a.HandlePartyEvent(mustJSON(t, PartyEvent{BotGuid: 1, From: "Bob", Text: "second", GroupID: "g"}))
	if !strings.Contains(gotUser[1], `"first"`) || !strings.Contains(gotUser[1], "since you joined") {
		t.Fatalf("expected history in second prompt, got %q", gotUser[1])
	}

	a.HandleSessionReset(mustJSON(t, map[string]any{"botGuid": 1}))
	a.HandlePartyEvent(mustJSON(t, PartyEvent{BotGuid: 1, From: "Bob", Text: "third", GroupID: "g2"}))
	if strings.Contains(gotUser[2], `"first"`) {
		t.Fatalf("history leaked across a group leave/join: %q", gotUser[2])
	}
}

func TestBotPartyReplyVisibleToOtherBotsInSameGroup(t *testing.T) {
	var gotUser []string
	fl := &captureLLM{toolName: "bot_say", toolArgs: `{"text":"on my way"}`, users: &gotUser}
	a := New(fl, &fakeBridge{}, 0)
	a.HistoryLines = 20

	a.HandlePartyEvent(mustJSON(t, PartyEvent{BotGuid: 2, From: "Bob", Text: "hello", GroupID: "g"})) // bot 2 registers in g
	a.HandlePartyEvent(mustJSON(t, PartyEvent{BotGuid: 1, From: "Bob", Text: "who is coming?", GroupID: "g"}))
	fl.toolName = "no_action"
	a.HandlePartyEvent(mustJSON(t, PartyEvent{BotGuid: 2, From: "Bob", Text: "anyone?", GroupID: "g"}))

	last := gotUser[len(gotUser)-1]
	if !strings.Contains(last, "on my way") {
		t.Fatalf("expected other bot's reply in transcript, got %q", last)
	}
}

type captureLLM struct {
	toolName, toolArgs string
	users              *[]string
}

func (c *captureLLM) ChooseTool(ctx context.Context, sys, user string, tools []llm.Tool) (llm.ToolCall, error) {
	*c.users = append(*c.users, user)
	return llm.ToolCall{Name: c.toolName, Arguments: json.RawMessage(c.toolArgs)}, nil
}
