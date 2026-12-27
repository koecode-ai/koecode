// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"errors"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// A message typed into the terminal that the agent gives no sign of at all
// (its text stayed in the input box): once it is reported as not delivered,
// the session does not say it works, and the next message goes.
func TestUnacknowledgedMessageHoldsNothing(t *testing.T) {
	f := newGateFixture(t, true, true)
	f.p.silent = true
	res := f.deliverAsync(plainDelivery("M1"))
	f.typedCount(t, 1)
	testutil.Eventually(t, "the deadline armed", 5*time.Second, func() bool { return f.timers.armed(session.DeliverTimeout) == 1 })
	f.timers.fire(session.DeliverTimeout)
	if r := result(t, res); !errors.Is(r.err, session.ErrNotAcknowledged) {
		t.Fatalf("deliver = %q, %v; want not acknowledged", r.notNow, r.err)
	}
	if s, _ := f.m.Session(f.id); stateOf(s) != koewire.SessionStateIdle {
		t.Errorf("the session is %v, want idle", stateOf(s))
	}
	if h := f.m.CanTakeInput(f.id); !h.OK() {
		t.Errorf("the next message waits for %q", h)
	}
}

// unacknowledged delivers M1 to f's session, whose agent gives no sign of
// it, until it is given up on; the input box then holds its text.
func (f *gateFixture) unacknowledged(t *testing.T) {
	t.Helper()
	f.p.silent = true
	res := f.deliverAsync(plainDelivery("M1"))
	f.typedCount(t, 1)
	testutil.Eventually(t, "the deadline armed", 5*time.Second, func() bool { return f.timers.armed(session.DeliverTimeout) == 1 })
	f.timers.fire(session.DeliverTimeout)
	if r := result(t, res); !errors.Is(r.err, session.ErrNotAcknowledged) {
		t.Fatalf("deliver = %q, %v; want not acknowledged", r.notNow, r.err)
	}
	f.p.session(f.id).holding("[KoeCode] plan done")
}

// The agent takes late a message reported as not delivered (its
// UserPromptSubmit, after the deadline, with no sign before): the session
// works on it, as a background turn still, until that turn ends.
func TestUnacknowledgedMessageTakenLate(t *testing.T) {
	f := newGateFixture(t, true, true)
	turns := watchTurns(t, f.m, f.id)
	f.unacknowledged(t)
	if e := turns.next(t); e.End != session.TurnEndUnacknowledged || len(e.MessageIDs) != 0 || e.PromptID != "M1" {
		t.Fatalf("signal of the turn given up on: %+v", e)
	}

	f.p.session(f.id).holding("")
	f.emit(provider.Event{Kind: provider.EvProcessingStarted, MessageID: "M1", Text: "[KoeCode] plan done"})
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "M1", Text: "[KoeCode] plan done"})
	f.wait(t, session.HoldTurn)
	if s, _ := f.m.Session(f.id); stateOf(s) != koewire.SessionStateWorking || s.TurnOrigin == nil || *s.TurnOrigin != koewire.TurnOriginBackground {
		t.Errorf("the session is %v, turn of %v; want working on a background turn", stateOf(s), s.TurnOrigin)
	}
	f.notBlocked(t, "taken late")
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	if e := turns.next(t); e.Outcome != session.OutcomeFinished || len(e.MessageIDs) != 1 || e.MessageIDs[0] != "M1" {
		t.Fatalf("signal of the late turn: %+v", e)
	}
	f.wait(t, 0)
}

// The text of an unacknowledged message in the input box holds nothing,
// and the agent's provider is told it is the engine's before the next
// message is typed. Once the agent took a prompt, what the box holds is the
// user's again.
func TestUnacknowledgedTextIsNoDraft(t *testing.T) {
	f := newGateFixture(t, true, true)
	f.unacknowledged(t)
	s := f.p.session(f.id)
	if h := f.m.CanTakeInput(f.id); !h.OK() {
		t.Fatalf("the message's own text holds the next one: %q", h)
	}
	f.p.silent = false
	if notNow, err := f.m.DeliverMessage(t.Context(), f.id, plainDelivery("M2")); err != nil || notNow != "" {
		t.Fatalf("the next message = %q, %v", notNow, err)
	}
	if n := s.discarded(); n != 1 {
		t.Fatalf("the box was told to hold the engine's text %d times, want once", n)
	}
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	s.holding("un borrador")
	f.wait(t, session.HoldInputBox)
}

// A line the user typed in the terminal after the unacknowledged text is a
// draft: the engine's next message waits, and a prompt of the user's from
// an app does not make the box be emptied.
func TestDraftAfterUnacknowledgedTextIsKept(t *testing.T) {
	f := newGateFixture(t, true, true)
	f.unacknowledged(t)
	f.m.TerminalInput(f.id, term.SlotAgent, provenance.Device("d1", "iPhone"), []byte("mi borrador"))
	f.timers.fire(session.RecentTyping)
	f.wait(t, session.HoldInputBox)
	if notNow, err := f.m.DeliverMessage(t.Context(), f.id, plainDelivery("M2")); err != nil || notNow != session.NotNowTyping {
		t.Fatalf("a message over the draft = %q, %v; want it to wait", notNow, err)
	}
	if err := f.m.SendPrompt(t.Context(), f.id, session.Prompt{Text: "del usuario", MessageID: "U1"}); err != nil {
		t.Fatal(err)
	}
	if n := f.p.session(f.id).discarded(); n != 0 {
		t.Fatalf("the user's draft was given for the engine's text (%d times)", n)
	}
}

// A message whose typing failed with part of it in the box leaves the
// engine's text there too: the next one goes, and the provider is told.
func TestPartOfAMessageLeftInTheBoxHoldsNothing(t *testing.T) {
	f := newGateFixture(t, true, true)
	s := f.p.session(f.id)
	failed := errors.New("the terminal went away")
	s.mu.Lock()
	s.sendErr = &provider.PromptLeftError{Err: failed}
	s.mu.Unlock()
	if _, err := f.m.DeliverMessage(t.Context(), f.id, plainDelivery("M1")); !errors.Is(err, failed) {
		t.Fatalf("deliver = %v", err)
	}
	s.holding("[KoeCode] pl")
	s.mu.Lock()
	s.sendErr = nil
	s.mu.Unlock()
	if notNow, err := f.m.DeliverMessage(t.Context(), f.id, plainDelivery("M2")); err != nil || notNow != "" {
		t.Fatalf("the next message = %q, %v", notNow, err)
	}
	if n := s.discarded(); n != 1 {
		t.Fatalf("the box was told to hold the engine's text %d times, want once", n)
	}
}
