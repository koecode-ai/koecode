// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// The app's open decisions replace the inbox's open items; the closed ones
// stay and each change is published.
func TestReplaceOpenDecisions(t *testing.T) {
	h := newDecisionHarness(t)
	own, _, err := h.dec.Post(openChoice("Del motor"))
	if err != nil {
		t.Fatal(err)
	}
	closed, _, err := h.dec.Post(openChoice("Cerrada"))
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	if _, err := h.dec.Answer(closed.ID, &zero, "", "Mac"); err != nil {
		t.Fatal(err)
	}
	h.events()

	items := []Decision{{ID: "4D5E6F7A-8B9C-4DAE-BFC0-3B4C5D6E7F8A", Kind: DecisionChoice, Title: "¿Publico?",
		Options: []DecisionOption{{Label: "Sí"}, {Label: "No"}}, Status: StatusOpen, Urgency: UrgencyBlocking, CreatedAt: t0}}
	d := items[0]
	for range 2 {
		if _, err := h.dec.ReplaceOpen(items); err != nil {
			t.Fatal(err)
		}
	}
	open := h.dec.Open()
	if len(open) != 1 || !strings.EqualFold(open[0].ID, d.ID) {
		t.Errorf("open %+v", open)
	}
	all := h.dec.List(true)
	if len(all) != 2 || !strings.EqualFold(all[1].ID, closed.ID) {
		t.Errorf("all %+v", all)
	}
	got := h.events()
	want := []koewire.MessageType{koewire.TypeDecisionRemoved, koewire.TypeDecisionUpsert, koewire.TypeDecisionUpsert}
	if !slices.Equal(got, want) {
		t.Errorf("events %v, want %v (own %s)", got, want, own.ID)
	}
}
