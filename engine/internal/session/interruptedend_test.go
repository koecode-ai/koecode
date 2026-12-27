// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// settled emits a usage event after the events under test and waits until
// the session counts it: the session handles its agent's events in order,
// so every effect of the earlier ones (a «Needs you») is done.
func (f *chatFixture) settled(t *testing.T) {
	t.Helper()
	var before int64
	if u := f.usageOf(t); u != nil && u.OutputTokens != nil {
		before = *u.OutputTokens
	}
	f.emit(provider.Event{Kind: provider.EvUsage, Usage: &provider.TokenUsage{Input: 1, Output: 1, Model: "m"}})
	testutil.Eventually(t, "the events handled", 10*time.Second, func() bool {
		u := f.usageOf(t)
		return u != nil && u.OutputTokens != nil && *u.OutputTokens > before
	})
}

// cancelledPrompt starts the session, sends prompt C1, which the agent
// takes (start then prompt, or prompt then start, as its provider reports
// them), and cancels it: the session is cancelling.
func cancelledPrompt(t *testing.T, f *chatFixture, accepted []provider.Event) {
	t.Helper()
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	if err := f.m.SendPrompt(context.Background(), f.id, session.Prompt{Text: "hola", MessageID: "C1"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range accepted {
		f.emit(ev)
	}
	f.settled(t)
	if err := f.m.Cancel(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	waitState(t, f.m, f.id, session.StateCancelling)
}

// Each provider reports its agent's interrupted end (EvTurnInterrupted):
// Codex's turn/completed interrupted, ACP's stopReason cancelled in the
// answer to session/prompt. The events each one sends at the end of a
// cancelled turn end the cancelling state idle, not waiting for the user.
func TestInterruptedEndOfEachAgentGetsNoNeedsYou(t *testing.T) {
	prompt := provider.Event{Kind: provider.EvPromptSubmitted, Text: "hola", MessageID: "C1"}
	started := provider.Event{Kind: provider.EvProcessingStarted}
	for _, c := range []struct {
		name     string
		accepted []provider.Event
		end      []provider.Event
	}{
		// turn/started, the user message; the answer cut short, then
		// turn/completed interrupted.
		{"codex", []provider.Event{started, prompt}, []provider.Event{
			{Kind: provider.EvResponse, Text: "One. Two. Thr", ID: "a1"},
			{Kind: provider.EvTurnInterrupted},
		}},
		// session/prompt sent; its answer stopReason cancelled.
		{"acp", []provider.Event{prompt, started}, []provider.Event{
			{Kind: provider.EvTurnInterrupted, Reason: "cancelled"},
		}},
		// The answer cut short, then session.execution.interrupted.
		{"opencode", []provider.Event{prompt, started}, []provider.Event{
			{Kind: provider.EvResponse, Text: "Line 1 of a long answer.", ID: "r1"},
			{Kind: provider.EvTurnInterrupted},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newChatFixture(t, nil)
			cancelledPrompt(t, f, c.accepted)
			for _, ev := range c.end {
				f.emit(ev)
			}
			f.settled(t)
			if st := f.m.StateOf(f.id); st != session.StateReady {
				t.Fatalf("state %s after the interrupted end, want ready", st)
			}
			s, _ := state(f.m, f.id)
			if s.AwaitingReplySince != nil {
				t.Fatal("«Needs you» after an interrupted turn")
			}
			if s.Activity != koewire.SessionActivityIdle || s.TurnOrigin != nil {
				t.Fatalf("after the interrupted end: activity %s, origin %v", s.Activity, s.TurnOrigin)
			}
		})
	}
}

// Edge case: a Codex cancel before turn/start names the turn. The provider
// takes the cancel (it interrupts the turn once turn/start answers), and
// the session stays cancelling, however far the clock moves and through
// the turn's own start and user message, until turn/completed interrupted
// ends it.
func TestCodexCancelBeforeTheTurnIDStaysCancelling(t *testing.T) {
	clock := newTestClock()
	f := newChatFixture(t, func(c *session.Config) { c.Now = clock.Now })
	cancelledPrompt(t, f, nil)

	clock.advance(10 * time.Minute)
	// turn/started and the user message of the cancelled prompt's turn.
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, Text: "hola", MessageID: "C1"})
	f.settled(t)
	if st := f.m.StateOf(f.id); st != session.StateCancelling {
		t.Fatalf("state %s before turn/completed, want cancelling", st)
	}
	working(t, f, koewire.TurnOriginUser)

	// turn/completed interrupted.
	f.emit(provider.Event{Kind: provider.EvTurnInterrupted})
	f.settled(t)
	if st := f.m.StateOf(f.id); st != session.StateReady {
		t.Fatalf("state %s after turn/completed, want ready", st)
	}
	if s, _ := state(f.m, f.id); s.AwaitingReplySince != nil {
		t.Fatal("«Needs you» after an interrupted turn")
	}
}

// The dropped end of a compaction with no turn (a /compact typed in Claude
// Code's terminal, cancelled) names no prompt. The cancel waits for the
// agent's end, the dropped end takes the session to ready leaving the «Needs
// you» of the last, answered turn as it was, and only an open turn's prompt
// can be the one dropped.
func TestCancelOfATurnlessCompactionEndsDropped(t *testing.T) {
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	if err := f.m.SendPrompt(context.Background(), f.id, session.Prompt{Text: "hola", MessageID: "C1"}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, Text: "hola", MessageID: "C1"})
	f.emit(provider.Event{Kind: provider.EvResponse, Text: "OK", ID: "r1"})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	f.settled(t)
	waitState(t, f.m, f.id, session.StateReady)
	before, _ := state(f.m, f.id)

	// /compact typed in the terminal: no prompt hook, no turn.
	f.emit(provider.Event{Kind: provider.EvCompactingStarted})
	waitState(t, f.m, f.id, session.StateCompacting)
	if err := f.m.Cancel(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	waitState(t, f.m, f.id, session.StateCancelling)

	// The CLI puts /compact back in its box: the dropped end.
	f.emit(provider.Event{Kind: provider.EvTurnInterrupted, Dropped: true, Text: "/compact"})
	f.settled(t)
	if st := f.m.StateOf(f.id); st != session.StateReady {
		t.Fatalf("state %s after the dropped compaction, want ready", st)
	}
	s, _ := state(f.m, f.id)
	if s.Activity != koewire.SessionActivityIdle || s.TurnOrigin != nil {
		t.Fatalf("after the dropped compaction: activity %s, origin %v", s.Activity, s.TurnOrigin)
	}
	if (s.AwaitingReplySince == nil) != (before.AwaitingReplySince == nil) ||
		s.AwaitingReplySince != nil && *s.AwaitingReplySince != *before.AwaitingReplySince {
		t.Fatalf("«Needs you» %v after the dropped compaction, %v before it", s.AwaitingReplySince, before.AwaitingReplySince)
	}
	for _, it := range f.page(t, "", "", 0).Items {
		if it.ID == "C1" && it.User != nil && it.User.Delivery == koewire.ChatUserDeliveryDiscarded {
			t.Fatal("the answered prompt was marked discarded")
		}
	}
}
