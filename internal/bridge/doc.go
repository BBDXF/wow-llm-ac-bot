// Package bridge will hold the WebSocket + JSON-RPC 2.0 server that the
// mod-llm-bridge AzerothCore module connects to as a client.
//
// Responsibilities (per docs/design.md section 5):
//   - accept and hold the single persistent connection from mod-llm-bridge
//   - encode/decode JSON-RPC 2.0 messages
//   - route inbound notifications/requests to the agent/MCP layer
//   - send outbound notifications (RpcEmit-equivalent on this side) and
//     requests (RpcCall-equivalent) back down to AC
//
// Not yet implemented: this package is an empty placeholder created as part
// of the repository scaffold.
package bridge
