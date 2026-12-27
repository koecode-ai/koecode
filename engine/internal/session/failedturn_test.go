// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"testing"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/wire/koewire"
)

// A turn the agent ended failed (Claude Code's StopFailure) ends as a
// finished one does, back to ready, and its signal says failed with the
// agent's error, on session.turn_ended too.
func TestTurnEndedFailed(t *testing.T) {
	res, ok := Transition(StateReady, AgentStarted("", "hi"), Context{})
	if !ok || res.State != StateProcessing {
		t.Fatalf("start: %v %v", res.State, ok)
	}
	res, ok = Transition(res.State, ProcessingFailed("rate_limit"), res.Context)
	if !ok || res.State != StateReady || res.Context.Turn.Open {
		t.Fatalf("failed end: %v %v open=%v", res.State, ok, res.Context.Turn.Open)
	}
	e := turnEndedOf("s", res.Context.Turn)
	if e.Outcome != OutcomeFailed || e.Error != "rate_limit" {
		t.Fatalf("signal = %+v", e)
	}
	f := e.Frame()
	if f.Outcome != koewire.TurnOutcomeFailed || f.Error == nil || *f.Error != "rate_limit" {
		t.Fatalf("frame = %+v", f)
	}
	// The next turn that ends well is finished, with no error.
	res, _ = Transition(res.State, AgentStarted("", "again"), res.Context)
	res, _ = Transition(res.State, ProcessingFinished(), res.Context)
	if e := turnEndedOf("s", res.Context.Turn); e.Outcome != OutcomeFinished || e.Error != "" || e.Frame().Error != nil {
		t.Fatalf("next turn = %+v", e)
	}
}

// A manual /compact (no turn open) ends with its PostCompact: back to
// ready, so a message waiting for the turn's end can go.
func TestManualCompactEndsToReady(t *testing.T) {
	res, ok := Transition(StateReady, CompactingStarted(), Context{})
	if !ok || res.State != StateCompacting {
		t.Fatalf("PreCompact: %v %v", res.State, ok)
	}
	res, ok = Transition(res.State, CompactingFinished(), res.Context)
	if !ok || res.State != StateReady || res.Context.Turn.Open {
		t.Fatalf("PostCompact: %v %v", res.State, ok)
	}
}

// A /compact a client sent opens a turn (the engine types it as a prompt),
// which the compaction's end alone leaves open: the provider ends it after
// the manual PostCompact (claudecode.TestRecordedManualCompactTypedByEngineEndsItsTurn),
// and the session is ready with the turn finished.
func TestTypedCompactTurnEndsToReady(t *testing.T) {
	res, ok := Transition(StateReady, UserPromptSubmitted(koewire.TurnOriginUser, "m1", "/compact"), Context{})
	if !ok || res.State != StateProcessing || !res.Context.Turn.Open {
		t.Fatalf("typed: %v %v %+v", res.State, ok, res.Context.Turn)
	}
	for _, in := range []Input{PromptAccepted("m1", "/compact", provenance.Origin{}), CompactingStarted(), CompactingFinished()} {
		if r, ok := Transition(res.State, in, res.Context); ok {
			res = r
		}
	}
	if res.State != StateProcessing || !res.Context.Turn.Open {
		t.Fatalf("after the compaction: %v %+v", res.State, res.Context.Turn)
	}
	res, ok = Transition(res.State, ProcessingFinished(), res.Context)
	if !ok || res.State != StateReady || res.Context.Turn.Open || res.Context.Turn.End != TurnEndFinished {
		t.Fatalf("the /compact's end: %v %v %+v", res.State, ok, res.Context.Turn)
	}
}
