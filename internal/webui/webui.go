// Package webui is a small, dependency-free dashboard for the gateway: a
// "what is actually happening right now" view (recent chat/ambient events
// and decisions, from internal/eventlog) plus a form that writes a few
// settings back to config.yaml. Changes take effect only after the
// gateway is restarted (the UI tells the user so) -- no live reload.
//
// Protected by HTTP Basic Auth; cmd/gateway generates a one-off password
// when none is configured, so it is never unauthenticated.
package webui

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"time"

	"github.com/BBDXF/wow-llm-ac-bot/internal/config"
	"github.com/BBDXF/wow-llm-ac-bot/internal/eventlog"
)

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

	// lines (gateway log capture) and status are optional extras wired by
	// cmd/gateway; the endpoints degrade to empty answers when unset.
	lines  *eventlog.Lines
	status func() map[string]any
}

// SetLines provides the captured gateway log output served at /api/logs.
func (s *Server) SetLines(l *eventlog.Lines) { s.lines = l }

// SetStatus provides the runtime snapshot served at /api/status.
func (s *Server) SetStatus(f func() map[string]any) { s.status = f }

// New builds the dashboard handler. username/password must both be
// non-empty -- callers (cmd/gateway) are expected to refuse to start the
// webui at all rather than call New with blank credentials.
func New(store *config.Store, log *eventlog.Log, b Bridge, username, password string) *Server {
	s := &Server{store: store, eventLog: log, bridge: b, username: username, password: password}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/api/events", s.handleEvents)
	mux.HandleFunc("/api/bots", s.handleBots)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/logs", s.handleLogs)
	mux.HandleFunc("/api/status", s.handleStatus)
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

var indexTemplate = template.Must(template.New("index").Parse(`<!doctype html>
<html lang="zh"><head><meta charset="utf-8"><title>wow-llm-ac-bot dashboard</title>
<style>
body{font-family:system-ui,sans-serif;max-width:900px;margin:2rem auto;padding:0 1rem;color:#222}
table{border-collapse:collapse;width:100%;font-size:.9rem}
td,th{border-bottom:1px solid #ddd;padding:.3rem .5rem;text-align:left}
.kind-chat_in,.kind-ambient_in{color:#555}
.kind-bot_say{color:#0a7d26;font-weight:600}
.kind-no_action{color:#999}
.kind-trade_decision{color:#a85b00}
form{display:grid;gap:.5rem;max-width:420px;margin:1rem 0}
label{font-size:.85rem;color:#444}
input{padding:.3rem}
button{padding:.4rem 1rem;width:fit-content}
#status{font-size:.85rem}
</style></head>
<body>
<h1>wow-llm-ac-bot</h1>

<h2>在线 LLM bot</h2>
<ul id="bots"><li>加载中…</li></ul>

<h2>设置（保存后需重启 gateway 才生效）</h2>
<form id="hotform">
  <label>reply_min_cooldown_seconds
    <input type="number" min="0" name="replyMinCooldownSeconds"></label>
  <label>ambient_reply_probability (0-1)
    <input type="number" min="0" max="1" step="0.01" name="ambientReplyProbability"></label>
  <label>llm model
    <input type="text" name="llmModel"></label>
  <label>额外提示词 (追加到每个 bot 的 system prompt;每个角色单独的提示词请在 config.yaml 的 prompt.bots 里写)
    <textarea name="promptExtra" rows="6" style="width:100%"></textarea></label>
  <button type="submit">保存</button>
  <span id="status"></span>
</form>

<h2>最近事件</h2>
<table><thead><tr><th>时间</th><th>类型</th><th>bot</th><th>来源</th><th>内容</th></tr></thead>
<tbody id="events"></tbody></table>

<script>
async function refresh() {
  const [events, bots] = await Promise.all([
    fetch('/api/events?n=100').then(r => r.json()),
    fetch('/api/bots').then(r => r.json()),
  ]);
  const tbody = document.getElementById('events');
  tbody.innerHTML = events.slice().reverse().map(e =>
    '<tr class="kind-' + e.kind + '"><td>' + new Date(e.time).toLocaleTimeString() +
    '</td><td>' + e.kind + '</td><td>' + (e.botGuid||'') + '</td><td>' + (e.from||'') +
    '</td><td>' + (e.text||'') + '</td></tr>').join('');
  const botsEl = document.getElementById('bots');
  const list = Array.isArray(bots) ? bots : (bots && bots.bots) || [];
  botsEl.innerHTML = list.length ? list.map(b => '<li>' + JSON.stringify(b) + '</li>').join('') : '<li>(无)</li>';
}
refresh();
setInterval(refresh, 4000);

async function loadConfig() {
  const cfg = await fetch('/api/config').then(r => r.json());
  const f = document.getElementById('hotform');
  f.replyMinCooldownSeconds.value = cfg.replyMinCooldownSeconds;
  f.ambientReplyProbability.value = cfg.ambientReplyProbability;
  f.llmModel.value = cfg.llmModel;
  f.promptExtra.value = cfg.promptExtra || '';
}
loadConfig();

document.getElementById('hotform').addEventListener('submit', async (ev) => {
  ev.preventDefault();
  const f = ev.target;
  const body = {
    replyMinCooldownSeconds: Number(f.replyMinCooldownSeconds.value),
    ambientReplyProbability: Number(f.ambientReplyProbability.value),
    llmModel: f.llmModel.value,
    promptExtra: f.promptExtra.value,
  };
  const res = await fetch('/api/config', {method: 'POST', body: JSON.stringify(body)});
  document.getElementById('status').textContent = res.ok ? '已写入 config.yaml。请重启 gateway(例如 systemctl restart wow-llm-gateway / docker restart <容器名>)使其生效' : '保存失败: ' + await res.text();
});
</script>
</body></html>`))

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = indexTemplate.Execute(w, nil)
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

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
