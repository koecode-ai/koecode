// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"strings"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
)

// InputHolds is what keeps the engine from sending a session input on its
// own now (CanTakeInput): a set of reasons, empty when it may. Every path
// that sends a session something the engine chose (a message, a digest, a
// handoff, a first prompt, a continuation, /reload-skills, an answer typed
// into a dialog) asks it, and waits for its change signal (WatchInput).
type InputHolds uint32

// The reasons a session cannot take input. A session that does not run holds
// only for that (HoldNotRunning, HoldStopped, HoldStartFailed); the others
// are all reported together, so a caller that cares about some of them only
// (SetPermissionMode, an answer typed into a dialog) reads its own.
const (
	// HoldNotRunning: the session is not open in this engine (never
	// started, or its stop finished).
	HoldNotRunning InputHolds = 1 << iota
	// HoldStarting: its start has not finished, or the agent has not said
	// it runs yet.
	HoldStarting
	// HoldStartFailed: its start failed.
	HoldStartFailed
	// HoldStopped: it is stopping, or its agent ended.
	HoldStopped
	// HoldTurn: a turn runs.
	HoldTurn
	// HoldCompacting: the agent compacts its conversation.
	HoldCompacting
	// HoldCancelling: a cancelled turn waits for the agent's end.
	HoldCancelling
	// HoldAwaiting: a permission or a question is open (the session's
	// queue of requests is not empty).
	HoldAwaiting
	// HoldStartupDialog: the agent shows a dialog at its start (its
	// folder-trust dialog, or any before it says it runs): typing would
	// answer it.
	HoldStartupDialog
	// HoldAgentDialog: the agent shows another dialog of its own, or an
	// MCP server's elicitation: typing would answer it.
	HoldAgentDialog
	// HoldPeerMessage: a peer message waits for the user's approval.
	HoldPeerMessage
	// HoldVoice: a client is in a voice exchange with the session.
	HoldVoice
	// HoldTyping: a client typed into the agent's terminal less than
	// RecentTyping ago (agents whose prompts are typed).
	HoldTyping
	// HoldInputBox: the agent's input box is not empty (agents whose
	// prompts are typed): read from the screen when the agent can
	// (provider.InputReader), else a line a client typed and did not
	// submit.
	HoldInputBox
	// HoldRestarting: the agent's conversation restarts in place (the
	// engine sent /clear, or the agent ended its conversation for a /clear
	// or an in-process /resume) and the new one has not started yet.
	HoldRestarting
)

var holdNames = []string{
	"not_running", "starting", "start_failed", "stopped", "turn", "compacting", "cancelling",
	"awaiting", "startup_dialog", "agent_dialog", "peer_message", "voice", "typing", "input_box", "restarting",
}

// OK reports whether nothing holds: the engine may send input now.
func (h InputHolds) OK() bool { return h == 0 }

// Has reports whether any of the reasons in r holds.
func (h InputHolds) Has(r InputHolds) bool { return h&r != 0 }

// String names the reasons, "+" between them; "" when none holds.
func (h InputHolds) String() string {
	var names []string
	for i, name := range holdNames {
		if h&(1<<i) != 0 {
			names = append(names, name)
		}
	}
	return strings.Join(names, "+")
}

// HoldsWork are the reasons that mean the session works or waits for the
// user: a change of permission mode waits for none of them (voice and
// typing do not touch a mode changed through the agent's API).
const HoldsWork = HoldNotRunning | HoldStarting | HoldStartFailed | HoldStopped | HoldTurn |
	HoldCompacting | HoldCancelling | HoldAwaiting | HoldStartupDialog | HoldAgentDialog | HoldPeerMessage | HoldRestarting

// HoldsUserTyping are the reasons that mean a person is using the agent's
// input box.
const HoldsUserTyping = HoldTyping | HoldInputBox

// holdsForUser are the reasons that mean the agent waits for the user in
// its terminal: a prompt sent then may wait there too.
const holdsForUser = HoldAwaiting | HoldStartupDialog | HoldAgentDialog | HoldPeerMessage

// RecentTyping is how long after the last key any client typed into a
// session's agent terminal the engine still may not type into it: a box
// that reads empty may be between two words of the user's. Its end is a
// timer (Config.AfterFunc) that raises the input change signal.
const RecentTyping = 10 * time.Second

// Timer is a timer the manager can stop (Config.AfterFunc).
type Timer interface{ Stop() bool }

// CanTakeInput is the one rule for whether the engine may send session id
// input on its own now: what holds it, none when it may. It reads the
// session's live state (its FSM, its open requests, its dialog, a held
// peer message, a voice exchange, the typing window and the input box),
// never a published snapshot. The typing window and the input box hold
// only sessions whose prompts are typed into a terminal (typesPrompts).
func (m *Manager) CanTakeInput(id string) InputHolds {
	id = ids.Norm(id)
	m.mu.Lock()
	l, failed := m.live[id], m.startFailed[id]
	m.mu.Unlock()
	if l == nil {
		if failed {
			return HoldStartFailed
		}
		return HoldNotRunning
	}
	select {
	case <-l.stopped:
		return HoldStopped
	default:
	}
	var h InputHolds
	select {
	case <-l.ready:
		if l.startErr != nil {
			return HoldStartFailed
		}
	default:
		h |= HoldStarting
	}
	l.mu.Lock()
	st, ctx := l.fsm.Snapshot()
	x := l.extras
	l.mu.Unlock()
	switch st {
	case StateReady:
	case StateProcessing:
		h |= HoldTurn
	case StateCompacting:
		h |= HoldCompacting
	case StateCancelling:
		h |= HoldCancelling
	case StateRestarting:
		h |= HoldRestarting
	case StateAwaitingPermission:
	case StateStarting:
		h |= HoldStarting
	default: // disconnected, ended
		return HoldStopped
	}
	if len(ctx.Pending) > 0 {
		h |= HoldAwaiting
	}
	// The dialogs hold as Classify tells them apart: the folder's trust,
	// or any dialog before the agent says it runs, is of its start. The
	// other blocks (a limit, a failure, a message not delivered…) do not
	// hold: the session takes input as at rest.
	switch {
	case x.Dialog == provider.DialogFolderTrust, x.Dialog == provider.DialogOther && st == StateStarting:
		h |= HoldStartupDialog
	case x.Dialog == provider.DialogOther:
		h |= HoldAgentDialog
	}
	if x.Elicitation {
		// An MCP server's elicitation is a dialog of the agent's.
		h |= HoldAgentDialog
	}
	if x.HoldingPeerMessage {
		h |= HoldPeerMessage
	}
	if fn := m.voiceActive.Load(); fn != nil && (*fn)(id) {
		h |= HoldVoice
	}
	if h.Has(HoldStarting) {
		return h // ps may not exist yet
	}
	snap, _ := m.Session(id)
	if !typesPrompts(snap) {
		return h
	}
	m.typedMu.Lock()
	_, typing := m.typing[id]
	unsent := m.unsent[id]
	m.typedMu.Unlock()
	if typing {
		h |= HoldTyping
	}
	// A box that may hold a prompt of the engine's the agent never took
	// says nothing of the user's: only a line a client typed holds then,
	// and the next prompt empties the rest (discardLeftInBox).
	if r, ok := l.ps.(provider.InputReader); ok && !ctx.LeftInBox {
		if text, known := r.InputText(); known {
			unsent = text != ""
			if unsent && l.watchingBox.CompareAndSwap(false, true) {
				go l.watchDraft(r)
			}
		}
	}
	if unsent {
		h |= HoldInputBox
	}
	return h
}

// A redraw can clear a draft after the last key and its typing window.
// Subscribe before reading again so even a redraw during setup wakes the
// gate. The change signal only asks waiters to recheck all input holds.
func (l *liveSession) watchDraft(r provider.InputReader) {
	cleared := false
	defer func() {
		l.watchingBox.Store(false)
		if cleared {
			l.m.inputChanged(l.id)
		}
	}()
	t := l.m.procs.Get(host.SessionOwner(l.id), string(term.SlotAgent))
	if t == nil {
		return
	}
	output := make(chan struct{}, 1)
	stop := t.NotifyOutput(output)
	defer stop()
	for {
		if text, known := r.InputText(); known && text == "" {
			cleared = true
			return
		}
		select {
		case <-output:
		case <-l.stopped:
			return
		case <-t.Done():
			return
		}
	}
}

// unsentLine reports whether a client typed a line into session id's agent
// terminal and did not send it.
func (m *Manager) unsentLine(id string) bool {
	m.typedMu.Lock()
	defer m.typedMu.Unlock()
	return m.unsent[id]
}

// MayType reports whether the engine may send session id input on its own
// now: CanTakeInput holds nothing.
func (m *Manager) MayType(id string) bool { return m.CanTakeInput(id).OK() }

// WatchInput calls fn with a session's id each time something CanTakeInput
// reads may have changed for it: every input of its FSM or change of its
// extras (a turn's end, a request answered, a dialog closed, a peer
// message released), its start finishing, its stop, a voice exchange
// beginning or ending, a key typed into its agent terminal, the end of
// the typing window, and a session closed (IsOpen turning false). fn runs on the goroutine that made the change, with
// no lock of the session's held, and must not block: it notes the change
// and acts elsewhere (CanTakeInput may be asked from fn). cancel stops the
// calls.
func (m *Manager) WatchInput(fn func(id string)) (cancel func()) { return m.inputs.watch(fn) }

// inputChanged raises the input change signal for session id: a pending
// /reload-skills goes if it now may, then every watcher hears it. No lock
// of the session's is held.
func (m *Manager) inputChanged(id string) {
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if l != nil {
		l.flushReload()
	}
	m.busyChanged(id)
	m.inputs.raise(id)
}

// WaitInput waits until done accepts what holds session id
// (CanTakeInput), asking again on each change signal and never on a clock,
// and returns it; ctx's error with the last holds when ctx ends first.
func (m *Manager) WaitInput(ctx context.Context, id string, done func(InputHolds) bool) (InputHolds, error) {
	id = ids.Norm(id)
	changed := make(chan struct{}, 1)
	cancel := m.WatchInput(func(sid string) {
		if sid != id {
			return
		}
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	defer cancel()
	for {
		h := m.CanTakeInput(id)
		if done(h) {
			return h, nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return h, ctx.Err()
		}
	}
}

// VoiceChanged tells the manager that a voice exchange with session id
// began or ended (server's voice exchanges): it raises the input change
// signal.
func (m *Manager) VoiceChanged(id string) { m.inputChanged(ids.Norm(id)) }

// armTypingLocked notes a key a client typed into session id's agent
// terminal: the typing window holds from now until RecentTyping after the last key,
// when its timer raises the change signal. typedMu is held.
func (m *Manager) armTypingLocked(id string) {
	if t := m.typing[id]; t != nil {
		t.Stop()
	}
	var t Timer
	t = m.cfg.AfterFunc(RecentTyping, func() {
		m.typedMu.Lock()
		mine := m.typing[id] == t
		if mine {
			delete(m.typing, id)
		}
		m.typedMu.Unlock()
		if mine {
			m.inputChanged(id)
		}
	})
	m.typing[id] = t
}
