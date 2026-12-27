// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// networkPlan starts a plan of one step whose Claude Code plays ps, with
// the engine reading net as the system's network; launches is the file
// where each `claude -p` the engine starts leaves a line.
func networkPlan(t *testing.T, ps script.PrintScript, net platform.Network, more func(*serveHooks)) (r *serveRun, c *testclient.KoeWire, planID, launches string) {
	t.Helper()
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	data := t.TempDir()
	planRepo(t, repo, "a")
	env := planRunEnv(t, data, filepath.Join(dir, "worktrees"), script.Script{PrintMode: &ps})
	launches = filepath.Join(dir, "launches")
	r = startServeAt(t, data, repo, script.Script{}, func(h *serveHooks) {
		env(h)
		h.network = net
		run := []string{h.printExecutable}
		h.printExecutable = fakecli.Write(t, filepath.Join(dir, "claude"), fakecli.Spec{
			Cases: []fakecli.Case{{Prefix: []string{"-p"}, Spec: fakecli.Spec{Runs: launches, Mark: "launch", Exec: run}}},
			Exec:  run,
		})
		if more != nil {
			more(h)
		}
	})
	c = r.dialKoeWire(t)
	plan := stepPlanOf(t, r, c, repo, []plans.StepInput{{Title: "Uno", Brief: "Haz el trabajo."}})
	rpctest.Decode[koewire.PlanStartResult](t, c.Call(koewire.MethodPlanStart, &koewire.PlanStartParams{PlanID: plan.ID}))
	return r, c, plan.ID, launches
}

// countLaunches is how many `claude -p` the engine started.
func countLaunches(launches string) int {
	b, _ := os.ReadFile(launches)
	return strings.Count(string(b), "launch")
}

// waitPlan waits until ok holds of the plan, failing after within.
func waitPlan(t *testing.T, c *testclient.KoeWire, planID string, within time.Duration, what string, ok func(koewire.Plan) bool) koewire.Plan {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		plan := planOf(t, c, planID)
		if ok(plan) {
			return plan
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s:\n%s", what, jsonOf(plan))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// claudeHeld: the plan shows Claude Code held.
func claudeHeld(p koewire.Plan) bool {
	return p.Run != nil && len(p.Run.Holds) == 1 && p.Run.Holds[0].Agent == "claude_code"
}

// wantGoesOn: the plan's step neither stopped nor spent its relaunch.
func wantGoesOn(t *testing.T, plan koewire.Plan) {
	t.Helper()
	if s := plan.Steps[0]; s.Stop != nil || s.Relaunched != nil {
		t.Fatalf("the step stopped or spent its relaunch: %s", jsonOf(s))
	}
}

// A plan's Claude Code that cannot reach its service (it announces
// retries with no HTTP status, then ends its turn on that API error) is
// held, not cut off: twice in a row, which once stopped the step, the
// step goes on. And with the system's network down, a silent agent is not
// cut off for its silence.
func TestServePlanNetworkFailures(t *testing.T) {
	t.Run("connection failed twice", func(t *testing.T) {
		const retry = `{"type":"system","subtype":"api_retry","attempt":1,"max_retries":10,"retry_delay_ms":500,"error_status":null,"error":"unknown"}`
		const failed = "API Error: Can't reach the API server — check your internet or DNS (ENOTFOUND)"
		ps := script.PrintScript{
			Steps: []script.PrintStep{{Raw: retry}, {Raw: retry},
				{Raw: `{"type":"assistant","message":{"model":"<synthetic>","role":"assistant","content":[{"type":"text","text":"` + failed + `"}]},"error":"server_error","is_api_error_message":true}`}},
			Result: failed, IsError: true, Exit: 1,
			ResultFields: map[string]any{"subtype": "success", "terminal_reason": "api_error", "api_error": "connection_failed", "api_error_status": nil},
		}
		net := platform.NewFakeNetwork(platform.NetOffline)
		r, c, planID, launches := networkPlan(t, ps, net, nil)

		// With no network, it is held until the network comes back.
		plan := waitPlan(t, c, planID, 60*time.Second, "Claude Code not held", claudeHeld)
		if h := plan.Run.Holds[0]; h.Cause != koewire.PlanHoldCauseNetwork {
			t.Fatalf("hold %+v", h)
		}
		wantGoesOn(t, plan)
		if n := countLaunches(launches); n != 1 {
			t.Fatalf("%d launches with no network", n)
		}
		// The network back: launched again at once, it fails the same way
		// and is held again, with the backoff.
		net.Set(platform.NetOnline)
		deadline := time.Now().Add(60 * time.Second)
		for countLaunches(launches) < 2 || len(r.engine.jobs.Live()) != 0 {
			if time.Now().After(deadline) {
				t.Fatal("not launched again when the network came back, or its agent did not end")
			}
			time.Sleep(100 * time.Millisecond)
		}
		plan = waitPlan(t, c, planID, 60*time.Second, "Claude Code not held again", claudeHeld)
		wantGoesOn(t, plan)
		if st := plan.Status; st != koewire.PlanStatusRunning {
			t.Fatalf("plan %s", st)
		}
	})

	t.Run("silent with no network", func(t *testing.T) {
		// The stall's limit is checked every 200 ms on the agents' own
		// clock, which only the test moves.
		const stall = 2 * time.Second
		net := platform.NewFakeNetwork(platform.NetOffline)
		clock := providertest.NewClock()
		r, c, planID, launches := networkPlan(t, script.PrintScript{Steps: []script.PrintStep{{SleepMS: 120_000}}}, net,
			func(h *serveHooks) { h.printStall, h.printClock = stall, clock })
		deadline := time.Now().Add(60 * time.Second)
		for countLaunches(launches) < 1 || len(r.engine.jobs.Live()) == 0 {
			if time.Now().After(deadline) {
				t.Fatal("the agent did not start")
			}
			time.Sleep(100 * time.Millisecond)
		}
		// checked waits for the agent's watch to check its limits a few
		// times from now (two reads of the clock a check). A watch that
		// stopped the agent reads it no more, but for its end: it never
		// gets there.
		checked := func(what string) {
			t.Helper()
			n, deadline := clock.Reads()+8, time.Now().Add(30*time.Second)
			for clock.Reads() < n {
				if time.Now().After(deadline) {
					t.Fatalf("%s: the agent's watch no longer reads its clock", what)
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		// Silent three times the stall limit, with no network: it works on.
		clock.Advance(3 * stall)
		checked("cut off with no network")
		plan := planOf(t, c, planID)
		if n := len(r.engine.jobs.Live()); n != 1 || claudeHeld(plan) {
			t.Fatalf("cut off with no network: %d agents, %s", n, jsonOf(plan))
		}
		wantGoesOn(t, plan)
		// The network back and the agent still silent past the stall limit:
		// the stall cuts it, and as the network fell since its last output,
		// it is held, not counted.
		net.Set(platform.NetOnline)
		checked("the network's return")
		clock.Advance(2 * stall)
		plan = waitPlan(t, c, planID, 60*time.Second, "the silent agent was not held", claudeHeld)
		wantGoesOn(t, plan)
		if n := countLaunches(launches); n != 1 {
			t.Fatalf("%d launches", n)
		}
	})
}
