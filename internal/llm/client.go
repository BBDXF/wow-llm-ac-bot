// Package llm provides a minimal client for an OpenAI-compatible Chat
// Completions API with tool calling, plus the Client interface the agent
// package depends on (so tests can substitute a fake implementation instead
// of calling a real LLM -- see docs/design.md section 8.2 point 2 for why
// tool_choice is forced rather than optional).
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Tool describes one callable tool in OpenAI function-calling schema shape.
type Tool struct {
	Name        string
	Description string
	// Parameters is a JSON Schema object describing the tool's arguments.
	Parameters json.RawMessage
}

// ToolCall is the model's decision to invoke exactly one tool.
type ToolCall struct {
	Name      string
	Arguments json.RawMessage
}

// Client is what the agent package depends on. The only implementation
// shipped here (OpenAIClient) talks to an OpenAI-compatible Chat
// Completions endpoint, but anything satisfying this interface (Anthropic,
// a local model server, a fake for tests) can be plugged in instead.
type Client interface {
	// ChooseTool sends systemPrompt + userMessage and forces the model to
	// pick exactly one of tools. Returns the chosen tool call.
	ChooseTool(ctx context.Context, systemPrompt, userMessage string, tools []Tool) (ToolCall, error)
}

type OpenAIClient struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client

	// EnableThinking turns the model's "thinking"/reasoning mode on. Default
	// false. Sent as chat_template_kwargs.enable_thinking (the vLLM/SGLang/
	// Qwen convention) except to api.openai.com, which has no such switch
	// (and rejects unknown fields). ExtraBody is merged into the top level
	// of every request for provider-specific switches (e.g. DeepSeek's
	// {"thinking": {"type": "disabled"}}) and wins over the built-in field.
	EnableThinking bool
	ExtraBody      map[string]any

	mu    sync.RWMutex
	model string
}

func NewOpenAIClient(baseURL, apiKey, model string) *OpenAIClient {
	return &OpenAIClient{
		BaseURL:    baseURL,
		APIKey:     apiKey,
		model:      model,
		HTTPClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// SetModel changes the model used for subsequent ChooseTool calls. Safe to
// call concurrently with ChooseTool (internal/webui's hot-reload endpoint
// uses this).
func (c *OpenAIClient) SetModel(model string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.model = model
}

func (c *OpenAIClient) Model() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.model
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type functionSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type toolSpec struct {
	Type     string       `json:"type"`
	Function functionSpec `json:"function"`
}

type chatRequest struct {
	Model      string        `json:"model"`
	Messages   []chatMessage `json:"messages"`
	Tools      []toolSpec    `json:"tools"`
	ToolChoice string        `json:"tool_choice"`

	ChatTemplateKwargs map[string]any `json:"chat_template_kwargs,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			ToolCalls []struct {
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"message"`
	} `json:"choices"`
}

func (c *OpenAIClient) ChooseTool(ctx context.Context, systemPrompt, userMessage string, tools []Tool) (ToolCall, error) {
	specs := make([]toolSpec, 0, len(tools))
	for _, t := range tools {
		params := t.Parameters
		if params == nil {
			params = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		specs = append(specs, toolSpec{
			Type: "function",
			Function: functionSpec{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  params,
			},
		})
	}

	reqBody := chatRequest{
		Model: c.Model(),
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userMessage},
		},
		Tools: specs,
		// Force the model to call one of the listed tools rather than
		// returning free text -- see docs/design.md 8.2 point 2.
		ToolChoice: "required",
	}

	if !strings.Contains(c.BaseURL, "api.openai.com") {
		reqBody.ChatTemplateKwargs = map[string]any{"enable_thinking": c.EnableThinking}
	}

	data, err := marshalWithExtra(reqBody, c.ExtraBody)
	if err != nil {
		return ToolCall{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(data))
	if err != nil {
		return ToolCall{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return ToolCall{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return ToolCall{}, err
	}

	if resp.StatusCode != http.StatusOK {
		return ToolCall{}, &StatusError{Code: resp.StatusCode, Body: string(body), RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"))}
	}

	var parsed chatResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ToolCall{}, fmt.Errorf("llm: decoding response: %w", err)
	}

	if len(parsed.Choices) == 0 || len(parsed.Choices[0].Message.ToolCalls) == 0 {
		return ToolCall{}, fmt.Errorf("llm: model returned no tool call despite tool_choice=required")
	}

	tc := parsed.Choices[0].Message.ToolCalls[0]
	return ToolCall{Name: tc.Function.Name, Arguments: json.RawMessage(tc.Function.Arguments)}, nil
}

// marshalWithExtra marshals v and overlays extra's keys onto the top-level
// JSON object.
func marshalWithExtra(v any, extra map[string]any) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil || len(extra) == 0 {
		return data, err
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	for k, val := range extra {
		m[k] = val
	}
	return json.Marshal(m)
}
