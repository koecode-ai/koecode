// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"
	"errors"
	"testing"

	"koecode.ai/engine/internal/provider"
)

// The slot holds one message: only the main thread's PostToolUse takes
// it, sent is told before the sender is released, an admit that fails
// ends the wait with its error, and the agent's end with ErrNoTurn; a
// message that leaves the slot frees it for the next.
func TestInTurnSlot(t *testing.T) {
	var s InTurnSlot
	post := HookEvent{HookEventName: "PostToolUse", SessionID: "A1"}
	admit := func() error { return nil }

	w, err := s.Park(provider.Prompt{Text: "uno"}, admit)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Park(provider.Prompt{Text: "dos"}, admit); !errors.Is(err, errInTurnBusy) {
		t.Fatalf("second message parked: %v", err)
	}
	never := func(provider.Prompt) { t.Fatal("sent for a hook that is no safe point") }
	sub := post
	sub.AgentID = "sub-1"
	for _, ev := range []HookEvent{sub, {HookEventName: "PreToolUse", SessionID: "A1"}} {
		if _, ok := s.Take(ev, never); ok {
			t.Fatalf("%s (agent %q) took it", ev.HookEventName, ev.AgentID)
		}
	}
	var sent []string
	p, ok := s.Take(post, func(p provider.Prompt) { sent = append(sent, p.Text) })
	if !ok || p.Text != "uno" || len(sent) != 1 {
		t.Fatalf("take = %+v %v, sent %v", p, ok, sent)
	}
	if err := s.Await(context.Background(), w, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Take(post, never); ok {
		t.Fatal("taken twice")
	}

	refused := errors.New("refused")
	w, _ = s.Park(provider.Prompt{Text: "tres"}, func() error { return refused })
	if _, ok := s.Take(post, never); ok {
		t.Fatal("taken against its admit")
	}
	if err := s.Await(context.Background(), w, nil); !errors.Is(err, refused) {
		t.Fatalf("await = %v", err)
	}

	w, err = s.Park(provider.Prompt{Text: "cuatro"}, admit)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	close(done)
	if err := s.Await(context.Background(), w, done); !errors.Is(err, provider.ErrNoTurn) {
		t.Fatalf("await after the end = %v", err)
	}
	if _, err := s.Park(provider.Prompt{Text: "cinco"}, admit); err != nil {
		t.Fatalf("the slot stayed taken: %v", err)
	}
}
