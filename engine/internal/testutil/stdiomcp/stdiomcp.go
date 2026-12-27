// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package stdiomcp is a minimal MCP server over stdio for the tests that
// hand a real agent CLI an MCP server of their own: the test binary serves
// it (Serve on its stdin and stdout) when the variable the test set in the
// server's environment is there, instead of running the tests. It answers
// initialize, tools/list and tools/call; every other request gets "method
// not found", and notifications nothing.
package stdiomcp

import (
	"bufio"
	"encoding/json"
	"io"
)

// Tool is one tool the server lists, with no required arguments unless
// Schema says so (nil: an object with no properties).
type Tool struct {
	Name        string
	Description string
	Schema      map[string]any
}

// Server is what the server says and does.
type Server struct {
	// Name is the server's name in initialize's serverInfo.
	Name  string
	Tools []Tool
	// Call answers tools/call of a tool with its arguments; nil answers
	// "done: <tool>".
	Call func(tool string, args map[string]any) string
	// Log, when set, gets the method of every message read (requests and
	// notifications), as it comes.
	Log func(method string)
}

// KoeCodeTest is the recorders' stand-in for the engine's `koecode` MCP
// server: koecode-test, with list_tasks, which answers an empty list.
var KoeCodeTest = Server{Name: "koecode-test", Tools: []Tool{{Name: "list_tasks", Description: "Lists the project's tasks."}},
	Call: func(string, map[string]any) string { return `{"tasks":[]}` }}

// Serve speaks MCP on in and out until in ends.
func (s Server) Serve(in io.Reader, out io.Writer) {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	enc := json.NewEncoder(out)
	for sc.Scan() {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				ProtocolVersion string         `json:"protocolVersion"`
				Name            string         `json:"name"`
				Arguments       map[string]any `json:"arguments"`
			} `json:"params"`
		}
		if json.Unmarshal(sc.Bytes(), &req) != nil {
			continue
		}
		if s.Log != nil {
			s.Log(req.Method)
		}
		if len(req.ID) == 0 {
			continue
		}
		var result any
		switch req.Method {
		case "initialize":
			version := req.Params.ProtocolVersion
			if version == "" {
				version = "2025-06-18"
			}
			result = map[string]any{"protocolVersion": version, "capabilities": map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]any{"name": s.Name, "version": "1"}}
		case "tools/list":
			tools := []any{}
			for _, t := range s.Tools {
				schema := t.Schema
				if schema == nil {
					schema = map[string]any{"type": "object", "properties": map[string]any{}}
				}
				tools = append(tools, map[string]any{"name": t.Name, "description": t.Description, "inputSchema": schema})
			}
			result = map[string]any{"tools": tools}
		case "tools/call":
			text := "done: " + req.Params.Name
			if s.Call != nil {
				text = s.Call(req.Params.Name, req.Params.Arguments)
			}
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}}
		default:
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": "method not found"}})
			continue
		}
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}
}
