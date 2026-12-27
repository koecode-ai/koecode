// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"bytes"
	"encoding/json"

	"koecode.ai/engine/internal/provider"
)

// MCPConfigJSON is the inline MCP configuration an agent is given at
// launch, in the schema the agents share ({"mcpServers": {…}}): the `koecode`
// server, running `koecode mcp` with the engine's socket in its environment.
// Nothing names the session (the engine finds the caller by ancestry). ""
// when there is no server.
func MCPConfigJSON(s *provider.MCPServer) (string, error) {
	if s == nil || s.Command == "" {
		return "", nil
	}
	args := s.Args
	if args == nil {
		args = []string{}
	}
	env := s.Env
	if env == nil {
		env = map[string]string{}
	}
	cfg := map[string]any{"mcpServers": map[string]any{
		provider.KoeCodeMCPName: map[string]any{"command": s.Command, "args": args, "env": env},
	}}
	// Paths go as they are: Go would escape <, > and &.
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(cfg); err != nil {
		return "", err
	}
	return string(bytes.TrimRight(b.Bytes(), "\n")), nil
}
