// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"testing"

	"koecode.ai/engine/internal/provider"
)

// When the engine injected a memory file in the instructions (Koe's
// CLAUDE.md), the thread's config empties Codex's fallback instruction
// files, which the user's config.toml may point at CLAUDE.md; otherwise
// the config is left as it was.
func TestThreadConfigMemoryFallback(t *testing.T) {
	mcp := &provider.MCPServer{Command: "/bin/koecode", Args: []string{"mcp"}}
	if c := settingsOf(provider.SessionConfig{KoeCodeMCP: mcp}, nil).config; c["project_doc_fallback_filenames"] != nil {
		t.Errorf("fallback touched without an injected memory: %v", c)
	}
	c := settingsOf(provider.SessionConfig{KoeCodeMCP: mcp, InjectedMemory: "/k/CLAUDE.md"}, nil).config
	if f, ok := c["project_doc_fallback_filenames"].([]string); !ok || len(f) != 0 || c["mcp_servers"] == nil {
		t.Errorf("config = %v", c)
	}
	if c := settingsOf(provider.SessionConfig{InjectedMemory: "/k/CLAUDE.md"}, nil).config; c == nil {
		t.Error("no config to carry the fallback")
	}
}
