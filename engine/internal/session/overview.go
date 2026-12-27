// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"errors"
	"fmt"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// What Koe's get_sessions_overview reads besides the Session: when each
// session was last used, and the chat the engine holds in memory for it.

// markActivity records that a prompt reached the session's agent at t (now
// when zero), kept on every prompt so the overview's last_activity is the
// last one.
func (m *Manager) markActivity(id string, t time.Time) {
	if t.IsZero() {
		t = m.cfg.Now()
	}
	t = t.UTC()
	if _, err := m.UpdateSaved(id, func(r *Record) bool {
		if !t.After(r.LastActivityAt) {
			return false
		}
		r.LastActivityAt = t
		return true
	}); err != nil && !errors.Is(err, ErrNotFound) {
		m.reportError(id, fmt.Errorf("last activity: %w", err))
	}
}

// LastActivities are the sessions' last activity by id (lower case), for
// the sessions that have had one.
func (m *Manager) LastActivities() map[string]time.Time {
	out := map[string]time.Time{}
	for _, r := range m.store.Sessions() {
		if !r.LastActivityAt.IsZero() {
			out[ids.Norm(r.ID())] = r.LastActivityAt
		}
	}
	return out
}

// RecentChat is the part of the session's chat the engine holds in memory
// (what arrived since it launched, up to the chat limit), oldest first.
// Unlike ChatHistory it never reads the agent's record.
func (m *Manager) RecentChat(id string) []koewire.ChatItem {
	items, _ := m.chat.snapshot(ids.Norm(id))
	return items
}
