package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/BBDXF/wow-llm-ac-bot/internal/llm"
)

type fakeRunner struct{ got []string }

func (f *fakeRunner) Exec(_ context.Context, bot, cmd string) error {
	f.got = append(f.got, bot+"|"+cmd)
	return nil
}

func TestRunBehavior(t *testing.T) {
	a := New(nil, nil, 0)
	r := &fakeRunner{}
	a.Behavior = r
	tc := llm.ToolCall{Name: "bot_act", Arguments: json.RawMessage(`{"mode":"follow","text":"好的"}`)}
	if got := a.runBehavior(context.Background(), 1, "party", "阿明", tc); got != "好的" {
		t.Fatalf("reply = %q", got)
	}
	if len(r.got) != 2 || r.got[1] != "阿明|follow" {
		t.Fatalf("commands = %v", r.got)
	}
	// second change within the cooldown is ignored
	a.runBehavior(context.Background(), 1, "party", "阿明", tc)
	if len(r.got) != 2 {
		t.Fatalf("cooldown not applied: %v", r.got)
	}
	// unknown mode never runs anything
	bad := llm.ToolCall{Name: "bot_act", Arguments: json.RawMessage(`{"mode":"rm -rf"}`)}
	a.runBehavior(context.Background(), 2, "party", "阿明", bad)
	if len(r.got) != 2 {
		t.Fatalf("unknown mode ran: %v", r.got)
	}
}
