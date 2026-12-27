// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages_test

import (
	"context"
	"slices"
	"testing"

	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
)

// Koe's context compacts while an event waits for it: the compaction
// swallows nothing. A digest queued while Koe compacts, on its own or
// within a turn, is never typed into the compaction; it goes once the
// compaction is over (the gate's change, or the turn's end), and is
// reported delivered, never dropped.
func TestDigestWaitsForKoesCompaction(t *testing.T) {
	for _, inTurn := range []bool{false, true} {
		e := newEngine()
		e.add(idKoe, "Koe", nil)
		holds := session.HoldCompacting
		if inTurn {
			holds |= session.HoldTurn
		}
		e.setHolds(idKoe, holds)
		r := newRig(t, e)
		if res := r.s.Queue(context.Background(), messages.Entry{Target: idKoe, Text: "[KoeCode] digest", Kind: messages.KindDigest,
			Origin: provenance.Digest()}); res.Outcome != messages.Queued {
			t.Fatalf("in turn %v: digest %+v", inTurn, res)
		}
		r.s.Settle()
		if got := e.texts(idKoe); len(got) != 0 {
			t.Fatalf("in turn %v: typed into the compaction: %q", inTurn, got)
		}
		if inTurn {
			// The compaction ends and the turn goes on: still not now.
			e.setHolds(idKoe, session.HoldTurn)
			r.s.Settle()
			if got := e.texts(idKoe); len(got) != 0 {
				t.Fatalf("typed into the turn: %q", got)
			}
			e.endTurn(idKoe)
		} else {
			e.setHolds(idKoe, 0)
		}
		r.s.Settle()
		if got := e.texts(idKoe); !slices.Equal(got, []string{"[KoeCode] digest"}) {
			t.Fatalf("in turn %v: after the compaction %q", inTurn, got)
		}
		e.endTurn(idKoe, e.last(t, idKoe).ID)
		r.s.Settle()
		if reps := r.reported(); len(reps) != 1 || !reps[0].Delivered || reps[0].Entry.Kind != messages.KindDigest {
			t.Fatalf("in turn %v: reports %+v", inTurn, reps)
		}
		if n := r.s.Pending(idKoe); n != 0 {
			t.Fatalf("in turn %v: %d left in Koe's queue", inTurn, n)
		}
	}
}
