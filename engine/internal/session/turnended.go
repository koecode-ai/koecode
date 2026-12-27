// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"slices"
	"sync"

	"koecode.ai/engine/internal/wire/koewire"
)

// TurnOutcome is how a turn ended, as the turn-ended signal tells it.
type TurnOutcome string

// Outcomes of a turn.
const (
	// OutcomeFinished: the agent ended the turn on its own.
	OutcomeFinished TurnOutcome = "finished"
	// OutcomeInterrupted: the turn was interrupted or dropped, its prompt never
	// reached the agent, or the session ended with it open.
	OutcomeInterrupted TurnOutcome = "interrupted"
	// OutcomeDenied: the agent ended the turn after a request of it was
	// denied.
	OutcomeDenied TurnOutcome = "denied"
	// OutcomeFailed: the agent ended the turn failed, with its error
	// (TurnEnded.Error).
	OutcomeFailed TurnOutcome = "failed"
)

// TurnEnded is the engine's internal signal that a session's turn ended
// (WatchTurns). It is raised once each time the record of a turn that ran
// closes (Turn.Ran), after every chat item of the turn was published,
// including when the session ends with the turn open. A record closes twice only when the agent takes
// late the prompt the engine gave up on (TurnEndUnacknowledged): the turn
// is reopened and raises it again when it ends. Clients learn of it from its frame,
// session.turn_ended, published on the bus right before it is raised
// (Frame).
type TurnEnded struct {
	SessionID string
	// MessageIDs are the prompts the agent took within the turn, by message
	// id (Turn.Taken): none for a turn the engine did not type, more
	// than one for a mixed turn.
	MessageIDs []string
	// PromptID is the prompt the engine typed that opened the turn, by
	// message id, whether or not the agent took it; "" for a turn the
	// engine did not type.
	PromptID string
	// Origin is who opened the turn.
	Origin  koewire.TurnOrigin
	Outcome TurnOutcome
	// Error is the agent's error of an OutcomeFailed turn.
	Error string
	// End is how the turn record closed.
	End TurnEnd
}

// Ran reports whether the closed turn t ran: every turn but one whose
// typing the provider refused (TurnEndRefused), which reached nothing in
// the agent and raises no end.
func (t Turn) Ran() bool { return t.End != TurnEndRefused }

// Failed reports whether the closed turn t failed: it recorded the agent's
// failure and ended by the agent (finished, or interrupted without the
// user's cancel, as Codex's guardian stopping it). A turn the user
// cancelled, or whose session ended with it open, did not.
func (t Turn) Failed() bool {
	return t.Failure != "" && !t.Cancelled && (t.End == TurnEndFinished || t.End == TurnEndInterrupted)
}

// AutoModeBlocked reports whether the closed turn t leaves its session
// blocked with auto_mode_denied: the agent's automatic mode denied
// a main-thread call with no later main-thread success, and its
// outcome finished or denied. An interrupted turn leaves none, whoever
// interrupted it (the engine's cancel, or Esc in the agent's terminal),
// nor does one the user cancelled, whatever end the agent then reported,
// nor a failed one (a failure's block comes first).
func (t Turn) AutoModeBlocked() bool {
	if !t.AutoDenied || t.Cancelled {
		return false
	}
	o := t.outcome()
	return o == OutcomeFinished || o == OutcomeDenied
}

// outcome is how the closed turn t ended.
func (t Turn) outcome() TurnOutcome {
	switch {
	case t.Failed():
		return OutcomeFailed
	case t.Denied && (t.End == TurnEndFinished || t.End == TurnEndInterrupted):
		// The agent ended the turn after a denial: Claude Code aborts it,
		// as an interrupt, others finish it.
		return OutcomeDenied
	case t.End != TurnEndFinished:
		return OutcomeInterrupted
	}
	return OutcomeFinished
}

// turnEndedOf is the signal of the turn record t, which just closed.
func turnEndedOf(id string, t Turn) TurnEnded {
	e := TurnEnded{SessionID: id, MessageIDs: t.Taken(), PromptID: t.PromptID, Origin: t.Origin, Outcome: t.outcome(), End: t.End}
	if e.Outcome == OutcomeFailed {
		e.Error = t.Failure
	}
	return e
}

// Frame is the turn's end as clients read it: the prompts it carried, the
// one that opened it first, even when the agent dropped it before taking
// it.
func (e TurnEnded) Frame() *koewire.SessionTurnEnded {
	f := &koewire.SessionTurnEnded{SessionID: e.SessionID, Origin: e.Origin, Outcome: koewire.TurnOutcome(e.Outcome)}
	if e.Error != "" {
		f.Error = koewire.OptString(e.Error)
	}
	f.MessageIDs = e.Carried()
	return f
}

// Carried are the messages the turn carried, by message id: the prompt the
// engine typed that opened it first, even when the agent dropped it before
// taking it (or its report that it took it came after the turn's end), then
// the others it took. The opportunity a message gave its session ends with
// the turn whichever way it went.
func (e TurnEnded) Carried() []string {
	var ids []string
	if e.PromptID != "" {
		ids = append(ids, e.PromptID)
	}
	for _, id := range e.MessageIDs {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// IsTurnEnded reports whether ev is a turn's end (session.turn_ended): the
// event a cut subscription keeps for its next one (SubscribeOptions.Keep).
func IsTurnEnded(ev Event) bool {
	_, ok := ev.Frame.(*koewire.SessionTurnEnded)
	return ok
}

// endTurn tells everyone that e's turn ended: the clients, by its frame on
// the bus, then the engine's own watchers (WatchTurns). The caller already
// published the turn's chat items and the patch that closed it.
func (m *Manager) endTurn(e TurnEnded) {
	t := SessionTopic(e.SessionID)
	if s, ok := m.Session(e.SessionID); ok {
		t = sessionTopic(&s)
	}
	m.bus.publish(Event{Topic: t, Time: m.cfg.Now(), Frame: e.Frame()})
	m.turns.raise(e)
}

// fanout calls its watchers with each value raised, on the goroutine that
// raised it.
type fanout[T any] struct {
	mu   sync.Mutex
	next int
	fns  map[int]func(T)
}

// watch adds fn; cancel removes it.
func (f *fanout[T]) watch(fn func(T)) (cancel func()) {
	f.mu.Lock()
	if f.fns == nil {
		f.fns = map[int]func(T){}
	}
	k := f.next
	f.next++
	f.fns[k] = fn
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		delete(f.fns, k)
		f.mu.Unlock()
	}
}

// raise calls every watcher with v, with no lock held.
func (f *fanout[T]) raise(v T) {
	f.mu.Lock()
	fns := make([]func(T), 0, len(f.fns))
	for _, fn := range f.fns {
		fns = append(fns, fn)
	}
	f.mu.Unlock()
	for _, fn := range fns {
		fn(v)
	}
}

// WatchTurns calls fn with every turn-ended signal of the manager's
// sessions. fn runs on the goroutine that ended the turn, with no lock of
// the session's held, and must not block: it notes the end and acts
// elsewhere (CanTakeInput already sees the turn closed). cancel stops the
// calls.
func (m *Manager) WatchTurns(fn func(TurnEnded)) (cancel func()) { return m.turns.watch(fn) }

// ackOutcome is how the wait for a typed prompt's acknowledgement ended
// (liveSession.awaitAck).
type ackOutcome int

const (
	// ackTaken: the agent took the prompt and its turn is open.
	ackTaken ackOutcome = iota + 1
	// ackNotSent: the prompt reached nothing in the agent.
	ackNotSent
	// ackDropped: the turn it opened was dropped, its prompt unread.
	ackDropped
	// ackCancelled: the turn it opened was dropped after the user
	// cancelled it (EvUserCancelled).
	ackCancelled
	// ackInterrupted: the turn it opened was interrupted before the agent
	// took it.
	ackInterrupted
	// ackStopped: the session ended or stopped first.
	ackStopped
)

// awaitAck registers a wait for the agent's acknowledgement of the prompt
// id, before it is typed: the channel gets how the wait ended
// (settleAcks). forget removes it.
func (l *liveSession) awaitAck(id string) (ch <-chan ackOutcome, forget func()) {
	c := make(chan ackOutcome, 1)
	l.mu.Lock()
	if l.acks == nil {
		l.acks = map[string]chan ackOutcome{}
	}
	l.acks[id] = c
	l.mu.Unlock()
	return c, func() {
		l.mu.Lock()
		delete(l.acks, id)
		l.mu.Unlock()
	}
}

// settleAcks ends the acknowledgement waits the transition in, from
// before to after (state to), decides: the turn is open and the agent took
// the prompt; the prompt was not sent; the turn it opened closed before the
// agent took it; the session ended. The end of a turn the agent ran for
// another prompt (Turn.Other) decides nothing: the agent takes this one, or
// not, afterwards. l.mu is held.
func (l *liveSession) settleAcks(in Input, before, after Turn, to State) {
	for id, c := range l.acks {
		var out ackOutcome
		switch {
		case after.Open && after.Took(id):
			out = ackTaken
		case in.Kind == EvPromptNotSent && in.PromptID == id:
			out = ackNotSent
		case before.Open && !after.Open && after.Other && (after.End == TurnEndFinished || after.End == TurnEndInterrupted):
			continue
		case before.Open && !after.Open && before.Holds(id):
			out = ackOf(after)
		case to == StateEnded || to == StateDisconnected:
			out = ackStopped
		default:
			continue
		}
		c <- out
		delete(l.acks, id)
	}
}

// ackOf is how the wait for a prompt ends when the turn it opened closed,
// as t, before the agent took it.
func ackOf(t Turn) ackOutcome {
	switch t.End {
	case TurnEndNotSent, TurnEndRefused:
		return ackNotSent
	case TurnEndDropped:
		if t.Cancelled {
			return ackCancelled
		}
		return ackDropped
	case TurnEndSessionEnded:
		return ackStopped
	}
	return ackInterrupted
}
