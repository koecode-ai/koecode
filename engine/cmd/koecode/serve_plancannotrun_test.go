// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// waitStopped waits for the plan's first step to stop and wait for its
// owner, failing when it does not within the time given.
func waitStopped(t *testing.T, c *testclient.KoeWire, planID string, within time.Duration) koewire.PlanStep {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		plan := planOf(t, c, planID)
		if len(plan.Steps) > 0 && plan.Steps[0].Stop != nil {
			return plan.Steps[0]
		}
		if time.Now().After(deadline) {
			b, _ := json.MarshalIndent(plan, "", "  ")
			t.Fatalf("the step does not wait for its owner:\n%s", b)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// A plan whose step's agent is a Claude Code that cannot run: the step
// stops for its owner, with the agent's own error, after a single launch, and
// its relaunch is not spent. Taken for a failure of the service, the CLI's
// exit would be relaunched, after a backoff, up to six times or for six
// hours.
func TestServePlanAgentThatCannotRun(t *testing.T) {
	t.Run("rejects its arguments", func(t *testing.T) {
		dir := t.TempDir()
		repo := filepath.Join(dir, "repo")
		data := t.TempDir()
		planRepo(t, repo, "a")
		sc := script.Script{PrintMode: &script.PrintScript{RejectOption: "--strict-mcp-config"}}
		env := planRunEnv(t, data, filepath.Join(dir, "worktrees"), sc)
		// Each `claude -p` the engine starts leaves a line in launches.
		launches := filepath.Join(dir, "launches")
		r := startServeAt(t, data, repo, script.Script{}, func(h *serveHooks) {
			env(h)
			run := []string{h.printExecutable}
			h.printExecutable = fakecli.Write(t, filepath.Join(dir, "claude"), fakecli.Spec{
				Cases: []fakecli.Case{{Prefix: []string{"-p"}, Spec: fakecli.Spec{Runs: launches, Mark: "launch", Exec: run}}},
				Exec:  run,
			})
		})
		c := r.dialKoeWire(t)
		plan := stepPlanOf(t, r, c, repo, []plans.StepInput{{Title: "Uno", Brief: "Haz el trabajo."}})
		rpctest.Decode[koewire.PlanStartResult](t, c.Call(koewire.MethodPlanStart, &koewire.PlanStartParams{PlanID: plan.ID}))
		step := waitStopped(t, c, plan.ID, 60*time.Second)
		if st := step.Stop; st.Reason != koewire.PlanStopReasonAgent || st.Text.Code != "plan_stop_agent_cannot_run" ||
			!strings.Contains(st.Text.Text, "error: unknown option '--strict-mcp-config'") {
			t.Fatalf("stop %+v", st)
		}
		if step.Relaunched != nil {
			t.Fatalf("its relaunch spent: %s", jsonOf(step))
		}
		b, err := os.ReadFile(launches)
		if err != nil || strings.Count(string(b), "launch") != 1 {
			t.Fatalf("launches: %q, %v", b, err)
		}
		if run := planOf(t, c, plan.ID).Run; run == nil || len(run.Holds) != 0 {
			t.Fatalf("the agent was held: %+v", run)
		}
	})

	t.Run("cannot be executed", func(t *testing.T) {
		dir := t.TempDir()
		repo := filepath.Join(dir, "repo")
		data := t.TempDir()
		planRepo(t, repo, "a")
		env := planRunEnv(t, data, filepath.Join(dir, "worktrees"), script.Script{})
		r := startServeAt(t, data, repo, script.Script{}, func(h *serveHooks) {
			env(h)
			// Not a program: a file without its execute bit, or, on
			// Windows, of no program's extension.
			notExecutable := filepath.Join(dir, "claude")
			if err := os.WriteFile(notExecutable, []byte("#!/bin/sh\nexit 0\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			h.printExecutable = notExecutable
		})
		c := r.dialKoeWire(t)
		plan := stepPlanOf(t, r, c, repo, []plans.StepInput{{Title: "Uno", Brief: "Haz el trabajo."}})
		rpctest.Decode[koewire.PlanStartResult](t, c.Call(koewire.MethodPlanStart, &koewire.PlanStartParams{PlanID: plan.ID}))
		step := waitStopped(t, c, plan.ID, 60*time.Second)
		why := fs.ErrPermission.Error()
		if runtime.GOOS == "windows" {
			why = term.ErrNotProgram.Error()
		}
		if st := step.Stop; st.Reason != koewire.PlanStopReasonAgent || st.Text.Code != "plan_stop_agent_cannot_run" || !strings.Contains(st.Text.Text, why) {
			t.Fatalf("stop %+v", st)
		}
		if step.Relaunched != nil {
			t.Fatalf("its relaunch spent: %s", jsonOf(step))
		}
	})
}
