// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"testing"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// A project held (the app's import replacing it) refuses the launch of its
// plans, with no worktree made; once released they launch. A plan active,
// or being launched, keeps the project from being held: one check under
// one lock, so a launch and a hold never both succeed.
func TestHoldProjectOrdersTheLaunches(t *testing.T) {
	f := newRunFixture(t)
	newRepo(t, f.root, "app")
	rec := f.launchableSteps(t, "Plan", "app")
	want := "plan " + itoa(int(rec.Plan.Number)) + " of project " + projA + " is active"

	// A launch between its checks and the plan saved running is seen by
	// the hold.
	end, err := f.svc.BeginLaunch(rec.Plan.ID, projA)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.HoldProject(projA); rpc.Code(err) != koewire.RPCErrorCodeConflict || err.Error() != want {
		t.Fatalf("hold with a launch in progress: %v, want conflict %q", err, want)
	}
	end()

	release, err := f.svc.HoldProject(projA)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.runs.Start(rec.Plan.ID, f.user); rpc.Code(err) != koewire.RPCErrorCodeConflict {
		t.Fatalf("launch of a held project: %v, want conflict", err)
	}
	if p := f.get(t, rec.Plan.ID).Plan; p.Status != rec.Plan.Status || p.Run != nil || worktreeCount(t, f.root) != 1 || len(f.started) != 0 {
		t.Fatalf("a refused launch changed the plan: %s run=%v worktrees=%d", p.Status, p.Run, worktreeCount(t, f.root))
	}
	release()

	if _, err := f.runs.Start(rec.Plan.ID, f.user); err != nil {
		t.Fatalf("launch once released: %v", err)
	}
	if _, err := f.svc.HoldProject(projA); rpc.Code(err) != koewire.RPCErrorCodeConflict || err.Error() != want {
		t.Fatalf("hold with an active plan: %v, want conflict %q", err, want)
	}
}
