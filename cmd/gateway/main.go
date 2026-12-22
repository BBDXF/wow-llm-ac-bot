// Command gateway is the entry point for the Wow_LLM_AC_BOT gateway process.
//
// It will eventually host:
//   - a persistent WebSocket/JSON-RPC server that mod-llm-bridge (the C++
//     AzerothCore module) connects to as a client,
//   - an MCP server exposing bot-scoped and global tools to LLM agents,
//   - the LLM agent orchestration loop itself.
//
// This is currently a scaffold: see docs/design.md for the full plan and
// docs/repos.md for how this repository relates to mod-llm-bridge and
// AzerothCore-portable-builds.
package main

import (
	"log"
	"os"
)

func main() {
	log.SetOutput(os.Stdout)
	log.Println("wow-llm-ac-bot gateway: scaffold build, no functionality wired up yet")
}
