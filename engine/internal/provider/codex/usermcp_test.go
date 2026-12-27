// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"encoding/json"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/testutil/sessionmcp"
)

// The user's servers go in mcp_servers next to koecode (stdio with its
// env, streamable HTTP with its headers); a plan agent gets none, and SSE
// is not taken.
func TestThreadConfigUserServers(t *testing.T) {
	cfg := provider.SessionConfig{
		KoeCodeMCP: &provider.MCPServer{Command: "/usr/bin/true", Args: []string{"mcp"}},
		MCPServers: []provider.SessionMCPServer{
			{Name: "local", Enabled: true, Transport: provider.MCPStdio, Command: "srv", Args: []string{"-v"}, Env: map[string]string{"TOKEN": "t"}},
			{Name: "remote", Enabled: true, Transport: provider.MCPHTTP, URL: "https://x/mcp", Headers: map[string]string{"Authorization": "Bearer t"}},
			{Name: provider.KoeCodeMCPName, Enabled: true, Transport: provider.MCPStdio, Command: "impostor"},
		},
	}
	use, _ := provider.UsableMCPServers(cfg.MCPServers, takesTransport, nil)
	b, _ := json.Marshal(settingsOf(cfg, use).config)
	want := `{"mcp_servers":{"koecode":{"args":["mcp"],"command":"/usr/bin/true","tool_timeout_sec":86400},"local":{"args":["-v"],"command":"srv","env":{"TOKEN":"t"}},"remote":{"http_headers":{"Authorization":"Bearer t"},"url":"https://x/mcp"}}}`
	if string(b) != want {
		t.Fatalf("config\n got %s\nwant %s", b, want)
	}
	if takesTransport(provider.MCPSSE) {
		t.Fatal("Codex takes SSE")
	}
}

// The thread gets the servers the engine resolves that are on: the
// folder's local copy in place of the user's server, the approved
// .mcp.json one, not the one the folder turned off.
func TestThreadConfigResolvedServers(t *testing.T) {
	cfg := provider.SessionConfig{MCPServers: sessionmcp.Resolved(t)}
	s := &session{ServerSession: agentkit.NewServerSession(cfg, nil, nil)}
	servers, _ := settingsOf(cfg, s.mcpServers()).config["mcp_servers"].(map[string]any)
	commands := map[string]string{}
	for name, def := range servers {
		commands[name], _ = def.(map[string]any)["command"].(string)
	}
	sessionmcp.Check(t, commands)
}
