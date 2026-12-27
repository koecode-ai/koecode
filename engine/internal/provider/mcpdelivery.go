// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// What every provider shares to deliver a session's MCP servers: the
// status lines of the ones its agent skips, and the session's private file
// for an agent that takes them in one (Claude Code's and Qwen Code's
// --mcp-config).

// StatusLineEvent shows text in the chat as a line of the agent's, not a
// reply: an EvNotification whose Source is StatusLineSource (the one the
// session's live state shows) and whose Error is the text, stamped with
// the conversation agentSessionID.
func StatusLineEvent(text koewire.Text, agentSessionID string) Event {
	return Event{Kind: EvNotification, Time: time.Now(), Source: StatusLineSource, Message: text.Text, Error: text, AgentSessionID: agentSessionID}
}

// ReportSkippedMCPServers hands emit one status line (StatusLineEvent) for
// each server of skipped (UsableMCPServers') that agent does not take.
// Call it once per session, not at every resume.
func ReportSkippedMCPServers(agent string, skipped []SessionMCPServer, agentSessionID string, emit func(Event)) {
	for _, s := range skipped {
		emit(StatusLineEvent(texts.McpServerSkipped(agent, s.Name, s.Transport), agentSessionID))
	}
}

// WriteMCPConfigFile writes {"mcpServers": servers} to path, a session's
// file: their env and headers may hold secrets, so it is private (0600,
// its folder made 0700 when missing, platform.WriteFileAtomic), and it
// goes in place of any value in the command's arguments.
func WriteMCPConfigFile(path string, servers map[string]any) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(map[string]any{"mcpServers": servers}); err != nil {
		return err
	}
	if err := platform.EnsureDir(filepath.Dir(path)); err != nil {
		return err
	}
	return platform.WriteFileAtomic(path, b.Bytes())
}
