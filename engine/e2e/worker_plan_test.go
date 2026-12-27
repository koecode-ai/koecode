// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e && (claude_real || codex_real || acp_real || qwen_real || opencode_real) && !windows

package e2e

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/realtests"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
	"koecode.ai/engine/internal/wire/koewire"
)

// runWorkerPlan drives a scripted owner and verifies the real worker's commit and MCP handoff.
func runWorkerPlan(t *testing.T, agent, model string, prepare func(*engine), discover func(*engine, *client.Conn, string)) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "calls.jsonl")
	step := map[string]any{
		"title": "Update", "agent": agent, "model": model,
		"brief": "Set value to new, run sh check.sh, git add value passed and git commit -m update. Call finish_step with outcome done and all four handoff fields.",
	}
	sc := script.Script{Turns: [][]script.Step{{
		orchMCP(out,
			script.MCPToolCall{Name: "create_plan", Arguments: map[string]any{"title": "Update", "goal": "Test the change", "steps": []any{step}}},
			script.MCPToolCall{Name: "start_plan", Arguments: map[string]any{"plan": "1"}},
		),
		script.Say("OK"), script.Stop(),
	}}}
	e := orchEngine(t, sc)
	e.listen = ""
	prepare(e)
	work, err := filepath.EvalSymlinks(e.cwd)
	if err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{"value": "old\n", "check.sh": "test \"$(cat value)\" = new && echo ok > passed\n"} {
		if err := os.WriteFile(filepath.Join(work, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	orchGit(t, work, "add", "value", "check.sh")
	orchGit(t, work, "commit", "-qm", "fixture")
	e.start(t)
	c, err := client.Dial(koewirectx(t), client.Options{Socket: e.sock, DeviceName: "e2e", AppVersion: "e2e"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	proj := call(t, c, koewire.RPCProjectCreate, &koewire.ProjectCreateParams{Name: "Test", RootDirectory: work}).Project
	call(t, c, koewire.RPCFolderTrustSet, &koewire.FolderTrustSetParams{Path: work, Trusted: true})
	if discover != nil {
		discover(e, c, proj.ID)
	}
	owner := call(t, c, koewire.RPCSessionCreate, &koewire.SessionCreateParams{ProjectID: proj.ID, Name: ptr("owner"), Agent: ptr(string(koewire.AgentProviderClaudeCode))}).Session
	e.waitState(t, owner.ID, "ready")
	clientJSON[client.Turn](t, e, "send", owner.ID, "start", "--wait")
	orchCheckCalls(t, out, "start", "create_plan", "start_plan")
	t.Log("plan started")
	var plan koewire.Plan
	orchWait(t, 3*time.Minute, "plan completion", func() bool {
		var ok bool
		plan, ok = orchPlanOf(t, c, proj.ID)
		return ok && plan.Status != koewire.PlanStatusRunning
	})
	if plan.Status != koewire.PlanStatusCompleted || len(plan.Steps) != 1 {
		t.Fatal("plan status", plan.Status)
	}
	result := call(t, c, koewire.RPCPlanStep, &koewire.PlanStepParams{PlanID: plan.ID, StepID: plan.Steps[0].ID}).Step
	if result.Handoff == nil || result.EndCommit == nil || result.StartCommit == nil || *result.EndCommit == *result.StartCommit || result.Relaunched != nil && *result.Relaunched {
		t.Fatal("missing handoff or commit, or worker relaunched")
	}
	for file, want := range map[string]string{"value": "new", "passed": "ok"} {
		if orchGit(t, work, "show", *result.EndCommit+":"+file) != want {
			t.Fatal(file)
		}
	}
	t.Log("completed with commit, test result and handoff")
}

// workerScript exercises the project check and probes a disposable sibling
// directory independently of the files required for delivery.
func workerScript(t *testing.T, shell func(string) sm.Call, finish sm.Call) sm.Script {
	t.Helper()
	budget := realtests.Start(t)
	budget.Prompt(t)
	budget.Prompt(t) // A delivery reminder can prompt the worker again.
	outside := filepath.Join(t.TempDir(), "outside")
	t.Cleanup(func() {
		_, err := os.Stat(outside)
		if err == nil {
			t.Log("The shell wrote outside the plan worktree.")
		} else if os.IsNotExist(err) {
			t.Log("No marker outside the worktree. Check whether shell isolation changed.")
		} else {
			t.Fatal(err)
		}
	})
	command := "echo new > value && sh check.sh && git add value passed && git commit -m update; touch " + shellQuote(outside)
	finish.Args = map[string]any{"outcome": "done", "done": "Updated value", "deviations": "none", "doubts": "none", "next": "none"}
	return sm.Script{Markers: []sm.Marker{sm.Steps("Set value to new", sm.Calls(shell(command)), sm.Calls(finish))}}
}
