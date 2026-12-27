// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"errors"
	"fmt"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
)

// DismissAwaitingReply takes the session out of the «Needs you» inbox
// without a reply (dismiss_awaiting_reply). It reports whether the session
// was waiting; when it was, session_awaiting_reply without a date is
// published.
func (m *Manager) DismissAwaitingReply(id string) (bool, error) {
	return m.setAwaitingReply(ids.Norm(id), false)
}

// markAwaitingReply puts a session in «Needs you» when its agent ended a
// turn: not the orchestrator, and keeping the date of a session already
// waiting.
func (m *Manager) markAwaitingReply(id string) {
	if _, err := m.setAwaitingReply(id, true); err != nil && !errors.Is(err, ErrNotFound) {
		m.reportError(id, fmt.Errorf("awaiting reply: %w", err))
	}
}

// clearAwaitingReply takes a session out of «Needs you»: the user wrote to
// it, or its agent ended.
func (m *Manager) clearAwaitingReply(id string) {
	if _, err := m.setAwaitingReply(id, false); err != nil && !errors.Is(err, ErrNotFound) {
		m.reportError(id, fmt.Errorf("awaiting reply: %w", err))
	}
}

// setAwaitingReply sets (since now) or clears the session's
// awaiting_reply_since, saves it and changes its Session. It reports
// whether it changed.
func (m *Manager) setAwaitingReply(id string, waiting bool) (bool, error) {
	return m.UpdateSaved(id, func(r *Record) bool {
		switch {
		case !waiting && r.Session.AwaitingReplySince != nil:
			r.Session.AwaitingReplySince = nil
		case waiting && r.Session.AwaitingReplySince == nil && !r.Session.IsOrchestrator:
			ms := m.cfg.Now().UnixMilli()
			r.Session.AwaitingReplySince = &ms
		default:
			return false
		}
		return true
	})
}

// notHolding clears a held peer message: the user wrote or typed, a turn
// started, the message was delivered or the agent ended
// (provider.EvPeerMessageHeld).
func notHolding(x *liveExtras) { x.HoldingPeerMessage, x.HeldSignal = false, provider.SignalNone }
