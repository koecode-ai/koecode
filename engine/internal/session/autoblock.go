// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import "time"

// AutoModeBlock is a call the agent's auto mode blocked (a Claude Code
// PermissionDenied, a Codex reviewer's rejection), as the session layer
// hands it to Config.OnAutoModeBlock: the one place a live session turns a
// denial into a denied tool item reports it.
type AutoModeBlock struct {
	// SessionID is the session's id, in lower case.
	SessionID string
	// ToolCallID is the tool item's id (the agent's tool call); a later
	// report of the same call carries the same one.
	ToolCallID string
	// Tool is the tool's name, Input its input as the item holds it.
	Tool  string
	Input map[string]any
	// Reason is the agent's own words for the block, verbatim; "" when it
	// gave none.
	Reason string
	// SubagentID is the subagent that made the call; "" for the main
	// thread.
	SubagentID string
	At         time.Time
}

// reportBlock hands b to the configured callback, if any.
func (m *Manager) reportBlock(b AutoModeBlock) {
	if m.cfg.OnAutoModeBlock != nil {
		m.cfg.OnAutoModeBlock(b)
	}
}
