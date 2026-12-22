package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
