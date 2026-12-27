// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// StateOf is the running session's FSM state, "" when it is not running:
// the tests tell cancelling from processing, which the projection shows
// alike (working).
func (m *Manager) StateOf(id string) State {
	m.mu.Lock()
	l := m.live[ids.Norm(id)]
	m.mu.Unlock()
	if l == nil {
		return ""
	}
	st, _ := l.turnState()
	return st
}

// AgentHistory is the session's conversation as its agent's record gives
// it, before the session's record in memory is merged in: the tests check
// how the agent's history names an item the live chat showed.
func (m *Manager) AgentHistory(ctx context.Context, id string) ([]koewire.ChatItem, error) {
	return m.agentHistory(ctx, ids.Norm(id))
}
