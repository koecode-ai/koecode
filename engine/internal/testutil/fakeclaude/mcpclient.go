// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"fmt"

	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/fakekit"
)

// mcpServerConfig is a server of --mcp-config.
type mcpServerConfig struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

// mcpSession is the script's MCP step: the CLI starting an MCP server of its
// --mcp-config and calling it (script.MCPSession).
func (f *fake) mcpSession(m script.MCPSession) {
	out := f.expand(m.Out)
	record := func(x script.MCPExchange) {
		x.SessionID, x.Prompt = f.sessionID, f.vars["prompt"]
		if err := fakekit.AppendJSON(out, x); err != nil {
			f.logf("mcp out: %v", err)
		}
	}
	name := m.Server
	if name == "" {
		name = "koecode"
	}
	var cfg struct {
		MCPServers map[string]mcpServerConfig `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(f.mcpConfig), &cfg); err != nil {
		record(script.MCPExchange{Method: "start", Failure: fmt.Sprintf("--mcp-config %q: %v", f.mcpConfig, err)})
		return
	}
	srv, ok := cfg.MCPServers[name]
	if !ok {
		record(script.MCPExchange{Method: "start", Failure: "no server " + name + " in --mcp-config"})
		return
	}
	calls := make([]fakekit.MCPCall, len(m.Calls))
	for i, c := range m.Calls {
		calls[i] = fakekit.MCPCall{Name: c.Name, Arguments: f.expandMap(c.Arguments)}
	}
	fakekit.RunMCP("fakeclaude", fakekit.MCPServer(srv), calls, func(r fakekit.MCPResult) {
		record(script.MCPExchange{Method: r.Method, Tool: r.Tool, Result: r.Result, Error: r.Error, Failure: r.Failure})
	})
}
