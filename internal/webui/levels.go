package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/BBDXF/wow-llm-ac-bot/internal/gameparams"
	"github.com/BBDXF/wow-llm-ac-bot/internal/levelmgr"
)

// LevelsAPI is wired only in the one-click image (needs the conf file and console).
type LevelsAPI struct {
	Preview func(ctx context.Context) (levelmgr.Result, error)
	Apply   func(ctx context.Context) (levelmgr.Result, error)
	Last    func() levelmgr.Result
}

// SetLevels enables GET /api/levels (what applying would do + the last apply)
// and POST /api/levels/apply (rewrite the bot level brackets now).
func (s *Server) SetLevels(a LevelsAPI) {
	s.mux.HandleFunc("/api/levels", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		pv, err := a.Preview(ctx)
		resp := map[string]any{"last": a.Last()}
		if err != nil {
			resp["error"] = err.Error()
		} else {
			resp["preview"] = pv
		}
		writeJSON(w, resp)
	})
	s.mux.HandleFunc("/api/levels/apply", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		res, err := a.Apply(ctx)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, res)
	})
}

// SetGameParams enables GET/POST /api/gameparams backed by the KEY=VALUE file at path.
func (s *Server) SetGameParams(path string) {
	s.mux.HandleFunc("/api/gameparams", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
		case http.MethodPost:
			var req struct {
				Values map[string]string `json:"values"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "invalid JSON body: "+err.Error(), http.StatusBadRequest)
				return
			}
			if err := gameparams.Save(path, req.Values); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, map[string]any{"params": gameparams.Params, "values": gameparams.Load(path)})
	})
}
