// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

// KoeHandoffDone clears Koe's pending handoff, as its delivery does.
func (m *Manager) KoeHandoffDone(id string) error { return m.koeHandoffDone(id) }

// ExcerptForHandoff is the bounded end of a conversation's chat, for the
// handoff.
var ExcerptForHandoff = koeExcerpt

// Bounds of the handoff's excerpt.
const (
	KoeHandoffTurns        = koeHandoffTurns
	KoeHandoffTurnChars    = koeHandoffTurnChars
	KoeHandoffExcerptChars = koeHandoffExcerptChars
)
