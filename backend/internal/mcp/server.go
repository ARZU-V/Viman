// Package mcp is a small Model Context Protocol server for Viman.
//
// It speaks MCP over stdio (newline-delimited JSON-RPC 2.0) and turns tool
// calls into requests to the Viman HTTP API. It never calls an AI model and
// holds no API keys: the user's own AI client (Claude Desktop, Claude Code,
// Cursor, …) runs the model with the user's key and launches this program.
//
// Every tool answer is plain text in the same shape:
//
//	RESULT: OK | FAILED | IN PROGRESS
//	what happened (with ✓ / ✗ per step)
//	HOW TO CHECK: concrete next steps
package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"sync"
)

const serverVersion = "0.1.0"

// Protocol versions this server can speak, newest first.
var protocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"` // absent for notifications
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Server dispatches MCP requests to Viman tools.
type Server struct {
	tools *Tools
	out   io.Writer
	mu    sync.Mutex // one JSON message per line, never interleaved
}

func NewServer(t *Tools, out io.Writer) *Server { return &Server{tools: t, out: out} }

// Serve reads requests from in until EOF. Logs go to stderr; stdout carries
// protocol messages only.
func (s *Server) Serve(in io.Reader) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			s.write(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error: " + err.Error()}})
			continue
		}
		s.handle(req)
	}
	return sc.Err()
}

func (s *Server) handle(req request) {
	isNotification := len(req.ID) == 0
	reply := func(result any, err *rpcError) {
		if isNotification {
			return
		}
		s.write(response{JSONRPC: "2.0", ID: req.ID, Result: result, Error: err})
	}

	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := protocolVersions[0]
		for _, v := range protocolVersions {
			if v == p.ProtocolVersion {
				version = v
			}
		}
		reply(map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "viman", "version": serverVersion},
			"instructions": "Viman deploys GitHub repos as containers on this machine, live at https://<subdomain>.<base domain>, " +
				"with zero-downtime swaps. Start with viman_status. Deploys run in the background: after viman_deploy or " +
				"viman_rollback, call viman_deployment_status with wait_seconds to follow it. Every answer starts with " +
				"RESULT: and ends with HOW TO CHECK; relay both to the user.",
		}, nil)
	case "notifications/initialized", "notifications/cancelled":
		// nothing to do
	case "ping":
		reply(map[string]any{}, nil)
	case "tools/list":
		reply(map[string]any{"tools": toolList()}, nil)
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			reply(nil, &rpcError{-32602, "invalid params: " + err.Error()})
			return
		}
		text, failed, known := s.tools.Call(p.Name, p.Arguments)
		if !known {
			reply(nil, &rpcError{-32602, "unknown tool: " + p.Name})
			return
		}
		reply(map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
			"isError": failed,
		}, nil)
	default:
		reply(nil, &rpcError{-32601, "method not found: " + req.Method})
	}
}

func (s *Server) write(r response) {
	b, err := json.Marshal(r)
	if err != nil {
		log.Printf("mcp: encode response: %v", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintf(s.out, "%s\n", b)
}
