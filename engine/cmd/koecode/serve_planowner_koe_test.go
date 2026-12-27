// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package main

// A plan Koe owns, and the machine that carries Koe's footprint, on the
// real engine with fakeclaude as Koe and as the plan's agents.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// toolResults are the tools/call fakeclaude recorded in path, by tool:
// each call's text and whether it failed.
func toolResults(t *testing.T, path string) map[string][]mcpCallResult {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	out := map[string][]mcpCallResult{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var x script.MCPExchange
		if json.Unmarshal([]byte(line), &x) != nil || x.Method != "tools/call" {
			continue
		}
		var res struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		}
		if json.Unmarshal(x.Result, &res) != nil || len(res.Content) == 0 {
			out[x.Tool] = append(out[x.Tool], mcpCallResult{text: x.Failure + string(x.Error), isErr: true})
			continue
		}
		out[x.Tool] = append(out[x.Tool], mcpCallResult{text: res.Content[0].Text, isErr: res.IsError})
	}
	return out
}

type mcpCallResult struct {
	text  string
	isErr bool
}

// A plan whose owner is Koe:
//   - the stopped step reaches Koe through its queue; Koe escalates it,
//     tied to the plan, in that turn: Koe is not blocked;
//   - the escalation answered with the step still stopped, Koe is told
//     what the plan needs and its turn ends without acting: Koe's session
//     is blocked by the plan and the alert point tells the user;
//   - Koe paused and the plan paused for lack of disk: Koe is blocked by
//     the plan at once, with no message delivered;
//   - Koe resumed, the disk message reaches it, and in that turn (not the
//     user's) resume_plan is accepted and start_plan of another plan is
//     refused; the plan completes and Koe is blocked by nothing.
func TestServePlanOwnerKoe(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	out := filepath.Join(t.TempDir(), "koe-mcp.jsonl")
	sc := script.Script{Turns: [][]script.Step{{{
		PromptContains: []script.PromptCase{
			{When: []string{"PAUSED for lack of disk"}, Steps: []script.Step{
				// A turn long enough to see Koe out of its block while it
				// runs, before it resumes the plan.
				{SleepMS: 4000},
				{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{
					{Name: "resume_plan", Arguments: map[string]any{"project": "Proyecto", "plan": "1"}},
					{Name: "start_plan", Arguments: map[string]any{"project": "Proyecto", "plan": "2"}},
				}}},
				script.Say("Espacio liberado"), script.Stop(),
			}},
			{When: []string{"NEEDS NOW"}, Steps: []script.Step{script.Say("Sigue igual"), script.Stop()}},
			{When: []string{"STOPPED"}, Steps: []script.Step{
				{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{
					{Name: "post_decision", Arguments: map[string]any{
						"title": "¿Transporte de la telemetría?", "context": "El paso 1 lo pregunta.", "project": "Proyecto", "plan": "1",
						"options": []any{"MQTT", "HTTP"},
					}},
				}}},
				script.Say("Escalado"), script.Stop(),
			}},
		},
		Default: []script.Step{script.Say("Visto"), script.Stop()},
	}}}}

	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	data := t.TempDir()
	planRepo(t, repo, "a")
	agents := filepath.Join(dir, "agents.jsonl")
	worktrees := filepath.Join(dir, "worktrees")
	env := planRunEnv(t, data, worktrees, askingSteps(agents))
	logAgentCalls(t, agents)
	// The disk guard on, with the free space the test says.
	settings, _ := json.Marshal(plans.Settings{WorktreeRoot: worktrees, AgentTimeoutMinutes: 15, MinFreeDiskGB: 1})
	if err := os.WriteFile(filepath.Join(data, plans.DirName, plans.SettingsFileName), settings, 0o600); err != nil {
		t.Fatal(err)
	}
	var free atomic.Uint64
	free.Store(1 << 40)
	testutil.SetHome(t, t.TempDir())
	r := startServeFlags(t, data, repo, sc, func(h *serveHooks) {
		env(h)
		h.readLoad = idleMachine
		h.freeSpace = func(string) (uint64, error) { return free.Load(), nil }
	}, []string{serveTCP})
	log := &frameLog{}
	c := r.dialDeviceLogged(t, "iPhone", log)
	koe := rpctest.Decode[koewire.KoeEnsureResult](t, c.Call(koewire.MethodKoeEnsure, &koewire.KoeEnsureParams{})).Session
	waitState(t, r, koe.ID, "ready")

	plan := askingPlan(t, r, c, repo)
	rec, _, err := r.engine.planSvc.CreatePlan(plans.Actor{Kind: plans.ActorUser}, plan.ProjectID,
		plans.PlanFields{Title: ptr("Otro"), Goal: ptr("Otro plan."), Steps: []plans.StepInput{{Title: "Otro", Brief: "Escribe otro.txt."}}})
	if err != nil {
		t.Fatal(err)
	}
	other := rec.Plan
	if other.Number != 2 {
		t.Fatalf("the other plan is number %d", other.Number)
	}
	launchOwnedBy(t, r, c, plan, koewire.PlanOwnerKindKoe, "")
	waitStopped(t, c, plan.ID, 30*time.Second)

	// Koe gets it and escalates it, tied to the plan: no block.
	var decision koewire.Decision
	testutil.Eventually(t, "Koe's escalation about the plan", 30*time.Second, func() bool {
		d := rpctest.Decode[koewire.DecisionListResult](t, c.Call(koewire.MethodDecisionList, &koewire.DecisionListParams{})).Decisions
		if len(d) != 1 {
			return false
		}
		decision = d[0]
		return true
	})
	waitFor(t, 20*time.Second, "Koe's turn to end", func() bool { return lastAssistant(r, koe.ID) == "Escalado" })
	time.Sleep(500 * time.Millisecond) // the reconciliations after the turn
	if !noPlanNeeds(t, r, koe.ID) {
		t.Fatalf("Koe blocked with an escalation about the plan open: %+v", sessionWait(t, r, koe.ID))
	}
	if _, ok := alertOf(listAlerts(t, c), koe.ID, koewire.AlertReasonBlocked); ok {
		t.Fatal("Koe's block alerted with an escalation open")
	}

	// The escalation answered, the step still stopped: Koe is told what the
	// plan needs, its turn ends without acting, and Koe is blocked.
	opt := int64(1)
	if res := c.Call(koewire.MethodDecisionAnswer, &koewire.DecisionAnswerParams{DecisionID: decision.ID, OptionIndex: &opt}); res.Error != nil {
		t.Fatalf("decision.answer: %+v", res.Error)
	}
	testutil.Eventually(t, "what the plan needs, told to Koe", 30*time.Second, func() bool {
		return slices.ContainsFunc(koeMessages(r, koe.ID), func(m string) bool { return strings.Contains(m, "NEEDS NOW") })
	})
	var koeAlert koewire.Alert
	testutil.Eventually(t, "Koe blocked by its plan, and the user told", alertWithin, func() bool {
		var ok bool
		koeAlert, ok = alertOf(listAlerts(t, c), koe.ID, koewire.AlertReasonBlocked)
		return ok && planBlocked(t, r, koe.ID, plan.ID)
	})
	if koeAlert.Family != koewire.AlertFamilyNeedsYou {
		t.Fatalf("Koe's alert %+v", koeAlert)
	}
	// Its block by its own plan is no wait of Koe's: Koe stays available,
	// so a message of any plan of its opens its opportunity at once.
	if av := r.engine.mgr.KoeAvailability(); !av.Available {
		t.Fatalf("Koe blocked by its plan is not available: %+v", av)
	}

	// Koe paused; the step answered from the app, and its agent does not
	// fit on the disk: the plan is paused for it, and Koe, unavailable, is
	// blocked by it at once.
	rpctest.Decode[koewire.DecisionPauseResult](t, c.Call(koewire.MethodDecisionPause, &koewire.DecisionPauseParams{Paused: true}))
	free.Store(0)
	answerStep(t, c, plan.ID, "Usa MQTT")
	testutil.Eventually(t, "the plan paused for lack of disk, Koe blocked by it", 30*time.Second, func() bool {
		return planOf(t, c, plan.ID).Status == koewire.PlanStatusPaused && planBlocked(t, r, koe.ID, plan.ID)
	})
	if _, ok := alertOf(listAlerts(t, c), koe.ID, koewire.AlertReasonBlocked); !ok {
		t.Fatal("Koe blocked by the disk with no alert")
	}
	if slices.ContainsFunc(koeMessages(r, koe.ID), func(m string) bool { return strings.Contains(m, "PAUSED for lack of disk") }) {
		t.Fatal("paused Koe got the disk message")
	}

	// Koe back, room on the disk: Koe resumes the plan on its own, and may
	// not launch another.
	free.Store(1 << 40)
	rpctest.Decode[koewire.DecisionPauseResult](t, c.Call(koewire.MethodDecisionPause, &koewire.DecisionPauseParams{Paused: false}))
	// Available again with the disk message: Koe is out of its block, and
	// its alert gone, while that message's turn runs, before resume_plan
	// (no escalation open).
	testutil.Eventually(t, "the disk message, delivered to Koe", 30*time.Second, func() bool {
		return slices.ContainsFunc(koeMessages(r, koe.ID), func(m string) bool { return strings.Contains(m, "PAUSED for lack of disk") })
	})
	testutil.Eventually(t, "Koe out of its block in the turn of its plan's message", 2500*time.Millisecond, func() bool {
		_, alerted := alertOf(listAlerts(t, c), koe.ID, koewire.AlertReasonBlocked)
		return noPlanNeeds(t, r, koe.ID) && !alerted
	})
	if got := toolResults(t, out); len(got["resume_plan"]) != 0 {
		t.Fatal("the check ran after Koe resumed the plan")
	}
	testutil.Eventually(t, "Koe's resume_plan and start_plan", 30*time.Second, func() bool {
		got := toolResults(t, out)
		return len(got["resume_plan"]) == 1 && len(got["start_plan"]) == 1
	})
	got := toolResults(t, out)
	if res := got["resume_plan"][0]; res.isErr {
		t.Fatalf("resume_plan refused: %s", res.text)
	}
	if res := got["start_plan"][0]; !res.isErr || !strings.Contains(res.text, "start_plan refused") {
		t.Fatalf("start_plan: %+v", res)
	}
	if p := planOf(t, c, other.ID); p.Status != koewire.PlanStatusDrafting {
		t.Fatalf("the other plan is %s", p.Status)
	}
	waitPlanStatus(t, c, plan.ID, koewire.PlanStatusCompleted, 60*time.Second)
	testutil.Eventually(t, "Koe blocked by nothing, its alert gone", alertWithin, func() bool {
		_, ok := alertOf(listAlerts(t, c), koe.ID, koewire.AlertReasonBlocked)
		return !ok && noPlanNeeds(t, r, koe.ID)
	})
}
