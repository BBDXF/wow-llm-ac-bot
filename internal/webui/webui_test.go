package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/BBDXF/wow-llm-ac-bot/internal/config"
	"github.com/BBDXF/wow-llm-ac-bot/internal/eventlog"
)

type fakeBridge struct {
	result json.RawMessage
	err    error
}

func (f fakeBridge) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	return f.result, f.err
}

func newTestServer() *Server {
	store := config.NewStore(config.Default(), "")
	log := eventlog.New(10)
	log.Add(eventlog.Entry{Kind: eventlog.KindBotSay, BotGuid: 7, Text: "hi"})
	fb := fakeBridge{result: json.RawMessage(`[{"botGuid":7,"name":"Bob"}]`)}
	return New(store, log, fb, "admin", "secret")
}

func doReq(t *testing.T, s *Server, method, path, body string, user, pass string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if user != "" {
		req.SetBasicAuth(user, pass)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestRejectsWithoutAuth(t *testing.T) {
	s := newTestServer()
	rec := doReq(t, s, http.MethodGet, "/", "", "", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestRejectsWrongPassword(t *testing.T) {
	s := newTestServer()
	rec := doReq(t, s, http.MethodGet, "/", "", "admin", "wrong")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestIndexServedWithAuth(t *testing.T) {
	s := newTestServer()
	rec := doReq(t, s, http.MethodGet, "/", "", "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "wow-llm-ac-bot") {
		t.Fatalf("expected dashboard title in body")
	}
	if !strings.Contains(rec.Body.String(), "/static/app.js") {
		t.Fatalf("expected dashboard to reference the embedded JS bundle")
	}
}

func TestStaticAssetsServed(t *testing.T) {
	s := newTestServer()
	for _, path := range []string{"/static/app.css", "/static/app.js"} {
		rec := doReq(t, s, http.MethodGet, path, "", "admin", "secret")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", path, rec.Code)
		}
		if rec.Body.Len() == 0 {
			t.Fatalf("%s: expected non-empty body", path)
		}
	}
}

func TestUnknownPath404s(t *testing.T) {
	s := newTestServer()
	rec := doReq(t, s, http.MethodGet, "/nope", "", "admin", "secret")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown path, got %d", rec.Code)
	}
	rec = doReq(t, s, http.MethodGet, "/static/nope.css", "", "admin", "secret")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown static path, got %d", rec.Code)
	}
}

func TestEventsEndpoint(t *testing.T) {
	s := newTestServer()
	rec := doReq(t, s, http.MethodGet, "/api/events?n=10", "", "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var entries []eventlog.Entry
	if err := json.Unmarshal(rec.Body.Bytes(), &entries); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if len(entries) != 1 || entries[0].Text != "hi" {
		t.Fatalf("unexpected entries: %+v", entries)
	}
}

func TestBotsEndpointProxiesBridgeCall(t *testing.T) {
	s := newTestServer()
	rec := doReq(t, s, http.MethodGet, "/api/bots", "", "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Bob") {
		t.Fatalf("expected bot list in body, got %s", rec.Body.String())
	}
}

func TestConfigGetAndPost(t *testing.T) {
	s := newTestServer()

	rec := doReq(t, s, http.MethodGet, "/api/config", "", "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var hf config.HotFields
	if err := json.Unmarshal(rec.Body.Bytes(), &hf); err != nil {
		t.Fatalf("decoding: %v", err)
	}

	hf.AmbientReplyProbability = 0.3
	body, _ := json.Marshal(hf)
	rec = doReq(t, s, http.MethodPost, "/api/config", string(body), "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = doReq(t, s, http.MethodGet, "/api/config", "", "admin", "secret")
	var updated config.HotFields
	_ = json.Unmarshal(rec.Body.Bytes(), &updated)
	if updated.AmbientReplyProbability != 0.3 {
		t.Fatalf("expected update to stick, got %+v", updated)
	}
}

func TestConfigPostRejectsInvalid(t *testing.T) {
	s := newTestServer()
	rec := doReq(t, s, http.MethodPost, "/api/config", `{"replyMinCooldownSeconds":-1,"ambientReplyProbability":0,"llmModel":"x"}`, "admin", "secret")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestLogsAndStatusEndpoints(t *testing.T) {
	s := newTestServer()
	lines := eventlog.NewLines(10)
	lines.Write([]byte("hello gateway\n"))
	s.SetLines(lines)
	s.SetStatus(func() map[string]any { return map[string]any{"acConnected": true} })

	rec := doReq(t, s, http.MethodGet, "/api/logs", "", "admin", "secret")
	if !strings.Contains(rec.Body.String(), "hello gateway") {
		t.Fatalf("logs missing line: %s", rec.Body.String())
	}
	rec = doReq(t, s, http.MethodGet, "/api/status", "", "admin", "secret")
	if !strings.Contains(rec.Body.String(), `"acConnected":true`) {
		t.Fatalf("status missing field: %s", rec.Body.String())
	}
}

func TestEventsSince(t *testing.T) {
	s := newTestServer() // holds one entry with id 1
	rec := doReq(t, s, http.MethodGet, "/api/events?since=1", "", "admin", "secret")
	if strings.TrimSpace(rec.Body.String()) != "[]" && strings.TrimSpace(rec.Body.String()) != "null" {
		t.Fatalf("expected no entries after id 1, got %s", rec.Body.String())
	}
}
