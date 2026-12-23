// Package mcpserver implements a minimal MCP (Model Context Protocol)
// server over the "Streamable HTTP" transport's simplest form: a single
// HTTP endpoint accepting JSON-RPC 2.0 POST requests and returning a single
// JSON response (no SSE upgrade), supporting "initialize", "tools/list" and
// "tools/call". This is a deliberately small subset of the full MCP spec --
// enough for an LLM agent (ours, or any standard MCP client) to discover
// and call the bot-scoped and global tools from docs/design.md section 7.2.
package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/BBDXF/wow-llm-ac-bot/internal/llm"
)

// Tool is one MCP tool: a name, description, a JSON Schema for its
// arguments, and a handler.
type Tool struct {
	Name        string
	Description string
	InputSchema json.RawMessage
	Handler     func(ctx context.Context, args json.RawMessage) (any, error)
}

// Server dispatches MCP JSON-RPC requests to registered tools.
type Server struct {
	tools map[string]Tool
	order []string
}

func NewServer() *Server {
	return &Server{tools: map[string]Tool{}}
}

func (s *Server) Register(t Tool) {
	if _, exists := s.tools[t.Name]; !exists {
		s.order = append(s.order, t.Name)
	}
	s.tools[t.Name] = t
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req rpcRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error"}})
		return
	}

	switch req.Method {
	case "initialize":
		s.handleInitialize(w, req)
	case "tools/list":
		s.handleToolsList(w, req)
	case "tools/call":
		s.handleToolsCall(w, r.Context(), req)
	default:
		writeJSON(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: "method not found: " + req.Method}})
	}
}

func (s *Server) handleInitialize(w http.ResponseWriter, req rpcRequest) {
	writeJSON(w, rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result: map[string]any{
			"protocolVersion": "2024-11-05",
			"serverInfo":      map[string]any{"name": "wow-llm-ac-bot", "version": "0.1.0"},
			"capabilities":    map[string]any{"tools": map[string]any{}},
		},
	})
}

func (s *Server) handleToolsList(w http.ResponseWriter, req rpcRequest) {
	list := make([]map[string]any, 0, len(s.order))
	for _, name := range s.order {
		t := s.tools[name]
		schema := t.InputSchema
		if schema == nil {
			schema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		list = append(list, map[string]any{
			"name":        t.Name,
			"description": t.Description,
			"inputSchema": schema,
		})
	}
	writeJSON(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": list}})
}

type toolsCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func (s *Server) handleToolsCall(w http.ResponseWriter, ctx context.Context, req rpcRequest) {
	var params toolsCallParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		writeJSON(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params"}})
		return
	}

	t, ok := s.tools[params.Name]
	if !ok {
		writeJSON(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: "unknown tool: " + params.Name}})
		return
	}

	result, err := t.Handler(ctx, params.Arguments)
	if err != nil {
		// MCP convention: tool-level errors are reported as a successful
		// JSON-RPC response with isError:true, not a JSON-RPC error, so
		// the model can see and react to them (docs/design.md 8.4: "treat
		// tool failures as an observation, not a hard stop").
		writeJSON(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
			"isError": true,
			"content": []map[string]any{{"type": "text", "text": err.Error()}},
		}})
		return
	}

	writeJSON(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
		"isError": false,
		"content": []map[string]any{{"type": "text", "text": textOf(result)}},
	}})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// textOf renders a handler result as MCP text content: strings as-is, anything
// else as JSON.
func textOf(v any) string {
	if str, ok := v.(string); ok {
		return str
	}
	return mustJSON(v)
}

// Call runs a registered tool in-process (no HTTP) and returns its text
// result. The built-in agent uses this so MCP stays the single place where
// tools are defined and maintained.
func (s *Server) Call(ctx context.Context, name string, args json.RawMessage) (string, error) {
	t, ok := s.tools[name]
	if !ok {
		return "", fmt.Errorf("unknown tool: %s", name)
	}
	result, err := t.Handler(ctx, args)
	if err != nil {
		return "", err
	}
	return textOf(result), nil
}

// LLMTools returns the named registered tools in the LLM client's tool shape
// (names that are not registered are skipped), in the order given.
func (s *Server) LLMTools(names []string) []llm.Tool {
	var out []llm.Tool
	for _, n := range names {
		if t, ok := s.tools[n]; ok {
			out = append(out, llm.Tool{Name: t.Name, Description: t.Description, Parameters: t.InputSchema})
		}
	}
	return out
}
