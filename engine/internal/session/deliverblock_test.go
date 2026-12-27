// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// waitGateBlocked waits until the gate fixture's session is blocked for
// reason, with the engine's signal.
func (f *gateFixture) waitGateBlocked(t *testing.T, reason koewire.SessionBlockReason) {
	t.Helper()
	var s koewire.Session
	testutil.Eventually(t, "blocked "+string(reason), 10*time.Second, func() bool {
		s, _ = f.m.Session(f.id)
		return blockedFor(s, reason)
	})
	if s.WaitingFor.Signal != koewire.WaitSignal(provider.SignalEngine) {
		t.Errorf("signal %q, want engine", s.WaitingFor.Signal)
	}
}

// notBlocked fails when the gate fixture's session is blocked.
func (f *gateFixture) notBlocked(t *testing.T, what string) {
	t.Helper()
	if s, _ := f.m.Session(f.id); s.WaitingFor != nil && s.WaitingFor.Kind == koewire.SessionWaitKindBlocked {
		t.Errorf("%s: blocked %+v, want no block", what, s.WaitingFor)
	}
}

// A message typed into the terminal whose prompt the agent never names (no
// UserPromptSubmit: written without its Enter) is not delivered, though
// the agent works meanwhile, its main thread's tool and a subagent's: at
// DeliverTimeout it is not acknowledged, and that is all. The deadline is
// time, no signal of the agent's: the session is not blocked, neither then
// nor when the agent takes the message late.
func TestDeliveryNeedsTheAgentToNameItsPrompt(t *testing.T) {
	f := newGateFixture(t, true, true)
	f.p.silent = true
	res := f.deliverAsync(plainDelivery("M1"))
	f.typedCount(t, 1)
	testutil.Eventually(t, "the deadline armed", 5*time.Second, func() bool { return f.timers.armed(session.DeliverTimeout) == 1 })
	f.emit(provider.Event{Kind: provider.EvSubagentStarted, SubagentID: "sub-1"})
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Read", ToolUseID: "t-sub", SubagentID: "sub-1"})
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Bash", ToolUseID: "t-main"})
	pendingResult(t, res)
	f.timers.fire(session.DeliverTimeout)
	r := result(t, res)
	if !errors.Is(r.err, session.ErrNotAcknowledged) {
		t.Fatalf("deliver = %q, %v; want not acknowledged", r.notNow, r.err)
	}
	f.notBlocked(t, "not acknowledged")

	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "M1", Text: "[KoeCode] plan done"})
	testutil.Eventually(t, "the turn took the message", 5*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		return stateOf(s) == koewire.SessionStateWorking
	})
	f.notBlocked(t, "taken late")
}

// Each way a delivery ends untaken, and whether it blocks the session: a
// prompt not sent (EvPromptFailed) or a turn dropped unread do, the
// agent's own signals; a turn the user cancelled before the agent dropped
// it (Esc), a stopped session and a message unacknowledged by DeliverTimeout
// (only time) do not.
func TestUndeliveredMessageBlocks(t *testing.T) {
	for name, tc := range map[string]struct {
		do    func(t *testing.T, f *gateFixture)
		want  error
		block bool
	}{
		"not sent": {func(_ *testing.T, f *gateFixture) {
			f.emit(provider.Event{Kind: provider.EvPromptFailed, MessageID: "M1", Text: "[KoeCode] plan done", Message: "dialog", TurnOpened: true})
		}, session.ErrPromptNotSent, true},
		"dropped": {func(_ *testing.T, f *gateFixture) {
			f.emit(provider.Event{Kind: provider.EvTurnInterrupted, Dropped: true})
		}, session.ErrTurnDropped, true},
		"cancelled, then dropped": {func(t *testing.T, f *gateFixture) {
			if err := f.m.Cancel(context.Background(), f.id); err != nil {
				t.Fatal(err)
			}
			f.emit(provider.Event{Kind: provider.EvTurnInterrupted, Dropped: true})
		}, session.ErrTurnDropped, false},
		"not acknowledged": {func(t *testing.T, f *gateFixture) {
			testutil.Eventually(t, "the deadline armed", 5*time.Second, func() bool { return f.timers.armed(session.DeliverTimeout) == 1 })
			f.timers.fire(session.DeliverTimeout)
		}, session.ErrNotAcknowledged, false},
		"stopped": {func(_ *testing.T, f *gateFixture) {
			_ = f.m.Close(context.Background(), f.id)
		}, session.ErrSessionStopped, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newGateFixture(t, false, true)
			f.p.silent = true
			res := f.deliverAsync(plainDelivery("M1"))
			f.typedCount(t, 1)
			pendingResult(t, res)
			tc.do(t, f)
			if r := result(t, res); !errors.Is(r.err, tc.want) {
				t.Fatalf("deliver = %q, %v; want %v", r.notNow, r.err, tc.want)
			}
			if tc.block {
				f.waitGateBlocked(t, koewire.SessionBlockReasonMessageNotDelivered)
				return
			}
			f.notBlocked(t, name)
		})
	}
}

// A prompt the agent held and could not type once its dialog closed
// (EvPromptFailed) blocks the session with message_not_delivered, also
// when it opened no turn.
func TestPromptFailedBlocks(t *testing.T) {
	f := newGateFixture(t, false, true)
	f.emit(provider.Event{Kind: provider.EvPromptFailed, MessageID: "U1", Text: "hola", Message: "dialog"})
	f.waitGateBlocked(t, koewire.SessionBlockReasonMessageNotDelivered)
}

// A turn in which the agent's automatic mode denied something of its main
// thread ends blocked with auto_mode_denied, not as an end of turn:
// Claude Code's denial of a tool call
// (PermissionDenied), and Codex's reviewer's, of a tool call or of an
// action with none (a network review). While the turn runs there is no
// block. A subagent's denial, a turn the user cancelled, and one the user
// interrupted with Esc in the agent's terminal (no cancel of the engine's:
// the turn ends interrupted), leave none.
func TestAutoModeDenialBlocks(t *testing.T) {
	claude := provider.Event{Kind: provider.EvPermissionDenied, Tool: "Bash", ToolUseID: "toolu_1", Reason: "destructive"}
	codexCall := provider.Event{Kind: provider.EvPermissionDenied, ToolUseID: "call_1"}
	codexNetwork := provider.Event{Kind: provider.EvPermissionDenied, ToolCallID: "net-1", Tool: "network", Reason: "not allowed"}
	subagent := claude
	subagent.SubagentID = "sub-1"
	for _, c := range []struct {
		name   string
		denial provider.Event
		cancel bool
		esc    bool
		block  bool
	}{
		{"Claude Code", claude, false, false, true},
		{"Codex reviewer", codexCall, false, false, true},
		{"Codex network review", codexNetwork, false, false, true},
		{"subagent", subagent, false, false, false},
		{"cancelled", claude, true, false, false},
		{"Esc in the terminal", claude, false, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newBlockFixture(t)
			f.emit(provider.Event{Kind: provider.EvProcessingStarted})
			if c.denial.ToolUseID != "" {
				f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: c.denial.Tool, ToolUseID: c.denial.ToolUseID, SubagentID: c.denial.SubagentID})
			}
			f.emit(c.denial)
			f.emit(provider.Event{Kind: provider.EvResponse, Text: "I could not."})
			testutil.Eventually(t, "the turn runs", 5*time.Second, func() bool {
				s, _ := f.m.Session(f.id)
				return stateOf(s) == koewire.SessionStateWorking
			})
			if c.cancel {
				if err := f.m.Cancel(context.Background(), f.id); err != nil {
					t.Fatal(err)
				}
				f.emit(provider.Event{Kind: provider.EvTurnInterrupted})
			} else if c.esc {
				f.emit(provider.Event{Kind: provider.EvTurnInterrupted, Text: "[Request interrupted by user]"})
			} else {
				f.emit(provider.Event{Kind: provider.EvProcessingFinished})
			}
			if c.block {
				s := f.waitBlocked(t, koewire.SessionBlockReasonAutoModeDenied)
				if s.WaitingFor.Signal != koewire.WaitSignal(provider.SignalEngine) {
					t.Errorf("signal %q, want engine", s.WaitingFor.Signal)
				}
				if b := f.saved(); b == nil || b.Ended {
					t.Errorf("saved block %+v, want a turn's", b)
				}
				// The agent taking a new prompt lifts it.
				f.emit(provider.Event{Kind: provider.EvProcessingStarted})
				testutil.Eventually(t, "the block lifted", 5*time.Second, func() bool { return f.saved() == nil })
				return
			}
			testutil.Eventually(t, "the turn ended", 5*time.Second, func() bool {
				s, _ := f.m.Session(f.id)
				return stateOf(s) == koewire.SessionStateIdle
			})
			if b := f.saved(); b != nil {
				t.Errorf("saved block %+v, want none", b)
			}
		})
	}
}
