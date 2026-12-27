// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
)

// stuckTurn is a turn that writes a reply, asks permission and then waits
// for a cancel; with script.Script.IgnoreCancel it never ends.
var stuckTurn = script.Turn{Steps: []script.Step{
	{Text: "working", MessageID: "msg-1"},
	{Request: &script.Request{Method: "session/request_permission", Params: json.RawMessage(`{"toolCall":{"toolCallId":"tool-1"},"options":[` +
		`{"optionId":"allow","name":"Allow","kind":"allow_once"},{"optionId":"reject","name":"Reject","kind":"reject_once"}]}`)}},
	{WaitCancel: true},
}}

// boundArmed tells whether the last turn's call has not returned, and
// whether its cancel bound is armed.
func (s *session) boundArmed() (call, armed bool) {
	m := s.mapper
	m.mu.Lock()
	c := m.call
	m.mu.Unlock()
	if c == nil {
		return false, false
	}
	return c.live(), c.live() && c.boundArmed()
}

// TestCancelBoundArmedByCancel: a turn has no cancel bound until Cancel
// arms it (the agent ignores the cancel, so the call is still there).
func TestCancelBoundArmedByCancel(t *testing.T) {
	r := newRig(t, script.Script{IgnoreCancel: true, Turns: []script.Turn{stuckTurn}})
	s := r.mustOpen(provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvPermissionRequested)
	if call, armed := s.boundArmed(); !call || armed {
		t.Fatalf("before the cancel: call %v, bound armed %v; want a call without a bound", call, armed)
	}
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if call, armed := s.boundArmed(); !call || !armed {
		t.Fatalf("after the cancel: call %v, bound armed %v; want both", call, armed)
	}
}

// TestCancelAnsweredWithinBound: an agent that answers the cancelled
// prompt within the bound ends the turn as interrupted, as it ends it,
// and the call and its bound go with the answer.
func TestCancelAnsweredWithinBound(t *testing.T) {
	r := newRig(t, script.Script{Turns: []script.Turn{stuckTurn}})
	s := r.mustOpen(provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvPermissionRequested)
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvTurnInterrupted)
	if len(of(evs, provider.EvProcessingFinished)) != 0 {
		t.Errorf("a finished end too: %v", evs)
	}
	if call, _ := s.boundArmed(); call {
		t.Error("the call outlived its answer")
	}
	if n := len(script.Replied(t, r.log, protocol.MethodSessionPrompt)); n != 1 {
		t.Errorf("%d prompt answers, want 1", n)
	}
}

// TestCancelBoundPasses: an agent that ignores session/cancel has its
// turn ended as cancelled once the bound passes: the open reply is handed
// and then EvProcessingFinished with the cancelled reason, never an
// answer of the agent's.
func TestCancelBoundPasses(t *testing.T) {
	r := newRig(t, script.Script{IgnoreCancel: true, Turns: []script.Turn{stuckTurn}})
	r.p.opts.CancelBound = 50 * time.Millisecond
	s := r.mustOpen(provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvPermissionRequested)
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvProcessingFinished)
	if end := evs[len(evs)-1]; end.Reason != string(protocol.StopReasonCancelled) {
		t.Errorf("end %+v, want the cancelled reason", end)
	}
	replies := of(evs, provider.EvResponse)
	if len(replies) != 1 || replies[0].Text != "working" {
		t.Errorf("replies handed %+v, want the open one", replies)
	}
	if len(of(evs, provider.EvTurnInterrupted)) != 0 {
		t.Errorf("an interrupted end too: %v", evs)
	}
	if call, _ := s.boundArmed(); call {
		t.Error("the call outlived the bound")
	}
	if n := len(script.Replied(t, r.log, protocol.MethodSessionPrompt)); n != 0 {
		t.Errorf("the agent answered %d prompts, want none", n)
	}
	if n := len(script.Requests(t, r.log, protocol.MethodSessionCancel)); n != 1 {
		t.Errorf("%d session/cancel sent, want 1", n)
	}
}

// TestCancelRightAfterPrompt: a Cancel right after SendPrompt, while the
// turn's call may not have written session/prompt yet, reaches the agent
// after session/prompt: the agent ends the turn as cancelled within the
// bound, and nothing restarts it. Repeated, since the prompt is written on
// the turn's own goroutine; the fake plays each scripted turn once, so
// each round has its own.
func TestCancelRightAfterPrompt(t *testing.T) {
	const rounds = 20
	sc := script.Script{}
	for range rounds {
		sc.Turns = append(sc.Turns, script.Turn{Steps: []script.Step{{WaitCancel: true}}})
	}
	r := newRig(t, sc)
	r.p.opts.CancelBound = time.Hour
	s := r.mustOpen(provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	for i := range rounds {
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
		if err := s.Cancel(context.Background()); err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
		for _, ev := range until(t, s, provider.EvTurnInterrupted) {
			if isRestartLine(ev) || ev.Kind == provider.EvProcessingFinished {
				t.Fatalf("round %d: %+v before the interrupted end", i, ev)
			}
		}
	}
	var methods []string
	for _, rec := range script.ReadLog(t, r.log) {
		switch m := rec.Decode().Method; m {
		case protocol.MethodSessionPrompt, protocol.MethodSessionCancel:
			methods = append(methods, m)
		}
	}
	if len(methods) != 2*rounds {
		t.Fatalf("the agent read %v, want %d prompts each followed by its cancel", methods, rounds)
	}
	for i := 0; i < len(methods); i += 2 {
		if methods[i] != protocol.MethodSessionPrompt || methods[i+1] != protocol.MethodSessionCancel {
			t.Fatalf("the agent read %v, want each cancel after its prompt", methods)
		}
	}
	if init := pids(t, r, protocol.MethodInitialize); len(init) != 1 {
		t.Fatalf("initialize read by %v, want one process (no restart)", init)
	}
}

// TestCancelBoundOnTheCancelledCallOnly: Cancel holds the call of the turn it
// cancelled and arms the bound on that one only; one that returned gets none.
// An agent that answers the cancel at once ends the turn, and the next
// prompt's call may already be in place: a bound on that healthy turn would
// kill it and restart the agent. The first turn's Cancel arming late, after
// the next turn started, is played by arming its own call again then.
func TestCancelBoundOnTheCancelledCallOnly(t *testing.T) {
	const bound = 100 * time.Millisecond
	r := newRig(t, script.Script{Turns: []script.Turn{
		{Steps: []script.Step{{WaitCancel: true}}},
		{Steps: []script.Step{{Sleep: (4 * bound).String()}, {Text: "done"}}},
	}})
	r.p.opts.CancelBound = bound
	s := r.mustOpen(provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	ctx := context.Background()
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "stop at once"}); err != nil {
		t.Fatal(err)
	}
	s.mapper.mu.Lock()
	first := s.mapper.call
	s.mapper.mu.Unlock()
	if err := s.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvTurnInterrupted)
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "work longer than the bound"}); err != nil {
		t.Fatal(err)
	}
	if first.live() {
		t.Fatal("the cancelled turn's call outlived its answer")
	}
	first.armBound(bound)
	if call, armed := s.boundArmed(); !call || armed {
		t.Fatalf("the new turn: call %v, bound armed %v; want a call without a bound", call, armed)
	}
	evs := until(t, s, provider.EvProcessingFinished)
	for _, ev := range evs {
		if isRestartLine(ev) {
			t.Fatalf("the agent was restarted: %+v", evs)
		}
	}
	if end := evs[len(evs)-1]; end.Reason != string(protocol.StopReasonEndTurn) {
		t.Errorf("the new turn ended with %q, want end_turn", end.Reason)
	}
	if rep := of(evs, provider.EvResponse); len(rep) != 1 || rep[0].Text != "done" {
		t.Errorf("replies %+v", rep)
	}
	if init := pids(t, r, protocol.MethodInitialize); len(init) != 1 {
		t.Fatalf("initialize read by %v, want one process (no restart)", init)
	}
}
