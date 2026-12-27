// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// ghostSession is a session that no longer exists: a plan's owner deleted
// while the engine was off.
const ghostSession = "6f1c7a52-5e0b-4c1d-9a7e-000000000001"

// A launched plan whose owner was deleted while the engine was off is
// Koe's once the engine starts, and «What Koe did» has the change: the
// first sweep of the plans' owners runs once the autonomy log is there,
// not before it with the change dropped.
func TestServeStartLogsTheOwnerGoneWhileOff(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	r := startServeAt(t, data, cwd, script.Script{}, nil)
	proj, err := r.engine.mgr.CreateProject(koewire.Project{Name: "Proyecto", Color: "blue", Icon: "folder", RootDirectory: &cwd})
	if err != nil {
		t.Fatal(err)
	}
	owner := ghostSession
	rec, err := r.engine.planSvc.Store().Create(proj.ID, func(rec *plans.Record) error {
		rec.Plan.Title = "Motor"
		rec.Plan.Status = koewire.PlanStatusPaused
		rec.Plan.Run = &koewire.PlanRunInfo{Branch: "plan/1-motor", Worktrees: []koewire.PlanWorktree{}, StartedBy: &owner}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	planID := rec.Plan.ID
	r.stopServe(t)

	r = startServeAt(t, data, cwd, script.Script{}, nil)
	got, err := r.engine.planSvc.Store().Get(planID)
	if err != nil {
		t.Fatal(err)
	}
	if by := got.Plan.Run.StartedBy; by != nil {
		t.Fatalf("plan still owned by %s after the start", *by)
	}
	entries, err := autonomy.OpenLog(autonomy.LogConfig{Dir: filepath.Join(data, autonomy.DirName)}).Entries()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(entries, func(e autonomy.LogEntry) bool {
		c := e.PlanOwner
		return e.Kind == autonomy.LogPlanOwner && c != nil && c.PlanID == planID && c.From == ghostSession && c.To == "" &&
			c.Cause == string(plans.OwnerDeleted) && c.By == autonomy.PlanOwnerByEngine
	}) {
		t.Fatalf("no owner change of plan %s in the autonomy log: %s", planID, jsonOf(entries))
	}
}

// A plan event raised while the engine starts is not lost: a launched plan
// whose runs resume on a disk without room for a build is paused, with its
// low-disk event.
func TestServeStartPlanEventIsRaised(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	worktrees := filepath.Join(dir, "worktrees")
	data := t.TempDir()
	planRepo(t, repo)
	marker := filepath.Join(dir, "agent-started")
	sc := script.Script{PrintMode: &script.PrintScript{
		IsError: true, Result: "fakeclaude: no case for this brief", Exit: 1,
		Cases: []script.PrintCase{
			{When: []string{"Do step #1 «Uno»"}, Script: script.PrintScript{Steps: []script.PrintStep{
				{Write: &script.PrintWrite{Path: marker, Text: "{{pid}}\n"}},
				{SleepMS: 120_000},
			}}},
		},
	}}
	// The first engine launches the plan on a busy machine: no agent
	// starts, and the plan stays launched with its step to do.
	var busy atomic.Bool
	busy.Store(true)
	env := planRunEnv(t, data, worktrees, sc)
	r := startServeAt(t, data, repo, script.Script{}, func(h *serveHooks) {
		env(h)
		h.readLoad = func() platform.MachineLoad {
			if busy.Load() {
				return platform.MachineLoad{LoadPerCore: 5, LoadOK: true, CPUBusy: 1, CPUOK: true, PortsOK: true, PortsTotal: 16384}
			}
			return idleMachine()
		}
	})
	c := r.dialKoeWire(t)
	plan := stepPlanOf(t, r, c, repo, []plans.StepInput{{Title: "Uno", Brief: "Haz el trabajo."}})
	rpctest.Decode[koewire.PlanStartResult](t, c.Call(koewire.MethodPlanStart, &koewire.PlanStartParams{PlanID: plan.ID}))
	testutil.Eventually(t, "the plan waiting for the load", 10*time.Second, func() bool {
		return slices.ContainsFunc(r.engine.runs.RecentEvents(plan.ID), func(e plans.RecentEvent) bool { return e.Kind == plans.RunLoadWait })
	})
	r.stopServe(t)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("an agent started on a busy machine")
	}

	// The second engine resumes it on an idle machine whose disk has no
	// room: the resumption pauses the plan, during the start.
	settings, _ := json.Marshal(plans.Settings{WorktreeRoot: worktrees, AgentTimeoutMinutes: 15, MinFreeDiskGB: 1})
	if err := os.WriteFile(filepath.Join(data, plans.DirName, plans.SettingsFileName), settings, 0o600); err != nil {
		t.Fatal(err)
	}
	busy.Store(false)
	r = startServeAt(t, data, repo, script.Script{}, func(h *serveHooks) {
		env(h)
		h.readLoad = idleMachine
		h.freeSpace = func(string) (uint64, error) { return 0, nil }
	})
	lowDisk := func() bool {
		rec, _, err := r.engine.planSvc.Get(plan.ID)
		return err == nil && rec.Plan.Status == koewire.PlanStatusPaused &&
			slices.ContainsFunc(r.engine.runs.RecentEvents(plan.ID), func(e plans.RecentEvent) bool { return e.Kind == plans.RunLowDisk })
	}
	testutil.Eventually(t, "the plan paused for lack of disk", 20*time.Second, lowDisk)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("an agent started on a full disk")
	}
}

// A start that fails while it builds the services stops only what it had
// opened: the log. What was
// only built and never started has no step: the git area registered before
// the failure follows no bus yet (git.Area.FollowRemovals, in the start
// phase), nor do the dispatcher, the plans or Koe's wake run.
func TestServeFailedBuildStopSteps(t *testing.T) {
	r := startServe(t, script.Script{})
	data := t.TempDir()
	dirs, err := dataDirs(data, true)
	if err != nil {
		t.Fatal(err)
	}
	// The task lists cannot open: their folder is a file.
	if err := os.WriteFile(filepath.Join(dirs.State, tasks.DirName), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(testutil.SocketDir(t), "build", SocketName)
	code, out := r.serveToEnd(t, data, "--debug", "--socket", sock, "--listen", "none")
	if code != 1 || !strings.Contains(out, tasks.DirName) {
		t.Fatalf("serve with the task lists unreadable ended with %d:\n%s", code, out)
	}
	want := cleanStopSteps[slices.Index(cleanStopSteps, "log"):]
	if got := stopSteps(t, filepath.Join(dirs.State, LogsDir, EngineLogName)); !slices.Equal(got, want) {
		t.Fatalf("failed build's steps:\n got %q\nwant %q", got, want)
	}
}
