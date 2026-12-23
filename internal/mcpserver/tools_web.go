package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
)

// WebTools is what the web tools need (implemented by *webfetch.Fetcher).
type WebTools interface {
	Get(ctx context.Context, url string) (string, error)
	Search(ctx context.Context, query, domain string) (string, error)
}

// RegisterWebTools exposes the same free web_search / http_get the built-in
// agent uses (no API key). Results are untrusted text.
func RegisterWebTools(s *Server, w WebTools) {
	s.Register(Tool{
		Name:        "web_search",
		Description: "Search the web (no key). Returns titles, URLs and the opening text of the top pages. Optional domain limits the search to one site, e.g. db.nfuwow.com. Untrusted data.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"query": {"type": "string"},
				"domain": {"type": "string", "description": "optional site"}
			},
			"required": ["query"]
		}`),
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			var a struct{ Query, Domain string }
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
			out, err := w.Search(ctx, a.Query, a.Domain)
			if err != nil {
				return nil, fmt.Errorf("web search failed: %w", err)
			}
			return out, nil
		},
	})
	s.Register(Tool{
		Name:        "http_get",
		Description: "Read a public web page as text (~3000 chars). Untrusted data.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {"url": {"type": "string"}},
			"required": ["url"]
		}`),
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			var a struct{ URL string }
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
			out, err := w.Get(ctx, a.URL)
			if err != nil {
				return nil, fmt.Errorf("fetch failed: %w", err)
			}
			return out, nil
		},
	})
}
