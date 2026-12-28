// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
)

// TurnOpening is what opened a session's current turn: the origin of
// the prompt that opened it, and whether something that is not the user's
// reached the session within it. record_user_answer, Koe's sends and the
// plan actions use it, since only the user's own turn may do them.
type TurnOpening struct {
	// Origin is the provenance of the prompt that opened the turn; Kind ""
	// when the engine did not type it.
	Origin provenance.Origin
	// Mixed: within the turn a message arrived from another session, from
	// the app ([KoeCode], a digest) or from a background task.
	Mixed bool
	// At is when the turn opened.
	At time.Time
}

// ByUser reports whether the turn counts as opened by the user: a device's
// prompt opened it and nothing else spoke within it.
func (t TurnOpening) ByUser() bool { return t.Origin.Kind == provenance.KindDevice && !t.Mixed }

// ByUserForFootprint reports whether the turn counts as opened by the
// user for Koe's footprint only (footprint.go): a prompt of the user's
// (FootprintUserOrigin: a device's or a local one) opened it and nothing
// else spoke within it. Koe may write to a session the user took from it
// only in such a turn.
func (t TurnOpening) ByUserForFootprint() bool { return FootprintUserOrigin(t.Origin) && !t.Mixed }

// TurnOpening is what opened the session's current (or last) turn, read
// from its turn record; false when the session is not running or no turn
// opened since its agent started.
func (m *Manager) TurnOpening(sessionID string) (TurnOpening, bool) {
	m.mu.Lock()
	l := m.live[ids.Norm(sessionID)]
	m.mu.Unlock()
	if l == nil {
		return TurnOpening{}, false
	}
	_, t := l.turnState()
	if t.At.IsZero() {
		return TurnOpening{}, false
	}
	return TurnOpening{Origin: t.Provenance, Mixed: t.Mixed, At: t.At}, true
}

// promptAccepted is the provenance host's Accepted: the agent accepted a
// prompt, of the entry's origin when the engine typed it (ok). The opening
// input that reports the prompt takes it (liveSession.takeAccepted). A
// prompt of the user's takes the session from Koe (userWrote).
func (m *Manager) promptAccepted(sessionID, text string, e provenance.Entry, ok bool) {
	var o provenance.Origin
	if ok {
		o = e.Origin
	}
	m.mu.Lock()
	l := m.live[ids.Norm(sessionID)]
	m.mu.Unlock()
	if l == nil {
		return
	}
	if ok && e.DraftSeparator != "" {
		m.resolveDraft(l.id, e.ID, true)
	}
	l.noteAccepted(text, o)
	l.mu.Lock()
	l.lastPrompt = &LastPrompt{Voice: ok && e.Voice, Origin: o}
	l.mu.Unlock()
	if ok {
		m.userWrote(l.id, e.Origin)
	}
}
