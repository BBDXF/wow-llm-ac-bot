// Command gateway is the entry point for the Wow_LLM_AC_BOT gateway
// process: it runs two HTTP servers --
//
//   - the bridge WebSocket server (mod-llm-bridge connects to it as a
//     client; see internal/bridge),
//   - the MCP server (LLM agents/clients call its tools; see
//     internal/mcpserver) --
//
// plus the built-in LLM agent (internal/agent) wired directly to the
// bridge's "bot.event.chat"/"bot.event.ambient" notifications so the
// closed loop from docs/design.md section 10 (stages 3-4) works without
// needing an external MCP client at all. The MCP server is still started
// and exposes the same tools, for any additional/external agent to use
// (stage 5's bot_exec_command/bot_inspect/web_search tools are registered
// here too, each independently gated on its own config being present).
//
// See docs/repos.md for how this fits with AzerothCore-portable-builds and
// mod-llm-bridge, and deploy/deploy.md for how to run this in production.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/BBDXF/wow-llm-ac-bot/internal/agent"
	"github.com/BBDXF/wow-llm-ac-bot/internal/bridge"
	"github.com/BBDXF/wow-llm-ac-bot/internal/config"
	"github.com/BBDXF/wow-llm-ac-bot/internal/eventlog"
	"github.com/BBDXF/wow-llm-ac-bot/internal/llm"
	"github.com/BBDXF/wow-llm-ac-bot/internal/mcpserver"
	"github.com/BBDXF/wow-llm-ac-bot/internal/soap"
	"github.com/BBDXF/wow-llm-ac-bot/internal/websearch"
	"github.com/BBDXF/wow-llm-ac-bot/internal/webui"
	"github.com/BBDXF/wow-llm-ac-bot/internal/worlddb"
)

func main() {
	configPath := flag.String("config", "", "path to config.yaml (optional; built-in defaults are used if omitted)")
	flag.Parse()

	log.SetOutput(os.Stdout)

	cfg := config.Default()
	if *configPath != "" {
		loaded, err := config.Load(*configPath)
		if err != nil {
			log.Fatalf("loading config: %v", err)
		}
		cfg = loaded
	}
	// Store wraps cfg for the webui's hot-reload endpoint; its persistence
	// path is only set when we actually loaded from a file, so running
	// with built-in defaults never writes anything to disk.
	cfgStore := config.NewStore(cfg, *configPath)

	bridgeSrv := bridge.NewServer()

	llmClient := llm.NewOpenAIClient(cfg.LLM.BaseURL, cfg.LLM.APIKey(), cfg.LLM.Model)
	ag := agent.New(llmClient, bridgeSrv, time.Duration(cfg.Bot.ReplyMinCooldownSeconds)*time.Second)
	ag.SetAmbientReplyProbability(cfg.Bot.AmbientReplyProbability)
	ag.EventLog = eventlog.New(cfg.WebUI.EventLogCapacity)

	// Applies whatever internal/webui's /api/config endpoint most recently
	// wrote to cfgStore onto the live agent/llmClient. Polling rather than
	// a callback keeps internal/webui decoupled from internal/agent and
	// internal/llm (it only knows about *config.Store).
	go pollHotFields(cfgStore, ag, llmClient)

	// This is the stage-3/4 closed loop: AC's RpcEmit("bot.event.chat"/
	// "bot.event.ambient", ...) (see lua_scripts/llm_bridge_bot.lua)
	// arrives here as a notification, and the agent's decision (bot_say or
	// no_action) is what closes it.
	bridgeSrv.RegisterNotificationHandler("bot.event.chat", ag.HandleChatEvent)
	bridgeSrv.RegisterNotificationHandler("bot.event.ambient", ag.HandleAmbientEvent)

	mcpSrv := mcpserver.NewServer()
	mcpserver.RegisterBotTools(mcpSrv, bridgeSrv)

	if dsn := cfg.Database.ResolvedDSN(); dsn != "" {
		db, err := worlddb.Open(dsn)
		if err != nil {
			log.Fatalf("opening world database: %v", err)
		}
		defer db.Close()
		mcpserver.RegisterGlobalTools(mcpSrv, db)
	} else {
		log.Println("gateway: no database.dsn configured, lookup_quest/lookup_item tools are disabled")
	}

	if cfg.SOAP.Enabled {
		soapClient := soap.NewClient(cfg.SOAP.URL, cfg.SOAP.Username, cfg.SOAP.Password())
		mcpserver.RegisterSOAPTools(mcpSrv, soapClient)
	} else {
		log.Println("gateway: soap.enabled is false, bot_exec_command/bot_inspect tools are disabled")
	}

	if apiKey := cfg.WebSearch.APIKey(); apiKey != "" {
		mcpserver.RegisterWebSearchTool(mcpSrv, websearch.NewTavilyClient(apiKey))
	} else {
		log.Println("gateway: no web search API key configured, web_search tool is disabled")
	}

	bridgeHTTP := &http.Server{Addr: cfg.Bridge.Listen, Handler: withPath(cfg.Bridge.Path, bridgeSrv)}
	mcpHTTP := &http.Server{Addr: cfg.MCP.Listen, Handler: withPath(cfg.MCP.Path, mcpSrv)}
	servers := []*http.Server{bridgeHTTP, mcpHTTP}

	go runServer("bridge", bridgeHTTP)
	go runServer("mcp", mcpHTTP)

	log.Printf("gateway: bridge listening on %s%s, mcp listening on %s%s",
		cfg.Bridge.Listen, cfg.Bridge.Path, cfg.MCP.Listen, cfg.MCP.Path)

	if cfg.WebUI.Enabled {
		password := cfg.WebUI.Password()
		if password == "" {
			log.Fatalf("gateway: webui.enabled is true but no password is set (export %s)", firstNonEmpty(cfg.WebUI.PasswordEnv, "WOW_LLM_WEBUI_PASSWORD"))
		}
		webuiSrv := webui.New(cfgStore, ag.EventLog, bridgeSrv, cfg.WebUI.Username, password)
		webuiHTTP := &http.Server{Addr: cfg.WebUI.Listen, Handler: webuiSrv}
		servers = append(servers, webuiHTTP)
		go runServer("webui", webuiHTTP)
		log.Printf("gateway: webui listening on %s", cfg.WebUI.Listen)
	} else {
		log.Println("gateway: webui.enabled is false, dashboard is disabled")
	}

	waitForShutdown(servers...)
}

// pollHotFields applies internal/config.Store's hot-reloadable fields onto
// the live agent and LLM client every few seconds. A short interval is
// fine: this is a human clicking "save" in a browser, not a hot path.
func pollHotFields(store *config.Store, ag *agent.Agent, llmClient *llm.OpenAIClient) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		hf := store.HotFields()
		ag.SetMinCooldown(time.Duration(hf.ReplyMinCooldownSeconds) * time.Second)
		ag.SetAmbientReplyProbability(hf.AmbientReplyProbability)
		llmClient.SetModel(hf.LLMModel)
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func withPath(path string, handler http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	return mux
}

func runServer(name string, srv *http.Server) {
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("%s server failed: %v", name, err)
	}
}

func waitForShutdown(servers ...*http.Server) {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Println("gateway: shutting down")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, srv := range servers {
		_ = srv.Shutdown(ctx)
	}
}
