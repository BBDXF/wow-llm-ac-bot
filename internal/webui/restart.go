package webui

import (
	"encoding/json"
	"net/http"
	"time"
)

// RestartAPI is wired only in the one-click image.
type RestartAPI struct {
	Gateway func(delay time.Duration)
	Server  func(delay time.Duration) error
	Cancel  func(target string) error
	Pending func() map[string]int64
}

// SetRestart enables GET /api/restart (pending), POST /api/restart
// {target: gateway|server, delaySeconds} and POST /api/restart/cancel {target}.
func (s *Server) SetRestart(a RestartAPI) {
	s.mux.HandleFunc("/api/restart", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			writeJSON(w, map[string]any{"pending": a.Pending(), "now": time.Now().Unix()})
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Target       string `json:"target"`
			DelaySeconds int    `json:"delaySeconds"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.DelaySeconds < 0 || req.DelaySeconds > 86400 {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		d := time.Duration(req.DelaySeconds) * time.Second
		switch req.Target {
		case "gateway":
			a.Gateway(d)
		case "server":
			if err := a.Server(d); err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
		default:
			http.Error(w, `target must be "gateway" or "server"`, http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]any{"pending": a.Pending(), "now": time.Now().Unix()})
	})
	s.mux.HandleFunc("/api/restart/cancel", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Target string `json:"target"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if err := a.Cancel(req.Target); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]any{"pending": a.Pending(), "now": time.Now().Unix()})
	})
}
