package webui

import (
	"context"
	"net/http"
	"time"
)

// SetBotNames enables GET /api/botnames (current state) and, when rebuild is
// non-nil, POST /api/botnames/rebuild (replace the name pool, delete all
// random bots and recreate them; wired only in the one-click image).
func (s *Server) SetBotNames(info func(ctx context.Context) (any, error), rebuild func(ctx context.Context) error) {
	s.mux.HandleFunc("/api/botnames", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		v, err := info(ctx)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]any{"info": v, "canRebuild": rebuild != nil})
	})
	if rebuild == nil {
		return
	}
	s.mux.HandleFunc("/api/botnames/rebuild", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		if err := rebuild(ctx); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]any{"started": true})
	})
}
