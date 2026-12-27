// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

import (
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestE2EKoeWirePlanBoard(t *testing.T) {
	out := filepath.Join(t.TempDir(), "plans.jsonl")
	e := startEngineTCP(t, script.Script{Turns: [][]script.Step{{orchMCP(out,
		orchCall("create_plan", map[string]any{"title": "First", "steps": []any{map[string]any{"title": "One"}, map[string]any{"title": "Two"}}}),
		orchCall("create_plan", map[string]any{"title": "Second", "steps": []any{map[string]any{"title": "Three"}}})), script.Stop()}}})
	ipad := newKoeWireDevice(t, "iPad")
	eng := ipad.pairPIN(t, e)

	// The plans, made on the local socket.
	c4, err := client.Dial(koewirectx(t), client.Options{Socket: e.sock, DeviceName: "e2e", AppVersion: "e2e"})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { c4.Close() })
	proj := call(t, c4, koewire.RPCProjectCreate,
		&koewire.ProjectCreateParams{Name: orchProject, RootDirectory: e.cwd}).Project

	// The iPad, over TCP+mTLS.
	s := clientJSON[koewire.Session](t, e, "session", "create", orchProject, "--name", "web")
	e.waitState(t, s.ID, "ready")
	if turn := clientJSON[client.Turn](t, e, "send", s.ID, "Plans", "--wait"); turn.Outcome != client.OutcomeFinished {
		t.Fatal(turn)
	}
	if calls := mcpCalls(t, out, "Plans"); len(calls) != 2 {
		t.Fatal(calls)
	}
	pad := ipad.dial(t, eng)
	var planA, planB string

	// The project's open plans, both drafting, with their steps.
	list := call(t, pad, koewire.RPCPlanList, &koewire.PlanListParams{ProjectID: proj.ID}).Plans
	steps := map[string]int64{}
	for _, p := range list {
		if p.Status != koewire.PlanStatusDrafting || p.DoneStepCount == nil || *p.DoneStepCount != 0 || p.StepCount == nil {
			t.Fatalf("plan on the iPad %+v", p)
		}
		steps[p.ID] = *p.StepCount
		if p.Number == 1 {
			planA = p.ID
		} else {
			planB = p.ID
		}
	}
	if len(list) != 2 || steps[planA] != 2 || steps[planB] != 1 {
		t.Fatalf("plan.list %+v", list)
	}
	plan := call(t, pad, koewire.RPCPlanGet, &koewire.PlanGetParams{PlanID: planA}).Plan

	if len(plan.Steps) != 2 || plan.Steps[0].Title != "One" {
		t.Fatal(plan)
	}
	call(t, pad, koewire.RPCPlanArchive, &koewire.PlanArchiveParams{PlanID: planA})
	if got := call(t, c4, koewire.RPCPlanGet, &koewire.PlanGetParams{PlanID: planA}).Plan; got.Status != koewire.PlanStatusArchived {
		t.Fatal(got)
	}
	up := koewireUntil(t, pad, "plan.upsert with the archive", func(m koewire.Message) bool {
		u, ok := m.(*koewire.PlanUpsert)
		return ok && u.Plan.ID == planA && u.Plan.Status == koewire.PlanStatusArchived
	}).(*koewire.PlanUpsert)
	// What each step launches changes with the archive, so both come.
	if up.ProjectID != proj.ID || len(up.StepIDs) != 2 || up.StepIDs[0] != plan.Steps[0].ID || up.StepIDs[1] != plan.Steps[1].ID || len(up.Plan.Steps) != 2 {
		t.Fatal(up)
	}
}
