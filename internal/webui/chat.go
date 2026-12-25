package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// The in-game chat endpoints used by the voice / external chat client
// (docs/voice-design.md section 4 and 12.3). They are thin: all the real work
// (echoing the line into the game's chat frame as a real chat message, then
// dispatching it to the LLM bots exactly like typed chat) happens in the Lua
// RPC handlers "player.say" and "player.party" in lua_scripts/llm_bridge_bot.lua.

// maxChatBytes is WoW's chat message limit: longer lines are dropped by the
// core, so the client must split them (about 85 CJK characters per line).
const maxChatBytes = 255

type chatSayRequest struct {
	Player  string `json:"player"`
	Channel string `json:"channel"` // "party" (default) | "whisper"
	Bot     string `json:"bot"`     // required for channel=whisper
	Text    string `json:"text"`
}

// handleChatSay: POST /api/chat/say -- speak as a human player, in the party
// channel or as a whisper to one bot.
func (s *Server) handleChatSay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req chatSayRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON body: "+err.Error(), http.StatusBadRequest)
		return
	}
	req.Player = strings.TrimSpace(req.Player)
	req.Bot = strings.TrimSpace(req.Bot)
	req.Text = strings.TrimSpace(req.Text)
	if req.Channel == "" {
		req.Channel = "party"
	}
	switch {
	case req.Player == "":
		http.Error(w, "player is required", http.StatusBadRequest)
		return
	case req.Channel != "party" && req.Channel != "whisper":
		http.Error(w, `channel must be "party" or "whisper"`, http.StatusBadRequest)
		return
	case req.Channel == "whisper" && req.Bot == "":
		http.Error(w, "bot is required for channel=whisper", http.StatusBadRequest)
		return
	case req.Text == "":
		http.Error(w, "text is required", http.StatusBadRequest)
		return
	case strings.HasPrefix(req.Text, "/") || strings.HasPrefix(req.Text, "."):
		// Never let recognized speech turn into a slash or GM command.
		http.Error(w, "text must not start with / or .", http.StatusBadRequest)
		return
	case len(req.Text) > maxChatBytes:
		http.Error(w, "text is longer than 255 bytes (about 85 Chinese characters); split it into several lines", http.StatusBadRequest)
		return
	case !utf8.ValidString(req.Text):
		http.Error(w, "text is not valid UTF-8", http.StatusBadRequest)
		return
	}
	if s.bridge == nil {
		http.Error(w, "no game server connection", http.StatusServiceUnavailable)
		return
	}

	params := map[string]any{"player": req.Player, "channel": req.Channel, "text": req.Text}
	if req.Channel == "whisper" {
		params["bot"] = req.Bot
	}
	s.callGame(w, r, "player.say", params)
}

// handleChatParty: GET /api/chat/party?player=NAME -- the player's current
// group members (bots with class/race/gender/llmEnabled, plus humans).
func (s *Server) handleChatParty(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	player := strings.TrimSpace(r.URL.Query().Get("player"))
	if player == "" {
		http.Error(w, "player is required", http.StatusBadRequest)
		return
	}
	if s.bridge == nil {
		http.Error(w, "no game server connection", http.StatusServiceUnavailable)
		return
	}
	s.callGame(w, r, "player.party", map[string]any{"player": player})
}

// callGame runs an RPC on the game server and relays the result. A Lua error()
// (player offline, not in a group, echo failed, ...) comes back as a JSON-RPC
// error and is surfaced as 502 with its text, so the client can show why.
func (s *Server) callGame(w http.ResponseWriter, r *http.Request, method string, params any) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	result, err := s.bridge.Call(ctx, method, params)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if len(result) == 0 {
		w.Write([]byte("{}"))
		return
	}
	w.Write(result)
}
