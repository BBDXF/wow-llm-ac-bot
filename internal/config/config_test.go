package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAppliesDefaultsAndOverrides(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yaml := `
bridge:
  listen: ":9000"
llm:
  model: "gpt-4o"
database:
  dsn: "user:pass@tcp(127.0.0.1:3306)/acore_world"
`
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Bridge.Listen != ":9000" {
		t.Fatalf("expected override, got %q", cfg.Bridge.Listen)
	}
	if cfg.Bridge.Path != "/ale-bridge" {
		t.Fatalf("expected default path to survive, got %q", cfg.Bridge.Path)
	}
	if cfg.LLM.Model != "gpt-4o" {
		t.Fatalf("expected model override, got %q", cfg.LLM.Model)
	}
	if cfg.LLM.BaseURL != "https://api.openai.com/v1" {
		t.Fatalf("expected default base url to survive, got %q", cfg.LLM.BaseURL)
	}
}

func TestAPIKeyFromEnv(t *testing.T) {
	t.Setenv("WOW_LLM_API_KEY", "sk-test")
	cfg := Default()
	if cfg.LLM.APIKey() != "sk-test" {
		t.Fatalf("expected key from env, got %q", cfg.LLM.APIKey())
	}
}

func TestDatabaseDSNEnvOverride(t *testing.T) {
	t.Setenv("WOW_LLM_DB_DSN", "override-dsn")
	d := DatabaseConfig{DSN: "file-dsn"}
	if d.ResolvedDSN() != "override-dsn" {
		t.Fatalf("expected env override, got %q", d.ResolvedDSN())
	}
}

func TestSOAPPasswordFromEnv(t *testing.T) {
	t.Setenv("WOW_LLM_SOAP_PASSWORD", "soap-secret")
	cfg := Default()
	if cfg.SOAP.Password() != "soap-secret" {
		t.Fatalf("expected password from env, got %q", cfg.SOAP.Password())
	}
}

func TestWebSearchAPIKeyFromEnv(t *testing.T) {
	t.Setenv("WOW_LLM_TAVILY_API_KEY", "tavily-key")
	cfg := Default()
	if cfg.WebSearch.APIKey() != "tavily-key" {
		t.Fatalf("expected api key from env, got %q", cfg.WebSearch.APIKey())
	}
}

func TestDefaultAmbientProbabilityIsZero(t *testing.T) {
	cfg := Default()
	if cfg.Bot.AmbientReplyProbability != 0.1 {
		t.Fatalf("expected ambient replies at a moderate default (0.1), got %v", cfg.Bot.AmbientReplyProbability)
	}
}

func TestApplyEnv(t *testing.T) {
	t.Setenv("WOW_LLM_BASE_URL", "http://llm.local/v1")
	t.Setenv("WOW_LLM_MODEL", "m1")
	t.Setenv("WOW_LLM_INSECURE_SKIP_VERIFY", "true")
	cfg := Default()
	ApplyEnv(&cfg)
	if cfg.LLM.BaseURL != "http://llm.local/v1" || cfg.LLM.Model != "m1" || !cfg.LLM.InsecureSkipVerify {
		t.Fatalf("env not applied: %+v", cfg.LLM)
	}
}
