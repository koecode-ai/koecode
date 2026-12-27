// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import "koecode.ai/engine/internal/ids"

// KoeMarks are session id's marks of the messages delivered on Koe's
// behalf, the oldest first.
func (m *Manager) KoeMarks(id string) []koeMark { return m.koeMarks.of(id) }

// RequestID is the request id of session id's open request toolUseID (""
// for the one shown), "none" when it is not open.
func (m *Manager) RequestID(id, toolUseID string) string {
	m.mu.Lock()
	l := m.live[ids.Norm(id)]
	m.mu.Unlock()
	if l == nil {
		return "none"
	}
	for _, p := range l.openRequests() {
		if toolUseID == "" || p.ToolUseID == toolUseID {
			return p.RequestID
		}
	}
	return "none"
}

// Creating reports whether a creation is between saving what it makes and
// publishing it: another one waits for it.
func (m *Manager) Creating() bool {
	if m.createMu.TryLock() {
		m.createMu.Unlock()
		return false
	}
	return true
}
