package webui

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/BBDXF/wow-llm-ac-bot/internal/worlddb"
)

type gmFake struct {
	lines  []string
	runErr error
	chars  []worlddb.PlayerCharacter
	items  map[uint32]worlddb.Item
}

func (f *gmFake) api() GMAPI {
	return GMAPI{
		Run: func(ctx context.Context, line string) error {
			if f.runErr != nil {
				return f.runErr
			}
			f.lines = append(f.lines, line)
			return nil
		},
		SearchCharacters: func(ctx context.Context, q string) ([]worlddb.PlayerCharacter, error) {
			var out []worlddb.PlayerCharacter
			for _, c := range f.chars {
				if q == "" || strings.Contains(c.Name, q) || strings.Contains(c.Account, q) {
					out = append(out, c)
				}
			}
			return out, nil
		},
		FindCharacter: func(ctx context.Context, name string) (worlddb.PlayerCharacter, error) {
			for _, c := range f.chars {
				if c.Name == name {
					return c, nil
				}
			}
			return worlddb.PlayerCharacter{}, sql.ErrNoRows
		},
		LookupItem: func(ctx context.Context, entry uint32) (worlddb.Item, error) {
			if it, ok := f.items[entry]; ok {
				return it, nil
			}
			return worlddb.Item{}, sql.ErrNoRows
		},
	}
}

func newGMFake() *gmFake {
	return &gmFake{
		chars: []worlddb.PlayerCharacter{
			{Guid: 2000001, Name: "小德之神", Account: "PLAYER2", Level: 6, Money: 1057, Online: true, Class: 3, Race: 10},
			{Guid: 1004, Name: "Hello", Account: "PLAYER1", Level: 3, Money: 201, Class: 1, Race: 1},
		},
		items: map[uint32]worlddb.Item{
			6948:  {Entry: 6948, Name: "Hearthstone", Stackable: 1},
			2589:  {Entry: 2589, Name: "Linen Cloth", Stackable: 20},
			49623: {Entry: 49623, Name: "Shadowmourne", Stackable: 1, MaxCount: 1},
		},
	}
}

func newGMServer(t *testing.T) (*Server, *gmFake) {
	t.Helper()
	s := newTestServer()
	f := newGMFake()
	s.SetGM(f.api())
	return s, f
}

func TestGMEndpointsRequireAuth(t *testing.T) {
	s, _ := newGMServer(t)
	for _, path := range []string{"/api/gm/characters", "/api/gm/item?id=6948"} {
		rec := doReq(t, s, http.MethodGet, path, "", "", "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: expected 401, got %d", path, rec.Code)
		}
	}
	rec := doReq(t, s, http.MethodPost, "/api/gm/server/save", "", "", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST save: expected 401, got %d", rec.Code)
	}
}

func TestGMSearchCharacters(t *testing.T) {
	s, _ := newGMServer(t)

	rec := doReq(t, s, http.MethodGet, "/api/gm/characters?q=", "", "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var list []worlddb.PlayerCharacter
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(list) != 2 || list[0].Name != "小德之神" || !list[0].Online || list[0].Money != 1057 {
		t.Fatalf("unexpected list: %+v", list)
	}

	rec = doReq(t, s, http.MethodGet, "/api/gm/characters?q=%E5%B0%8F%E5%BE%B7", "", "admin", "secret")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Hello") {
		t.Fatalf("filter failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = doReq(t, s, http.MethodPost, "/api/gm/characters", "", "admin", "secret")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rec.Code)
	}
}

func TestGMSearchCharactersEmptyIsArray(t *testing.T) {
	s, f := newGMServer(t)
	f.chars = nil
	rec := doReq(t, s, http.MethodGet, "/api/gm/characters", "", "admin", "secret")
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("expected [], got %s", rec.Body.String())
	}
}

func TestGMItemLookup(t *testing.T) {
	s, _ := newGMServer(t)

	rec := doReq(t, s, http.MethodGet, "/api/gm/item?id=2589", "", "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var it worlddb.Item
	if err := json.Unmarshal(rec.Body.Bytes(), &it); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if it.Name != "Linen Cloth" || it.Stackable != 20 {
		t.Fatalf("unexpected item: %+v", it)
	}

	if rec := doReq(t, s, http.MethodGet, "/api/gm/item?id=999999", "", "admin", "secret"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing item: expected 404, got %d", rec.Code)
	}
	if rec := doReq(t, s, http.MethodGet, "/api/gm/item?id=abc", "", "admin", "secret"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad id: expected 400, got %d", rec.Code)
	}
}

func TestGMMailMoney(t *testing.T) {
	s, f := newGMServer(t)

	rec := doReq(t, s, http.MethodPost, "/api/gm/mail/money", `{"name":"小德之神","gold":100,"silver":2,"copper":3}`, "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.OK || !strings.Contains(resp.Message, "小德之神") {
		t.Fatalf("unexpected response: %s", rec.Body.String())
	}
	want := `send money 小德之神 "GM 金币" "来自 GM 工具的金币发放" 1000203`
	if len(f.lines) != 1 || f.lines[0] != want {
		t.Fatalf("console lines = %q, want %q", f.lines, want)
	}
}

func TestGMMailMoneyValidation(t *testing.T) {
	s, f := newGMServer(t)
	cases := []struct {
		body string
		code int
	}{
		{`{"name":"小德之神","gold":0,"silver":0,"copper":0}`, http.StatusBadRequest},
		{`{"name":"小德之神","gold":-1,"silver":0,"copper":0}`, http.StatusBadRequest},
		{`{"name":"小德之神","gold":0,"silver":100,"copper":0}`, http.StatusBadRequest},
		{`{"name":"小德之神","gold":0,"silver":0,"copper":100}`, http.StatusBadRequest},
		{`{"name":"小德之神","gold":200001,"silver":0,"copper":0}`, http.StatusBadRequest},
		{`{"name":"不存在","gold":1,"silver":0,"copper":0}`, http.StatusNotFound},
		{`{"name":"小 德","gold":1,"silver":0,"copper":0}`, http.StatusBadRequest},
		{`{"name":"小德之神\"; shutdown","gold":1,"silver":0,"copper":0}`, http.StatusBadRequest},
		{`not json`, http.StatusBadRequest},
	}
	for _, c := range cases {
		rec := doReq(t, s, http.MethodPost, "/api/gm/mail/money", c.body, "admin", "secret")
		if rec.Code != c.code {
			t.Fatalf("body %s: expected %d, got %d: %s", c.body, c.code, rec.Code, rec.Body.String())
		}
	}
	if len(f.lines) != 0 {
		t.Fatalf("no console lines should have been sent, got %q", f.lines)
	}
}

func TestGMMailItem(t *testing.T) {
	s, f := newGMServer(t)

	rec := doReq(t, s, http.MethodPost, "/api/gm/mail/item", `{"name":"Hello","itemId":2589,"count":40}`, "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	want := `send items Hello "GM 物品" "来自 GM 工具的物品发放" 2589:40`
	if len(f.lines) != 1 || f.lines[0] != want {
		t.Fatalf("console lines = %q, want %q", f.lines, want)
	}
}

func TestGMMailItemLimits(t *testing.T) {
	s, f := newGMServer(t)

	// 20 per stack * 12 stacks = 240 allowed; 241 too many.
	if rec := doReq(t, s, http.MethodPost, "/api/gm/mail/item", `{"name":"Hello","itemId":2589,"count":241}`, "admin", "secret"); rec.Code != http.StatusBadRequest {
		t.Fatalf("over stack limit: expected 400, got %d", rec.Code)
	}
	// unique item MaxCount=1.
	if rec := doReq(t, s, http.MethodPost, "/api/gm/mail/item", `{"name":"Hello","itemId":49623,"count":2}`, "admin", "secret"); rec.Code != http.StatusBadRequest {
		t.Fatalf("over maxcount: expected 400, got %d", rec.Code)
	}
	if rec := doReq(t, s, http.MethodPost, "/api/gm/mail/item", `{"name":"Hello","itemId":999999,"count":1}`, "admin", "secret"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing item: expected 404, got %d", rec.Code)
	}
	if rec := doReq(t, s, http.MethodPost, "/api/gm/mail/item", `{"name":"Hello","itemId":2589,"count":0}`, "admin", "secret"); rec.Code != http.StatusBadRequest {
		t.Fatalf("zero count: expected 400, got %d", rec.Code)
	}
	if len(f.lines) != 0 {
		t.Fatalf("no console lines should have been sent, got %q", f.lines)
	}
}

func TestGMCharacterLevel(t *testing.T) {
	s, f := newGMServer(t)

	rec := doReq(t, s, http.MethodPost, "/api/gm/character/level", `{"name":"Hello","level":80}`, "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(f.lines) != 1 || f.lines[0] != "character level Hello 80" {
		t.Fatalf("console lines = %q", f.lines)
	}
	for _, body := range []string{`{"name":"Hello","level":0}`, `{"name":"Hello","level":81}`} {
		if rec := doReq(t, s, http.MethodPost, "/api/gm/character/level", body, "admin", "secret"); rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s: expected 400, got %d", body, rec.Code)
		}
	}
	if rec := doReq(t, s, http.MethodPost, "/api/gm/character/level", `{"name":"Nobody","level":10}`, "admin", "secret"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown char: expected 404, got %d", rec.Code)
	}
}

func TestGMCharacterResetOnlyTalents(t *testing.T) {
	s, f := newGMServer(t)

	rec := doReq(t, s, http.MethodPost, "/api/gm/character/reset", `{"name":"Hello","kind":"talents"}`, "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(f.lines) != 1 || f.lines[0] != "reset talents Hello" {
		t.Fatalf("console lines = %q", f.lines)
	}
	for _, kind := range []string{"spells", "stats", ""} {
		rec := doReq(t, s, http.MethodPost, "/api/gm/character/reset", `{"name":"Hello","kind":"`+kind+`"}`, "admin", "secret")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("kind %q: expected 400, got %d", kind, rec.Code)
		}
	}
	if len(f.lines) != 1 {
		t.Fatalf("disallowed resets must not reach the console: %q", f.lines)
	}
}

func TestGMServerAnnounce(t *testing.T) {
	s, f := newGMServer(t)

	rec := doReq(t, s, http.MethodPost, "/api/gm/server/announce", `{"text":"今晚维护"}`, "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(f.lines) != 1 || f.lines[0] != "announce 今晚维护" {
		t.Fatalf("console lines = %q", f.lines)
	}
	bad := []string{
		`{"text":""}`,
		`{"text":"   "}`,
		`{"text":"a\nb"}`,
		`{"text":"a\"b"}`,
		`{"text":"a\\b"}`,
		`{"text":"` + strings.Repeat("长", maxAnnounceLen+1) + `"}`,
	}
	for _, body := range bad {
		rec := doReq(t, s, http.MethodPost, "/api/gm/server/announce", body, "admin", "secret")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q: expected 400, got %d", body, rec.Code)
		}
	}
	if len(f.lines) != 1 {
		t.Fatalf("invalid announcements must not reach the console: %q", f.lines)
	}
}

func TestGMServerSaveAll(t *testing.T) {
	s, f := newGMServer(t)
	rec := doReq(t, s, http.MethodPost, "/api/gm/server/save", `{}`, "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(f.lines) != 1 || f.lines[0] != "saveall" {
		t.Fatalf("console lines = %q", f.lines)
	}
}

func TestGMUnavailableWithoutConsole(t *testing.T) {
	s, f := newGMServer(t)
	api := f.api()
	api.Run = nil
	s.SetGM(api)
	rec := doReq(t, s, http.MethodPost, "/api/gm/server/save", `{}`, "admin", "secret")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	rec = doReq(t, s, http.MethodPost, "/api/gm/character/level", `{"name":"Hello","level":5}`, "admin", "secret")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	if len(f.lines) != 0 {
		t.Fatalf("nothing should reach the console: %q", f.lines)
	}
}

func TestGMRunErrorSurfaces(t *testing.T) {
	s, f := newGMServer(t)
	f.runErr = context.DeadlineExceeded
	rec := doReq(t, s, http.MethodPost, "/api/gm/server/save", `{}`, "admin", "secret")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", rec.Code)
	}
}

func TestGMRejectsOversizedBody(t *testing.T) {
	s, _ := newGMServer(t)
	big := `{"text":"` + strings.Repeat("a", 70<<10) + `"}`
	rec := doReq(t, s, http.MethodPost, "/api/gm/server/announce", big, "admin", "secret")
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 400/413, got %d", rec.Code)
	}
}

func TestValidCharacterName(t *testing.T) {
	ok := []string{"Hello", "小德之神", "A1"}
	bad := []string{"", "a b", "a\"b", "a\\b", "a'b", "a\nb", "小德之神非常非常长的一个角色名", "bad\x00name"}
	for _, n := range ok {
		if !validCharacterName(n) {
			t.Errorf("validCharacterName(%q) = false, want true", n)
		}
	}
	for _, n := range bad {
		if validCharacterName(n) {
			t.Errorf("validCharacterName(%q) = true, want false", n)
		}
	}
}

func TestItemMaxCount(t *testing.T) {
	cases := []struct {
		item worlddb.Item
		want int
	}{
		{worlddb.Item{Stackable: 1}, 12},
		{worlddb.Item{Stackable: 20}, 240},
		{worlddb.Item{Stackable: 0}, 12},
		{worlddb.Item{Stackable: 20, MaxCount: 5}, 5},
		{worlddb.Item{Stackable: 1, MaxCount: 1}, 1},
	}
	for _, c := range cases {
		if got := itemMaxCount(c.item); got != c.want {
			t.Errorf("itemMaxCount(%+v) = %d, want %d", c.item, got, c.want)
		}
	}
}

var _ = httptest.NewRecorder
