package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/BBDXF/wow-llm-ac-bot/internal/eventlog"
)

func TestPersonaDeterministicAndGendered(t *testing.T) {
	orcM := &Profile{Name: "Grom", Class: 1, Race: 2, Gender: 0, Level: 80, IsTank: true}
	orcF := &Profile{Name: "Grom", Class: 1, Race: 2, Gender: 1}

	a, b := BuildPersona(orcM), BuildPersona(orcM)
	if a != b {
		t.Fatalf("persona must be deterministic: %+v vs %+v", a, b)
	}
	if a.Gender != "male" || BuildPersona(orcF).Gender != "female" {
		t.Fatalf("gender not mapped: %+v / %+v", a, BuildPersona(orcF))
	}
	if a.Voice == BuildPersona(orcF).Voice {
		t.Fatalf("expected different voice for male/female orc")
	}
	if !strings.Contains(a.Voice, "gravelly") {
		t.Fatalf("expected orc voice descriptor, got %q", a.Voice)
	}
}

func TestSameRaceClassDifferentNamesCanDiffer(t *testing.T) {
	styles := map[string]bool{}
	for _, n := range []string{"Aaa", "Bbb", "Ccc", "Ddd", "Eee", "Fff", "Ggg", "Hhh"} {
		styles[BuildPersona(&Profile{Name: n, Class: 1, Race: 2}).Style] = true
	}
	if len(styles) < 2 {
		t.Fatalf("name hash should vary chat habit, got %d distinct style(s)", len(styles))
	}
}

func TestPromptIncludesPersonaStateAndExtras(t *testing.T) {
	p := &Profile{Name: "Lyra", Class: 5, Race: 1, Gender: 1, Level: 70, IsHealer: true}
	st := &State{Level: 70, Health: 50, MaxHealth: 100, Gold: 12,
		Equipped: []ItemInfo{{Name: "Staff of Light", Quality: 4}},
		Bags:     []ItemInfo{{Name: "Linen Bandage", Count: 5, Quality: 1}},
		Members:  []MemberInfo{{Name: "Thrall", Class: 1, Level: 80, Role: "tank"}}}
	out := BuildPrompt(PromptInput{Profile: p, State: st, Options: PromptOptions{
		Extra:  "Always end with a pun.",
		PerBot: map[string]string{"lyra": "You secretly love tea."},
	}})
	for _, want := range []string{"a female Human Priest", "Voice:", "Staff of Light (epic)", "Linen Bandage x5", "Thrall (level 80 Warrior, tank)", "health 50/100 (50%)", "Always end with a pun.", "You secretly love tea."} {
		if !strings.Contains(out, want) {
			t.Fatalf("prompt missing %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "Always end with a pun.") < strings.Index(out, "# Output contract") {
		t.Fatalf("extra instructions must come after the contract")
	}
}

type stateBridge struct {
	fakeBridge
	stateCalls int
	stateErr   error
}

func (s *stateBridge) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if method == "bot.query.state" {
		s.stateCalls++
		if s.stateErr != nil {
			return nil, s.stateErr
		}
		return json.RawMessage(`{"level":60,"gold":3}`), nil
	}
	return s.fakeBridge.Call(ctx, method, params)
}

func TestStateFetchedOnceThenRefreshedAfterTTLAndReset(t *testing.T) {
	sb := &stateBridge{}
	a := New(&fakeLLM{toolName: "no_action"}, sb, 0)
	a.StateTTL = time.Hour

	ctx := context.Background()
	_ = a.DecideChat(ctx, ChatEvent{BotGuid: 1, From: "x", Text: "hi"})
	_ = a.DecideChat(ctx, ChatEvent{BotGuid: 1, From: "x", Text: "hi"})
	if sb.stateCalls != 1 {
		t.Fatalf("expected state fetched once within TTL, got %d", sb.stateCalls)
	}

	a.HandleSessionReset(mustJSON(t, map[string]any{"botGuid": 1}))
	_ = a.DecideChat(ctx, ChatEvent{BotGuid: 1, From: "x", Text: "hi"})
	if sb.stateCalls != 2 {
		t.Fatalf("expected a fresh fetch after session reset, got %d", sb.stateCalls)
	}
}

func TestStateFailureDegradesWithoutBlockingReply(t *testing.T) {
	sb := &stateBridge{stateErr: errors.New("boom")}
	fl := &fakeLLM{toolName: "no_action"}
	a := New(fl, sb, 0)

	if err := a.DecideChat(context.Background(), ChatEvent{BotGuid: 1, From: "x", Text: "hi"}); err != nil {
		t.Fatalf("state failure must not fail the decision: %v", err)
	}
	if fl.calls != 1 || strings.Contains(fl.lastSys, "# What you know") {
		t.Fatalf("expected a model call without a status section, calls=%d", fl.calls)
	}
}

func TestContextOverflowRestartsSessionAndKeepsLatestLine(t *testing.T) {
	var users []string
	fl := &captureLLM{toolName: "no_action", users: &users}
	a := New(fl, &fakeBridge{}, 0)
	a.HistoryLines = 50

	// Build up a long transcript with no guard in force.
	long := strings.Repeat("blah ", 100)
	for i := 0; i < 6; i++ {
		a.HandlePartyEvent(mustJSON(t, PartyEvent{BotGuid: 1, From: "Bob", Text: long, GroupID: "g"}))
	}
	if !strings.Contains(users[len(users)-1], "since you joined") {
		t.Fatalf("expected history to have built up")
	}

	// Now turn the guard on with a window the transcript no longer fits in.
	a.ContextTokens = 1500
	a.HandlePartyEvent(mustJSON(t, PartyEvent{BotGuid: 1, From: "Bob", Text: "fresh start", GroupID: "g"}))

	last := users[len(users)-1]
	if strings.Contains(last, "since you joined") || !strings.Contains(last, "fresh start") {
		t.Fatalf("expected a restarted session with only the latest line, got %q", last)
	}
	// The latest line must be the start of the new transcript.
	a.HandlePartyEvent(mustJSON(t, PartyEvent{BotGuid: 1, From: "Bob", Text: "next", GroupID: "g"}))
	if !strings.Contains(users[len(users)-1], "fresh start") {
		t.Fatalf("latest line should seed the new session's history, got %q", users[len(users)-1])
	}
}

func TestContextGuardOffWhenUnknown(t *testing.T) {
	a := New(&fakeLLM{toolName: "no_action"}, &fakeBridge{}, 0)
	if a.contextLimit() != 0 {
		t.Fatalf("guard must be off when the context window is unknown")
	}
}

func TestDecisionTraceRecordedWithPromptsAndBotName(t *testing.T) {
	fb := &fakeBridge{profile: json.RawMessage(`{"name":"Lyra","class":5,"race":1}`)}
	a := New(&fakeLLM{toolName: "bot_say", toolArgs: `{"text":"hi"}`}, fb, 0)
	a.EventLog = eventlog.New(20)

	_ = a.DecideChat(context.Background(), ChatEvent{BotGuid: 7, From: "Andy", Text: "hello"})

	var trace *eventlog.Entry
	for _, e := range a.EventLog.Recent(0) {
		if e.Kind == eventlog.KindDecision {
			e := e
			trace = &e
		}
	}
	if trace == nil || trace.Tool != "bot_say" || !strings.Contains(trace.SystemPrompt, "Lyra") || !strings.Contains(trace.UserMessage, "hello") {
		t.Fatalf("missing/incomplete decision trace: %+v", trace)
	}
	if trace.BotName != "Lyra" {
		t.Fatalf("expected bot name from profile, got %q", trace.BotName)
	}
}

func TestFailedDecisionLogsErrorEntry(t *testing.T) {
	a := New(&fakeLLM{err: errors.New("boom")}, &fakeBridge{}, 0)
	a.EventLog = eventlog.New(20)
	_ = a.DecideChat(context.Background(), ChatEvent{BotGuid: 7, From: "Andy", Text: "x"})
	found := false
	for _, e := range a.EventLog.Recent(0) {
		if e.Kind == eventlog.KindError && strings.Contains(e.Error, "boom") {
			found = true
		}
	}
	if !found {
		t.Fatal("expected an error entry on the dashboard log")
	}
}

func TestFromBotPartyLineIsHistoryOnly(t *testing.T) {
	fl := &fakeLLM{toolName: "bot_say", toolArgs: `{"text":"hi"}`}
	a := New(fl, &fakeBridge{}, 0)
	a.HistoryLines = 10
	a.HandlePartyEvent(json.RawMessage(`{"botGuid":1,"from":"Brak","text":"following you","fromBot":true,"groupId":"g"}`))
	if fl.calls != 0 {
		t.Fatalf("a native bot's line must never trigger the model, got %d calls", fl.calls)
	}
	prior := a.recordPartyLine(PartyEvent{BotGuid: 1, From: "Andy", Text: "x"})
	if len(prior) != 1 || prior[0].Speaker != "Brak" {
		t.Fatalf("native bot line should be in history, got %+v", prior)
	}
}
