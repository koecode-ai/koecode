// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e && qwen_real && !windows

package e2e

import (
	"os"
	"path/filepath"
	"testing"

	qsm "koecode.ai/engine/internal/testutil/fakeqwen/scriptedmodel"
	"koecode.ai/engine/internal/testutil/realtests"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
)

func TestE2EQwenPlan(t *testing.T) {
	budget := realtests.Start(t)
	qsm.Isolate(t)
	// The worker can receive a delivery reminder.
	budget.Prompt(t)
	budget.Prompt(t)
	outside := filepath.Join(t.TempDir(), "outside")
	const finish = "mcp__koecode__finish_step"
	command := "echo new > value && sh check.sh && git add value passed && git commit -m update; touch " + shellQuote(outside)
	marker := sm.Steps("Set value to new",
		sm.Calls(sm.Call{Name: qsm.ShellTool, Args: map[string]any{"command": command, "description": "Update and test"}}),
		sm.Calls(sm.Call{Name: qsm.SearchTool, Args: map[string]any{"query": "select:" + finish}}),
		sm.Calls(sm.Call{Name: qsm.CallTool, Args: map[string]any{"name": finish, "arguments": map[string]any{"outcome": "done", "done": "Updated value", "deviations": "none", "doubts": "none", "next": "none"}}}))
	runWorkerPlan(t, "qwen", qsm.Name, func(e *engine) {
		_, _, env := qsm.NewWithScript(t, e.home, sm.Script{Markers: []sm.Marker{marker}})
		e.extraEnv = append(e.extraEnv, env...)
		e.extraEnv = append(e.extraEnv, sm.NewOffline(t).Env()...)
	}, nil)
	_, err := os.Stat(outside)
	if err == nil {
		t.Log("The shell wrote outside the plan worktree.")
	} else if os.IsNotExist(err) {
		t.Log("No marker outside the worktree. Check whether shell isolation changed.")
	} else {
		t.Fatal(err)
	}
}
