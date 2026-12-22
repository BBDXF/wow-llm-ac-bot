package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// DetectContextTokens asks GET {baseURL}/models for the model's context
// window. The OpenAI spec has no such field, but vLLM (max_model_len),
// llama.cpp / llama-swap (meta.n_ctx, context_length, ...) and several
// gateways expose one; returns 0 with a nil error when the endpoint answers
// but offers no usable number (callers then rely on configuration).
func DetectContextTokens(ctx context.Context, hc *http.Client, baseURL, apiKey, model string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/models", nil)
	if err != nil {
		return 0, err
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("models endpoint returned %d", resp.StatusCode)
	}

	var parsed struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return 0, err
	}
	for _, m := range parsed.Data {
		if id, _ := m["id"].(string); id != model {
			continue
		}
		return contextFromModel(m), nil
	}
	return 0, nil
}

func contextFromModel(m map[string]any) int {
	for _, k := range []string{"max_model_len", "context_length", "max_context_length", "context_window", "n_ctx"} {
		if n := asInt(m[k]); n > 0 {
			return n
		}
	}
	if meta, ok := m["meta"].(map[string]any); ok {
		if n := asInt(meta["n_ctx"]); n > 0 {
			return n
		}
	}
	return 0
}

func asInt(v any) int {
	if f, ok := v.(float64); ok {
		return int(f)
	}
	return 0
}
