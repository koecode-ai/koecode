// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages_test

import (
	"context"
	"testing"

	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The view reads what each entry waits for from
// the target's live input gate: a change of the gate alone, with the
// queue unchanged, tells the view again (session.queue_changed) when it
// changed what the clients show.

// An entry queued for a session that waits for the user's answer to a
// question shows waiting "user"; the question answered while the turn
// goes on, it waits for the turn's end, and a queue_changed says so.
func TestQueueViewToldAgainWhenTheQuestionCloses(t *testing.T) {
	e := newEngine()
	e.setHolds(idB, session.HoldTurn|session.HoldAwaiting)
	r := newRig(t, e)
	if res := r.s.Send(context.Background(), idA, idB, "hello"); res.Outcome != messages.Queued || res.Waiting != messages.WaitUser {
		t.Fatalf("send: %+v", res)
	}
	r.s.Settle()
	evs := r.queueEvents(idB)
	if len(evs) != 1 || evs[0].Entries[0].Waiting != koewire.QueueWaitingUser {
		t.Fatalf("queued: %+v", evs)
	}
	e.setHolds(idB, session.HoldTurn)
	r.s.Settle()
	evs = r.queueEvents(idB)
	if len(evs) != 2 || len(evs[1].Entries) != 1 || evs[1].Entries[0].Waiting != koewire.QueueWaitingTurnEnd {
		t.Fatalf("after the answer: %+v", evs)
	}
	// A change that leaves the view as it was tells nothing.
	e.setHolds(idB, session.HoldTurn|session.HoldCompacting)
	r.s.Settle()
	if n := len(r.queueEvents(idB)); n != 2 {
		t.Fatalf("an unchanged view told again: %d events", n)
	}
}
