// Package agent implements the LLM agent orchestration loop described in
// docs/design.md section 8: it receives "bot.event.chat" and
// "bot.event.ambient" notifications forwarded by internal/bridge, applies
// the layered defenses from section 8.2 (pre-filtering, forced tool
// choice, output validation, per-bot cooldown), and -- if and only if the
// model chooses bot_say -- forwards the sanitized text back to AC via the
// bridge.
//
// Stage 3: direct chat only, shared static persona, bot_say/no_action.
// Stage 4 adds: ambient events (kill/loot/zone-change) with probability
// gating applied BEFORE the model is ever called (the cheapest, most
// important layer per 8.2.1), and per-bot persona templating fetched via
// "bot.query.profile" (8.3's "static persona, filled from variables").
// The webui/hot-reload feature adds: MinCooldown and AmbientReplyProbability
// are mutex-guarded and changeable at runtime via SetMinCooldown/
// SetAmbientReplyProbability (internal/webui calls these), and every
// decision is optionally recorded to EventLog for internal/webui's
// dashboard.
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/BBDXF/wow-llm-ac-bot/internal/eventlog"
	"github.com/BBDXF/wow-llm-ac-bot/internal/llm"
	"github.com/BBDXF/wow-llm-ac-bot/internal/mcpserver"
)

// Bridge is the subset of *bridge.Server the agent needs: Notify to send
// replies, Call to fetch a bot's profile for persona templating.
type Bridge interface {
	Notify(method string, params any) error
	Call(ctx context.Context, method string, params any) (json.RawMessage, error)
}

// ChatEvent mirrors the "bot.event.chat" notification payload emitted by
// lua_scripts/llm_bridge_bot.lua's RpcEmit call for direct whispers.
type ChatEvent struct {
	BotGuid uint32 `json:"botGuid"`
	From    string `json:"from"`
	Text    string `json:"text"`
}

// AmbientEvent mirrors the "bot.event.ambient" notification payload
// (stage 4): kill/loot/zone-change, unified under one wire method with a
// Kind discriminator rather than one method per event type (fewer wire
// methods to ever have to hardcode validation for, per docs/design.md 5.5).
type AmbientEvent struct {
	BotGuid uint32 `json:"botGuid"`
	Kind    string `json:"kind"`
	Detail  string `json:"detail"`
}

// PartyEvent mirrors the "bot.event.party" notification: a human spoke in
// party chat; one event is emitted per LLM-enabled bot in that group.
type PartyEvent struct {
	BotGuid   uint32 `json:"botGuid"`
	From      string `json:"from"`
	Text      string `json:"text"`
	Addressed bool   `json:"addressed"`
	GroupID   string `json:"groupId"`
}

const (
	channelWhisper = "whisper"
	channelParty   = "party"
)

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

// randSource lets tests substitute a deterministic source instead of
// math/rand's global one.
type randSource interface {
	Float64() float64
}

// Agent wires an llm.Client to a Bridge, with per-bot cooldown enforcement
// independent of what the model decides (docs/design.md 8.2 point 4), and
// probability gating for ambient events (8.2.1).
type Agent struct {
	LLM    llm.Client
	Bridge Bridge

	// EventLog, if set, receives a record of every incoming event and
	// outgoing decision -- purely for internal/webui's dashboard; nil is
	// fine (no-op) and is what every test that doesn't care about it gets.
	EventLog *eventlog.Log

	// PartyUnaddressedProbability is the chance that a party line NOT naming
	// this bot is evaluated at all (0 = bots only answer when named).
	// PartyGroupCooldown allows at most one unaddressed evaluation per
	// group per window, so five bots don't all chime in on one line.
	// Set both before the bridge starts delivering events.
	PartyUnaddressedProbability float64
	PartyGroupCooldown          time.Duration

	rand randSource

	mu                      sync.Mutex
	minCooldown             time.Duration
	ambientReplyProbability float64
	lastSaid                map[uint32]time.Time
	groupLast               map[string]time.Time
}

func New(client llm.Client, b Bridge, minCooldown time.Duration) *Agent {
	return &Agent{
		LLM:         client,
		Bridge:      b,
		minCooldown: minCooldown,
		rand:        globalRand{},
		lastSaid:    map[uint32]time.Time{},
		groupLast:   map[string]time.Time{},
	}
}

type globalRand struct{}

func (globalRand) Float64() float64 { return rand.Float64() }

// SetMinCooldown changes the per-bot cooldown floor at runtime (safe to
// call concurrently with event handling -- internal/webui's config-reload
// endpoint uses this).
func (a *Agent) SetMinCooldown(d time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.minCooldown = d
}

func (a *Agent) MinCooldown() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.minCooldown
}

// SetAmbientReplyProbability changes the ambient-event gate at runtime
// (same concurrency note as SetMinCooldown).
func (a *Agent) SetAmbientReplyProbability(p float64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ambientReplyProbability = p
}

func (a *Agent) AmbientReplyProbability() float64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ambientReplyProbability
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

	a.logEvent(eventlog.Entry{Kind: eventlog.KindChatIn, BotGuid: ev.BotGuid, From: ev.From, Text: ev.Text})

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	userMessage := BuildChatUserMessage(ev)
	if err := a.decide(ctx, ev.BotGuid, userMessage, channelWhisper); err != nil {
		log.Printf("agent: handling chat event for bot %d failed: %v", ev.BotGuid, err)
	}
}

// HandleAmbientEvent implements the bridge.NotificationHandler signature
// for "bot.event.ambient" (stage 4): probability-gate first (the cheapest
// possible filter -- no model call, no profile fetch, nothing, if the roll
// misses), then run the same decision pipeline as direct chat.
func (a *Agent) HandleAmbientEvent(params json.RawMessage) {
	var ev AmbientEvent
	if err := json.Unmarshal(params, &ev); err != nil {
		log.Printf("agent: malformed bot.event.ambient payload, dropping: %v", err)
		return
	}

	probability := a.AmbientReplyProbability()
	if probability <= 0 || a.rand.Float64() >= probability {
		return
	}

	a.logEvent(eventlog.Entry{Kind: eventlog.KindAmbientIn, BotGuid: ev.BotGuid, Text: ev.Kind + ": " + ev.Detail})

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	userMessage := BuildAmbientUserMessage(ev)
	if err := a.decide(ctx, ev.BotGuid, userMessage, channelWhisper); err != nil {
		log.Printf("agent: handling ambient event for bot %d failed: %v", ev.BotGuid, err)
	}
}

// HandlePartyEvent is the entry point for "bot.event.party". Addressed
// lines are always evaluated (the model can still choose silence);
// unaddressed lines are optional: command-looking lines are dropped, then
// a probability gate and a per-group throttle apply BEFORE any model call.
func (a *Agent) HandlePartyEvent(params json.RawMessage) {
	var ev PartyEvent
	if err := json.Unmarshal(params, &ev); err != nil {
		log.Printf("agent: malformed bot.event.party payload, dropping: %v", err)
		return
	}
	if !ev.Addressed && !a.admitUnaddressedParty(ev) {
		return
	}

	a.logEvent(eventlog.Entry{Kind: eventlog.KindPartyIn, BotGuid: ev.BotGuid, From: ev.From, Text: ev.Text})

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := a.decide(ctx, ev.BotGuid, BuildPartyUserMessage(ev), channelParty); err != nil {
		log.Printf("agent: handling party event for bot %d failed: %v", ev.BotGuid, err)
	}
}

func (a *Agent) admitUnaddressedParty(ev PartyEvent) bool {
	if a.PartyUnaddressedProbability <= 0 || looksLikeCommand(ev.Text) {
		return false
	}
	if a.rand.Float64() >= a.PartyUnaddressedProbability {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if last, ok := a.groupLast[ev.GroupID]; ok && time.Since(last) < a.PartyGroupCooldown {
		return false
	}
	a.groupLast[ev.GroupID] = time.Now()
	return true
}

// looksLikeCommand is a cheap pre-filter for lines mod-playerbots handles
// natively as commands ("+tank", "@dps follow", "!x", "/..."): not worth a
// model call. Bare words like "follow" are left to the prompt.
func looksLikeCommand(text string) bool {
	text = strings.TrimSpace(text)
	if len([]rune(text)) < 2 {
		return true
	}
	switch text[0] {
	case '+', '-', '@', '!', '.', '/', '#':
		return true
	}
	return false
}

// DecideChat runs one full decision cycle for a single chat event.
// Exported (alongside DecideAmbient) so tests can assert on returned
// errors instead of only log output; HandleChatEvent/HandleAmbientEvent
// are the bridge-facing entry points used in production.
func (a *Agent) DecideChat(ctx context.Context, ev ChatEvent) error {
	return a.decide(ctx, ev.BotGuid, BuildChatUserMessage(ev), channelWhisper)
}

// DecideAmbient runs one full decision cycle for an ambient event,
// skipping the probability gate (tests that want to exercise the gate
// itself should go through HandleAmbientEvent instead).
func (a *Agent) DecideAmbient(ctx context.Context, ev AmbientEvent) error {
	return a.decide(ctx, ev.BotGuid, BuildAmbientUserMessage(ev), channelWhisper)
}

func (a *Agent) decide(ctx context.Context, botGuid uint32, userMessage, channel string) error {
	// Hard rate-limit floor, independent of the model (8.2 point 4).
	if !a.allowedToSpeak(botGuid) {
		log.Printf("agent: bot %d is in cooldown, skipping without calling the model", botGuid)
		return nil
	}

	systemPrompt := BuildSystemPrompt(a.fetchProfile(ctx, botGuid))

	tc, err := a.LLM.ChooseTool(ctx, systemPrompt, userMessage, []llm.Tool{botSayTool, noActionTool})
	if err != nil {
		return fmt.Errorf("llm.ChooseTool: %w", err)
	}

	switch tc.Name {
	case "no_action":
		a.logEvent(eventlog.Entry{Kind: eventlog.KindNoAction, BotGuid: botGuid})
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
			log.Printf("agent: bot %d bot_say text was empty after sanitization, treating as no_action", botGuid)
			a.logEvent(eventlog.Entry{Kind: eventlog.KindNoAction, BotGuid: botGuid})
			return nil
		}
		if err := a.Bridge.Notify("bot.say", map[string]any{"botGuid": botGuid, "text": text, "channel": channel}); err != nil {
			return fmt.Errorf("forwarding bot.say to AC: %w", err)
		}
		a.markSaid(botGuid)
		a.logEvent(eventlog.Entry{Kind: eventlog.KindBotSay, BotGuid: botGuid, Text: text})
		return nil
	default:
		// Defensive: the model chose something outside the two tools we
		// offered. Treat as a hard failure of tool_choice=required rather
		// than silently guessing what was meant.
		return fmt.Errorf("model chose unexpected tool %q", tc.Name)
	}
}

func (a *Agent) logEvent(e eventlog.Entry) {
	if a.EventLog == nil {
		return
	}
	a.EventLog.Add(e)
}

// fetchProfile fetches persona fields for the system prompt (8.3). A
// failure (bot not registered yet, RPC timeout, ...) just means we fall
// back to the generic, un-templated persona -- it must never abort the
// whole decision.
func (a *Agent) fetchProfile(ctx context.Context, botGuid uint32) *Profile {
	result, err := a.Bridge.Call(ctx, "bot.query.profile", map[string]any{"botGuid": botGuid})
	if err != nil {
		log.Printf("agent: bot.query.profile failed for bot %d, using generic persona: %v", botGuid, err)
		return nil
	}
	var p Profile
	if err := json.Unmarshal(result, &p); err != nil {
		log.Printf("agent: decoding bot.query.profile result for bot %d, using generic persona: %v", botGuid, err)
		return nil
	}
	return &p
}

func (a *Agent) allowedToSpeak(botGuid uint32) bool {
	a.mu.Lock()
	cooldown := a.minCooldown
	a.mu.Unlock()

	if cooldown <= 0 {
		return true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	last, ok := a.lastSaid[botGuid]
	if !ok {
		return true
	}
	return time.Since(last) >= cooldown
}

func (a *Agent) markSaid(botGuid uint32) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lastSaid[botGuid] = time.Now()
}
