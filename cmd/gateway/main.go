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
// (stage 5's bot_exec_command/bot_inspect tools are registered
// here too, each independently gated on its own config being present).
//
// See docs/repos.md for how this fits with AzerothCore-portable-builds and
// mod-llm-bridge, and deploy/deploy.md for how to run this in production.
package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/BBDXF/wow-llm-ac-bot/internal/agent"
	"github.com/BBDXF/wow-llm-ac-bot/internal/botctl"
	"github.com/BBDXF/wow-llm-ac-bot/internal/bridge"
	"github.com/BBDXF/wow-llm-ac-bot/internal/config"
	"github.com/BBDXF/wow-llm-ac-bot/internal/eventlog"
	"github.com/BBDXF/wow-llm-ac-bot/internal/llm"
	"github.com/BBDXF/wow-llm-ac-bot/internal/mcpserver"
	"github.com/BBDXF/wow-llm-ac-bot/internal/restarter"
	"github.com/BBDXF/wow-llm-ac-bot/internal/soap"
	"github.com/BBDXF/wow-llm-ac-bot/internal/webfetch"
	"github.com/BBDXF/wow-llm-ac-bot/internal/webui"
	"github.com/BBDXF/wow-llm-ac-bot/internal/worlddb"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "levels" {
		os.Exit(runLevels())
	}
	if len(os.Args) > 1 && os.Args[1] == "init-ahbot" {
		os.Exit(runAHBotInit())
	}
	configPath := flag.String("config", "", "path to config.yaml (optional; built-in defaults are used if omitted)")
	flag.Parse()

	// Tee the process log into a ring buffer so the dashboard can show it.
	logLines := eventlog.NewLines(3000)
	log.SetOutput(io.MultiWriter(os.Stdout, logLines))
	startedAt := time.Now()

	cfg := config.Default()
	if *configPath != "" {
		loaded, err := config.Load(*configPath)
		if err != nil {
			log.Fatalf("loading config: %v", err)
		}
		cfg = loaded
	}
	config.ApplyEnv(&cfg)
	// Store wraps cfg for the webui's hot-reload endpoint; its persistence
	// path is only set when we actually loaded from a file, so running
	// with built-in defaults never writes anything to disk.
	storePath := *configPath
	if storePath == "" {
		storePath = "config.yaml"
	}
	cfgStore := config.NewStore(cfg, storePath)

	bridgeSrv := bridge.NewServer()

	llmClient := llm.NewOpenAIClient(cfg.LLM.BaseURL, cfg.LLM.APIKey(), cfg.LLM.Model)
	if cfg.LLM.InsecureSkipVerify {
		log.Println("gateway: llm.insecure_skip_verify is true, TLS certificates of the LLM endpoint are NOT verified")
		llmClient.HTTPClient.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	}
	llmClient.EnableThinking = cfg.LLM.EnableThinking
	llmClient.ExtraBody = cfg.LLM.ExtraBody
	limited := llm.NewLimited(llmClient, llm.LimitOptions{
		MaxConcurrency: cfg.LLM.MaxConcurrency,
		MaxQueue:       cfg.LLM.QueueSize,
		MaxRetries:     cfg.LLM.MaxRetries,
	})
	contextTokens := cfg.LLM.ContextTokens
	if contextTokens == 0 {
		dctx, dcancel := context.WithTimeout(context.Background(), 10*time.Second)
		n, err := llm.DetectContextTokens(dctx, llmClient.HTTPClient, cfg.LLM.BaseURL, cfg.LLM.APIKey(), cfg.LLM.Model)
		dcancel()
		switch {
		case err != nil:
			log.Printf("gateway: could not detect the model's context window (%v); context guard is off -- set llm.context_tokens to enable it", err)
		case n == 0:
			log.Println("gateway: the models endpoint does not report a context window; context guard is off -- set llm.context_tokens to enable it")
		default:
			contextTokens = n
			log.Printf("gateway: detected model context window: %d tokens", n)
		}
	}
	ag := agent.New(limited, bridgeSrv, time.Duration(cfg.Bot.ReplyMinCooldownSeconds)*time.Second)
	ag.SetAmbientReplyProbability(cfg.Bot.AmbientReplyProbability)
	ag.StateTTL = time.Duration(cfg.Bot.StateRefreshSeconds) * time.Second
	ag.Prompt = agent.PromptOptions{Extra: cfg.Prompt.Extra, PerBot: cfg.Prompt.Bots}
	if cfg.Prompt.ExtraFile != "" {
		data, err := os.ReadFile(cfg.Prompt.ExtraFile)
		if err != nil {
			log.Fatalf("reading prompt.extra_file: %v", err)
		}
		ag.Prompt.Extra = strings.TrimSpace(ag.Prompt.Extra + "\n\n" + string(data))
	}
	ag.ContextTokens = contextTokens
	ag.ContextResetRatio = cfg.Bot.ContextResetRatio
	ag.HistoryLines = cfg.Bot.PartyHistoryLines
	ag.RequireCJK = cfg.Bot.RequireCJK
	ag.BlockCommands, ag.ExtraCommands = cfg.Bot.BlockCommands, cfg.Bot.ExtraCommands
	ag.ResearchCalls = cfg.Bot.ResearchCalls
	if cfg.Bot.AllowBehavior {
		if console := os.Getenv("WOW_AC_CONSOLE"); console != "" {
			ag.Behavior = botctl.Console{Path: console}
		} else if cfg.SOAP.Enabled {
			ag.Behavior = botctl.SOAPExec{Client: soap.NewClient(cfg.SOAP.URL, cfg.SOAP.Username, cfg.SOAP.Password())}
		}
	}
	ag.EventLog = eventlog.New(cfg.WebUI.EventLogCapacity)

	// This is the stage-3/4 closed loop: AC's RpcEmit("bot.event.chat"/
	// "bot.event.ambient", ...) (see lua_scripts/llm_bridge_bot.lua)
	// arrives here as a notification, and the agent's decision (bot_say or
	// no_action) is what closes it.
	bridgeSrv.RegisterNotificationHandler("bot.event.chat", ag.HandleChatEvent)
	bridgeSrv.RegisterNotificationHandler("bot.event.ambient", ag.HandleAmbientEvent)
	bridgeSrv.RegisterNotificationHandler("bot.event.party", ag.HandlePartyEvent)
	bridgeSrv.RegisterNotificationHandler("bot.event.session_reset", ag.HandleSessionReset)
	bridgeSrv.RegisterNotificationHandler("bot.say_result", ag.HandleSayResult)

	mcpSrv := mcpserver.NewServer()
	mcpserver.RegisterBotTools(mcpSrv, bridgeSrv)

	var worldDB *worlddb.DB
	if dsn := cfg.Database.ResolvedDSN(); dsn != "" {
		db, err := worlddb.Open(dsn)
		if err != nil {
			log.Fatalf("opening world database: %v", err)
		}
		defer db.Close()
		worldDB = db
		mcpserver.RegisterGlobalTools(mcpSrv, db)
	} else {
		log.Println("gateway: no database.dsn configured, lookup_quest/lookup_item tools are disabled")
	}

	if cfg.SOAP.Enabled && cfg.MCP.AllowSOAP {
		soapClient := soap.NewClient(cfg.SOAP.URL, cfg.SOAP.Username, cfg.SOAP.Password())
		mcpserver.RegisterSOAPTools(mcpSrv, soapClient)
	} else {
		log.Println("gateway: bot_exec_command/bot_inspect are not registered (need soap.enabled and mcp.allow_soap, both off by default)")
	}

	{
		mcpFetch := webfetch.New()
		mcpFetch.Engines = cfg.Bot.SearchEngines
		mcpserver.RegisterWebTools(mcpSrv, mcpFetch)
	}

	// The built-in agent uses the very same tool registry, in-process.
	ag.Research = mcpSrv
	ag.ResearchTools = cfg.Bot.AgentTools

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
			// Default-on dashboard must never be open: generate a one-off
			// password and print it so the operator can still log in.
			buf := make([]byte, 8)
			if _, err := rand.Read(buf); err != nil {
				log.Fatalf("gateway: generating webui password: %v", err)
			}
			password = hex.EncodeToString(buf)
			log.Printf("gateway: %s not set; generated a one-off webui password for this run: user=%q password=%q (set %s to make it stable)",
				firstNonEmpty(cfg.WebUI.PasswordEnv, "WOW_LLM_WEBUI_PASSWORD"), cfg.WebUI.Username, password,
				firstNonEmpty(cfg.WebUI.PasswordEnv, "WOW_LLM_WEBUI_PASSWORD"))
		}
		webuiSrv := webui.New(cfgStore, ag.EventLog, bridgeSrv, cfg.WebUI.Username, password)
		webuiSrv.SetLines(logLines)
		if worldDB != nil {
			webuiSrv.SetPlayers(func(ctx context.Context) (any, error) { return worldDB.OnlinePlayers(ctx) })
		}
		// One-click image only: the entrypoint exports these paths.
		var rst *restarter.Restarter
		renameSQL := os.Getenv("WOW_RENAME_SQL")
		if console, marker := os.Getenv("WOW_AC_CONSOLE"), os.Getenv("WOW_RESTART_MARKER"); console != "" && marker != "" {
			rst = restarter.New(console, marker, renameSQL)
			webuiSrv.SetRestart(webui.RestartAPI{Gateway: rst.Gateway, Server: rst.Server, Cancel: rst.Cancel, Pending: rst.Pending})
		}
		if lm := newLevelMgr(worldDB); lm != nil {
			webuiSrv.SetLevels(webui.LevelsAPI{Preview: lm.Preview, Apply: lm.Apply, Last: lm.Last})
		}
		if console, guidFile := os.Getenv("WOW_AC_CONSOLE"), os.Getenv("WOW_AHBOT_GUID_FILE"); console != "" && guidFile != "" {
			webuiSrv.SetAHBot(webui.AHBotAPI{
				Run:      func(ctx context.Context, line string) error { return botctl.Console{Path: console}.Run(ctx, line) },
				GUIDFile: guidFile,
			})
		}
		if path := os.Getenv("WOW_GAMEPARAMS"); path != "" {
			webuiSrv.SetGameParams(path)
		}
		if worldDB != nil {
			gm := webui.GMAPI{
				SearchCharacters: worldDB.SearchPlayerCharacters,
				FindCharacter:    worldDB.FindPlayerCharacter,
				LookupItem:       worldDB.LookupItem,
			}
			if console := os.Getenv("WOW_AC_CONSOLE"); console != "" {
				gm.Run = func(ctx context.Context, line string) error {
					return botctl.Console{Path: console}.Run(ctx, line)
				}
			}
			webuiSrv.SetGM(gm)
		}
		if worldDB != nil {
			api := webui.BotNamesAPI{
				List:      func(ctx context.Context) (any, error) { return worldDB.BotChars(ctx) },
				NameTaken: worldDB.NameTaken,
			}
			if rst != nil {
				api.Apply = func(renames map[uint32]string, delay time.Duration) error {
					var sb strings.Builder
					for guid, name := range renames { // names already validated by the web layer
						// at_login & 65534 (~1): also clear AT_LOGIN_RENAME. Bots have
						// no client rename dialog to clear it, so a bot that ever
						// tripped the name check (which stamps the flag in
						// Player::LoadFromDB) and is now renamed to a valid name
						// would otherwise stay locked out forever.
						fmt.Fprintf(&sb, "UPDATE acore_characters.characters SET name='%s', at_login = at_login & 65534 WHERE guid=%d;\n", name, guid)
					}
					if err := os.WriteFile(renameSQL, []byte(sb.String()), 0o644); err != nil {
						return fmt.Errorf("writing %s: %w", renameSQL, err)
					}
					// The entrypoint applies the SQL while only MySQL runs.
					return rst.Server(delay)
				}
			}
			webuiSrv.SetBotNames(api)
		}
		webuiSrv.SetSay(func(botGuid uint32, channel, text string) error {
			text = mcpserver.SanitizeOutboundText(text)
			if text == "" {
				return errors.New("text is empty after sanitization")
			}
			ag.EventLog.Add(eventlog.Entry{Kind: eventlog.KindBotSay, Channel: channel, BotGuid: botGuid, From: "dashboard-test", Text: text})
			return bridgeSrv.Notify("bot.say", map[string]any{"botGuid": botGuid, "text": text, "channel": channel})
		})
		webuiSrv.SetStatus(func() map[string]any {
			active, waiting := limited.Stats()
			hf := cfgStore.HotFields()
			return map[string]any{
				"uptimeSeconds": int(time.Since(startedAt).Seconds()),
				"acConnected":   bridgeSrv.ActiveConn() != nil,
				"llm": map[string]any{
					"baseUrl":        cfg.LLM.BaseURL,
					"model":          hf.LLMModel,
					"enableThinking": cfg.LLM.EnableThinking,
					"contextTokens":  contextTokens,
					"maxConcurrency": cfg.LLM.MaxConcurrency,
					"inFlight":       active,
					"queued":         waiting,
					"hasApiKey":      cfg.LLM.APIKey() != "",
				},
				"features": map[string]any{
					"soap":     cfg.SOAP.Enabled,
					"database": cfg.Database.ResolvedDSN() != "",
				},
			}
		})
		webuiHTTP := &http.Server{Addr: cfg.WebUI.Listen, Handler: webuiSrv}
		servers = append(servers, webuiHTTP)
		go runServer("webui", webuiHTTP)
		log.Printf("gateway: webui listening on %s", cfg.WebUI.Listen)
	} else {
		log.Println("gateway: webui.enabled is false, dashboard is disabled")
	}

	waitForShutdown(servers...)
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
