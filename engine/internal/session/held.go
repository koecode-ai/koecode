// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
)

// Held items: what a session's own record keeps for the engine to send it
// before anything queued for it. The delivery queue (the messages service)
// pulls them (NextHeld, DeliverHeld) ahead of its own entries, one at a
// time, when the input gate lets it, in a fixed order:
//
//  1. a clear asked mid-turn (Record.PendingClear, RequestClear), run
//     through the manager's clear: no prompt, no turn;
//  2. that clear's handoff, the first message of the fresh conversation;
//  3. Koe's handoff after a change of its agent (Record.KoeHandoff);
//  4. the continuation after a change of mode (Record.PendingContinuation).
//
// Each stays in the record until it is done: a delivery once its agent
// acknowledged it, a clear once it ran. A delivery is marked in flight in
// the record (Record.HeldInFlight) while it is typed: one found so when
// the engine starts may have reached the agent, so it is reported and
// never typed again. A change of what a record holds raises the input
// gate's change signal, which tries the session's queue.

// HeldKind is a kind of held item.
type HeldKind string

// The held items, in the order they go.
const (
	HeldClear        HeldKind = "clear"
	HeldClearHandoff HeldKind = "clear_handoff"
	HeldKoeHandoff   HeldKind = "koe_handoff"
	HeldContinuation HeldKind = "continuation"
)

// PendingClear is a clear asked by the session's agent (clear_session),
// kept with its record until it ran and its handoff went.
type PendingClear struct {
	// Handoff is the first message of the fresh conversation, as its agent
	// reads it; "" for none.
	Handoff string `json:"handoff,omitempty"`
	// Cleared: the clear ran; the handoff is still to go.
	Cleared bool `json:"cleared,omitempty"`
}

// HeldInFlight is the held item whose delivery began: its kind and the
// message id it was typed under.
type HeldInFlight struct {
	Kind      HeldKind `json:"kind"`
	MessageID string   `json:"message_id"`
}

// ErrNoHeld: the held item asked for is not the session's next any more.
var ErrNoHeld = errors.New("session: that held item is not the next one")

// heldOf is r's next held item, in the order above.
func heldOf(r Record) (HeldKind, bool) {
	switch {
	case r.PendingClear != nil && !r.PendingClear.Cleared:
		return HeldClear, true
	case r.PendingClear != nil && r.PendingClear.Handoff != "":
		return HeldClearHandoff, true
	case r.Session.IsOrchestrator && r.KoeHandoff != nil:
		return HeldKoeHandoff, true
	case r.PendingContinuation:
		return HeldContinuation, true
	}
	return "", false
}

// clearHeld takes the held item kind out of r, done (or never to be typed
// again).
func clearHeld(r *Record, kind HeldKind) {
	switch kind {
	case HeldClear:
		if r.PendingClear != nil && !r.PendingClear.Cleared {
			r.PendingClear.Cleared = true
			if r.PendingClear.Handoff == "" {
				r.PendingClear = nil
			}
		}
	case HeldClearHandoff:
		// A newer clear asked meanwhile stays.
		if r.PendingClear != nil && r.PendingClear.Cleared {
			r.PendingClear = nil
		}
	case HeldKoeHandoff:
		r.KoeHandoff, r.KoeHandoffExcerpt = nil, nil
	case HeldContinuation:
		r.PendingContinuation = false
	}
}

// NextHeld is the item session id's record holds for its queue, the first
// in the order clear, clear's handoff, Koe's handoff, continuation; false
// when it holds none, or when one is in flight (its delivery settles it).
func (m *Manager) NextHeld(id string) (HeldKind, bool) {
	rec, ok := m.store.Session(ids.Norm(id))
	if !ok || rec.HeldInFlight != nil {
		return "", false
	}
	return heldOf(rec)
}

// RequestClear is clear_session: it keeps a clear of session id in its
// record, with handoff ("" for none) as the fresh conversation's first
// message, and runs it now when the session can take input (true: it
// cleared). Else the session's queue runs it on the gate's first «yes»: at
// the end of the turn that asked for it. A newer request replaces one
// still to run. The handoff of an earlier clear that ran and whose handoff
// has not gone yet is kept before the new one: its conversation never got
// it, and the new clear's conversation is its successor.
func (m *Manager) RequestClear(ctx context.Context, id, handoff string) (bool, error) {
	id = ids.Norm(id)
	carried := false
	if _, err := m.store.UpdateSession(id, func(r *Record) bool {
		next := &PendingClear{Handoff: handoff}
		if prev := r.PendingClear; prev != nil && prev.Cleared && prev.Handoff != "" &&
			(r.HeldInFlight == nil || r.HeldInFlight.Kind != HeldClearHandoff) {
			next.Handoff = strings.TrimSpace(prev.Handoff + "\n\n" + handoff)
			carried = true
		}
		r.PendingClear = next
		return true
	}); err != nil {
		return false, err
	}
	if carried {
		m.cfg.Log.Info("session: a new clear keeps the previous clear's handoff, not delivered yet", "session", id)
	}
	defer m.inputChanged(id)
	if !m.CanTakeInput(id).OK() {
		return false, nil
	}
	ran, err := m.runHeldClear(ctx, id)
	if errors.Is(err, ErrNoHeld) {
		// The session's queue ran it first: its outcome is this request's.
		m.mu.Lock()
		l := m.live[id]
		m.mu.Unlock()
		if l == nil {
			return false, ErrNotRunning
		}
		l.deliverMu.Lock()
		err = l.clearErr
		l.deliverMu.Unlock()
		return err == nil, err
	}
	return ran, err
}

// DeliverHeld sends session id's held item kind, still its next one
// (NextHeld; else ErrNoHeld). A clear runs through the manager's clear
// (Clear on a running session): no prompt, no turn, a context_cleared
// item and the usage reset. A handoff or the continuation is a delivery
// under messageID (DeliverMessage), marked in flight in the record
// from the moment the gates let it be typed (Delivery.Typing) until it is
// settled. The record is settled: a clear once it ran (one that failed is
// dropped, with its handoff, and told); a delivery once acknowledged, or
// once typed and not taken (logged, told, never typed again). Nothing sent
// (NotNow, ErrNotTyped: the drain before an exit held it) keeps it held and
// not in flight. When ctx ends after it was typed it stays in flight, and
// the next start reports it.
func (m *Manager) DeliverHeld(ctx context.Context, id string, kind HeldKind, messageID string) (NotNow, error) {
	id = ids.Norm(id)
	if kind == HeldClear {
		ran, err := m.runHeldClear(ctx, id)
		switch {
		case err != nil:
			return "", err
		case !ran:
			return notNowOf(m.CanTakeInput(id)), nil
		}
		return "", nil
	}
	rec, ok := m.store.Session(id)
	if !ok {
		return "", ErrNotFound
	}
	if next, ok := heldOf(rec); !ok || next != kind || rec.HeldInFlight != nil {
		return "", ErrNoHeld
	}
	d := Delivery{ID: messageID, Origin: provenance.App()}
	switch kind {
	case HeldClearHandoff:
		d.Text = rec.PendingClear.Handoff
	case HeldKoeHandoff:
		d.Text, d.Origin = m.koeHandoffText(ctx, rec), provenance.Digest()
	case HeldContinuation:
		d.Text = ContinuePrompt
	}
	if d.ID == "" {
		d.ID = ids.UUID()
	}
	// Marked in flight only once the gates let it be typed: an item the
	// drain before an exit held stays held, and the next start sends it.
	d.Typing = func() error {
		marked, err := m.store.UpdateSession(id, func(r *Record) bool {
			if next, ok := heldOf(*r); !ok || next != kind || r.HeldInFlight != nil {
				return false
			}
			r.HeldInFlight = &HeldInFlight{Kind: kind, MessageID: d.ID}
			return true
		})
		if err == nil && !marked {
			err = ErrNoHeld
		}
		return err
	}
	why, err := m.DeliverMessage(ctx, id, d)
	switch {
	case err == nil && why == "":
		m.settleHeld(id, kind, true)
		m.cfg.Log.Info("session: held message delivered", "session", id, "kind", string(kind), "message_id", d.ID,
			"chars", utf8.RuneCountInString(d.Text))
	case err == nil:
		m.settleHeld(id, kind, false)
	case errors.Is(err, ErrNotTyped):
		// Nothing typed (the engine stops, or the item is no longer the
		// next): it stays held, not in flight.
	case ctx.Err() != nil:
		// The engine stops after typing it: it stays in flight, and the
		// next start reports it.
	case errors.Is(err, ErrNotFound):
	default:
		m.settleHeld(id, kind, true)
		m.cfg.Log.Warn("session: held message not delivered; it is not typed again", "session", id, "kind", string(kind),
			"message_id", d.ID, "err", err)
		m.publishError(id, fmt.Errorf("the %s was not delivered and is not typed again: %w", heldName(kind), err))
	}
	return why, err
}

// runHeldClear runs session id's pending clear, when it still has one and
// can take input: true when it ran. One clear at a time with the session's
// deliveries (deliverMu). A clear that failed is dropped with its handoff,
// whose conversation never came; one whose session no longer runs stays.
func (m *Manager) runHeldClear(ctx context.Context, id string) (bool, error) {
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if l == nil {
		return false, nil
	}
	l.deliverMu.Lock()
	defer l.deliverMu.Unlock()
	rec, ok := m.store.Session(id)
	if !ok {
		return false, ErrNotFound
	}
	if next, ok := heldOf(rec); !ok || next != HeldClear {
		return false, ErrNoHeld
	}
	if !m.CanTakeInput(id).OK() {
		return false, nil
	}
	err := m.clear(ctx, id)
	if errors.Is(err, ErrNotRunning) || errors.Is(err, ErrNotFound) {
		return false, nil
	}
	l.clearErr = err
	if err != nil {
		m.cfg.Log.Warn("session: the pending clear failed; dropped with its handoff", "session", id, "err", err)
		_, _ = m.store.UpdateSession(id, func(r *Record) bool {
			r.PendingClear = nil
			return true
		})
		return false, err
	}
	if _, err := m.store.UpdateSession(id, func(r *Record) bool {
		clearHeld(r, HeldClear)
		return true
	}); err != nil {
		m.cfg.Log.Warn("session: the clear ran but its record was not updated", "session", id, "err", err)
	}
	return true, nil
}

// settleHeld ends the delivery of session id's held item kind: done takes
// it out of the record, else it stays held; either way it is no longer in
// flight.
func (m *Manager) settleHeld(id string, kind HeldKind, done bool) {
	if _, err := m.store.UpdateSession(id, func(r *Record) bool {
		if done {
			clearHeld(r, kind)
		}
		r.HeldInFlight = nil
		return true
	}); err != nil {
		m.cfg.Log.Warn("session: a held message was not settled in its record", "session", id, "kind", string(kind), "err", err)
	}
}

// dropHeldInFlight drops, at start, each held item whose delivery an
// earlier run began and never settled: it may have reached the agent, so
// it is never typed again. Each is logged and told to the clients.
func (m *Manager) dropHeldInFlight() {
	for _, r := range m.store.Sessions() {
		h := r.HeldInFlight
		if h == nil {
			continue
		}
		if _, err := m.store.UpdateSession(r.ID(), func(r *Record) bool {
			if r.HeldInFlight == nil {
				return false
			}
			clearHeld(r, r.HeldInFlight.Kind)
			r.HeldInFlight = nil
			return true
		}); err != nil {
			m.cfg.Log.Warn("session: a held message in flight at start was not dropped", "session", r.ID(), "err", err)
			continue
		}
		m.cfg.Log.Warn("session: a held message was being delivered when the engine stopped; it is not typed again",
			"session", r.ID(), "kind", string(h.Kind), "message_id", h.MessageID)
		m.publishError(r.ID(), fmt.Errorf("the %s was being delivered when the engine stopped; it is not typed again", heldName(h.Kind)))
	}
}

// heldName is how the notices name a held item.
func heldName(k HeldKind) string {
	switch k {
	case HeldClearHandoff:
		return "handoff of the cleared conversation"
	case HeldKoeHandoff:
		return "handoff of Koe's new agent"
	case HeldContinuation:
		return "continuation after the change of mode"
	}
	return "clear"
}
