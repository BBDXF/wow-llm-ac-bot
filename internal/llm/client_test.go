package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAIClientChooseTool(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decoding request: %v", err)
		}
		if req.ToolChoice != "required" {
			t.Fatalf("expected tool_choice=required, got %q", req.ToolChoice)
		}
		if len(req.Tools) != 2 {
			t.Fatalf("expected 2 tools, got %d", len(req.Tools))
		}

		resp := `{
			"choices": [{
				"message": {
					"tool_calls": [{
						"function": {"name": "bot_say", "arguments": "{\"text\":\"hi\"}"}
					}]
				}
			}]
		}`
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(resp))
	}))
	defer srv.Close()

	client := NewOpenAIClient(srv.URL, "test-key", "test-model")
	tools := []Tool{
		{Name: "bot_say", Description: "say something"},
		{Name: "no_action", Description: "do nothing"},
	}

	tc, err := client.ChooseTool(context.Background(), "system", "user message", tools)
	if err != nil {
		t.Fatalf("ChooseTool: %v", err)
	}
	if tc.Name != "bot_say" {
		t.Fatalf("expected bot_say, got %q", tc.Name)
	}

	var args struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(tc.Arguments, &args); err != nil {
		t.Fatalf("unmarshal args: %v", err)
	}
	if args.Text != "hi" {
		t.Fatalf("unexpected args: %+v", args)
	}
}

func TestOpenAIClientNoToolCallIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{}}]}`))
	}))
	defer srv.Close()

	client := NewOpenAIClient(srv.URL, "", "test-model")
	_, err := client.ChooseTool(context.Background(), "s", "u", []Tool{{Name: "no_action"}})
	if err == nil {
		t.Fatal("expected error when model returns no tool call")
	}
}

func TestThinkingFlagAndExtraBody(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"tool_calls":[{"function":{"name":"no_action","arguments":"{}"}}]}}]}`))
	}))
	defer srv.Close()

	c := NewOpenAIClient(srv.URL, "", "m")
	c.ExtraBody = map[string]any{"thinking": map[string]any{"type": "disabled"}}
	if _, err := c.ChooseTool(context.Background(), "s", "u", []Tool{{Name: "no_action"}}); err != nil {
		t.Fatalf("ChooseTool: %v", err)
	}
	kw, _ := body["chat_template_kwargs"].(map[string]any)
	if kw["enable_thinking"] != false {
		t.Fatalf("expected enable_thinking=false by default, got %v", body["chat_template_kwargs"])
	}
	if body["thinking"] == nil {
		t.Fatalf("expected extra_body merged, got %v", body)
	}
}

func TestThinkingFieldNotSentToOpenAI(t *testing.T) {
	c := NewOpenAIClient("https://api.openai.com/v1", "", "m")
	c.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "chat_template_kwargs") {
			t.Errorf("must not send chat_template_kwargs to api.openai.com: %s", b)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"tool_calls":[{"function":{"name":"no_action","arguments":"{}"}}]}}]}`)), Header: http.Header{}}, nil
	})}
	if _, err := c.ChooseTool(context.Background(), "s", "u", []Tool{{Name: "no_action"}}); err != nil {
		t.Fatalf("ChooseTool: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
