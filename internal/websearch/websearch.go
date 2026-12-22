// Package websearch provides the pluggable web-search capability behind
// the "web_search" MCP global tool (docs/design.md section 7.2 and
// section 9's "联网搜索作为另一个 MCP 全局工具"). The Searcher interface
// keeps the provider swappable; TavilyClient (chosen because its API is
// specifically designed for LLM-agent tool use: a single REST call, a
// short per-result snippet rather than raw HTML) is the only
// implementation shipped so far.
//
// Per docs/design.md section 7.2: results from this tool must be treated
// as untrusted/raw by the agent and summarized before ever reaching
// bot_say -- this package only fetches results, it never talks to AC.
package websearch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type Result struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
}

type Searcher interface {
	Search(ctx context.Context, query string) ([]Result, error)
}

type TavilyClient struct {
	APIKey     string
	BaseURL    string // defaults to https://api.tavily.com if empty
	HTTPClient *http.Client
}

func NewTavilyClient(apiKey string) *TavilyClient {
	return &TavilyClient{
		APIKey:     apiKey,
		BaseURL:    "https://api.tavily.com",
		HTTPClient: &http.Client{Timeout: 15 * time.Second},
	}
}

type tavilyRequest struct {
	APIKey     string `json:"api_key"`
	Query      string `json:"query"`
	MaxResults int    `json:"max_results"`
}

type tavilyResponse struct {
	Results []struct {
		Title   string `json:"title"`
		URL     string `json:"url"`
		Content string `json:"content"`
	} `json:"results"`
}

func (c *TavilyClient) Search(ctx context.Context, query string) ([]Result, error) {
	reqBody := tavilyRequest{APIKey: c.APIKey, Query: query, MaxResults: 5}
	data, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	base := c.BaseURL
	if base == "" {
		base = "https://api.tavily.com"
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/search", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("websearch: tavily returned status %d", resp.StatusCode)
	}

	var parsed tavilyResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("websearch: decoding tavily response: %w", err)
	}

	results := make([]Result, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		results = append(results, Result{Title: r.Title, URL: r.URL, Snippet: r.Content})
	}
	return results, nil
}
