// Package webui is a small, dependency-free dashboard for the gateway: a
// "what is actually happening right now" view (recent chat/ambient events
// and decisions, from internal/eventlog), a form that writes a few settings
// back to config.yaml, and a read-only view of the full effective config
// with secrets masked (see fullconfig.go). Changes take effect only after
// the gateway is restarted (the UI tells the user so) -- no live reload.
//
// Protected by HTTP Basic Auth; cmd/gateway generates a one-off password
// when none is configured, so it is never unauthenticated.
//
// The page itself (static/index.html + app.css + app.js) is embedded with
// go:embed and served from "/static/" -- vanilla JS, no CDN and no build
// step, so it also works on offline LAN servers.
package webui

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"time"

	"github.com/BBDXF/wow-llm-ac-bot/internal/config"
	"github.com/BBDXF/wow-llm-ac-bot/internal/eventlog"
)

//go:embed static
var staticFS embed.FS

// Bridge is the subset of *bridge.Server the dashboard needs to list
// currently-active bots (same "bot.list_active" RPC that the
// list_active_bots MCP tool uses -- see internal/mcpserver/tools.go).
type Bridge interface {
	Call(ctx context.Context, method string, params any) (json.RawMessage, error)
}

// Server is an http.Handler serving the dashboard. Construct with New.
type Server struct {
	store    *config.Store
	eventLog *eventlog.Log
	bridge   Bridge
	username string
	password string
	mux      *http.ServeMux

	// indexHTML is static/index.html read once at construction (it is part
	// of the binary via go:embed and never changes at runtime).
	indexHTML []byte

	// lines (gateway log capture) and status are optional extras wired by
	// cmd/gateway; the endpoints degrade to empty answers when unset.
	lines   *eventlog.Lines
	status  func() map[string]any
	players func(ctx context.Context) (any, error)
	gmAPI   *GMAPI
}

// SetLines provides the captured gateway log output served at /api/logs.
func (s *Server) SetLines(l *eventlog.Lines) { s.lines = l }

// SetPlayers provides the online human players served at /api/players.
func (s *Server) SetPlayers(f func(ctx context.Context) (any, error)) { s.players = f }

// SetStatus provides the runtime snapshot served at /api/status.
func (s *Server) SetStatus(f func() map[string]any) { s.status = f }

// New builds the dashboard handler. username/password must both be
// non-empty -- callers (cmd/gateway) are expected to refuse to start the
// webui at all rather than call New with blank credentials.
func New(store *config.Store, log *eventlog.Log, b Bridge, username, password string) *Server {
	indexHTML, err := fs.ReadFile(staticFS, "static/index.html")
	if err != nil {
		// Unreachable unless static/index.html is removed from the repo --
		// go:embed would fail to build.
		panic("webui: reading embedded index.html: " + err.Error())
	}
	s := &Server{
		store:     store,
		eventLog:  log,
		bridge:    b,
		username:  username,
		password:  password,
		indexHTML: indexHTML,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	// Static assets (app.css / app.js) straight off the embedded FS.
	staticSub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic("webui: sub embedding static/: " + err.Error())
	}
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServerFS(staticSub)))
	mux.HandleFunc("/api/events", s.handleEvents)
	mux.HandleFunc("/api/bots", s.handleBots)
	mux.HandleFunc("/api/players", s.handlePlayers)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/config/full", s.handleConfigFull)
	mux.HandleFunc("/api/logs", s.handleLogs)
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/chat/say", s.handleChatSay)
	mux.HandleFunc("/api/chat/party", s.handleChatParty)
	s.mux = mux
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user, pass, ok := r.BasicAuth()
	if !ok || subtle.ConstantTimeCompare([]byte(user), []byte(s.username)) != 1 ||
		subtle.ConstantTimeCompare([]byte(pass), []byte(s.password)) != 1 {
		w.Header().Set("WWW-Authenticate", `Basic realm="wow-llm-ac-bot"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// handleIndex serves the embedded dashboard. Only "/" is handled; every
// other unknown path (that didn't match a more specific route) 404s.
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(s.indexHTML)
}

// queryUint/queryInt read optional numeric query parameters.
func queryUint(r *http.Request, key string) uint64 {
	var v uint64
	fmt.Sscanf(r.URL.Query().Get(key), "%d", &v)
	return v
}

func queryInt(r *http.Request, key string, def int) int {
	v := def
	if raw := r.URL.Query().Get(key); raw != "" {
		fmt.Sscanf(raw, "%d", &v)
	}
	return v
}

// handleEvents: GET /api/events?since=<id>&limit=<n> -- entries with
// id > since, oldest first (limit defaults to 500; the newest are kept).
// "?n=" is accepted as a legacy alias of limit.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", queryInt(r, "n", 500))
	writeJSON(w, s.eventLog.Since(queryUint(r, "since"), limit))
}

// handleLogs: GET /api/logs?since=<id>&limit=<n> -- captured gateway log lines.
func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	if s.lines == nil {
		writeJSON(w, []eventlog.Line{})
		return
	}
	writeJSON(w, s.lines.Since(queryUint(r, "since"), queryInt(r, "limit", 500)))
}

// handleStatus: GET /api/status -- runtime snapshot (AC connection, LLM
// queue, uptime, ...), assembled by cmd/gateway.
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if s.status == nil {
		writeJSON(w, map[string]any{})
		return
	}
	writeJSON(w, s.status())
}

func (s *Server) handleBots(w http.ResponseWriter, r *http.Request) {
	if s.bridge == nil {
		writeJSON(w, []any{})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	result, err := s.bridge.Call(ctx, "bot.list_active", map[string]any{})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if len(result) == 0 {
		w.Write([]byte("[]"))
		return
	}
	w.Write(result)
}

// handlePlayers: GET /api/players -- online human characters ([] when the
// database is not configured).
func (s *Server) handlePlayers(w http.ResponseWriter, r *http.Request) {
	if s.players == nil {
		writeJSON(w, []any{})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	list, err := s.players(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, list)
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, s.store.HotFields())
	case http.MethodPost:
		var hf config.HotFields
		if err := json.NewDecoder(r.Body).Decode(&hf); err != nil {
			http.Error(w, "invalid JSON body: "+err.Error(), http.StatusBadRequest)
			return
		}
		if err := s.store.UpdateHotFields(hf); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, s.store.HotFields())
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// handleConfigFull: GET /api/config/full -- the full effective config as a
// nested object with every secret masked (see fullconfig.go). Read-only:
// the editable subset is what /api/config's HotFields covers.
func (s *Server) handleConfigFull(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	m, err := fullConfig(s.store.Get())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, m)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
