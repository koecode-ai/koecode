// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The lifecycle of a launched plan and the engine's restart on temporary
// repositories with a fake runner.

// restart is the engine starting again on the same plans: a new run
// service with a new runner and job table (the old agents are gone), then
// ResumeAfterStart.
func (f *buildFixture) restart(t *testing.T) {
	t.Helper()
	f.runner = &fakeRunner{exits: map[string]func(provider.PrintExit){}}
	f.jobs = plans.NewJobTable()
	cfg := plans.RunConfig{
		Service:   f.svc,
		Settings:  f.runs.Settings(),
		Runner:    f.runner,
		Jobs:      f.jobs,
		MCP:       &provider.MCPServer{Command: "koecode", Args: []string{"mcp"}},
		Now:       func() time.Time { return f.clock() },
		SessionIn: f.sessionIn,
	}
	if f.more != nil {
		f.more(&cfg)
	}
	var err error
	f.runs, err = plans.NewRunService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	f.runs.ResumeAfterStart()
	f.runs.Wait()
}

func (f *buildFixture) clock() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Pause lets the running agent finish its step and starts nothing
// new; resume carries on; abort stops the agents and closes the plan.
func TestPauseResumeAbort(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{{Title: "First", Brief: "Do the first part."}, {Title: "Second", Brief: "Do the second part."}})
	planID := rec.Plan.ID
	wt := rec.Plan.Run.Worktrees[0].Path
	first := f.agent(t, 1)

	if _, err := f.runs.ResumePlan(planID); err == nil || err.Error() != "only a paused plan can be resumed" {
		t.Fatalf("resume of a running plan: %v", err)
	}
	paused, err := f.runs.Pause(planID)
	if err != nil || paused.Plan.Status != koewire.PlanStatusPaused {
		t.Fatalf("pause: %v %s", err, paused.Plan.Status)
	}
	if _, err := f.runs.Pause(planID); err == nil || err.Error() != "only a running plan can be paused" {
		t.Fatalf("pause of a paused plan: %v", err)
	}
	if slices.Contains(f.runner.cancelled, first.ID) {
		t.Fatal("pause stopped the step's agent")
	}
	// The agent finishes its step; the next step's waits for the resume.
	f.do(t, 1, "first.txt")
	if n := len(f.running()); n != 0 {
		t.Fatalf("%d agents started in a paused plan", n)
	}
	if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusPaused {
		t.Fatalf("plan %s while paused", st)
	}
	resumed, err := f.runs.ResumePlan(planID)
	f.runs.Wait()
	if err != nil || resumed.Plan.Status != koewire.PlanStatusRunning {
		t.Fatalf("resume: %v %s", err, resumed.Plan.Status)
	}
	second := f.agent(t, 2)

	aborted, err := f.runs.Abort(planID)
	if err != nil || aborted.Plan.Status != koewire.PlanStatusAborted || aborted.Plan.FinishedAt == nil {
		t.Fatalf("abort: %v %+v", err, aborted.Plan.Status)
	}
	if _, err := f.svc.UpdatePlan(f.user, planID, plans.PlanFields{AgentTimeoutMinutes: ptr(int64(90))}); rpcCode(err) != koewire.RPCErrorCodeConflict {
		t.Errorf("changed an aborted plan's time limit: %v", err)
	}
	if !slices.Contains(f.runner.cancelled, second.ID) {
		t.Fatalf("abort did not stop the second step's agent: %v", f.runner.cancelled)
	}
	f.exit(t, second.ID, provider.PrintExit{Failure: "cancelled"})
	if n := len(f.running()); n != 0 {
		t.Fatalf("%d agents after the abort", n)
	}
	if !isDir(wt) {
		t.Fatal("the abort removed the worktree; it stays for the user")
	}
	for _, call := range []func(string) (plans.Record, error){f.runs.Abort, f.runs.Pause, f.runs.ResumePlan} {
		if _, err := call(planID); err == nil {
			t.Fatal("an aborted plan was acted on")
		}
	}
	if _, err := f.runs.Abort(planID); err == nil || err.Error() != "only a launched plan can be aborted" {
		t.Fatalf("abort of an aborted plan: %v", err)
	}
}

func TestAbortWaitsForStepMerge(t *testing.T) {
	f := newStepFixture(t)
	rec := f.start(t, f.launchableSteps(t, "Parallel", "a", "b").Plan.ID)
	job := f.agent(t, 2)
	write(t, filepath.Join(job.Dir, "a.txt"), "work")
	if err := f.finish(t, 2, handoff("done")); err != nil {
		t.Fatal(err)
	}
	// Pause git inside the lane merge while another caller aborts the plan.
	aborted := make(chan error, 1)
	plans.FailGit(t, func(_ string, args []string) bool {
		if len(args) > 0 && args[0] == "merge" {
			go func() { _, err := f.runs.Abort(rec.Plan.ID); aborted <- err }()
			select {
			case err := <-aborted:
				t.Errorf("abort returned during the merge: %v", err)
				aborted <- err
			case <-time.After(100 * time.Millisecond):
			}
		}
		return false
	})
	f.exit(t, job.ID, provider.PrintExit{})
	select {
	case err := <-aborted:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("abort did not finish")
	}
	if s := f.step(t, rec.Plan.ID, 2); s.FinishedAt == nil {
		t.Fatalf("merge not recorded: %s", mustJSON(t, s))
	}
}

// Integration stops without touching the user's checkout on another
// branch, a conflict or uncommitted changes in the way; then merges the
// base into the plan branch in the worktree, fast-forwards the base, marks
// the plan merged and removes worktrees, builds and branch.
func TestIntegratePlan(t *testing.T) {
	f := newStepFixture(t)
	_, notCompleted := f.runs.Integrate(f.launchableSteps(t, "Sin lanzar", "app").Plan.ID)
	if notCompleted == nil || notCompleted.Error() != "only a completed plan can be integrated" {
		t.Fatalf("integrate of a plan not completed: %v", notCompleted)
	}
	wantDetail(t, notCompleted, texts.CodePlanErrorNotCompleted, nil)
	rec, wt := f.completeSteps(t, "Integrar")
	run := rec.Plan.Run
	head := func() string { return gitT(t, f.root, "rev-parse", "HEAD") }

	// The checkout on another branch.
	gitT(t, f.root, "checkout", "-q", "-b", "feature")
	_, err := f.runs.Integrate(rec.Plan.ID)
	if err == nil || err.Error() != run.Worktrees[0].RepoRoot+" is on branch feature, not main: switch to main or integrate "+run.Branch+" by hand" {
		t.Fatalf("other branch: %v", err)
	}
	wantDetail(t, err, texts.CodePlanErrorIntegrateWrongBranch, map[string]any{"repo": run.Worktrees[0].RepoRoot, "current": "feature", "base": "main"})
	gitT(t, f.root, "checkout", "-q", "main")

	// A conflict with the user's base branch: nothing of theirs moves.
	write(t, filepath.Join(f.root, "app", "core.go"), "package core\n")
	gitT(t, f.root, "add", "-A")
	gitT(t, f.root, "commit", "-q", "-m", "user's core")
	before := head()
	if _, err = f.runs.Integrate(rec.Plan.ID); err == nil || !strings.Contains(err.Error(), "conflicts in app/core.go") {
		t.Fatalf("conflict: %v", err)
	}
	if head() != before || !gitClean(t, f.root) || !gitClean(t, wt) {
		t.Fatal("a conflicting integration touched the checkout or left the worktree mid-merge")
	}
	gitT(t, f.root, "reset", "-q", "--hard", "HEAD~1")

	// Uncommitted changes in the way of the fast-forward.
	write(t, filepath.Join(f.root, "app", "core.go"), "package mine\n")
	before = head()
	if _, err = f.runs.Integrate(rec.Plan.ID); err == nil {
		t.Fatal("integrated over the user's uncommitted changes")
	}
	if head() != before {
		t.Fatal("the checkout moved")
	}
	if got, _ := os.ReadFile(filepath.Join(f.root, "app", "core.go")); string(got) != "package mine\n" {
		t.Fatalf("the user's file changed: %q", got)
	}
	if st := f.get(t, rec.Plan.ID).Plan.Status; st != koewire.PlanStatusCompleted {
		t.Fatalf("plan %s after a failed integration", st)
	}
	if err := os.Remove(filepath.Join(f.root, "app", "core.go")); err != nil {
		t.Fatal(err)
	}

	// A commit of the user's meanwhile: merged into the plan branch first.
	write(t, filepath.Join(f.root, "NOTES.md"), "user\n")
	gitT(t, f.root, "add", "-A")
	gitT(t, f.root, "commit", "-q", "-m", "user's notes")
	merged, err := f.runs.Integrate(rec.Plan.ID)
	f.runs.Wait()
	if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
		t.Fatalf("integrate: %v %s", err, merged.Plan.Status)
	}
	if got, _ := os.ReadFile(filepath.Join(f.root, "app", "core.go")); string(got) != "package app\n" {
		t.Fatalf("the plan's work is not in the checkout: %q", got)
	}
	if gitT(t, f.root, "log", "-1", "--format=%s") != "Merge main into the plan branch" {
		t.Fatalf("the base did not go into the plan branch first: %s", gitT(t, f.root, "log", "--oneline", "-3"))
	}
	if isDir(wt) || isDir(filepath.Dir(*run.BuildOutputRoot)) || plans.GitBranchExists(run.Branch, f.root) {
		t.Fatal("worktree, builds or branch left after the integration")
	}
	if _, err := f.runs.Integrate(rec.Plan.ID); err == nil {
		t.Fatal("a merged plan was integrated again")
	}
}

// At start, a completed plan the user integrated by hand is merged.
func TestIntegratedByHandAtStart(t *testing.T) {
	f := newStepFixture(t)
	rec, wt := f.completeSteps(t, "A mano")
	other, _ := f.completeSteps(t, "Sin integrar")
	gitT(t, f.root, "merge", "-q", "--ff-only", rec.Plan.Run.Branch)
	f.restart(t)
	if st := f.get(t, rec.Plan.ID).Plan.Status; st != koewire.PlanStatusMerged {
		t.Fatalf("plan integrated by hand: %s", st)
	}
	if isDir(wt) {
		t.Fatal("its worktree stayed")
	}
	if st := f.get(t, other.Plan.ID).Plan.Status; st != koewire.PlanStatusCompleted {
		t.Fatalf("plan not integrated: %s", st)
	}
}

// Archiving or deleting a plan while another one runs: the check of a plan
// being started, made under the store's lock, must not wait for the
// scheduler, which holds its own lock while it reads the store.
func TestRetireWhileAnotherRuns(t *testing.T) {
	f := newBuildFixture(t, plans.Settings{})
	newRepo(t, f.root, "app")
	running := f.start(t, f.launchableSteps(t, "En marcha", "app").Plan.ID)
	if len(f.running()) != 1 {
		t.Fatal("no agent running")
	}
	var others []string
	for i := range 60 {
		others = append(others, f.stepPlan(t, []plans.StepInput{{Title: "Otro " + num(int64(i))}}).Plan.ID)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i, id := range others {
			var wg sync.WaitGroup
			wg.Go(func() {
				for range 10 {
					f.runs.Pump(running.Plan.ID)
				}
			})
			wg.Go(func() {
				var err error
				if i%2 == 0 {
					_, err = f.svc.Archive(f.user, id)
				} else {
					_, err = f.svc.Delete(f.user, id)
				}
				if err != nil {
					t.Error(err)
				}
			})
			wg.Wait()
		}
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("deadlock: archiving or deleting a plan while another runs never returned")
	}
}

// A restart with two launched plans: every plan's agents are recovered
// before the loop schedules anything, so a plan not recovered yet neither
// gets an agent from the loop and another from its recovery, spending its
// step's relaunch, nor has its copy wiped under the agent it gets.
func TestRestartSeveralPlans(t *testing.T) {
	f := newStepFixture(t)
	f.secondProject(t)
	f.restart(t)
	first := f.start(t, f.launchableSteps(t, "Primero", "app").Plan.ID)
	second := f.start(t, f.planIn(t, projB, "Segundo").Plan.ID)
	// Both plans' agents work; the first one's leaves an edit.
	write(t, filepath.Join(f.runningIn(t, first.Plan.ID, 1)[0].Dir, "half.txt"), "half\n")

	f.restart(t)

	for _, rec := range []plans.Record{first, second} {
		agents := f.runningIn(t, rec.Plan.ID, 1)
		if s := f.step(t, rec.Plan.ID, 1); s.Relaunched != nil {
			t.Errorf("the restart spent the relaunch of plan %d's step", rec.Plan.Number)
		}
		if rec.Plan.ID == first.Plan.ID && !exists(filepath.Join(agents[0].Dir, "half.txt")) {
			t.Error("the first plan's copy lost what its agent left")
		}
	}
	if n := len(f.runner.launched); n != 2 {
		t.Fatalf("%d agents launched after the restart, want one per plan", n)
	}
}

// secondProject gives the fixture's service a second project, projB, whose
// root is a repository of its own (twoProjects): a plan of steps works in
// its project's folder, so two run at the same time only in two projects.
// The run service is the caller's to make again on it (restart). It
// returns projB's root.
func (f *buildFixture) secondProject(t *testing.T) string {
	t.Helper()
	svc, root := twoProjects(t, f.s, f.root)
	f.svc = svc
	return root
}

// planIn makes a plan of one step titled title in project.
func (f *buildFixture) planIn(t *testing.T, project, title string) plans.Record {
	t.Helper()
	rec, _, err := f.svc.CreatePlan(f.user, project, plans.PlanFields{Title: str(title), Goal: str("Change it."), Steps: []plans.StepInput{{Title: "Change"}}})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// runningIn are the running agents of the plan planID, which must be n.
func (f *buildFixture) runningIn(t *testing.T, planID string, n int) []provider.PrintJob {
	t.Helper()
	var out []provider.PrintJob
	for _, j := range f.running() {
		if job, ok := f.jobs.Job(j.ID); ok && job.PlanID == planID {
			out = append(out, j)
		}
	}
	if len(out) != n {
		t.Fatalf("plan %s has %d agents running, want %d", planID, len(out), n)
	}
	return out
}

// The scheduler's lock is not held across calls out of the plans: a slow
// spawn of an agent, or a listener of the plans' events busy with one,
// does not stop the other plans' calls (a pause here).
func TestNoLockAcrossExternalCalls(t *testing.T) {
	within := func(t *testing.T, what string, fn func()) {
		t.Helper()
		done := make(chan struct{})
		go func() { defer close(done); fn() }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s waited for a call out of the plans", what)
		}
	}

	t.Run("launch", func(t *testing.T) {
		f := newBuildFixture(t, plans.Settings{})
		newRepo(t, f.root)
		f.secondProject(t)
		f.restart(t)
		other := f.start(t, f.planIn(t, projB, "Otro").Plan.ID)
		gate := make(chan struct{})
		f.runner.mu.Lock()
		f.runner.gate = gate
		f.runner.mu.Unlock()
		defer func() { close(gate); f.runs.Wait() }()
		if _, err := f.runs.Start(f.launchableSteps(t, "Lento", "app").Plan.ID, f.user); err != nil {
			t.Fatal(err)
		}
		time.Sleep(300 * time.Millisecond) // the launch is now waiting in the runner
		within(t, "pause", func() {
			if _, err := f.runs.Pause(other.Plan.ID); err != nil {
				t.Error(err)
			}
		})
	})

	t.Run("events", func(t *testing.T) {
		f := newBuildFixture(t, plans.Settings{})
		newRepo(t, f.root)
		f.secondProject(t)
		release := make(chan struct{})
		var once sync.Once
		f.runs, _ = plans.NewRunService(plans.RunConfig{
			Service: f.svc, Settings: plans.Settings{WorktreeRoot: f.worktrees},
			Runner: f.runner, Jobs: f.jobs, MCP: &provider.MCPServer{Command: "koecode", Args: []string{"mcp"}},
			Now: f.clock,
			Events: func(ev plans.RunEvent) {
				if ev.Kind == plans.RunBlocked {
					once.Do(func() { <-release })
				}
			},
		})
		blocked := f.start(t, f.launchableSteps(t, "Bloquea", "app").Plan.ID)
		other := f.start(t, f.planIn(t, projB, "Otro").Plan.ID)
		b := f.runningIn(t, blocked.Plan.ID, 1)[0]
		reported := make(chan struct{})
		go func() {
			defer close(reported)
			_ = f.runs.FinishStep(plans.AgentJob{ID: b.ID}, plans.StepReport{Outcome: plans.StepQuestion, Reason: "¿v1 o v2?"})
		}()
		time.Sleep(300 * time.Millisecond) // the listener now holds the event
		within(t, "pause", func() {
			if _, err := f.runs.Pause(other.Plan.ID); err != nil {
				t.Error(err)
			}
		})
		close(release)
		<-reported
		f.runs.Wait()
	})
}

// An integration in progress refuses a second one, which would run its git
// in the same worktree at the same time.
func TestIntegrateInProgress(t *testing.T) {
	f := newStepFixture(t)
	rec, _ := f.completeSteps(t, "Integrar")
	write(t, filepath.Join(f.root, "NOTES.md"), "user\n")
	gitT(t, f.root, "add", "-A")
	gitT(t, f.root, "commit", "-q", "-m", "user's notes")
	arm, started, release := slowMerges(t, f.root)
	arm()
	first := make(chan error, 1)
	go func() {
		_, err := f.runs.Integrate(rec.Plan.ID)
		first <- err
	}()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the integration's merge never started")
	}
	_, err := f.runs.Integrate(rec.Plan.ID)
	release()
	if err == nil || err.Error() != "plan "+num(rec.Plan.Number)+" is being integrated; wait for it" {
		t.Fatalf("second integration: %v", err)
	}
	wantDetail(t, err, texts.CodePlanErrorIntegrating, nil)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if st := f.get(t, rec.Plan.ID).Plan.Status; st != koewire.PlanStatusMerged {
		t.Fatalf("plan %s", st)
	}
}

// Archiving or deleting a launched plan removes its worktrees and builds, and its branches
// only when integrated; what a worktree held uncommitted is parked first,
// and a worktree an engine session is open in stays.
func TestRetireRemovesWorkspace(t *testing.T) {
	f := newBuildFixture(t, plans.Settings{})
	newRepo(t, f.root, "a", "b")
	rec := f.start(t, f.launchableSteps(t, "Abortado", "a", "b").Plan.ID)
	run := rec.Plan.Run
	steps := workSteps(rec)
	laneA, laneB := run.ComponentWorktrees[steps[0].ID], run.ComponentWorktrees[steps[1].ID]
	var branchA string
	for _, l := range run.Lanes {
		if l.Path == laneA {
			branchA = l.Branch
		}
	}
	// a commits something and leaves an edit; a session is open in b.
	write(t, filepath.Join(laneA, "a", "done.go"), "package a\n")
	gitT(t, laneA, "add", "-A")
	gitT(t, laneA, "commit", "-q", "-m", "work of a")
	write(t, filepath.Join(laneA, "a", "wip.go"), "package a\n")
	f.mu.Lock()
	f.sessions = map[string]bool{laneB: true}
	f.mu.Unlock()
	if _, err := f.runs.Abort(rec.Plan.ID); err != nil {
		t.Fatal(err)
	}
	for _, j := range f.running() {
		f.exit(t, j.ID, provider.PrintExit{Failure: "cancelled"})
	}
	if !isDir(laneA) {
		t.Fatal("abort removed the worktrees: they stay for the user to inspect")
	}

	if _, err := f.svc.Archive(f.user, rec.Plan.ID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if isDir(laneA) || isDir(*run.BuildOutputRoot) {
		t.Fatal("archiving left the worktree of a or the builds")
	}
	if !isDir(laneB) {
		t.Fatal("archiving removed the worktree a session is open in")
	}
	if !plans.GitBranchExists(branchA, f.root) {
		t.Fatal("the branch of a, not integrated, was deleted")
	}
	parked := gitT(t, f.root, "for-each-ref", "--format=%(refname)", "refs/koecode/")
	if parked == "" || gitT(t, f.root, "show", "--name-only", "--format=", parked) != "a/wip.go" {
		t.Fatalf("what a left uncommitted was not parked: %q", parked)
	}

	// Deleting a completed plan removes its worktree and its branch.
	g := newStepFixture(t)
	done, wt := g.completeSteps(t, "Completo")
	gitT(t, g.root, "merge", "-q", "--ff-only", done.Plan.Run.Branch)
	if _, err := g.svc.Delete(g.user, done.Plan.ID); err != nil {
		t.Fatal(err)
	}
	g.runs.Wait()
	if isDir(wt) || isDir(filepath.Dir(*done.Plan.Run.BuildOutputRoot)) || plans.GitBranchExists(done.Plan.Run.Branch, g.root) {
		t.Fatal("deleting left the worktree, the builds or the integrated branch")
	}
}
