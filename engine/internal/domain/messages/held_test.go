// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages_test

import (
	"context"
	"slices"
	"sync"
	"testing"

	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
)

// heldItems are the items the fake sessions' records hold (Config.Held):
// a clear runs with no turn; the others are delivered through the fake
// engine, under the queue's message id, and leave the record once taken.
type heldItems struct {
	e     *engine
	mu    sync.Mutex
	items map[string][]session.HeldKind
	ran   []string
}

func (h *heldItems) hold(id string, kinds ...session.HeldKind) {
	h.mu.Lock()
	h.items[id] = append(h.items[id], kinds...)
	h.mu.Unlock()
}

func (h *heldItems) NextHeld(id string) (session.HeldKind, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if k := h.items[ids.Norm(id)]; len(k) > 0 {
		return k[0], true
	}
	return "", false
}

func (h *heldItems) DeliverHeld(ctx context.Context, id string, kind session.HeldKind, messageID string) (session.NotNow, error) {
	id = ids.Norm(id)
	if next, ok := h.NextHeld(id); !ok || next != kind {
		return "", session.ErrNoHeld
	}
	if kind != session.HeldClear {
		why, err := h.e.deliver(ctx, id, session.Delivery{ID: messageID, Text: string(kind), Origin: provenance.App()})
		if why != "" || err != nil {
			return why, err
		}
	}
	h.mu.Lock()
	h.items[id] = h.items[id][1:]
	h.ran = append(h.ran, string(kind))
	h.mu.Unlock()
	return "", nil
}

// What a session's record holds goes before anything
// queued for it, in its order (a clear, which opens no turn, then the
// handoffs), and the queue's own entries follow one per turn, each after
// the turn of the one before ended. A message sent meanwhile does not jump
// ahead of a held item.
func TestHeldItemsGoFirst(t *testing.T) {
	e := newEngine()
	e.add(idKoe, "Koe", nil)
	e.setHolds(idKoe, session.HoldTurn)
	h := &heldItems{e: e, items: map[string][]session.HeldKind{}}
	r := newRig(t, e, func(c *messages.Config) { c.Held = h })
	ctx := context.Background()
	if res := r.s.Send(ctx, idA, idKoe, "from alpha"); res.Outcome != messages.Queued {
		t.Fatalf("message: %+v", res)
	}
	if res := r.s.Queue(ctx, messages.Entry{Target: idKoe, Text: "[KoeCode] digest", Kind: messages.KindDigest,
		Origin: provenance.Digest()}); res.Outcome != messages.Queued {
		t.Fatalf("digest: %+v", res)
	}
	h.hold(idKoe, session.HeldClear, session.HeldClearHandoff, session.HeldKoeHandoff)

	// Koe's own turn ends: the clear runs, and its handoff goes.
	e.endTurn(idKoe)
	r.s.Settle()
	if got := e.texts(idKoe); !slices.Equal(got, []string{"clear_handoff"}) {
		t.Fatalf("after the turn: %q", got)
	}
	// Sent now, with the gate open between turns, it waits behind Koe's
	// handoff.
	e.setHolds(idKoe, 0)
	if res := r.s.Send(ctx, idB, idKoe, "from beta"); res.Outcome != messages.Queued {
		t.Fatalf("a message ahead of a held item: %+v", res)
	}
	r.s.Settle()
	want := []string{"clear_handoff", "koe_handoff", "from alpha", "[KoeCode] digest", "from beta"}
	for i := 1; i < len(want); i++ {
		if got := e.texts(idKoe); len(got) != i {
			t.Fatalf("before turn %d ended: %q", i, got)
		}
		e.endTurn(idKoe, e.last(t, idKoe).ID)
		r.s.Settle()
		if got := e.texts(idKoe); !slices.Equal(got, want[:i+1]) {
			t.Fatalf("turn %d: %q, want %q", i+1, got, want[:i+1])
		}
	}
	h.mu.Lock()
	ran := slices.Clone(h.ran)
	h.mu.Unlock()
	if !slices.Equal(ran, []string{"clear", "clear_handoff", "koe_handoff"}) {
		t.Fatalf("held items ran %q", ran)
	}
}
