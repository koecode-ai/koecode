// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import "testing"

// A turn the gate follows is in progress (InTurn) only once it started: a
// prompt sent counts as running (Running) but has no turn yet, so a signal
// that the agent is at rest is no end of it.
func TestTurnGateInTurn(t *testing.T) {
	var g TurnGate
	if g.InTurn() || g.Running() {
		t.Fatal("a new gate runs a turn")
	}
	if err := g.ask(true); err != nil {
		t.Fatal(err)
	}
	if g.InTurn() || !g.Running() {
		t.Fatalf("a prompt sent: InTurn %v, Running %v; want false, true", g.InTurn(), g.Running())
	}
	g.Opened()
	if !g.InTurn() || !g.Running() {
		t.Fatal("a started turn is not in progress")
	}
	g.Ended()
	if g.InTurn() || g.Running() {
		t.Fatal("an ended turn is in progress")
	}
}
