package webui

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/BBDXF/wow-llm-ac-bot/internal/config"
	"github.com/BBDXF/wow-llm-ac-bot/internal/eventlog"
)

func newFullConfigServer(t *testing.T, cfg config.Config) *Server {
	t.Helper()
	return New(config.NewStore(cfg, ""), eventlog.New(10), fakeBridge{}, "admin", "secret")
}

// TestConfigFullMasksSecrets proves that no secret material -- the four
// env-var-resolved secrets, the password inside the database DSN, or one
// smuggled into llm.extra_body (the key-name safety net) -- ever appears
// in the /api/config/full response body.
func TestConfigFullMasksSecrets(t *testing.T) {
	t.Setenv("WOW_LLM_API_KEY", "sk-llm-secret-aaa")
	t.Setenv("WOW_LLM_TAVILY_API_KEY", "tvly-secret-bbb")
	t.Setenv("WOW_LLM_SOAP_PASSWORD", "soap-secret-ccc")
	t.Setenv("WOW_LLM_WEBUI_PASSWORD", "webui-secret-ddd")

	cfg := config.Default()
	cfg.Database.DSN = "readonly:dsn-secret-eee@tcp(127.0.0.1:3306)/acore_world"
	cfg.LLM.ExtraBody = map[string]any{"api_key": "extra-body-secret-fff", "temperature": 0.7}
	cfg.Prompt.Bots = map[string]string{"Owaim": "说话简短一点"}

	s := newFullConfigServer(t, cfg)
	rec := doReq(t, s, http.MethodGet, "/api/config/full", "", "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()

	for _, secret := range []string{
		"sk-llm-secret-aaa", "tvly-secret-bbb", "soap-secret-ccc",
		"webui-secret-ddd", "dsn-secret-eee", "extra-body-secret-fff",
	} {
		if strings.Contains(body, secret) {
			t.Fatalf("secret %q leaked into /api/config/full:\n%s", secret, body)
		}
	}

	// The DSN keeps user/host/db, password masked; the *_env variable
	// names stay visible (they are names, not secrets).
	if !strings.Contains(body, "readonly:***@tcp(127.0.0.1:3306)/acore_world") {
		t.Fatalf("expected masked DSN in body:\n%s", body)
	}
	if !strings.Contains(body, "WOW_LLM_API_KEY") {
		t.Fatalf("expected api_key_env name in body:\n%s", body)
	}

	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	for section, key := range map[string]string{
		"llm":        "api_key",
		"web_search": "api_key",
		"soap":       "password",
		"webui":      "password",
	} {
		got := m[section].(map[string]any)[key]
		if got != "已设置" {
			t.Errorf("%s.%s = %v, want 已设置", section, key, got)
		}
	}

	// Safety net: a key named like a secret inside extra_body is masked
	// too, while its non-secret siblings survive.
	eb := m["llm"].(map[string]any)["extra_body"].(map[string]any)
	if got := eb["api_key"]; got != "已设置" {
		t.Errorf("llm.extra_body.api_key = %v, want 已设置", got)
	}
	if got, ok := eb["temperature"].(float64); !ok || got != 0.7 {
		t.Errorf("llm.extra_body.temperature = %v, want 0.7", eb["temperature"])
	}
}

// TestConfigFullUnsetSecrets: with no secrets in the environment, the
// masked view reports 未设置 everywhere and an empty DSN stays empty.
func TestConfigFullUnsetSecrets(t *testing.T) {
	t.Setenv("WOW_LLM_API_KEY", "")
	t.Setenv("WOW_LLM_TAVILY_API_KEY", "")
	t.Setenv("WOW_LLM_SOAP_PASSWORD", "")
	t.Setenv("WOW_LLM_WEBUI_PASSWORD", "")

	s := newFullConfigServer(t, config.Default())
	rec := doReq(t, s, http.MethodGet, "/api/config/full", "", "admin", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	for section, key := range map[string]string{
		"llm":        "api_key",
		"web_search": "api_key",
		"soap":       "password",
		"webui":      "password",
	} {
		got := m[section].(map[string]any)[key]
		if got != "未设置" {
			t.Errorf("%s.%s = %v, want 未设置", section, key, got)
		}
	}
	if got := m["database"].(map[string]any)["dsn"]; got != "" {
		t.Errorf("database.dsn = %q, want empty", got)
	}
}

func TestConfigFullRejectsPost(t *testing.T) {
	s := newFullConfigServer(t, config.Default())
	rec := doReq(t, s, http.MethodPost, "/api/config/full", "{}", "admin", "secret")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestMaskDSN(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"standard", "readonly:pass@tcp(127.0.0.1:3306)/acore_world", "readonly:***@tcp(127.0.0.1:3306)/acore_world"},
		{"with query params", "user:pw@tcp(h:3306)/db?parseTime=true", "user:***@tcp(h:3306)/db?parseTime=true"},
		{"at inside password", "user:pa@ss@tcp(h)/db", "user:***@tcp(h)/db"},
		{"no credentials", "tcp(h)/db", "tcp(h)/db"},
		{"user but no password", "user@tcp(h)/db", "user@tcp(h)/db"},
		{"empty", "", ""},
	} {
		if got := maskDSN(tc.in); got != tc.want {
			t.Errorf("%s: maskDSN(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}
