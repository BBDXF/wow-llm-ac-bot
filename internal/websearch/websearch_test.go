package websearch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTavilyClientSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req tavilyRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req.APIKey != "test-key" {
			t.Fatalf("unexpected api key: %q", req.APIKey)
		}
		if req.Query != "how to get to Ironforge" {
			t.Fatalf("unexpected query: %q", req.Query)
		}

		resp := tavilyResponse{Results: []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		}{
			{Title: "Ironforge - Wowpedia", URL: "https://wowpedia.example/ironforge", Content: "Ironforge is..."},
		}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := NewTavilyClient("test-key")
	c.BaseURL = srv.URL

	results, err := c.Search(context.Background(), "how to get to Ironforge")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 1 || results[0].Title != "Ironforge - Wowpedia" {
		t.Fatalf("unexpected results: %+v", results)
	}
}

func TestTavilyClientErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	c := NewTavilyClient("bad-key")
	c.BaseURL = srv.URL

	if _, err := c.Search(context.Background(), "test"); err == nil {
		t.Fatal("expected error for non-200 status")
	}
}
