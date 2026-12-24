package webui

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/BBDXF/wow-llm-ac-bot/internal/worlddb"
)

// GMAPI is wired only in the one-click image: ordinary GM actions are typed
// into worldserver's console FIFO (see botctl.Console), while the read side
// (character search, item lookup) comes from the same read-only database the
// lookup_* tools use.
type GMAPI struct {
	Run              func(ctx context.Context, line string) error
	SearchCharacters func(ctx context.Context, q string) ([]worlddb.PlayerCharacter, error)
	FindCharacter    func(ctx context.Context, name string) (worlddb.PlayerCharacter, error)
	LookupItem       func(ctx context.Context, entry uint32) (worlddb.Item, error)
}

const (
	maxMoneyCopper = 2_000_000_000 // int32-ish cap; well below the game's 214k gold money limit
	maxGold        = maxMoneyCopper / 10000
	maxMailStacks  = 12
	maxAnnounceLen = 300
)

// SetGM enables the GM tool endpoints:
//
//	GET  /api/gm/characters?q=     search real (non-bot) characters
//	GET  /api/gm/item?id=          item name / stack rules
//	POST /api/gm/mail/money        {name, gold, silver, copper}
//	POST /api/gm/mail/item         {name, itemId, count}
//	POST /api/gm/character/level   {name, level}
//	POST /api/gm/character/reset   {name, kind:"talents"}
//	POST /api/gm/server/announce   {text}
//	POST /api/gm/server/save       {}
//
// Calling SetGM again replaces the callbacks but keeps the same routes.
func (s *Server) SetGM(a GMAPI) {
	if s.gmAPI == nil {
		var gm GMAPI
		s.gmAPI = &gm
		s.mux.HandleFunc("/api/gm/characters", s.handleGMSearchCharacters)
		s.mux.HandleFunc("/api/gm/item", s.handleGMItem)
		s.mux.HandleFunc("/api/gm/mail/money", s.handleGMMailMoney)
		s.mux.HandleFunc("/api/gm/mail/item", s.handleGMMailItem)
		s.mux.HandleFunc("/api/gm/character/level", s.handleGMCharacterLevel)
		s.mux.HandleFunc("/api/gm/character/reset", s.handleGMCharacterReset)
		s.mux.HandleFunc("/api/gm/server/announce", s.handleGMServerAnnounce)
		s.mux.HandleFunc("/api/gm/server/save", s.handleGMServerSave)
	}
	*s.gmAPI = a
}

func (s *Server) gm() GMAPI {
	if s.gmAPI == nil {
		return GMAPI{}
	}
	return *s.gmAPI
}

func (s *Server) handleGMSearchCharacters(w http.ResponseWriter, r *http.Request) {
	a := s.gm()
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.SearchCharacters == nil {
		http.Error(w, "GM 工具不可用（仅一键镜像支持）", http.StatusServiceUnavailable)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if runes := []rune(q); len(runes) > 50 {
		q = string(runes[:50])
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	list, err := a.SearchCharacters(ctx, q)
	if err != nil {
		http.Error(w, "查询角色失败："+err.Error(), http.StatusBadGateway)
		return
	}
	if list == nil {
		list = []worlddb.PlayerCharacter{}
	}
	writeJSON(w, list)
}

func (s *Server) handleGMItem(w http.ResponseWriter, r *http.Request) {
	a := s.gm()
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.LookupItem == nil {
		http.Error(w, "GM 工具不可用（仅一键镜像支持）", http.StatusServiceUnavailable)
		return
	}
	id, ok := parseUint32(r.URL.Query().Get("id"))
	if !ok || id == 0 {
		http.Error(w, "物品 ID 无效", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	item, err := a.LookupItem(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "物品不存在", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "查询物品失败："+err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, item)
}

func (s *Server) handleGMMailMoney(w http.ResponseWriter, r *http.Request) {
	a := s.gm()
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !canGM(a, w) {
		return
	}
	var req struct {
		Name   string `json:"name"`
		Gold   int64  `json:"gold"`
		Silver int64  `json:"silver"`
		Copper int64  `json:"copper"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Gold < 0 || req.Silver < 0 || req.Copper < 0 || req.Silver > 99 || req.Copper > 99 || req.Gold > maxGold {
		http.Error(w, "金额无效：金不能为负（上限 200000），银/铜为 0-99", http.StatusBadRequest)
		return
	}
	total := req.Gold*10000 + req.Silver*100 + req.Copper
	if total <= 0 {
		http.Error(w, "金额必须大于 0", http.StatusBadRequest)
		return
	}
	if total > maxMoneyCopper {
		http.Error(w, "金额过大", http.StatusBadRequest)
		return
	}
	name, ok := resolveCharacter(w, r, a, req.Name)
	if !ok {
		return
	}
	runGM(w, r, a, fmt.Sprintf(`send money %s "GM 金币" "来自 GM 工具的金币发放" %d`, name, total),
		fmt.Sprintf("已将 %d金 %d银 %d铜 发送到 %s 的邮箱（请到游戏内邮箱领取）", req.Gold, req.Silver, req.Copper, name))
}

func (s *Server) handleGMMailItem(w http.ResponseWriter, r *http.Request) {
	a := s.gm()
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !canGM(a, w) {
		return
	}
	var req struct {
		Name   string `json:"name"`
		ItemID uint32 `json:"itemId"`
		Count  int64  `json:"count"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ItemID == 0 {
		http.Error(w, "物品 ID 无效", http.StatusBadRequest)
		return
	}
	if req.Count < 1 {
		http.Error(w, "数量必须大于 0", http.StatusBadRequest)
		return
	}
	if a.LookupItem == nil {
		http.Error(w, "GM 工具不可用（仅一键镜像支持）", http.StatusServiceUnavailable)
		return
	}
	name, ok := resolveCharacter(w, r, a, req.Name)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	item, err := a.LookupItem(ctx, req.ItemID)
	cancel()
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "物品不存在", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "查询物品失败："+err.Error(), http.StatusBadGateway)
		return
	}
	limit := itemMaxCount(item)
	if limit > 0 && req.Count > int64(limit) {
		http.Error(w, fmt.Sprintf("数量超出限制：这个物品一封信最多发 %d 个", limit), http.StatusBadRequest)
		return
	}
	runGM(w, r, a, fmt.Sprintf(`send items %s "GM 物品" "来自 GM 工具的物品发放" %d:%d`, name, item.Entry, req.Count),
		fmt.Sprintf("已将 %s ×%d 发送到 %s 的邮箱（请到游戏内邮箱领取）", item.Name, req.Count, name))
}

func (s *Server) handleGMCharacterLevel(w http.ResponseWriter, r *http.Request) {
	a := s.gm()
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !canGM(a, w) {
		return
	}
	var req struct {
		Name  string `json:"name"`
		Level int    `json:"level"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Level < 1 || req.Level > 80 {
		http.Error(w, "等级必须在 1-80 之间", http.StatusBadRequest)
		return
	}
	name, ok := resolveCharacter(w, r, a, req.Name)
	if !ok {
		return
	}
	runGM(w, r, a, fmt.Sprintf("character level %s %d", name, req.Level),
		fmt.Sprintf("已把 %s 的等级设为 %d", name, req.Level))
}

func (s *Server) handleGMCharacterReset(w http.ResponseWriter, r *http.Request) {
	a := s.gm()
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !canGM(a, w) {
		return
	}
	var req struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	// Only talents: reset spells/stats on an offline character dereferences a
	// null Player in AzerothCore and segfaults worldserver.
	if req.Kind != "talents" {
		http.Error(w, "只支持重置天赋", http.StatusBadRequest)
		return
	}
	name, ok := resolveCharacter(w, r, a, req.Name)
	if !ok {
		return
	}
	runGM(w, r, a, "reset talents "+name,
		fmt.Sprintf("已请求重置 %s 的天赋（离线角色下次登录生效）", name))
}

func (s *Server) handleGMServerAnnounce(w http.ResponseWriter, r *http.Request) {
	a := s.gm()
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !canGM(a, w) {
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" || utf8.RuneCountInString(text) > maxAnnounceLen || !utf8.ValidString(text) {
		http.Error(w, fmt.Sprintf("公告内容不能为空，且不超过 %d 个字", maxAnnounceLen), http.StatusBadRequest)
		return
	}
	if strings.ContainsAny(text, "\\\"\r\n\t") {
		http.Error(w, "公告内容不能包含换行、制表符、引号或反斜杠", http.StatusBadRequest)
		return
	}
	for _, c := range text {
		if unicode.IsControl(c) {
			http.Error(w, "公告内容包含控制字符", http.StatusBadRequest)
			return
		}
	}
	runGM(w, r, a, "announce "+text, "已发送全服公告")
}

func (s *Server) handleGMServerSave(w http.ResponseWriter, r *http.Request) {
	a := s.gm()
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !canGM(a, w) {
		return
	}
	runGM(w, r, a, "saveall", "已请求保存所有角色")
}

func canGM(a GMAPI, w http.ResponseWriter) bool {
	if a.Run == nil {
		http.Error(w, "GM 控制台不可用（仅一键镜像支持）", http.StatusServiceUnavailable)
		return false
	}
	return true
}

// decodeJSON reads a bounded JSON body and writes a 400 on failure.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil && err != io.EOF {
		http.Error(w, "请求内容无效："+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

func runGM(w http.ResponseWriter, r *http.Request, a GMAPI, line, okMessage string) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := a.Run(ctx, line); err != nil {
		http.Error(w, "控制台执行失败："+err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "message": okMessage})
}

// resolveCharacter validates the requested character name, looks it up in
// the database (bots are not matched) and returns the canonical name.
func resolveCharacter(w http.ResponseWriter, r *http.Request, a GMAPI, raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if !validCharacterName(name) {
		http.Error(w, "角色名无效", http.StatusBadRequest)
		return "", false
	}
	if a.FindCharacter == nil {
		http.Error(w, "GM 工具不可用（仅一键镜像支持）", http.StatusServiceUnavailable)
		return "", false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	ch, err := a.FindCharacter(ctx, name)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "找不到这个玩家角色（bot 不在 GM 工具范围内）", http.StatusNotFound)
		return "", false
	}
	if err != nil {
		http.Error(w, "查询角色失败："+err.Error(), http.StatusBadGateway)
		return "", false
	}
	if !validCharacterName(ch.Name) {
		http.Error(w, "角色名无效", http.StatusBadRequest)
		return "", false
	}
	return ch.Name, true
}

// validCharacterName rejects anything that could break out of the single
// console line we write: whitespace, quotes, backslashes, control characters.
func validCharacterName(name string) bool {
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 12 {
		return false
	}
	for _, c := range name {
		if unicode.IsSpace(c) || unicode.IsControl(c) || c == '"' || c == '\\' || c == '\'' {
			return false
		}
	}
	return true
}

func parseUint32(s string) (uint32, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	var v uint64
	if _, err := fmt.Sscanf(s, "%d", &v); err != nil || v > 1<<32-1 {
		return 0, false
	}
	return uint32(v), true
}

// itemMaxCount is how many of item fit in one GM mail: the item's MaxCount
// (0 = unlimited) capped by 12 stacks of its stack size (at least 1).
func itemMaxCount(item worlddb.Item) int {
	stack := item.Stackable
	if stack < 1 {
		stack = 1
	}
	limit := stack * maxMailStacks
	if item.MaxCount > 0 && item.MaxCount < limit {
		limit = item.MaxCount
	}
	return limit
}
