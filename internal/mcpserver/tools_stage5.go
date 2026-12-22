package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/BBDXF/wow-llm-ac-bot/internal/soap"
	"github.com/BBDXF/wow-llm-ac-bot/internal/websearch"
)

// SOAPClient is the subset of *soap.Client the tools in this file need.
type SOAPClient interface {
	ExecuteCommand(ctx context.Context, command string) (string, error)
}

// RegisterSOAPTools wires up bot_exec_command/bot_inspect (docs/design.md
// section 7.2 and section 9, referencing azerothcore/azerothMCP's SOAP
// wrapper as the reference design). Unlike the other bot-scoped tools,
// these identify the bot by NAME rather than botId/GUID, because that's
// what the underlying ".playerbots exec/inspect" command syntax takes --
// a deliberate, documented difference rather than an oversight.
func RegisterSOAPTools(s *Server, client SOAPClient) {
	s.Register(Tool{
		Name:        "bot_exec_command",
		Description: "Make a bot execute a raw playerbots command (e.g. movement, combat, inventory actions) via the server's SOAP interface. The command text must follow mod-playerbots' own command syntax, not natural language.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"botName": {"type": "string", "description": "The bot character's name (not its GUID)."},
				"command": {"type": "string", "description": "A mod-playerbots command, e.g. 'follow' or 'q complete'."}
			},
			"required": ["botName", "command"]
		}`),
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			var a struct {
				BotName string `json:"botName"`
				Command string `json:"command"`
			}
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
			result, err := client.ExecuteCommand(ctx, fmt.Sprintf(".playerbots exec %s %s", a.BotName, a.Command))
			if err != nil {
				return nil, fmt.Errorf("executing command via SOAP: %w", err)
			}
			return map[string]any{"output": result}, nil
		},
	})

	s.Register(Tool{
		Name:        "bot_inspect",
		Description: "Query a bot's fixed internal fields (state/position/movement/target/hp/strategy/action/values/travel/budget) via the server's SOAP interface.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"botName": {"type": "string", "description": "The bot character's name (not its GUID)."},
				"query": {"type": "string", "description": "One of: state, position, tpos, movement, target, hp, strategy, action, values, travel, budget."}
			},
			"required": ["botName", "query"]
		}`),
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			var a struct {
				BotName string `json:"botName"`
				Query   string `json:"query"`
			}
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
			result, err := client.ExecuteCommand(ctx, fmt.Sprintf(".playerbots inspect %s %s", a.BotName, a.Query))
			if err != nil {
				return nil, fmt.Errorf("inspecting bot via SOAP: %w", err)
			}
			return map[string]any{"output": result}, nil
		},
	})
}

// WebSearcher is the subset of websearch.Searcher the tool in this file
// needs.
type WebSearcher interface {
	Search(ctx context.Context, query string) ([]websearch.Result, error)
}

// RegisterWebSearchTool wires up web_search (docs/design.md section 7.2).
// Deliberately a single tool with a single responsibility (fetch results);
// the agent is instructed (docs/design.md 7.2) to summarize results itself
// before ever using them in bot_say, never forward raw search content
// as-is into the game.
func RegisterWebSearchTool(s *Server, searcher WebSearcher) {
	s.Register(Tool{
		Name:        "web_search",
		Description: "Search the web for current/external information not available from the game's own data (e.g. real-world facts, current events). Returned snippets are raw and must be summarized in your own words before use -- never quote or forward them verbatim into bot_say.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {"query": {"type": "string"}},
			"required": ["query"]
		}`),
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			var a struct {
				Query string `json:"query"`
			}
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
			results, err := searcher.Search(ctx, a.Query)
			if err != nil {
				return nil, fmt.Errorf("web search failed: %w", err)
			}
			return results, nil
		},
	})
}

var _ SOAPClient = (*soap.Client)(nil)
var _ WebSearcher = (*websearch.TavilyClient)(nil)
