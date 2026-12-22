// Package agent implements the LLM agent orchestration loop described in
// docs/design.md section 8: it receives "bot.event.chat" notifications
// forwarded by internal/bridge, applies the layered defenses from section
// 8.2 (pre-filtering, forced tool choice, output validation, per-bot
// cooldown), and -- if and only if the model chooses bot_say -- forwards
// the sanitized text back to AC via the bridge.
//
// Stage 3 scope only: bot_say and no_action, no multi-agent routing, no
// web_search, no classifier pre-pass (docs/design.md section 10, stage 3).
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/BBDXF/wow-llm-ac-bot/internal/llm"
	"github.com/BBDXF/wow-llm-ac-bot/internal/mcpserver"
)

// Bridge is the subset of *bridge.Server the agent needs to send replies.
type Bridge interface {
	Notify(method string, params any) error
}

// ChatEvent mirrors the "bot.event.chat" notification payload emitted by
// lua_scripts/llm_bridge_bot.lua's RpcEmit call.
type ChatEvent struct {
	BotGuid uint32 `json:"botGuid"`
	From    string `json:"from"`
	Text    string `json:"text"`
}

var botSayTool = llm.Tool{
	Name:        "bot_say",
	Description: "Speak in-character as this bot, replying to what was just said to it. Use this when a reply is clearly warranted (someone spoke directly to the bot). Keep it short, in-game-chat style, no markdown.",
	Parameters: json.RawMessage(`{
		"type": "object",
		"properties": {"text": {"type": "string"}},
		"required": ["text"]
	}`),
}

var noActionTool = llm.Tool{
	Name:        "no_action",
	Description: "Do not say anything. This is a normal, frequently-correct choice -- most events do not warrant a reply. Prefer this unless bot_say is clearly appropriate.",
}

// Agent wires an llm.Client to a Bridge, with per-bot cooldown enforcement
// independent of what the model decides (docs/design.md 8.2 point 4).
type Agent struct {
	LLM    llm.Client
	Bridge Bridge

	// MinCooldown is the hard floor on how often a given bot may speak,
	// regardless of model output.
	MinCooldown time.Duration

	mu       sync.Mutex
	lastSaid map[uint32]time.Time
}

func New(client llm.Client, b Bridge, minCooldown time.Duration) *Agent {
	return &Agent{
		LLM:         client,
		Bridge:      b,
		MinCooldown: minCooldown,
		lastSaid:    map[uint32]time.Time{},
	}
}

// HandleChatEvent implements the bridge.NotificationHandler signature for
// "bot.event.chat": decode, decide, (maybe) reply. Errors are logged, not
// propagated -- a single bad event must never take down the notification
// dispatch loop.
func (a *Agent) HandleChatEvent(params json.RawMessage) {
	var ev ChatEvent
	if err := json.Unmarshal(params, &ev); err != nil {
		log.Printf("agent: malformed bot.event.chat payload, dropping: %v", err)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := a.Decide(ctx, ev); err != nil {
		log.Printf("agent: handling chat event for bot %d failed: %v", ev.BotGuid, err)
	}
}

// Decide runs one full decision cycle for a single chat event: build the
// prompt, force a tool choice, validate it, and (if applicable) send the
// reply. Exported directly (rather than only via HandleChatEvent) so tests
// can assert on returned errors instead of only log output.
func (a *Agent) Decide(ctx context.Context, ev ChatEvent) error {
	// Hard rate-limit floor, independent of the model (8.2 point 4). A
	// direct whisper is always worth evaluating, but we still refuse to
	// let a single bot speak more often than MinCooldown allows.
	if !a.allowedToSpeak(ev.BotGuid) {
		log.Printf("agent: bot %d is in cooldown, skipping without calling the model", ev.BotGuid)
		return nil
	}

	systemPrompt := BuildSystemPrompt()
	userMessage := BuildUserMessage(ev)

	tc, err := a.LLM.ChooseTool(ctx, systemPrompt, userMessage, []llm.Tool{botSayTool, noActionTool})
	if err != nil {
		return fmt.Errorf("llm.ChooseTool: %w", err)
	}

	switch tc.Name {
	case "no_action":
		return nil
	case "bot_say":
		var args struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(tc.Arguments, &args); err != nil {
			return fmt.Errorf("decoding bot_say arguments: %w", err)
		}
		text := mcpserver.SanitizeOutboundText(args.Text)
		if text == "" {
			log.Printf("agent: bot %d bot_say text was empty after sanitization, treating as no_action", ev.BotGuid)
			return nil
		}
		if err := a.Bridge.Notify("bot.say", map[string]any{"botGuid": ev.BotGuid, "text": text}); err != nil {
			return fmt.Errorf("forwarding bot.say to AC: %w", err)
		}
		a.markSaid(ev.BotGuid)
		return nil
	default:
		// Defensive: the model chose something outside the two tools we
		// offered. Treat as a hard failure of tool_choice=required rather
		// than silently guessing what was meant.
		return fmt.Errorf("model chose unexpected tool %q", tc.Name)
	}
}

func (a *Agent) allowedToSpeak(botGuid uint32) bool {
	if a.MinCooldown <= 0 {
		return true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	last, ok := a.lastSaid[botGuid]
	if !ok {
		return true
	}
	return time.Since(last) >= a.MinCooldown
}

func (a *Agent) markSaid(botGuid uint32) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lastSaid[botGuid] = time.Now()
}
