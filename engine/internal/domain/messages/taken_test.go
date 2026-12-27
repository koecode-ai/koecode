// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// When a session's footprint turns to taken_by_user on the bus, Koe's
// messages queued for it outside a turn the user opened leave the queue
// with the drop notice to Koe and Config.Taken told; the ones of a turn
// the user opened stay, across a restart too (Entry.UserTurn is saved).
func TestTakenDropsKoesMessagesOutsideTheUsersTurn(t *testing.T) {
	e := newEngine()
	var taken []messages.Discarded
	path := filepath.Join(t.TempDir(), messages.FileName)
	r := newRig(t, e, func(c *messages.Config) {
		c.Path = path
		c.Taken = func(_ koewire.Session, d []messages.Discarded) { taken = append(taken, d...) }
	})
	e.mu.Lock()
	e.holds[idB] = session.HoldTurn
	e.mu.Unlock()
	ctx := context.Background()
	koe := provenance.Koe("log-1")
	for _, m := range []struct {
		text     string
		userTurn bool
		origin   provenance.Origin
	}{
		{"on my own", false, koe},
		{"the user asked", true, koe},
		{"a session's", false, provenance.Origin{}},
	} {
		res := r.s.SendWith(ctx, idA, idB, m.text, messages.SendOptions{Origin: m.origin, UserTurn: m.userTurn})
		if res.Outcome != messages.Queued {
			t.Fatalf("%s: %+v", m.text, res)
		}
	}
	// Koe's footprint (none to koe) drops nothing.
	koeFP := koewire.SessionKoeFootprintKoe
	r.s.Handle(session.Event{Frame: &koewire.SessionPatch{SessionID: idB, Changes: koewire.SessionChanges{KoeFootprint: &koeFP}}})
	if n := r.s.Pending(idB); n != 3 {
		t.Fatalf("pending %d", n)
	}
	r.restart(t)
	tk := koewire.SessionKoeFootprintTakenByUser
	r.s.Handle(session.Event{Frame: &koewire.SessionPatch{SessionID: idB, Changes: koewire.SessionChanges{KoeFootprint: &tk}}})
	if n := r.s.Pending(idB); n != 2 {
		t.Fatalf("pending after the take %d", n)
	}
	if len(taken) != 1 || taken[0].Text != "on my own" {
		t.Fatalf("taken %+v", taken)
	}
	// The sender (idA here) has the drop notice in its queue.
	if n := r.s.Pending(idA); n != 1 {
		t.Fatalf("notices %d", n)
	}
	e.mu.Lock()
	e.holds[idB] = 0
	e.mu.Unlock()
	r.s.Settle()
	var notice string
	e.mu.Lock()
	for _, d := range e.got {
		if d.to == idA {
			notice = d.Text
		}
	}
	e.mu.Unlock()
	if !strings.Contains(notice, "took the session over") || !strings.Contains(notice, "on my own") {
		t.Fatalf("notice %q", notice)
	}
}
