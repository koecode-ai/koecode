// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"encoding/json"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/sessionmcp"
	"koecode.ai/engine/internal/wire/koewire"
)

// The user's servers go in the generated config's mcp.servers, local and
// remote, next to koecode, which keeps its own definition; the local ones
// get the server's credentials and config emptied.
func TestServerConfigUserServers(t *testing.T) {
	b, err := ServerConfig{
		PermissionMode: koewire.PermissionModeDefault,
		KoeCodeMCP:     &provider.MCPServer{Command: "/k", Args: []string{"mcp"}},
		UserMCP: []provider.SessionMCPServer{
			{Name: "local", Enabled: true, Transport: provider.MCPStdio, Command: "srv", Args: []string{"-v"}, Env: map[string]string{"TOKEN": "t"}},
			{Name: "remote", Enabled: true, Transport: provider.MCPSSE, URL: "https://x/sse", Headers: map[string]string{"X-Key": "t"}},
		},
	}.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		MCP struct {
			Servers map[string]json.RawMessage `json:"servers"`
		} `json:"mcp"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	servers := cfg.MCP.Servers
	want := map[string]string{
		"local":   `{"command":["srv","-v"],"environment":{"OPENCODE_CONFIG_CONTENT":"","OPENCODE_PASSWORD":"","OPENCODE_SERVER_PASSWORD":"","TOKEN":"t"},"type":"local"}`,
		"remote":  `{"headers":{"X-Key":"t"},"type":"remote","url":"https://x/sse"}`,
		"koecode": `{"codemode":false,"command":["/k","mcp"],"environment":{"OPENCODE_CONFIG_CONTENT":"","OPENCODE_PASSWORD":"","OPENCODE_SERVER_PASSWORD":""},"type":"local"}`,
	}
	if len(servers) != len(want) {
		t.Fatalf("mcp %s", b)
	}
	for k, v := range want {
		if string(servers[k]) != v {
			t.Errorf("%s\n got %s\nwant %s", k, servers[k], v)
		}
	}
}

// OpenCode's server gets the servers the engine resolves that are on: the
// folder's local copy in place of the user's server, the approved
// .mcp.json one, not the one the folder turned off; a plan agent none.
func TestServerConfigResolvedServers(t *testing.T) {
	cfg := provider.SessionConfig{MCPServers: sessionmcp.Resolved(t)}
	commands := map[string]string{}
	for _, s := range mcpServers(cfg) {
		commands[s.Name] = s.Command
	}
	sessionmcp.Check(t, commands)
	b, err := ServerConfig{PermissionMode: koewire.PermissionModeDefault, UserMCP: mcpServers(cfg)}.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		MCP struct {
			Servers map[string]struct {
				Command []string `json:"command"`
			} `json:"servers"`
		} `json:"mcp"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	commands = map[string]string{}
	for name, s := range got.MCP.Servers {
		commands[name] = s.Command[0]
	}
	sessionmcp.Check(t, commands)
}
