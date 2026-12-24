package webui

import (
	"context"
	"net/http"
	"os"
	"strings"
	"time"
)

// AHBotAPI is wired only in the one-click image: it talks to worldserver's
// console. GUIDFile holds the guid of the auction-house character the
// entrypoint created (empty/missing = not set up yet).
type AHBotAPI struct {
	Run      func(ctx context.Context, line string) error
	GUIDFile string
}

// SetAHBot enables GET /api/ahbot (status) and POST /api/ahbot/{update,reload,empty}.
func (s *Server) SetAHBot(a AHBotAPI) {
	s.mux.HandleFunc("/api/ahbot", func(w http.ResponseWriter, r *http.Request) {
		guid := ""
		if b, err := os.ReadFile(a.GUIDFile); err == nil {
			guid = strings.TrimSpace(string(b))
		}
		writeJSON(w, map[string]any{"guid": guid, "ready": guid != ""})
	})
	s.mux.HandleFunc("/api/ahbot/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		action := strings.TrimPrefix(r.URL.Path, "/api/ahbot/")
		switch action {
		case "update", "reload", "empty":
		default:
			http.Error(w, "unknown action", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if err := a.Run(ctx, "ahbot "+action); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]any{"sent": action})
	})
}
