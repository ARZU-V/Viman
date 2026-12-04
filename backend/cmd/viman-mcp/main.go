// viman-mcp is Viman's MCP server. An AI client (Claude Desktop, Claude Code,
// Cursor, …) launches it and talks to it over stdin/stdout; the client runs
// the model with the user's own API key. This program only calls the Viman
// backend's HTTP API (VIMAN_URL, default http://127.0.0.1:3000) with an API
// token from the dashboard (VIMAN_TOKEN, Settings → API tokens).
package main

import (
	"log"
	"os"

	"github.com/ARZU-V/viman/internal/mcp"
)

func main() {
	log.SetOutput(os.Stderr) // stdout is reserved for the protocol
	api := os.Getenv("VIMAN_URL")
	if api == "" {
		api = "http://127.0.0.1:3000"
	}
	tools := mcp.NewTools(api)
	tools.Token = os.Getenv("VIMAN_TOKEN")
	if tools.Token == "" {
		log.Printf("viman-mcp: VIMAN_TOKEN is not set; create a token in the dashboard (Settings → API tokens)")
	}
	log.Printf("viman-mcp: using Viman API at %s", api)
	if err := mcp.NewServer(tools, os.Stdout).Serve(os.Stdin); err != nil {
		log.Fatalf("viman-mcp: %v", err)
	}
}
