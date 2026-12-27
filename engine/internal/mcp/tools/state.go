// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"fmt"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// A session's state as every session tool gives it: the classifier's
// fields (session.Classify, written into the Session by the session
// layer), never a reading of its own of the activity, the pending request
// or the dialogs.

// addState adds to d the four state fields of s: state, waiting_for (kind
// and signal while it waits for the user; a block's reason when the engine
// knows it for certain, and when the agent said it can be used again),
// waiting_since (since that wait began) and queued_messages.
func addState(d map[string]any, s koewire.Session) {
	d["state"] = session.StateName(s)
	if w := session.WaitingFor(s); w != nil {
		wait := map[string]any{"kind": string(w.Kind), "signal": string(w.Signal)}
		if w.Reason != nil {
			wait["reason"] = string(*w.Reason)
		}
		if w.RetryAt != nil {
			wait["retry_at"] = isoTime(*w.RetryAt)
		}
		d["waiting_for"] = wait
		if s.WaitingSince != nil {
			d["waiting_since"] = isoTime(*s.WaitingSince)
		}
	}
	d["queued_messages"] = queuedOf(s)
}

// queuedOf is how many messages wait in s's queue.
func queuedOf(s koewire.Session) int64 {
	if s.QueuedMessages == nil {
		return 0
	}
	return *s.QueuedMessages
}

// stateWords is s's state in words, for an agent: «idle», or «waiting
// for the user (the answer to a question; reported by the agent's hook)».
func stateWords(s koewire.Session) string {
	state := session.StateName(s)
	w := session.WaitingFor(s)
	if w == nil {
		return state
	}
	return fmt.Sprintf("%s (%s; %s)", state, waitWords(w), signalWords(w.Signal))
}

// waitWords says what a session waiting for the user waits for: a
// question, a permission, or a block with its reason when the engine
// knows it.
func waitWords(w *koewire.SessionWait) string {
	switch w.Kind {
	case koewire.SessionWaitKindQuestion:
		return "the user's answer to a question"
	case koewire.SessionWaitKindPermission:
		return "the user's permission for a tool or a message"
	}
	if w.Reason == nil {
		return "the user: it is blocked and cannot go on alone"
	}
	return "the user: " + blockReasonWords(*w.Reason)
}

// blockReasonWords says why a session is blocked.
func blockReasonWords(r koewire.SessionBlockReason) string {
	switch r {
	case koewire.SessionBlockReasonStartupDialog:
		return "its agent asks something in its terminal before it starts (such as trusting the folder)"
	case koewire.SessionBlockReasonAgentDialog:
		return "its agent shows a dialog in its terminal"
	case koewire.SessionBlockReasonUsageLimit:
		return "its agent ran out of credits or hit a usage limit"
	case koewire.SessionBlockReasonCredentials:
		return "its agent's credentials failed (it needs a new login or key)"
	case koewire.SessionBlockReasonService:
		return "its agent's service failed"
	case koewire.SessionBlockReasonAgentExited:
		return "its agent ended on its own"
	case koewire.SessionBlockReasonMessageNotDelivered:
		return "a message to it was not delivered"
	case koewire.SessionBlockReasonAutoModeDenied:
		return "the automatic mode denied an action of its agent"
	case koewire.SessionBlockReasonPlanNeedsAttention:
		return "a plan of it needs something"
	}
	return "it is blocked (" + string(r) + ")"
}

// signalWords says where a wait was learned of: only a terminal one is a
// reading of the screen, and is not firm.
func signalWords(s koewire.WaitSignal) string {
	switch s {
	case koewire.WaitSignalHook:
		return "reported by the agent's hook"
	case koewire.WaitSignalProtocol:
		return "reported by the agent's protocol"
	case koewire.WaitSignalEngine:
		return "known by the engine"
	}
	return "read from its terminal's screen, not reported by the agent"
}

// addFootprint adds, for Koe, who looks after s (Session.koe_footprint):
// `koe` when Koe does, `taken_by_user` when the user took it from Koe;
// absent when the user does.
func addFootprint(d map[string]any, s koewire.Session) {
	if s.KoeFootprint != nil {
		d["koe_footprint"] = string(*s.KoeFootprint)
	}
}
