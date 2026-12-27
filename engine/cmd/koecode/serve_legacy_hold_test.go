// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/appfixture"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// legacy.import's «no active plan» and «no running process» hold until
// the project is written. A plan launched, or a process started, at the
// point between the import's checks and its write is refused, and the import
// goes on: the two never both succeed. session.Manager.ReplaceProject's
// critical section covers only the sessions, so checks made before it are not
// enough: a launch or a start in that window would be overwritten.
func TestLegacyImportHoldsTheProjectUntilItIsWritten(t *testing.T) {
	fix := appfixture.Install(t)
	// P's folder is a repository: the plan could be launched.
	planRepo(t, filepath.Join(fix.Root, "web"))
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, nil, []string{"--embedded"})
	c := r.dialKoeWire(t)
	pID := strings.ToLower(appfixture.ProjectP)
	params := map[string]any{"project_id": pID}
	rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, params))

	t.Run("a plan launch", func(t *testing.T) {
		rec, _, err := r.engine.planSvc.CreatePlan(plans.Actor{Kind: plans.ActorUser}, pID,
			plans.PlanFields{Title: ptr("Plan"), Goal: ptr("A plan."), Steps: []plans.StepInput{{Title: "Step", Brief: "Do it."}}})
		if err != nil {
			t.Fatal(err)
		}
		planID := rec.Plan.ID

		var launchErr error
		r.engine.legacy.Held = func(string) {
			_, launchErr = r.engine.runs.Start(planID, plans.Actor{})
		}
		defer func() { r.engine.legacy.Held = nil }()
		rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, params))
		// The conflict of the project held, not any reason the plan could
		// not be launched: those are checked before it.
		if rpc.Code(launchErr) != koewire.RPCErrorCodeConflict || !strings.Contains(launchErr.Error(), "being imported from the app") {
			t.Fatalf("launch during the import: %v, want the import's conflict", launchErr)
		}
		if p := planOf(t, c, planID); plans.HoldsFolders(p.Status) || p.Run != nil {
			t.Errorf("the refused launch changed the plan: %s %v", p.Status, p.Run)
		}
	})

	t.Run("a process start", func(t *testing.T) {
		sleeper := rpctest.Decode[koewire.ProcessDefineResult](t, c.Call(koewire.MethodProcessDefine, &koewire.ProcessDefineParams{ProjectID: pID, Name: "Sleeper", Command: "sleep 30"}))
		var startErr error
		r.engine.legacy.Held = func(string) {
			_, _, startErr = r.engine.procs.Start(pID, sleeper.Process.ID)
		}
		defer func() { r.engine.legacy.Held = nil }()
		res := rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, params))
		if rpc.Code(startErr) != koewire.RPCErrorCodeConflict {
			t.Fatalf("start during the import: %v, want conflict", startErr)
		}
		if r.engine.procs.Running(pID) {
			t.Error("the refused start runs")
		}
		// The import leaves process definitions alone.
		if len(res.Failed) != 0 {
			t.Errorf("import = %s", mustJSON(t, res))
		}
	})

	// Once the import is done, nothing is held.
	sleeper := rpctest.Decode[koewire.ProcessDefineResult](t, c.Call(koewire.MethodProcessDefine, &koewire.ProcessDefineParams{ProjectID: pID, Name: "After", Command: "sleep 30"}))
	if res := c.Call(koewire.MethodProcessStart, &koewire.ProcessStartParams{ProjectID: pID, ProcessID: sleeper.Process.ID}); res.Error != nil {
		t.Fatalf("start after the import: %+v", res.Error)
	}
	if res := c.Call(koewire.MethodProcessStop, &koewire.ProcessStopParams{ProjectID: pID, ProcessID: sleeper.Process.ID}); res.Error != nil {
		t.Fatal(res.Error)
	}
}
