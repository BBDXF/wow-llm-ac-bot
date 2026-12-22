package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/BBDXF/wow-llm-ac-bot/internal/llm"
)

type fakeLLM struct {
	toolName string
	toolArgs string
	err      error
	calls    int
}

func (f *fakeLLM) ChooseTool(ctx context.Context, systemPrompt, userMessage string, tools []llm.Tool) (llm.ToolCall, error) {
	f.calls++
	if f.err != nil {
		return llm.ToolCall{}, f.err
	}
	return llm.ToolCall{Name: f.toolName, Arguments: json.RawMessage(f.toolArgs)}, nil
}

type fakeBridge struct {
	notified []map[string]any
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

func TestDecideBotSayForwardsSanitizedText(t *testing.T) {
	fl := &fakeLLM{toolName: "bot_say", toolArgs: `{"text":"**Hi there!**"}`}
	fb := &fakeBridge{}
	a := New(fl, fb, 0)

	err := a.Decide(context.Background(), ChatEvent{BotGuid: 1, From: "Tester", Text: "hello"})
	if err != nil {
		t.Fatalf("Decide: %v", err)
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

func TestDecideNoActionSendsNothing(t *testing.T) {
	fl := &fakeLLM{toolName: "no_action"}
	fb := &fakeBridge{}
	a := New(fl, fb, 0)

	if err := a.Decide(context.Background(), ChatEvent{BotGuid: 1, From: "Tester", Text: "random ambient event"}); err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if len(fb.notified) != 0 {
		t.Fatalf("expected no notification, got %v", fb.notified)
	}
}

func TestDecideUnexpectedToolIsError(t *testing.T) {
	fl := &fakeLLM{toolName: "something_else"}
	fb := &fakeBridge{}
	a := New(fl, fb, 0)

	if err := a.Decide(context.Background(), ChatEvent{BotGuid: 1}); err == nil {
		t.Fatal("expected error for unexpected tool choice")
	}
}

func TestDecidePropagatesLLMError(t *testing.T) {
	fl := &fakeLLM{err: errors.New("llm unavailable")}
	fb := &fakeBridge{}
	a := New(fl, fb, 0)

	if err := a.Decide(context.Background(), ChatEvent{BotGuid: 1}); err == nil {
		t.Fatal("expected error to propagate")
	}
}

func TestCooldownSkipsCallingTheModel(t *testing.T) {
	fl := &fakeLLM{toolName: "bot_say", toolArgs: `{"text":"hi"}`}
	fb := &fakeBridge{}
	a := New(fl, fb, time.Hour)

	ev := ChatEvent{BotGuid: 1, From: "Tester", Text: "hello"}
	if err := a.Decide(context.Background(), ev); err != nil {
		t.Fatalf("first Decide: %v", err)
	}
	if fl.calls != 1 {
		t.Fatalf("expected 1 model call, got %d", fl.calls)
	}

	if err := a.Decide(context.Background(), ev); err != nil {
		t.Fatalf("second Decide: %v", err)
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
