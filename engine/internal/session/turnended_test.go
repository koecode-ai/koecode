// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// turnSignals collects the turn-ended signals of one session.
type turnSignals chan session.TurnEnded

func watchTurns(t *testing.T, m *session.Manager, id string) turnSignals {
	t.Helper()
	ch := make(turnSignals, 16)
	cancel := m.WatchTurns(func(e session.TurnEnded) {
		if e.SessionID == id {
			ch <- e
		}
	})
	t.Cleanup(cancel)
	return ch
}

// next is the next signal, which must come within a few seconds.
func (c turnSignals) next(t *testing.T) session.TurnEnded {
	t.Helper()
	select {
	case e := <-c:
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("no turn-ended signal")
	}
	return session.TurnEnded{}
}

// none checks that no other signal came.
func (c turnSignals) none(t *testing.T) {
	t.Helper()
	select {
	case e := <-c:
		t.Fatalf("one more turn-ended signal: %+v", e)
	default:
	}
}

type deliverResult struct {
	notNow session.NotNow
	err    error
}

// deliverAsync starts DeliverMessage of d to the fixture's session.
func (f *gateFixture) deliverAsync(d session.Delivery) <-chan deliverResult {
	out := make(chan deliverResult, 1)
	go func() {
		notNow, err := f.m.DeliverMessage(context.Background(), f.id, d)
		out <- deliverResult{notNow, err}
	}()
	return out
}

// typedCount waits until the stub got n prompts.
func (f *gateFixture) typedCount(t *testing.T, n int) {
	t.Helper()
	testutil.Eventually(t, "the message typed", 5*time.Second, func() bool {
		s := f.p.session(f.id)
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.prompts) == n
	})
}

func result(t *testing.T, ch <-chan deliverResult) deliverResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("DeliverMessage did not answer")
	}
	return deliverResult{}
}

func pendingResult(t *testing.T, ch <-chan deliverResult) {
	t.Helper()
	select {
	case r := <-ch:
		t.Fatalf("DeliverMessage answered before the agent's acknowledgement: %q, %v", r.notNow, r.err)
	default:
	}
}

func plainDelivery(id string) session.Delivery {
	return session.Delivery{ID: id, Text: "[KoeCode] plan done", Origin: provenance.Plan("p")}
}

// DeliverMessage answers «delivered» on the agent's acknowledgement of
// the message, by its id, and not before: typing it is not enough. At that
// moment the turn record is open for that id, which the input gate reads
// live, so it already says no, whatever the published activity says yet.
// The peer item has the delivery's id. No clock moves.
func TestDeliverMessageAnswersOnTheAgentsAcknowledgement(t *testing.T) {
	f := newGateFixture(t, false, true)
	f.p.silent = true
	turns := watchTurns(t, f.m, f.id)
	res := f.deliverAsync(plainDelivery("M1"))
	f.typedCount(t, 1)
	pendingResult(t, res)
	// The agent reports another prompt taken: not this one's.
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "OTHER", Text: "x"})
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "M1", Text: "[KoeCode] plan done"})
	if r := result(t, res); r.err != nil || r.notNow != "" {
		t.Fatalf("deliver = %q, %v", r.notNow, r.err)
	}
	if h := f.m.CanTakeInput(f.id); !h.Has(session.HoldTurn) {
		t.Fatalf("the gate holds %q once delivered, want a turn", h)
	}
	page, err := f.m.ChatHistory(context.Background(), f.id, "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(page.Items, func(it koewire.ChatItem) bool { return it.ID == "M1" && it.Kind == koewire.ChatItemKindPeer }) {
		t.Fatalf("no peer item M1 in %+v", page.Items)
	}
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	e := turns.next(t)
	if !slices.Contains(e.MessageIDs, "M1") || e.Outcome != session.OutcomeFinished || e.Origin != koewire.TurnOriginBackground {
		t.Fatalf("signal %+v", e)
	}
	turns.none(t)
}

// The acknowledgement's deadline (DeliverTimeout) passes with no sign of
// the agent: the call fails, distinctly, and nothing is typed again. The
// agent then takes the message late: its turn keeps the gate closed (a
// second message is not sent into it) until that turn ends, whose signal
// carries the message's id.
func TestDeliverMessageDeadlineNeverRetypes(t *testing.T) {
	f := newGateFixture(t, false, true)
	f.p.silent = true
	turns := watchTurns(t, f.m, f.id)
	res := f.deliverAsync(plainDelivery("M1"))
	f.typedCount(t, 1)
	testutil.Eventually(t, "the deadline armed", 5*time.Second, func() bool { return f.timers.armed(session.DeliverTimeout) == 1 })
	pendingResult(t, res)
	f.timers.fire(session.DeliverTimeout)
	r := result(t, res)
	var de *session.DeliveryError
	if !errors.Is(r.err, session.ErrNotAcknowledged) || !errors.As(r.err, &de) || de.MessageID != "M1" {
		t.Fatalf("deliver = %q, %v; want not acknowledged for M1", r.notNow, r.err)
	}
	if h := f.m.CanTakeInput(f.id); !h.Has(session.HoldTurn) {
		t.Fatalf("after the deadline the gate holds %q, want the message's turn", h)
	}
	// It arrives late.
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "M1", Text: "[KoeCode] plan done"})
	if notNow, err := f.m.DeliverMessage(context.Background(), f.id, plainDelivery("M2")); err != nil || notNow != session.NotNowBusy {
		t.Fatalf("a second message during the late turn = %q, %v", notNow, err)
	}
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	e := turns.next(t)
	if !slices.Equal(e.MessageIDs, []string{"M1"}) || e.Outcome != session.OutcomeFinished {
		t.Fatalf("signal %+v", e)
	}
	f.wait(t, 0)
	s := f.p.session(f.id)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.prompts) != 1 {
		t.Fatalf("typed %q, want the message once", s.prompts)
	}
}

// The wait for the acknowledgement also ends on the agent's own signals
// that the message did not reach it, each with its reason: the prompt not
// sent, its turn dropped unread, the session stopping.
func TestDeliverMessageNotTakenReasons(t *testing.T) {
	for name, tc := range map[string]struct {
		do   func(f *gateFixture)
		want error
	}{
		"not sent": {func(f *gateFixture) {
			f.emit(provider.Event{Kind: provider.EvPromptFailed, MessageID: "M1", Text: "[KoeCode] plan done", Message: "dialog", TurnOpened: true})
		}, session.ErrPromptNotSent},
		"dropped": {func(f *gateFixture) {
			f.emit(provider.Event{Kind: provider.EvTurnInterrupted, Dropped: true})
		}, session.ErrTurnDropped},
		"stopped": {func(f *gateFixture) {
			_ = f.m.Close(context.Background(), f.id)
		}, session.ErrSessionStopped},
	} {
		t.Run(name, func(t *testing.T) {
			f := newGateFixture(t, false, true)
			f.p.silent = true
			res := f.deliverAsync(plainDelivery("M1"))
			f.typedCount(t, 1)
			pendingResult(t, res)
			tc.do(f)
			r := result(t, res)
			var de *session.DeliveryError
			if !errors.Is(r.err, tc.want) || !errors.As(r.err, &de) || de.MessageID != "M1" {
				t.Fatalf("deliver = %q, %v; want %v", r.notNow, r.err, tc.want)
			}
			if f.timers.armed(session.DeliverTimeout) != 0 {
				t.Fatal("the deadline is still armed")
			}
		})
	}
}

// The user's draft found in the box while typing (provider.ErrInputInUse):
// nothing was submitted, the answer is «not now (typing)», and the turn
// the typing opened closes, so the gate opens again.
func TestDeliverMessageInputInUseIsNotNow(t *testing.T) {
	f := newGateFixture(t, true, true)
	s := f.p.session(f.id)
	s.mu.Lock()
	s.sendErr = provider.ErrInputInUse
	s.mu.Unlock()
	if notNow, err := f.m.DeliverMessage(context.Background(), f.id, plainDelivery("M1")); err != nil || notNow != session.NotNowTyping {
		t.Fatalf("deliver = %q, %v", notNow, err)
	}
	f.wait(t, 0)
	if f.timers.armed(session.DeliverTimeout) != 0 {
		t.Fatal("a deadline armed for a message never typed")
	}
}

// A typing the provider refuses (the agent busy, the user's draft in its box)
// ran no turn: it raises no end, and the message's one end is its real
// turn's.
func TestARefusedTypingRaisesNoTurnEnd(t *testing.T) {
	for _, refusal := range []error{provider.ErrInputInUse, provider.ErrBusy} {
		t.Run(refusal.Error(), func(t *testing.T) {
			f := newGateFixture(t, false, true)
			turns := watchTurns(t, f.m, f.id)
			frames := f.m.Subscribe(session.SubscribeOptions{})
			defer frames.Close()
			ctx := context.Background()
			s := f.p.session(f.id)
			s.mu.Lock()
			s.sendErr = refusal
			s.mu.Unlock()
			if notNow, err := f.m.DeliverMessage(ctx, f.id, plainDelivery("M1")); err != nil || notNow == "" {
				t.Fatalf("deliver = %q, %v; want not now", notNow, err)
			}
			if st := f.m.StateOf(f.id); st != session.StateReady {
				t.Fatalf("state %s after the refused typing", st)
			}
			turns.none(t)
			s.mu.Lock()
			s.sendErr = nil
			s.mu.Unlock()
			if notNow, err := f.m.DeliverMessage(ctx, f.id, plainDelivery("M1")); err != nil || notNow != "" {
				t.Fatalf("deliver = %q, %v", notNow, err)
			}
			f.emit(provider.Event{Kind: provider.EvProcessingFinished})
			e := turns.next(t)
			if !slices.Equal(e.Carried(), []string{"M1"}) || e.Outcome != session.OutcomeFinished {
				t.Fatalf("turn end %+v, want M1's turn finished", e)
			}
			turns.none(t)
			// The first session.turn_ended on the bus is M1's real turn.
			if bt := nextTurn(t, frames); !slices.Equal(bt.end.MessageIDs, []string{"M1"}) || bt.end.Outcome != koewire.TurnOutcomeFinished {
				t.Fatalf("session.turn_ended %+v, want M1's turn finished", bt.end)
			}
		})
	}
}

// A cancelled turn still raises its signal, with its message's id and
// outcome interrupted; so does a session that ends with its turn open.
// Each turn raises exactly one.
func TestTurnEndedInterrupted(t *testing.T) {
	f := newGateFixture(t, false, true)
	turns := watchTurns(t, f.m, f.id)
	ctx := context.Background()
	if notNow, err := f.m.DeliverMessage(ctx, f.id, plainDelivery("M1")); err != nil || notNow != "" {
		t.Fatalf("deliver = %q, %v", notNow, err)
	}
	if err := f.m.Cancel(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	turns.none(t)
	f.emit(provider.Event{Kind: provider.EvTurnInterrupted})
	e := turns.next(t)
	if !slices.Equal(e.MessageIDs, []string{"M1"}) || e.Outcome != session.OutcomeInterrupted || e.End != session.TurnEndInterrupted {
		t.Fatalf("cancelled: %+v", e)
	}
	// The interruption's record again finds no turn: no second signal. The
	// events are read in order, so the next signal, of a turn typed in the
	// terminal after it, is the one that follows it.
	f.emit(provider.Event{Kind: provider.EvTurnInterrupted})
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	if e := turns.next(t); len(e.MessageIDs) != 0 || e.Outcome != session.OutcomeFinished {
		t.Fatalf("a second signal for the cancelled turn: %+v", e)
	}
	f.wait(t, 0)

	if notNow, err := f.m.DeliverMessage(ctx, f.id, plainDelivery("M2")); err != nil || notNow != "" {
		t.Fatalf("deliver = %q, %v", notNow, err)
	}
	if err := f.m.Close(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	e = turns.next(t)
	if !slices.Equal(e.MessageIDs, []string{"M2"}) || e.Outcome != session.OutcomeInterrupted || e.End != session.TurnEndSessionEnded {
		t.Fatalf("session ended: %+v", e)
	}
	turns.none(t)
}

// The signal comes after every chat item of its turn (the final reply),
// names no message for a turn the engine did not type, and says denied
// when a request of the turn was refused.
func TestTurnEndedAfterItsItems(t *testing.T) {
	f := newGateFixture(t, false, true)
	ctx := context.Background()
	replies := make(chan bool, 4)
	cancel := f.m.WatchTurns(func(e session.TurnEnded) {
		page, err := f.m.ChatHistory(ctx, f.id, "", "", 50)
		replies <- err == nil && slices.ContainsFunc(page.Items, func(it koewire.ChatItem) bool {
			return it.Assistant != nil && it.Assistant.Text == "hecho"
		})
	})
	defer cancel()
	turns := watchTurns(t, f.m, f.id)
	// Typed in the agent's terminal: a turn the engine did not type.
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvResponse, ID: "r1", Text: "hecho"})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	e := turns.next(t)
	if len(e.MessageIDs) != 0 || e.Origin != koewire.TurnOriginUser || e.Outcome != session.OutcomeFinished {
		t.Fatalf("terminal turn: %+v", e)
	}
	if !<-replies {
		t.Fatal("the signal came before the turn's reply")
	}

	if notNow, err := f.m.DeliverMessage(ctx, f.id, plainDelivery("M1")); err != nil || notNow != "" {
		t.Fatalf("deliver = %q, %v", notNow, err)
	}
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Bash", ToolUseID: "tu1"})
	f.wait(t, session.HoldAwaiting)
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, "tu1"), provider.PermissionAnswer{}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	e = turns.next(t)
	if !slices.Equal(e.MessageIDs, []string{"M1"}) || e.Outcome != session.OutcomeDenied {
		t.Fatalf("denied turn: %+v", e)
	}
	<-replies
	turns.none(t)
}
