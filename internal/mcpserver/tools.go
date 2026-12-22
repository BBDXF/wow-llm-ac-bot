package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/BBDXF/wow-llm-ac-bot/internal/bridge"
	"github.com/BBDXF/wow-llm-ac-bot/internal/worlddb"
)

// BotBridge is the subset of *bridge.Server the tools in this file need.
// Defined as an interface so tests can supply a fake instead of a real
// WebSocket connection.
type BotBridge interface {
	Notify(method string, params any) error
	Call(ctx context.Context, method string, params any) (json.RawMessage, error)
}

// RegisterBotTools wires up the bot-scoped MCP tools (docs/design.md 7.2)
// against a live bridge connection to mod-llm-bridge.
func RegisterBotTools(s *Server, b BotBridge) {
	s.Register(Tool{
		Name:        "bot_say",
		Description: "Make the given bot say something in-game. Use this ONLY when you have decided the bot should speak; otherwise call no_action. Text must be short, plain, in-character chat -- no markdown, no meta-commentary about being an AI.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"botId": {"type": "integer", "description": "The bot's GUID, as returned by list_active_bots."},
				"text": {"type": "string", "description": "The chat message to send, already final (no further editing will happen)."}
			},
			"required": ["botId", "text"]
		}`),
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			var a struct {
				BotID uint32 `json:"botId"`
				Text  string `json:"text"`
			}
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
			text := SanitizeOutboundText(a.Text)
			if text == "" {
				return nil, errors.New("text was empty after sanitization")
			}
			if err := b.Notify("bot.say", map[string]any{"botGuid": a.BotID, "text": text}); err != nil {
				return nil, fmt.Errorf("forwarding bot.say to AC: %w", err)
			}
			return map[string]any{"sent": true}, nil
		},
	})

	s.Register(Tool{
		Name:        "bot_query_profile",
		Description: "Look up a bot's persona fields (class, race, name, role) for prompt templating.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {"botId": {"type": "integer"}},
			"required": ["botId"]
		}`),
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			var a struct {
				BotID uint32 `json:"botId"`
			}
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
			result, err := b.Call(ctx, "bot.query.profile", map[string]any{"botGuid": a.BotID})
			if err != nil {
				return nil, fmt.Errorf("querying bot profile from AC: %w", err)
			}
			var profile any
			_ = json.Unmarshal(result, &profile)
			return profile, nil
		},
	})

	s.Register(Tool{
		Name:        "list_active_bots",
		Description: "List bots that currently have LLM interaction enabled (e.g. grouped with a player, or explicitly toggled on). Call this to discover valid botId values.",
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			result, err := b.Call(ctx, "bot.list_active", map[string]any{})
			if err != nil {
				return nil, fmt.Errorf("querying active bot list from AC: %w", err)
			}
			var list any
			_ = json.Unmarshal(result, &list)
			return list, nil
		},
	})
}

// WorldDB is the subset of *worlddb.DB the tools in this file need.
type WorldDB interface {
	LookupQuest(ctx context.Context, questID uint32) (worlddb.Quest, error)
	LookupItem(ctx context.Context, entry uint32) (worlddb.Item, error)
}

// RegisterGlobalTools wires up the global (non-bot-scoped) MCP tools that
// read directly from acore_world (docs/design.md section 6.2 gap 2).
func RegisterGlobalTools(s *Server, db WorldDB) {
	s.Register(Tool{
		Name:        "lookup_quest",
		Description: "Look up static quest text (title, details, objectives) by quest entry id, directly from the AzerothCore world database.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {"questId": {"type": "integer"}},
			"required": ["questId"]
		}`),
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			var a struct {
				QuestID uint32 `json:"questId"`
			}
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
			q, err := db.LookupQuest(ctx, a.QuestID)
			if err != nil {
				return nil, fmt.Errorf("quest %d not found: %w", a.QuestID, err)
			}
			return q, nil
		},
	})

	s.Register(Tool{
		Name:        "lookup_item",
		Description: "Look up static item text (name, description) by item entry id, directly from the AzerothCore world database.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {"itemId": {"type": "integer"}},
			"required": ["itemId"]
		}`),
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			var a struct {
				ItemID uint32 `json:"itemId"`
			}
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
			it, err := db.LookupItem(ctx, a.ItemID)
			if err != nil {
				return nil, fmt.Errorf("item %d not found: %w", a.ItemID, err)
			}
			return it, nil
		},
	})
}

var _ BotBridge = (*bridge.Server)(nil)
var _ WorldDB = (*worlddb.DB)(nil)
