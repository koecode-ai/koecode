// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// stepMCPCalls is a session writing a plan made of steps: its tree, one
// more step inside it, reading it and trying to launch it.
var stepMCPCalls = []script.MCPToolCall{
	{Name: "create_plan", Arguments: map[string]any{"title": "Pasos", "goal": "Un plan de pasos", "steps": []any{
		map[string]any{"title": "Motor", "workspace": true, "contract": map[string]any{"criteria": []any{
			map[string]any{"text": "El método responde.", "check": "go test ./..."},
		}}, "steps": []any{
			map[string]any{"title": "Protocolo", "brief": "Añade el método al esquema."},
		}},
		map[string]any{"title": "Revisión", "kind": "review"},
	}}},
	{Name: "add_steps", Arguments: map[string]any{"parent": "Motor", "steps": []any{
		map[string]any{"title": "Servidor", "depends_on": []any{"Protocolo"}},
	}}},
	{Name: "get_plan"},
	{Name: "start_plan"},
}

// nextPlanUpsert is the next plan.upsert c receives.
func nextPlanUpsert(t *testing.T, c *testclient.KoeWire) *koewire.PlanUpsert {
	t.Helper()
	for {
		fr, _, err := c.Frame(testutil.Context(t, 10*time.Second))
		if err != nil {
			t.Fatalf("waiting for a plan.upsert: %v", err)
		}
		if up, ok := fr.Msg.(*koewire.PlanUpsert); ok {
			return up
		}
	}
}

// A plan made of steps on the real engine. A session writes it with the
// MCP tools; a client gets its tree in the
// events and in plan.get, and each step in full with plan.step; launching it is
// refused, by the tool and by the client's method alike, for the review
// step it has with no contract to judge; and all of it is read the same
// after a restart.
func TestServePlanSteps(t *testing.T) {
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	sc := script.Script{Turns: [][]script.Step{{
		{MCP: &script.MCPSession{Out: out, Calls: stepMCPCalls}},
		script.Say("Hecho: {{prompt}}"),
		script.Stop(),
	}}}
	data, root := t.TempDir(), t.TempDir()
	r := startServeAt(t, data, root, sc, nil)
	proj, err := r.engine.mgr.CreateProject(koewire.Project{Name: "Proyecto", Color: "blue", Icon: "folder", RootDirectory: &root})
	if err != nil {
		t.Fatal(err)
	}
	c := r.dialKoeWire(t)

	web := clientJSON[koewire.Session](t, r, "session", "create", proj.ID, "--name", "web")
	waitState(t, r, web.ID, "ready")
	const prompt = "Define el plan"
	if turn := clientJSON[client.Turn](t, r, "send", web.ID, prompt, "--wait"); turn.Outcome != client.OutcomeFinished {
		t.Fatalf("turn %+v", turn)
	}
	run := readMCPCalls(t, out, prompt, len(stepMCPCalls))
	for _, tool := range []string{"add_steps", "update_step", "remove_step"} {
		if !slices.Contains(run.tools, tool) {
			t.Errorf("a session's tools lack %s", tool)
		}
	}
	for i, txt := range run.texts[:3] {
		if run.isErr[i] {
			t.Fatalf("%s: %s", stepMCPCalls[i].Name, txt)
		}
	}
	var got struct {
		Steps []struct {
			Number int
			Title  string
			Steps  []struct {
				Number    int
				Title     string
				DependsOn []int `json:"depends_on"`
			}
		}
	}
	if err := json.Unmarshal([]byte(run.texts[2]), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Steps) != 2 || got.Steps[0].Title != "Motor" || len(got.Steps[0].Steps) != 2 ||
		got.Steps[0].Steps[1].Title != "Servidor" || !slices.Equal(got.Steps[0].Steps[1].DependsOn, []int{2}) {
		t.Errorf("get_plan: %s", run.texts[2])
	}
	// Its review step is in no step with a contract, and the tool says so.
	if !run.isErr[3] || !strings.Contains(run.texts[3], "cannot be started: step #3 «Revisión» is a review step and no step that holds it has a contract") {
		t.Errorf("start_plan: %s", run.texts[3])
	}

	// The events carry the tree.
	created, added := nextPlanUpsert(t, c), nextPlanUpsert(t, c)
	if len(created.StepIDs) != 3 || len(created.Plan.Steps) != 3 || len(added.StepIDs) != 4 || len(added.Plan.Steps) != 1 || added.Plan.Steps[0].Title != "Servidor" {
		t.Errorf("plan.upsert: %d ids and %d steps, then %d ids and %d steps",
			len(created.StepIDs), len(created.Plan.Steps), len(added.StepIDs), len(added.Plan.Steps))
	}
	planID := created.Plan.ID

	// Reading it: the list, the plan and each step.
	read := func(c *testclient.KoeWire) (koewire.Plan, string) {
		t.Helper()
		list := rpctest.Decode[koewire.PlanListResult](t, c.Call(koewire.MethodPlanList, &koewire.PlanListParams{ProjectID: proj.ID}))
		plan := rpctest.Decode[koewire.PlanGetResult](t, c.Call(koewire.MethodPlanGet, &koewire.PlanGetParams{PlanID: planID})).Plan
		if len(list.Plans) != 1 || list.Plans[0].Title != "Pasos" || plan.Status != koewire.PlanStatusDrafting || plan.Run != nil {
			t.Fatalf("plan.list %+v, plan.get %+v", list.Plans, plan)
		}
		b, err := json.Marshal(struct {
			Summary koewire.PlanSummary
			Plan    koewire.Plan
		}{list.Plans[0], plan})
		if err != nil {
			t.Fatal(err)
		}
		return plan, string(b)
	}
	steps := func(c *testclient.KoeWire, plan koewire.Plan) string {
		t.Helper()
		var all []koewire.PlanStep
		for _, s := range plan.Steps {
			if s.Brief != nil || s.Contract != nil || s.Status == nil {
				t.Errorf("plan.get carries step #%d whole", s.Number)
			}
			res := rpctest.Decode[koewire.PlanStepResult](t, c.Call(koewire.MethodPlanStep, &koewire.PlanStepParams{PlanID: planID, StepID: s.ID}))
			all = append(all, res.Step)
		}
		b, err := json.Marshal(all)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	plan, before := read(c)
	if len(plan.Steps) != 4 || !strings.Contains(before, `"step_count":4`) {
		t.Fatalf("plan.get: %s", before)
	}
	full := steps(c, plan)
	if !strings.Contains(full, `"brief":"Añade el método al esquema."`) || !strings.Contains(full, `"text":"El método responde."`) {
		t.Errorf("plan.step: %s", full)
	}
	// A client is refused the same launch, and writes no plan of steps.
	if res := c.Call(koewire.MethodPlanStart, &koewire.PlanStartParams{PlanID: planID}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams {
		t.Errorf("plan.start: %+v", res)
	}

	// After a restart of the engine, the same plan and the same steps.
	r.stopServe(t)
	r = startServeAt(t, data, root, sc, nil)
	again := r.dialKoeWire(t)
	plan, after := read(again)
	if after != before {
		t.Errorf("after the restart:\n%s\nbefore:\n%s", after, before)
	}
	if got := steps(again, plan); got != full {
		t.Errorf("the steps after the restart:\n%s\nbefore:\n%s", got, full)
	}
}
