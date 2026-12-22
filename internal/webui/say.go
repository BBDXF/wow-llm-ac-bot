package webui

import (
	"encoding/json"
	"net/http"
)

// SayFunc sends text as bot botGuid on channel ("whisper" or "party") straight
// to AC, bypassing the LLM. Wired by cmd/gateway.
type SayFunc func(botGuid uint32, channel, text string) error

// SetSay enables POST /api/say. It is a delivery-path self test: if a message
// sent this way shows up in the game client but LLM replies do not, the
// problem is in the model/agent; if it does not show up either, the problem
// is on the AC side (the bot.say_result entries on the dashboard say why).
func (s *Server) SetSay(f SayFunc) {
	s.mux.HandleFunc("/api/say", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			BotGuid uint32 `json:"botGuid"`
			Channel string `json:"channel"`
			Text    string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON body: "+err.Error(), http.StatusBadRequest)
			return
		}
		if req.Channel == "" {
			req.Channel = "party"
		}
		if req.Channel != "party" && req.Channel != "whisper" {
			http.Error(w, `channel must be "party" or "whisper"`, http.StatusBadRequest)
			return
		}
		if req.BotGuid == 0 || req.Text == "" {
			http.Error(w, "botGuid and text are required", http.StatusBadRequest)
			return
		}
		if err := f(req.BotGuid, req.Channel, req.Text); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]any{"sent": true})
	})
}
