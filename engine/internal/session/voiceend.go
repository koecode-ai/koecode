// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// LastPrompt is the last prompt a session's agent accepted, as the engine
// recorded it when it typed it (provenance.Entry): what the tool
// end_voice_mode decides on. Nothing of it is read from the prompt's text.
type LastPrompt struct {
	// Voice: it was spoken (session.send with voice). False for a prompt
	// the engine did not type.
	Voice bool
	// Origin is who sent it; Kind "" when the engine did not type it. A
	// spoken prompt's DeviceID is the identity of the client that sent it
	// (its paired device, or its connection for a local app).
	Origin provenance.Origin
}

// LastPrompt is the last prompt the session's agent accepted; false when
// the session is not running or its agent accepted none since it started.
func (m *Manager) LastPrompt(sessionID string) (LastPrompt, bool) {
	m.mu.Lock()
	l := m.live[ids.Norm(sessionID)]
	m.mu.Unlock()
	if l == nil {
		return LastPrompt{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.lastPrompt == nil {
		return LastPrompt{}, false
	}
	return *l.lastPrompt, true
}

// MaxVoiceEndReason is the most runes of an agent's reason the chat line
// of VoiceEndedByAgent keeps.
const MaxVoiceEndReason = 200

// VoiceEndedByAgent writes in the session's chat that its agent turned
// voice mode off, with its reason on one line (ChatStatusCode voice_ended):
// every client that shows the chat reads the same line. It reports whether
// the session is running.
func (m *Manager) VoiceEndedByAgent(sessionID, reason string) bool {
	m.mu.Lock()
	l := m.live[ids.Norm(sessionID)]
	m.mu.Unlock()
	if l == nil {
		return false
	}
	msg := texts.ChatVoiceEndedByAgent(ids.ClipWithin(strings.Join(strings.Fields(reason), " "), MaxVoiceEndReason))
	line := l.status(koewire.ChatStatusCodeVoiceEnded, msg.Text, m.cfg.Now())
	line.Status.Message = &msg
	l.apply(Input{}, nil, line)
	return true
}
