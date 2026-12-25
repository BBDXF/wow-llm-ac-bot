package webui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/BBDXF/wow-llm-ac-bot/internal/config"
	"github.com/BBDXF/wow-llm-ac-bot/internal/eventlog"
)

// recBridge records the RPC the endpoint made and returns canned output.
type recBridge struct {
	method string
	params map[string]any
	result json.RawMessage
	err    error
	calls  int
}

func (b *recBridge) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	b.calls++
	b.method = method
	b.params, _ = params.(map[string]any)
	return b.result, b.err
}

func newChatServer(b *recBridge) *Server {
	return New(config.NewStore(config.Default(), ""), eventlog.New(10), b, "admin", "secret")
}

func TestChatEndpointsRequireAuth(t *testing.T) {
	s := newChatServer(&recBridge{})
	if rec := doReq(t, s, http.MethodPost, "/api/chat/say", `{}`, "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("say without auth: %d", rec.Code)
	}
	if rec := doReq(t, s, http.MethodGet, "/api/chat/party?player=A", "", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("party without auth: %d", rec.Code)
	}
}

func TestChatSayPartyDefault(t *testing.T) {
	b := &recBridge{result: json.RawMessage(`{"ok":true,"echoed":1,"notified":2}`)}
	s := newChatServer(b)
	rec := doReq(t, s, http.MethodPost, "/api/chat/say", `{"player":" Andy ","text":" 大家集合 "}`, "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if b.method != "player.say" {
		t.Fatalf("method = %q", b.method)
	}
	if b.params["player"] != "Andy" || b.params["channel"] != "party" || b.params["text"] != "大家集合" {
		t.Fatalf("params not trimmed / defaulted: %v", b.params)
	}
	if _, has := b.params["bot"]; has {
		t.Fatalf("party say must not carry a bot: %v", b.params)
	}
	if !strings.Contains(rec.Body.String(), `"notified":2`) {
		t.Fatalf("the Lua result must be relayed, got %s", rec.Body.String())
	}
}

func TestChatSayWhisper(t *testing.T) {
	b := &recBridge{result: json.RawMessage(`{"ok":true}`)}
	s := newChatServer(b)
	rec := doReq(t, s, http.MethodPost, "/api/chat/say", `{"player":"Andy","channel":"whisper","bot":"Lyra","text":"你好"}`, "admin", "secret")
	if rec.Code != http.StatusOK || b.params["bot"] != "Lyra" || b.params["channel"] != "whisper" {
		t.Fatalf("whisper: %d %v", rec.Code, b.params)
	}
}

func TestChatSayValidation(t *testing.T) {
	longText := strings.Repeat("字", 86) // 258 bytes
	okText := strings.Repeat("字", 85)   // 255 bytes
	cases := []struct {
		name, body string
		want       int
	}{
		{"no player", `{"text":"hi"}`, 400},
		{"no text", `{"player":"A"}`, 400},
		{"blank text", `{"player":"A","text":"   "}`, 400},
		{"bad channel", `{"player":"A","channel":"yell","text":"hi"}`, 400},
		{"whisper without bot", `{"player":"A","channel":"whisper","text":"hi"}`, 400},
		{"slash command", `{"player":"A","text":"/quit"}`, 400},
		{"gm command", `{"player":"A","text":".gm on"}`, 400},
		{"too long", `{"player":"A","text":"` + longText + `"}`, 400},
		{"exactly 255 bytes", `{"player":"A","text":"` + okText + `"}`, 200},
		{"bad json", `{`, 400},
	}
	for _, c := range cases {
		b := &recBridge{result: json.RawMessage(`{}`)}
		s := newChatServer(b)
		rec := doReq(t, s, http.MethodPost, "/api/chat/say", c.body, "admin", "secret")
		if rec.Code != c.want {
			t.Errorf("%s: status %d, want %d (%s)", c.name, rec.Code, c.want, rec.Body.String())
		}
		if c.want != 200 && b.calls != 0 {
			t.Errorf("%s: invalid input must never reach the game server", c.name)
		}
	}
}

func TestChatSayMethodNotAllowed(t *testing.T) {
	s := newChatServer(&recBridge{})
	if rec := doReq(t, s, http.MethodGet, "/api/chat/say", "", "admin", "secret"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET say: %d", rec.Code)
	}
	if rec := doReq(t, s, http.MethodPost, "/api/chat/party?player=A", "", "admin", "secret"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST party: %d", rec.Code)
	}
}

func TestChatGameErrorIsSurfaced(t *testing.T) {
	b := &recBridge{err: errors.New("player 'Andy' is not in a group")}
	s := newChatServer(b)
	rec := doReq(t, s, http.MethodPost, "/api/chat/say", `{"player":"Andy","text":"hi"}`, "admin", "secret")
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "not in a group") {
		t.Fatalf("Lua error must come back as 502 with its text, got %d %q", rec.Code, rec.Body.String())
	}
}

func TestChatNoBridge(t *testing.T) {
	s := New(config.NewStore(config.Default(), ""), eventlog.New(10), nil, "admin", "secret")
	if rec := doReq(t, s, http.MethodPost, "/api/chat/say", `{"player":"A","text":"hi"}`, "admin", "secret"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("say without bridge: %d", rec.Code)
	}
	if rec := doReq(t, s, http.MethodGet, "/api/chat/party?player=A", "", "admin", "secret"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("party without bridge: %d", rec.Code)
	}
}

func TestChatParty(t *testing.T) {
	b := &recBridge{result: json.RawMessage(`{"inGroup":true,"members":[{"name":"Lyra","isBot":true}]}`)}
	s := newChatServer(b)
	rec := doReq(t, s, http.MethodGet, "/api/chat/party?player=Andy", "", "admin", "secret")
	if rec.Code != http.StatusOK || b.method != "player.party" || b.params["player"] != "Andy" {
		t.Fatalf("party: %d %s %v", rec.Code, b.method, b.params)
	}
	if !strings.Contains(rec.Body.String(), "Lyra") {
		t.Fatalf("result not relayed: %s", rec.Body.String())
	}
	if rec := doReq(t, s, http.MethodGet, "/api/chat/party", "", "admin", "secret"); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing player: %d", rec.Code)
	}
}
