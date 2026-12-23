package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreHotFieldsRoundTrip(t *testing.T) {
	store := NewStore(Default(), "")
	hf := store.HotFields()
	if hf.ReplyMinCooldownSeconds != 60 {
		t.Fatalf("unexpected default: %+v", hf)
	}

	hf.AmbientReplyProbability = 0.2
	hf.ReplyMinCooldownSeconds = 30
	hf.LLMModel = "gpt-4o"
	if err := store.UpdateHotFields(hf); err != nil {
		t.Fatalf("UpdateHotFields: %v", err)
	}

	got := store.HotFields()
	if got != hf {
		t.Fatalf("expected update to stick, got %+v want %+v", got, hf)
	}
}

func TestStoreRejectsInvalidHotFields(t *testing.T) {
	store := NewStore(Default(), "")
	bad := store.HotFields()
	bad.AmbientReplyProbability = 1.5
	if err := store.UpdateHotFields(bad); err == nil {
		t.Fatal("expected validation error for probability > 1")
	}

	bad = store.HotFields()
	bad.ReplyMinCooldownSeconds = -1
	if err := store.UpdateHotFields(bad); err == nil {
		t.Fatal("expected validation error for negative cooldown")
	}

	bad = store.HotFields()
	bad.LLMModel = ""
	if err := store.UpdateHotFields(bad); err == nil {
		t.Fatal("expected validation error for empty model")
	}
}

func TestStorePersistsToFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	cfg := Default()
	data, err := yamlMarshalForTest(cfg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write initial file: %v", err)
	}

	store := NewStore(cfg, path)
	hf := store.HotFields()
	hf.ReplyMinCooldownSeconds = 42
	if err := store.UpdateHotFields(hf); err != nil {
		t.Fatalf("UpdateHotFields: %v", err)
	}

	reloaded, err := Load(path)
	if err != nil {
		t.Fatalf("reloading persisted config: %v", err)
	}
	if reloaded.Bot.ReplyMinCooldownSeconds != 42 {
		t.Fatalf("expected persisted change, got %+v", reloaded.Bot)
	}
}

func yamlMarshalForTest(cfg Config) ([]byte, error) {
	store := NewStore(cfg, "")
	_ = store // keep import of config used consistently; marshal directly instead
	return marshalYAML(cfg)
}
