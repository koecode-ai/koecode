// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
)

// TestAnswerAfterTurnCompleted: a server that writes turn/started, the
// turn's items and turn/completed, and only then answers turn/start, has
// the turn end (the session is not left in it), and the next prompt, one
// that must start a turn of its own (NewTurn), starts a new turn. Nothing
// reads a record of turns already ended: the connection hands the answer
// after the turn's notifications, and the answer opens nothing.
func TestAnswerAfterTurnCompleted(t *testing.T) {
	r := newRig(t, "", script.EnvMode+"="+script.ModeLateAnswer)
	s := r.mustOpen("s1", provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "one", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvProcessingFinished)
	if len(ofKind(evs, provider.EvProcessingStarted)) != 1 || len(ofKind(evs, provider.EvResponse)) != 1 {
		t.Fatalf("first turn %v", kinds(evs))
	}
	if s.mapper.inTurn() {
		_, turn := s.mapper.activeTurn()
		t.Fatalf("the session is still in a turn (%q) after turn/completed", turn)
	}
	err := s.SendPrompt(context.Background(), provider.Prompt{Text: "two", MessageID: "m-2", NewTurn: true})
	if errors.Is(err, provider.ErrBusy) {
		t.Fatal("the next prompt is refused: the ended turn was opened again by its answer")
	}
	if err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, provider.EvProcessingFinished)
	if sub := ofKind(evs, provider.EvPromptSubmitted); len(sub) != 1 || sub[0].MessageID != "m-2" || len(ofKind(evs, provider.EvProcessingStarted)) != 1 {
		t.Fatalf("second turn %v", kinds(evs))
	}
	methods := script.Methods(t, r.log)
	if n := len(script.Requests(t, r.log, protocol.MethodTurnStart)); n != 2 || slices.Contains(methods, protocol.MethodTurnSteer) {
		t.Fatalf("%d turn/start, methods %v", n, methods)
	}
}

// TestAnswerBeforeTurnStarted: a server that answers turn/start before it
// writes turn/started has the turn open on turn/started, not on the
// answer, and end on turn/completed.
func TestAnswerBeforeTurnStarted(t *testing.T) {
	r := newRig(t, "", script.EnvMode+"="+script.ModeHoldTurn)
	s := r.mustOpen("s1", provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "one", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	if _, turn := s.mapper.activeTurn(); turn != "" {
		t.Fatalf("turn %q opened by the answer to turn/start", turn)
	}
	release(t, s)
	evs := until(t, s, provider.EvProcessingFinished)
	if evs[0].Kind != provider.EvProcessingStarted || len(ofKind(evs, provider.EvPromptSubmitted)) != 1 || len(ofKind(evs, provider.EvResponse)) != 1 {
		t.Fatalf("turn %v", kinds(evs))
	}
	if s.mapper.inTurn() {
		t.Fatal("the session is still in a turn after turn/completed")
	}
}

// TestCancelBeforeTurnStarted: a Cancel after turn/start was answered but
// before turn/started came sends nothing yet; once the prompt's turn
// starts and its user message names it, the handler interrupts that turn,
// once.
func TestCancelBeforeTurnStarted(t *testing.T) {
	r := newRig(t, "", script.EnvMode+"="+script.ModeHoldTurn)
	s := r.mustOpen("s1", provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "one", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatalf("cancel before turn/started: %v", err)
	}
	if n := len(script.Requests(t, r.log, protocol.MethodTurnInterrupt)); n != 0 {
		t.Fatalf("%d turn/interrupt before the turn was known", n)
	}
	release(t, s)
	until(t, s, provider.EvProcessingFinished)
	var turns struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := s.srv.Conn.Call(context.Background(), protocol.MethodThreadTurnsList, map[string]any{"threadId": s.AgentSessionID()}, &turns); err != nil {
		t.Fatal(err)
	}
	stops := script.Requests(t, r.log, protocol.MethodTurnInterrupt)
	if len(turns.Data) != 1 || len(stops) != 1 {
		t.Fatalf("turns %+v, turn/interrupt %d", turns.Data, len(stops))
	}
	var p protocol.TurnInterruptParams
	if err := json.Unmarshal(stops[0].Params, &p); err != nil {
		t.Fatal(err)
	}
	if p.TurnID != turns.Data[0].ID || p.ThreadID != s.AgentSessionID() {
		t.Fatalf("turn/interrupt %+v, want turn %s of thread %s", p, turns.Data[0].ID, s.AgentSessionID())
	}
}

// release lets the turn the fake holds (script.ModeHoldTurn) play.
func release(t *testing.T, s *session) {
	t.Helper()
	if err := s.srv.Conn.Call(context.Background(), script.MethodRelease, nil, nil); err != nil {
		t.Fatal(err)
	}
}
