package config

import (
	"fmt"
	"os"
	"sync"

	"gopkg.in/yaml.v3"
)

// HotFields is the subset of Config that can be changed at runtime without
// restarting the gateway (internal/webui's config-reload endpoint writes
// these). Listen addresses, LLM base URL, database DSN, SOAP/web_search
// settings etc. are deliberately NOT here -- changing those safely would
// require restructuring server/connection lifecycles that this project
// doesn't need yet; they still require an edit to config.yaml + restart.
type HotFields struct {
	ReplyMinCooldownSeconds int     `json:"replyMinCooldownSeconds" yaml:"-"`
	AmbientReplyProbability float64 `json:"ambientReplyProbability" yaml:"-"`
	LLMModel                string  `json:"llmModel" yaml:"-"`
	PromptExtra             string  `json:"promptExtra" yaml:"-"`
}

func (h HotFields) Validate() error {
	if h.ReplyMinCooldownSeconds < 0 {
		return fmt.Errorf("reply_min_cooldown_seconds must be >= 0")
	}
	if h.AmbientReplyProbability < 0 || h.AmbientReplyProbability > 1 {
		return fmt.Errorf("ambient_reply_probability must be between 0 and 1")
	}
	if h.LLMModel == "" {
		return fmt.Errorf("llm model must not be empty")
	}
	return nil
}

// Store holds the live Config in memory, guarded by a mutex so
// internal/webui can read/update the hot-reloadable subset concurrently
// with the rest of the gateway running.
type Store struct {
	mu   sync.RWMutex
	cfg  Config
	path string // where to persist on Update; empty disables persistence
}

func NewStore(cfg Config, path string) *Store {
	return &Store{cfg: cfg, path: path}
}

// Get returns a copy of the full current config.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *Store) HotFields() HotFields {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return HotFields{
		ReplyMinCooldownSeconds: s.cfg.Bot.ReplyMinCooldownSeconds,
		AmbientReplyProbability: s.cfg.Bot.AmbientReplyProbability,
		LLMModel:                s.cfg.LLM.Model,
		PromptExtra:             s.cfg.Prompt.Extra,
	}
}

// UpdateHotFields validates and applies h, and -- if the Store was created
// with a non-empty path -- persists the whole config back to that YAML
// file so the change survives a restart. Note this rewrites the file from
// the in-memory struct, so any comments/formatting in a hand-edited
// config.yaml will be lost; that's a deliberate, documented trade-off (see
// deploy/deploy.md) rather than an oversight.
func (s *Store) UpdateHotFields(h HotFields) error {
	if err := h.Validate(); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.cfg.Bot.ReplyMinCooldownSeconds = h.ReplyMinCooldownSeconds
	s.cfg.Bot.AmbientReplyProbability = h.AmbientReplyProbability
	s.cfg.LLM.Model = h.LLMModel
	s.cfg.Prompt.Extra = h.PromptExtra

	if s.path == "" {
		return nil
	}

	data, err := yaml.Marshal(s.cfg)
	if err != nil {
		return fmt.Errorf("marshaling config: %w", err)
	}
	if err := os.WriteFile(s.path, data, 0o600); err != nil {
		return fmt.Errorf("writing config file %s: %w", s.path, err)
	}
	return nil
}
