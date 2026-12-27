// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// sentMemory is how long Deliver remembers a message_id it took, so the
// same message sent again (a client resending its queue after a
// reconnection) is not typed twice.
const sentMemory = time.Hour

// sendCall is a message_id Deliver took: done closes once it is accepted
// or refused (err).
type sendCall struct {
	done chan struct{}
	err  error
	at   time.Time
}

// Deliver is session.send: SendPrompt, starting first, continuing its
// conversation, a saved session that is not running. That one, and one still
// starting, answers once its agent is launched and gets the prompt typed once
// the agent says it runs (startThen), so the client is not held while the
// agent comes up; a prompt that cannot be typed then says so in the chat.
// Idempotent by MessageID: the same message again waits for the first one
// and answers as it did, without typing it twice; one refused, or not
// typed, can be sent again. It goes through the turn gate (Config.Gate):
// while the engine drains before an exit it is held, unanswered, until
// the drain is abandoned or p.Hold (its client) ends.
func (m *Manager) Deliver(ctx context.Context, id string, p Prompt) error {
	id = ids.Norm(id)
	if err := validateImages(p.Images); err != nil {
		return err
	}
	if p.MessageID == "" {
		return m.gatedDeliver(ctx, id, p, nil)
	}
	key := id + "\x00" + p.MessageID
	now := m.cfg.Now()
	m.sendMu.Lock()
	if m.sent == nil {
		m.sent = map[string]*sendCall{}
	}
	for k, c := range m.sent {
		if now.Sub(c.at) > sentMemory {
			delete(m.sent, k)
		}
	}
	if c, ok := m.sent[key]; ok {
		m.sendMu.Unlock()
		select {
		case <-c.done:
			return c.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c := &sendCall{done: make(chan struct{}), at: now}
	m.sent[key] = c
	m.sendMu.Unlock()
	forget := func() {
		m.sendMu.Lock()
		if m.sent[key] == c {
			delete(m.sent, key)
		}
		m.sendMu.Unlock()
	}
	c.err = m.gatedDeliver(ctx, id, p, forget)
	if c.err != nil {
		forget()
	}
	close(c.done)
	return c.err
}

// gatedDeliver types p into the session through the turn gate, starting
// it first when it is not running (startThen); notTyped runs if the typing
// in the background fails. The call holds its admission until it answers:
// a session it starts is not started during a drain. The typing in the
// background, after the answer, enters the gate again (SendPrompt).
func (m *Manager) gatedDeliver(ctx context.Context, id string, p Prompt, notTyped func()) error {
	release, err := m.enterGate(ctx, p.Hold)
	if err != nil {
		return err
	}
	defer release()
	now := func(ctx context.Context) error { return m.sendPromptTo(ctx, id, p) }
	// Answered by then: its client going away no longer drops it.
	bg := p
	bg.Hold = nil
	later := func(ctx context.Context) error {
		err := m.SendPrompt(ctx, id, bg)
		if err != nil && len(bg.Images) > 0 {
			// The device already removed this message from its outbox.
			// Keep the original text even when there are no stored bytes.
			reason, ok := ImageFailure(err)
			if !ok {
				reason = texts.AgentError(err.Error())
			}
			it := chatItem(id, bg.MessageID, koewire.ChatItemKindUser, time.Time{})
			it.User = &koewire.ChatUser{Text: bg.Text, Voice: bg.Voice, DeviceName: koewire.OptString(bg.DeviceName), Delivery: koewire.ChatUserDeliveryDiscarded}
			if prev, found := m.chat.item(id, bg.MessageID); found && prev.User != nil {
				it.User.Images = prev.User.Images
			}
			failure := chatItem(id, ids.UUID(), koewire.ChatItemKindError, time.Time{})
			failure.Error = &koewire.ChatError{Message: reason}
			m.publishChat(it)
			m.publishChat(failure)
			m.markNotDelivered(id)
			m.reproject(id)
			if ok {
				m.publishError(id, err)
			}
		}
		return err
	}
	return m.startThen(ctx, id, now, later, notTyped)
}

// startThen runs do on the session. A saved session that is not running is
// started first, continuing its conversation; then, as for a session still
// starting, the call answers once its agent is launched and later runs in
// the background once the agent says it runs (the input gate no longer
// holds it for its start: HoldStarting), and failed runs if it fails.
// Typed before, a prompt opened no turn (the state machine refuses it
// while starting) and the CLI, still mounting its prompt, dropped it. The
// wait ends on the input change signal, never on a clock: a start that
// fails, or a stop, ends it too, and later then reports it.
func (m *Manager) startThen(ctx context.Context, id string, do, later func(context.Context) error, failed func()) error {
	if !m.CanTakeInput(id).Has(HoldStarting) {
		err := do(ctx)
		if !errors.Is(err, ErrNotRunning) {
			return err
		}
		if err := m.Resume(ctx, id); err != nil && !errors.Is(err, ErrRunning) {
			return err
		}
	}
	if _, err := m.running(ctx, id); err != nil {
		return err
	}
	// The work outlives the call, which has answered by then.
	bg := context.WithoutCancel(ctx)
	go func() {
		started := func(h InputHolds) bool { return !h.Has(HoldStarting) }
		if _, err := m.WaitInput(bg, id, started); err != nil {
			return // bg never ends
		}
		if err := later(bg); err != nil && failed != nil {
			failed()
		}
	}()
	return nil
}

func (m *Manager) markNotDelivered(id string) {
	if err := m.putBlock(id, Block{Reason: koewire.SessionBlockReasonMessageNotDelivered, Signal: provider.SignalEngine}); err != nil {
		m.cfg.Log.Warn("prompt not typed: block not saved", "session", id, "err", err)
	}
}
