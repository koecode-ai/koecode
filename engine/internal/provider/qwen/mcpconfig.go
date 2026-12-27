// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"log/slog"
	"path/filepath"

	"koecode.ai/engine/internal/provider"
)

// mcpConfigFile is the session's MCP configuration (--mcp-config), in its
// folder beside the system defaults file: it goes with the session.
const mcpConfigFile = "mcp.json"

// takesTransport: Qwen Code's terminal takes stdio, streamable HTTP
// (httpUrl) and SSE (url) servers, all an ACP agent may.
func takesTransport(t string) bool {
	return provider.TakesMCPTransport(provider.MCPAgentQwenTerminal, t)
}

// mcpServers are the session's MCP servers Qwen Code gets: the ones that
// are on and it takes, and the ones it skips (for the chat's status
// line), the skipped ones logged to log (nil: not logged).
func mcpServers(cfg provider.SessionConfig, log *slog.Logger) (use, skipped []provider.SessionMCPServer) {
	return provider.UsableMCPServers(cfg.MCPServers, takesTransport, log)
}

// writeMCPConfig writes the session's MCP configuration in folder, the
// session's own, and returns its path; "" when there is no server. It is
// {"mcpServers": {…}} in Qwen Code's schema: the `koecode` server as
// tuihooks.MCPConfigJSON has it, and each of the session's servers that
// Qwen Code gets (mcpServers), in a private file (provider.WriteMCPConfigFile)
// deleted with the session's folder.
func writeMCPConfig(folder string, cfg provider.SessionConfig) (string, error) {
	servers := map[string]any{}
	use, _ := mcpServers(cfg, slog.Default())
	for _, s := range use {
		servers[s.Name] = qwenServer(s)
	}
	if m := cfg.KoeCodeMCP; m != nil && m.Command != "" {
		args, env := m.Args, m.Env
		if args == nil {
			args = []string{}
		}
		if env == nil {
			env = map[string]string{}
		}
		servers[provider.KoeCodeMCPName] = map[string]any{"command": m.Command, "args": args, "env": env}
	}
	if len(servers) == 0 {
		return "", nil
	}
	path := filepath.Join(folder, mcpConfigFile)
	if err := provider.WriteMCPConfigFile(path, servers); err != nil {
		return "", err
	}
	return path, nil
}

// qwenServer is s as Qwen Code's mcpServers takes it: command, args and
// env for stdio, httpUrl for streamable HTTP and url for SSE, with their
// headers.
func qwenServer(s provider.SessionMCPServer) map[string]any {
	out := map[string]any{}
	switch s.Transport {
	case provider.MCPHTTP, provider.MCPSSE:
		key := "url"
		if s.Transport == provider.MCPHTTP {
			key = "httpUrl"
		}
		out[key] = s.URL
		if len(s.Headers) > 0 {
			out["headers"] = s.Headers
		}
	default:
		out["command"] = s.Command
		if len(s.Args) > 0 {
			out["args"] = s.Args
		}
		if len(s.Env) > 0 {
			out["env"] = s.Env
		}
	}
	return out
}
