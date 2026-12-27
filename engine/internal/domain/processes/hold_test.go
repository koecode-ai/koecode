// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package processes

import (
	"testing"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// A project held (the app's import replacing it) refuses the starts of its
// processes, with nothing launched; once released they start. A process
// running, or being started, keeps the project from being held: one check
// under the lock the start takes, so a start and a hold never both
// succeed.
func TestHoldProjectOrdersTheStarts(t *testing.T) {
	h := newHarness(t, nil)
	p := h.define(t, "Web", "sleep 60")

	release, err := h.s.HoldProject(projA)
	if err != nil {
		t.Fatal(err)
	}
	pp, _, err := h.s.Start(projA, p.ID)
	if rpc.Code(err) != koewire.RPCErrorCodeConflict || pp.State == koewire.ProjectProcessStateRunning || pp.PID != nil {
		t.Fatalf("start of a held project: %+v %v, want a conflict and nothing launched", pp, err)
	}
	if h.s.Running(projA) {
		t.Fatal("a refused start runs")
	}
	// Another project is not held.
	q, err := h.s.Define(projB, Input{Name: "Other", Command: "true", Folder: h.root})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.s.Start(projB, q.Process.ID); rpc.Code(err) == koewire.RPCErrorCodeConflict {
		t.Fatalf("a process of another project: %v", err)
	}
	release()

	h.start(t, p.ID)
	want := "a process of project " + projA + " is running"
	if _, err := h.s.HoldProject(projA); rpc.Code(err) != koewire.RPCErrorCodeConflict || err.Error() != want {
		t.Fatalf("hold with a process running: %v, want conflict %q", err, want)
	}
	if _, err := h.s.Stop(projA, p.ID); err != nil {
		t.Fatal(err)
	}

	// A start between its check and its record is seen by the hold.
	end, err := h.s.reserveStart(projA)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.HoldProject(projA); rpc.Code(err) != koewire.RPCErrorCodeConflict {
		t.Fatalf("hold with a start in progress: %v, want conflict", err)
	}
	if !h.s.Running(projA) {
		t.Error("Running does not count a start in progress")
	}
	end()
	release, err = h.s.HoldProject(projA)
	if err != nil {
		t.Fatalf("hold once the start ended: %v", err)
	}
	release()
}
