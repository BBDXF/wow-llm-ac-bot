package webui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/BBDXF/wow-llm-ac-bot/internal/botnames"
)

// BotNamesAPI is what the rename page needs; wired by cmd/gateway.
type BotNamesAPI struct {
	List      func(ctx context.Context) (any, error)
	NameTaken func(ctx context.Context, name string, guid uint32) (bool, error)
	// Apply stores the renames and restarts the game server (nil when not
	// running in the one-click image).
	Apply func(renames map[uint32]string, delay time.Duration) error
}

// A rename must pass AzerothCore's login-time name check (botnames.Valid):
// letters or Chinese with the allowed fullwidth separators, no digits and no
// ASCII punctuation. Names that fail it would leave the bot unable to log in
// (and stamp it with AT_LOGIN_RENAME). Validating here also keeps the
// generated SQL safe (no quotes, spaces...).

// SetBotNames enables GET /api/botnames (bots + optional Chinese name pool)
// and POST /api/botnames/apply.
func (s *Server) SetBotNames(a BotNamesAPI) {
	s.mux.HandleFunc("/api/botnames", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		v, err := a.List(ctx)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		resp := map[string]any{"bots": v, "canApply": a.Apply != nil}
		if r.URL.Query().Get("pool") == "1" {
			resp["pool"] = botnames.Pool()
		}
		writeJSON(w, resp)
	})
	s.mux.HandleFunc("/api/botnames/apply", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if a.Apply == nil {
			http.Error(w, "只有一键镜像支持在页面里改名", http.StatusNotImplemented)
			return
		}
		var req struct {
			DelaySeconds int `json:"delaySeconds"`
			Renames      []struct {
				Guid uint32 `json:"guid"`
				Name string `json:"name"`
			} `json:"renames"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid JSON body: "+err.Error(), http.StatusBadRequest)
			return
		}
		if len(req.Renames) == 0 {
			http.Error(w, "没有要修改的名字", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		seen := map[string]bool{}
		out := map[uint32]string{}
		for _, rn := range req.Renames {
			if !botnames.Valid(rn.Name) {
				http.Error(w, fmt.Sprintf("名字「%s」不合法:2-12 个字,只能是汉字或英文字母(不能数字、空格和 - _ . · 等 ASCII 标点;分隔符只能用全角 － ＿ ． 或 丶)", rn.Name), http.StatusBadRequest)
				return
			}
			if seen[rn.Name] {
				http.Error(w, fmt.Sprintf("名字「%s」重复", rn.Name), http.StatusBadRequest)
				return
			}
			seen[rn.Name] = true
			taken, err := a.NameTaken(ctx, rn.Name, rn.Guid)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			if taken {
				http.Error(w, fmt.Sprintf("名字「%s」已被其他角色使用", rn.Name), http.StatusBadRequest)
				return
			}
			out[rn.Guid] = rn.Name
		}
		if req.DelaySeconds < 0 || req.DelaySeconds > 86400 {
			http.Error(w, "invalid delay", http.StatusBadRequest)
			return
		}
		if err := a.Apply(out, time.Duration(req.DelaySeconds)*time.Second); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]any{"started": true, "count": len(out)})
	})
}
