// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// backgroundStop is the end of a turn as Claude Code reports it when work
// the turn started runs on in the background (its Stop hook's
// background_tasks; testdata/interrupt/background-command).
func backgroundStop(tasks ...provider.BackgroundTask) provider.Event {
	return provider.Event{Kind: provider.EvProcessingFinished, Background: tasks, BackgroundKnown: true}
}

// checkState fails unless session id's state is want and its attention
// kind is att.
func checkState(t *testing.T, f *chatFixture, when string, want koewire.SessionState, att session.AttentionKind) {
	t.Helper()
	f.settled(t)
	s, err := state(f.m, f.id)
	if err != nil {
		t.Fatal(err)
	}
	if s.State == nil || *s.State != want {
		got := "nil"
		if s.State != nil {
			got = string(*s.State)
		}
		t.Fatalf("%s: state %s, want %s", when, got, want)
	}
	if a := session.AttentionOf(s); a.Kind != att {
		t.Fatalf("%s: attention %v, want %v", when, a.Kind, att)
	}
}

// The agent wakes up by itself when a command its turn left in the background
// ends (Bash run_in_background, Monitor). The session waits for its
// background work, and the end of its turn reaches no one until that work is
// over: then the turn the agent opens for it ends as usual.
func TestTurnEndWithBackgroundWorkWaitsForIt(t *testing.T) {
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(backgroundStop(provider.BackgroundTask{ID: "bvy4lpcrk", Kind: "shell"}))
	checkState(t, f, "the turn ended with a command running", koewire.SessionStateWaitingForBackground, session.AttentionNone)

	// The command ends: the agent wakes for its notification, in a turn
	// the user did not open, which ends with nothing left running.
	f.emit(provider.Event{Kind: provider.EvSubagentStopped, SubagentID: "bvy4lpcrk"})
	f.emit(provider.Event{Kind: provider.EvBackgroundTurnStarted})
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	checkState(t, f, "the agent woke up", koewire.SessionStateWorking, session.AttentionNone)
	f.emit(backgroundStop())
	checkState(t, f, "the last turn ended", koewire.SessionStateIdle, session.AttentionTurnEnded)
}

// Edge case: the background work ends and the agent opens no turn for it
// (its task was stopped): the turn that ended before is over now, and its
// end reaches Koe and the user then.
func TestBackgroundWorkEndingAloneEndsTheWait(t *testing.T) {
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(backgroundStop(provider.BackgroundTask{ID: "b1", Kind: "shell"}, provider.BackgroundTask{ID: "b2", Kind: "monitor"}))
	checkState(t, f, "two tasks running", koewire.SessionStateWaitingForBackground, session.AttentionNone)
	f.emit(provider.Event{Kind: provider.EvSubagentStopped, SubagentID: "b1"})
	checkState(t, f, "one task left", koewire.SessionStateWaitingForBackground, session.AttentionNone)
	f.emit(provider.Event{Kind: provider.EvSubagentStopped, SubagentID: "b2"})
	checkState(t, f, "no task left", koewire.SessionStateIdle, session.AttentionTurnEnded)
}

// Edge case: a turn's end that lists what still runs replaces what the
// session knew: a task whose end never reached the engine does not keep
// it waiting past the agent's next turn.
func TestTurnEndListReplacesTheBackgroundWork(t *testing.T) {
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(backgroundStop(provider.BackgroundTask{ID: "lost", Kind: "shell"}))
	checkState(t, f, "a task running", koewire.SessionStateWaitingForBackground, session.AttentionNone)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(backgroundStop())
	checkState(t, f, "the next turn listed none", koewire.SessionStateIdle, session.AttentionTurnEnded)
}

// A subagent still running after the main turn ended is background work
// too, for every agent that reports its subagents (the engine's subagent
// list), with no list at the turn's end.
func TestRunningSubagentAfterTheTurnWaits(t *testing.T) {
	f := subagentFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	checkState(t, f, "the subagent runs on", koewire.SessionStateWaitingForBackground, session.AttentionNone)
	f.emit(provider.Event{Kind: provider.EvSubagentStopped, SubagentID: "sa"})
	checkState(t, f, "the subagent ended", koewire.SessionStateIdle, session.AttentionTurnEnded)
}

// Edge case: the agent's session ends while it waits for its background
// work: the work is gone with it.
func TestSessionEndClearsTheBackgroundWork(t *testing.T) {
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(backgroundStop(provider.BackgroundTask{ID: "b1", Kind: "shell"}))
	checkState(t, f, "a task running", koewire.SessionStateWaitingForBackground, session.AttentionNone)
	f.emit(provider.Event{Kind: provider.EvEnded, Reason: "other"})
	waitState(t, f.m, f.id, session.StateEnded)
	if s, _ := state(f.m, f.id); s.State != nil && *s.State == koewire.SessionStateWaitingForBackground {
		t.Fatal("the session still waits for its background work after it ended")
	}
}
