// Package config loads the gateway's runtime configuration from a YAML file,
// with environment variable overrides for secrets (API keys, DB passwords
// should never live in the YAML file itself -- see deploy/deploy.md).
package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Bridge   BridgeConfig   `yaml:"bridge"`
	MCP      MCPConfig      `yaml:"mcp"`
	LLM      LLMConfig      `yaml:"llm"`
	Database DatabaseConfig `yaml:"database"`
	Bot      BotConfig      `yaml:"bot"`
	SOAP     SOAPConfig     `yaml:"soap"`
	WebUI    WebUIConfig    `yaml:"webui"`
	Prompt   PromptConfig   `yaml:"prompt"`
}

// PromptConfig lets the operator customize every bot's system prompt.
type PromptConfig struct {
	// Extra text appended to every bot's system prompt (style rules, world
	// lore, language preference, ...).
	Extra string `yaml:"extra"`
	// ExtraFile is a text file whose contents are appended after Extra
	// (handy for long prompts; read once at startup).
	ExtraFile string `yaml:"extra_file"`
	// Bots maps a bot's character name to extra text for that bot only.
	Bots map[string]string `yaml:"bots"`
}

type BridgeConfig struct {
	// Listen is the address the bridge WebSocket server binds to, e.g.
	// ":8787". mod-llm-bridge's LlmBridge.GatewayHost/GatewayPort/GatewayPath must point here.
	Listen string `yaml:"listen"`
	Path   string `yaml:"path"`
}

type MCPConfig struct {
	// Listen is the address the MCP server (tools/list, tools/call) binds
	// to. Default "127.0.0.1:8788" (local only: the MCP endpoint has no
	// authentication). Use ":8788" to expose it, e.g. WOW_LLM_MCP_LISTEN=:8788
	// in a container whose port 8788 is published.
	Listen string `yaml:"listen"`
	Path   string `yaml:"path"`
	// AllowSOAP additionally registers bot_exec_command and bot_inspect
	// (needs soap.enabled). Off by default: they let any MCP client drive
	// bots with raw playerbots commands.
	AllowSOAP bool `yaml:"allow_soap"`
}

type LLMConfig struct {
	// BaseURL of an OpenAI-compatible Chat Completions API
	// (https://api.openai.com/v1, a self-hosted vLLM/Ollama OpenAI-compat
	// endpoint, Azure OpenAI's compat endpoint, etc).
	BaseURL string `yaml:"base_url"`
	Model   string `yaml:"model"`
	// APIKeyEnv names the environment variable holding the API key, so the
	// key itself never has to appear in the YAML file or in version
	// control. Defaults to WOW_LLM_API_KEY.
	APIKeyEnv string `yaml:"api_key_env"`
	// EnableThinking turns the model's thinking/reasoning mode on (default
	// false: faster and cheaper, which suits short in-game chat).
	EnableThinking bool `yaml:"enable_thinking"`
	// InsecureSkipVerify disables TLS certificate verification for the LLM
	// endpoint (self-signed certs on a LAN/self-hosted server). Default false.
	InsecureSkipVerify bool `yaml:"insecure_skip_verify"`
	// MaxConcurrency caps simultaneous in-flight LLM requests (the API's own
	// rate/concurrency limit); excess requests wait in a bounded priority
	// queue. QueueSize bounds that queue; MaxRetries is how many times a
	// 429/5xx is retried (honoring Retry-After).
	MaxConcurrency int `yaml:"max_concurrency"`
	QueueSize      int `yaml:"queue_size"`
	MaxRetries     int `yaml:"max_retries"`
	// ContextTokens is the model's context window. 0 = auto-detect from
	// GET {base_url}/models at startup (vLLM / llama.cpp expose it); if that
	// fails the context guard is simply off.
	ContextTokens int `yaml:"context_tokens"`
	// ExtraBody is merged into every chat-completions request body, for
	// provider-specific switches that EnableThinking doesn't cover.
	ExtraBody map[string]any `yaml:"extra_body"`
}

func (l LLMConfig) APIKey() string {
	name := l.APIKeyEnv
	if name == "" {
		name = "WOW_LLM_API_KEY"
	}
	return os.Getenv(name)
}

type DatabaseConfig struct {
	// DSN for a read-only connection to AzerothCore's acore_world
	// database, in go-sql-driver/mysql format, e.g.
	// "readonly:pass@tcp(127.0.0.1:3306)/acore_world". May also be
	// supplied via the WOW_LLM_DB_DSN environment variable instead of
	// being written to the YAML file.
	DSN string `yaml:"dsn"`
}

func (d DatabaseConfig) ResolvedDSN() string {
	if v := os.Getenv("WOW_LLM_DB_DSN"); v != "" {
		return v
	}
	return d.DSN
}

type BotConfig struct {
	// ReplyMinCooldownSeconds is the hard rate-limit floor per bot,
	// independent of whatever the LLM/classifier decides (docs/design.md
	// section 8.2, point 4).
	ReplyMinCooldownSeconds int `yaml:"reply_min_cooldown_seconds"`

	// AmbientReplyProbability (stage 4, docs/design.md section 8.2.1) is
	// the chance, in [0,1], that an ambient event (kill/loot/zone-change)
	// is evaluated by the model at all. 0 (the default) disables ambient
	// replies entirely; direct chat is never subject to this gate.
	AmbientReplyProbability float64 `yaml:"ambient_reply_probability"`

	// PartyHistoryLines is how many recent party-chat lines (since the bot
	// joined the group) are shown to the model with each new party line.
	PartyHistoryLines int `yaml:"party_history_lines"`

	// RequireCJK: only player lines (whispers AND party chat) whose first character (after removing
	// item/spell hyperlinks) is Chinese are shown to the model. Everything
	// else (playerbot commands, item links, English chatter) is still handled
	// natively by the game and simply never reaches the LLM.
	RequireCJK bool `yaml:"require_cjk"`
	// BlockCommands: whispers and party lines that playerbots would run as commands (follow, co +tank, ...)
	// are not sent to the model (recorded as "filtered"); the game still executes them. ExtraCommands adds names.
	BlockCommands bool     `yaml:"block_commands"`
	ExtraCommands []string `yaml:"extra_commands"`

	// AllowBehavior lets the model switch a bot between follow / stay / roam (tool bot_act) when a
	// player asks. Needs the one-click image's console or soap.enabled; otherwise the tool is not offered.
	AllowBehavior bool `yaml:"allow_behavior"`

	// AgentTools names the MCP tools the bot's own model may call on
	// whispers / party questions (never ambient remarks). Default
	// every MCP tool except bot_say (the agent has its own) and the SOAP
	// ones; names not registered (e.g. lookup_* without a database) are skipped.
	// Empty turns research off.
	AgentTools []string `yaml:"agent_tools"`
	// ResearchCalls caps web_search/http_get calls per reply (default 3, max 10).
	ResearchCalls int `yaml:"research_max_calls"`
	// SearchEngines lists the free search engines used by web_search. Default
	// baidu, so360, bing-cn (work from mainland China). "bing" and
	// "duckduckgo" are also accepted but off by default (often unreachable).
	SearchEngines []string `yaml:"search_engines"`

	// StateRefreshSeconds: how long a bot's self/party review (gear, bags,
	// condition, teammates) is reused before being re-fetched. The first
	// decision of a session always fetches. 0 = once per session.
	StateRefreshSeconds int `yaml:"state_refresh_seconds"`

	// ContextResetRatio: when a prompt's estimated size exceeds this
	// fraction of the model's context window, the bot's session (party
	// history + state) is restarted. Default 0.8.
	ContextResetRatio float64 `yaml:"context_reset_ratio"`
}

type SOAPConfig struct {
	// Enabled must be explicitly turned on; this is a stage-5 feature and
	// requires SOAP.Enabled=1 on the AzerothCore side too
	// (worldserver.conf), which is off by default.
	Enabled bool `yaml:"enabled"`
	// URL of the worldserver's SOAP endpoint, e.g. "http://127.0.0.1:7878/".
	URL      string `yaml:"url"`
	Username string `yaml:"username"`
	// PasswordEnv names the environment variable holding the SOAP
	// account's password (never put it in the YAML file).
	PasswordEnv string `yaml:"password_env"`
}

func (s SOAPConfig) Password() string {
	name := s.PasswordEnv
	if name == "" {
		name = "WOW_LLM_SOAP_PASSWORD"
	}
	return os.Getenv(name)
}

type WebUIConfig struct {
	// Enabled must be explicitly turned on. Off by default: the dashboard
	// exposes operational detail (chat content, bot list) and a
	// config-write endpoint, so it should be a deliberate choice, same as
	// SOAP.
	Enabled bool   `yaml:"enabled"`
	Listen  string `yaml:"listen"`
	// Username/PasswordEnv gate HTTP Basic Auth. The password is never
	// written to the YAML file -- same convention as SOAP/LLM API keys.
	Username    string `yaml:"username"`
	PasswordEnv string `yaml:"password_env"`
	// EventLogCapacity bounds the in-memory ring buffer of recent events
	// shown on the dashboard (internal/eventlog). This is NOT a
	// persistent audit log; see internal/eventlog's doc comment.
	EventLogCapacity int `yaml:"event_log_capacity"`
}

func (w WebUIConfig) Password() string {
	name := w.PasswordEnv
	if name == "" {
		name = "WOW_LLM_WEBUI_PASSWORD"
	}
	return os.Getenv(name)
}

func Default() Config {
	return Config{
		Bridge: BridgeConfig{Listen: ":8787", Path: "/ale-bridge"},
		MCP:    MCPConfig{Listen: "127.0.0.1:8788", Path: "/mcp"},
		LLM: LLMConfig{
			BaseURL:   "https://api.openai.com/v1",
			Model:     "gpt-4o-mini",
			APIKeyEnv: "WOW_LLM_API_KEY",

			MaxConcurrency: 4,
			QueueSize:      32,
			MaxRetries:     2,
		},
		Bot: BotConfig{ReplyMinCooldownSeconds: 60, AmbientReplyProbability: 0.1, PartyHistoryLines: 20, RequireCJK: true, BlockCommands: true, AllowBehavior: true, AgentTools: []string{"web_search", "http_get", "lookup_quest", "lookup_item", "bot_query_profile", "list_active_bots"}, ResearchCalls: 3, SearchEngines: []string{"so360", "bing-cn"}, StateRefreshSeconds: 300, ContextResetRatio: 0.8},
		SOAP: SOAPConfig{
			Enabled:     false,
			PasswordEnv: "WOW_LLM_SOAP_PASSWORD",
		},
		WebUI: WebUIConfig{
			Enabled:          true,
			Listen:           ":8789",
			Username:         "admin",
			PasswordEnv:      "WOW_LLM_WEBUI_PASSWORD",
			EventLogCapacity: 500,
		},
	}
}

// Load reads a YAML config file and applies it on top of Default().
func Load(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, fmt.Errorf("reading config file %s: %w", path, err)
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parsing config file %s: %w", path, err)
	}
	return cfg, nil
}

// marshalYAML serializes cfg back to YAML, used by Store.UpdateHotFields to
// persist a hot-reloaded config to disk. Comments/formatting of a
// hand-edited file are not preserved; see deploy/deploy.md.
func marshalYAML(cfg Config) ([]byte, error) {
	return yaml.Marshal(cfg)
}

// ApplyEnv overlays a few deployment-time environment variables onto cfg, so
// container users can point the gateway at their LLM without editing YAML:
// WOW_LLM_BASE_URL, WOW_LLM_MODEL, WOW_LLM_INSECURE_SKIP_VERIFY=true.
func ApplyEnv(cfg *Config) {
	if v := os.Getenv("WOW_LLM_BASE_URL"); v != "" {
		cfg.LLM.BaseURL = v
	}
	if v := os.Getenv("WOW_LLM_MCP_LISTEN"); v != "" {
		cfg.MCP.Listen = v
	}
	if v := os.Getenv("WOW_LLM_MODEL"); v != "" {
		cfg.LLM.Model = v
	}
	if v := os.Getenv("WOW_LLM_INSECURE_SKIP_VERIFY"); v == "true" || v == "1" {
		cfg.LLM.InsecureSkipVerify = true
	}
}
