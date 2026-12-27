// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"slices"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// OpenRequests are a session's open requests by id, oldest first, split by
// kind: what autonomy binds an inbox item to and checks it against. It is
// an engine-internal read of the session's queue, not part of KoeWire.
type OpenRequests struct {
	// Running: the session is not stopped.
	Running bool
	// Permissions are the agent's requests without a question.
	Permissions []string
	// Questions are the agent's questions and the engine's ask_user ones.
	Questions []string
	// Block is the key of the session's block (its attention event,
	// blocked:<reason>:<since>), "" when it is not blocked: an escalation
	// tied to a block closes when this key goes.
	Block string
}

// Has reports whether requestID is one of the open requests, of either kind.
func (o OpenRequests) Has(requestID string) bool {
	return slices.Contains(o.Permissions, requestID) || slices.Contains(o.Questions, requestID)
}

// OpenRequests reads the open requests of session id from its queue,
// under the session's lock, and its block; ok is false for a session that
// does not exist. A session that is not live has no open request.
func (m *Manager) OpenRequests(id string) (OpenRequests, bool) {
	snap, ok := m.Session(id)
	if !ok {
		return OpenRequests{}, false
	}
	out := OpenRequests{Running: snap.Status != koewire.SessionStatusStopped}
	if ev := AttentionEventOf(snap); ev.Kind == AttentionBlocked {
		out.Block = ev.Key
	}
	m.mu.Lock()
	l := m.live[ids.Norm(id)]
	m.mu.Unlock()
	if l == nil {
		return out, true
	}
	for _, p := range l.openRequests() {
		if p.Kind == PendingEngineQuestion || p.IsQuestion() {
			out.Questions = append(out.Questions, p.RequestID)
		} else {
			out.Permissions = append(out.Permissions, p.RequestID)
		}
	}
	return out, true
}
