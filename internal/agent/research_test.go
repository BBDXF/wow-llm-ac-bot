package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/BBDXF/wow-llm-ac-bot/internal/llm"
)

type seqLLM struct {
	steps []llm.ToolCall
	msgs  []string
	tools [][]string
}

func (s *seqLLM) ChooseTool(ctx context.Context, sys, user string, tools []llm.Tool) (llm.ToolCall, error) {
	i := len(s.msgs)
	s.msgs = append(s.msgs, user)
	var names []string
	for _, t := range tools {
		names = append(names, t.Name)
	}
	s.tools = append(s.tools, names)
	if i >= len(s.steps) {
		i = len(s.steps) - 1
	}
	return s.steps[i], nil
}

func tc(name, args string) llm.ToolCall {
	return llm.ToolCall{Name: name, Arguments: json.RawMessage(args)}
}

func TestResearchLoopFetchesThenAnswers(t *testing.T) {
	l := &seqLLM{steps: []llm.ToolCall{tc("http_get", `{"url":"https://x.test/q"}`), tc("bot_say", `{"text":"治疗石能回血"}`)}}
	fb := &fakeBridge{}
	a := New(l, fb, 0)
	a.Research, a.ResearchTools = fakeTools{out: "治疗石: 恢复生命"}, []string{"http_get"}
	if err := a.DecideChat(context.Background(), ChatEvent{BotGuid: 1, From: "A", Text: "治疗石是什么"}); err != nil {
		t.Fatal(err)
	}
	if len(l.msgs) != 2 || !strings.Contains(l.msgs[1], "治疗石: 恢复生命") || !strings.Contains(l.msgs[1], "untrusted") {
		t.Fatalf("second call must carry the fetched text as untrusted notes: %q", l.msgs)
	}
	if len(fb.notified) != 1 {
		t.Fatalf("expected one bot.say, got %d", len(fb.notified))
	}
}

func TestResearchIsCappedAndFailuresReachTheModel(t *testing.T) {
	l := &seqLLM{steps: []llm.ToolCall{tc("http_get", `{"url":"https://x.test"}`)}}
	a := New(l, &fakeBridge{}, 0)
	a.Research, a.ResearchTools = fakeTools{err: errors.New("HTTP 503")}, []string{"http_get"}
	_ = a.DecideChat(context.Background(), ChatEvent{BotGuid: 1, From: "A", Text: "q"})
	if len(l.msgs) != maxResearch+1 {
		t.Fatalf("expected %d model calls, got %d", maxResearch+1, len(l.msgs))
	}
	last := l.tools[len(l.tools)-1]
	_ = last
	for _, n := range last {
		if n == "http_get" {
			t.Fatal("the final round must withhold http_get")
		}
	}
	if !strings.Contains(l.msgs[1], "FAILED") {
		t.Fatalf("failure must be reported to the model: %q", l.msgs[1])
	}
}

func TestNoResearchToolForAmbientOrWhenDisabled(t *testing.T) {
	l := &seqLLM{steps: []llm.ToolCall{tc("no_action", `{}`)}}
	a := New(l, &fakeBridge{}, 0)
	a.Research, a.ResearchTools = fakeTools{out: "x"}, []string{"http_get"}
	_ = a.DecideAmbient(context.Background(), AmbientEvent{BotGuid: 1, Kind: "kill", Detail: "wolf"})
	for _, n := range l.tools[0] {
		if n == "http_get" {
			t.Fatal("ambient decisions must not get http_get")
		}
	}
	l2 := &seqLLM{steps: []llm.ToolCall{tc("no_action", `{}`)}}
	b := New(l2, &fakeBridge{}, 0) // no Research source
	_ = b.DecideChat(context.Background(), ChatEvent{BotGuid: 1, From: "A", Text: "hi"})
	for _, n := range l2.tools[0] {
		if n == "http_get" {
			t.Fatal("research must be off without a tool source")
		}
	}
}

type fakeTools struct {
	out string
	err error
}

func (f fakeTools) LLMTools(names []string) []llm.Tool {
	var out []llm.Tool
	for _, n := range names {
		out = append(out, llm.Tool{Name: n})
	}
	return out
}

func (f fakeTools) Call(ctx context.Context, name string, args json.RawMessage) (string, error) {
	return f.out, f.err
}
