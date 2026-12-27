// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// NotNowUnfit: the message cannot go into a turn of the session's agent
// (provider.ErrInTurnUnfit): it waits for the turn's end.
const NotNowUnfit NotNow = "unfit"

// holdsInTurn are the reasons a message may go into the running turn
// with: the turn itself, and the user's use of the agent's input box, which
// a message that never goes through the terminal does not touch.
const holdsInTurn = HoldTurn | HoldsUserTyping

// AdmitsInTurn reports whether h lets the engine's message go into the
// turn the session runs now: the turn runs and nothing else holds but the
// user's typing. A session waiting for the user (a question, a permission,
// a dialog, a peer message to approve), compacting, cancelling or in a
// voice exchange takes nothing, as when it is idle.
func (h InputHolds) AdmitsInTurn() bool { return h.Has(HoldTurn) && h&^holdsInTurn == 0 }

// InTurnMode is when session id takes the engine's messages inside the
// turn it runs (provider.InTurnSender), 0 when it does not now: it runs no
// turn, its agent has no way into one, or it is Koe, whose wakes wait for
// it to be free.
func (m *Manager) InTurnMode(id string) provider.InTurnMode {
	id = ids.Norm(id)
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if l == nil {
		return 0
	}
	select {
	case <-l.ready:
		if l.startErr != nil {
			return 0
		}
	default:
		return 0
	}
	s, ok := l.ps.(provider.InTurnSender)
	if !ok {
		return 0
	}
	if snap, _ := m.Session(id); snap.IsOrchestrator {
		return 0
	}
	if !l.turnRuns() {
		return 0
	}
	return s.InTurn()
}

// turnRuns reports whether the session's turn is open and runs: working,
// waiting for the user within it, or compacting; not cancelled.
func (l *liveSession) turnRuns() bool {
	st, t := l.turnState()
	switch st {
	case StateProcessing, StateAwaitingPermission, StateCompacting:
		return t.Open
	}
	return false
}

// DeliverInTurn is DeliverMessage into the turn session id runs, through
// its agent's way in (provider.InTurnSender), never as a turn of its own:
// the delivery the queue makes while the session works. It sends nothing,
// and answers why (NotNowBusy), when the session runs no turn its agent
// can take it in; NotNowUnfit when the agent can never take this message
// in a turn. Otherwise it waits for the agent to take it (at once, or at
// the turn's next safe point), as long as the turn runs and ctx lasts: the
// turn's end, a cancel or the session's stop ends the wait with nothing
// sent (NotNowBusy, or NotNowStopped).
//
// The message goes only when the session's input gate admits it in the
// turn (InputHolds.AdmitsInTurn), checked by the agent's provider right
// before it goes; then Delivery.Typing runs. It is the engine's own,
// recorded with its provenance and shown as a peer item, as with
// DeliverMessage, and the open turn lists it among its prompts. It answers
// "" once the agent acknowledged it (EvPromptAbsorbed or
// EvPromptSubmitted); a *DeliveryError when it went and the agent did not
// take it. It opens no turn, so it does not go through the turn gate.
func (m *Manager) DeliverInTurn(ctx context.Context, id string, d Delivery) (NotNow, error) {
	id = ids.Norm(id)
	if strings.TrimSpace(d.Text) == "" {
		return "", errors.New("session: empty message")
	}
	if d.User || !provenance.FromApp(d.Origin) {
		return "", errors.New("session: an in-turn delivery is the engine's own message")
	}
	snap, ok := m.Session(id)
	if !ok {
		return "", ErrNotFound
	}
	if d.ID == "" {
		d.ID = ids.UUID()
	}
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if l == nil {
		return NotNowStopped, nil
	}
	// The wait lasts while the turn runs: watched before it is checked, so
	// an end in between is not missed.
	turnCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopWatch := m.WatchInput(func(sid string) {
		if sid == id && !l.turnRuns() {
			cancel()
		}
	})
	defer stopWatch()
	go func() {
		select {
		case <-l.stopped:
			cancel()
		case <-turnCtx.Done():
		}
	}()
	if m.InTurnMode(id) == 0 {
		return NotNowBusy, nil
	}
	sender := l.ps.(provider.InTurnSender)
	text := deliveredBody(d)
	if d.Origin.Kind == provenance.KindSession && typesPrompts(snap) {
		// As when it is typed: its history shows the sender.
		text = provenance.SessionMarked(d.Origin.SenderName, text)
	}
	entry := m.prov.Record(id, text, provenance.Entry{Origin: d.Origin, MessageID: d.ID, Kept: true})
	l.addOwn(d.ID)
	ack, forget := l.awaitAck(d.ID)
	defer forget()
	var admitted atomic.Bool
	var typingErr error
	admit := func() error {
		if h := m.CanTakeInput(id); !h.AdmitsInTurn() {
			return provider.ErrNotAdmitted
		}
		if d.Typing != nil {
			if err := d.Typing(); err != nil {
				typingErr = err
				return err
			}
		}
		admitted.Store(true)
		return nil
	}
	m.cfg.Log.Info("message waits for the turn", "session", id, "origin", string(d.Origin.Kind), "message_id", d.ID)
	at := m.cfg.Now()
	err := sender.SendInTurn(turnCtx, provider.Prompt{Text: text, MessageID: d.ID, ID: entry.ID}, admit)
	if err != nil {
		m.prov.Drop(entry)
		if admitted.Load() {
			// Its provenance may have been taken for a turn that refused it:
			// no later prompt takes it.
			l.takeAccepted(text)
		}
		return m.inTurnNotSent(ctx, l, d.ID, err, admitted.Load(), typingErr)
	}
	m.cfg.Log.Info("message delivered in the turn", "session", id, "origin", string(d.Origin.Kind), "message_id", d.ID)
	it := l.item(d.ID, koewire.ChatItemKindPeer, at)
	it.Peer = peerOf(d.ID, d)
	m.publishChat(it)
	if err := m.awaitDelivered(ctx, l, d.ID, ack); err != nil {
		return "", err
	}
	if d.Origin.Kind == provenance.KindKoe {
		// Delivered on Koe's behalf, as by DeliverMessage: its mark, for
		// the history.
		m.recordKoeDelivery(l, d.ID)
	}
	return "", nil
}

// inTurnNotSent is DeliverInTurn's answer for err, its provider's: nothing
// reached the agent, but when the message went (admitted) and the provider
// cannot tell it did not (a broken connection).
func (m *Manager) inTurnNotSent(ctx context.Context, l *liveSession, messageID string, err error, admitted bool, typingErr error) (NotNow, error) {
	select {
	case <-l.stopped:
		if !admitted {
			return NotNowStopped, nil
		}
	default:
	}
	switch {
	case typingErr != nil:
		return "", fmt.Errorf("%w: %w", ErrNotTyped, typingErr)
	case errors.Is(err, provider.ErrInTurnUnfit):
		return NotNowUnfit, nil
	case errors.Is(err, provider.ErrNoTurn), errors.Is(err, provider.ErrNotAdmitted):
		return NotNowBusy, nil
	case ctx.Err() != nil:
		return "", fmt.Errorf("%w: %w", ErrNotTyped, ctx.Err())
	case errors.Is(err, context.Canceled):
		// The turn ended, or the session stopped, before a safe point.
		return NotNowBusy, nil
	case !admitted:
		m.cfg.Log.Warn("message not sent in the turn", "session", l.id, "message_id", messageID, "err", err)
		return NotNowBusy, nil
	}
	m.cfg.Log.Warn("message lost in the turn", "session", l.id, "message_id", messageID, "err", err)
	return "", m.notDelivered(l, messageID, ErrPromptNotSent)
}
