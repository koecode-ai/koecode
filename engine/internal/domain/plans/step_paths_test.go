// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// A step's own files: a step of a parallel step whose working copy changed
// a file another of them declared as its own stops before it is delivered.

// ownedPlan is a parallel step whose two steps declare a folder each, and
// a step after it: 1 Build, 2 Left (left), 3 Right (right), 4 After.
func ownedPlan() []plans.StepInput {
	return []plans.StepInput{
		{Title: "Build", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
			{Title: "Left", Workspace: true, Paths: []string{"left"}},
			{Title: "Right", Workspace: true, Paths: []string{"right"}},
		}},
		{Title: "After"},
	}
}

// writes writes the files, each with its folders, under the agent's
// working directory.
func writes(t *testing.T, j provider.PrintJob, files ...string) {
	t.Helper()
	for _, file := range files {
		path := filepath.Join(j.Dir, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, path, file+"\n")
	}
}

// A branch that touches another's files stops when it is closed, naming
// them and whose they are, and its copy is not delivered; one that keeps
// to its own and to what nobody declared is delivered. A fresh agent that
// puts them back delivers it.
func TestBranchThatTouchesAnothersFilesStops(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, ownedPlan()).Plan.ID
	left, right := f.agent(t, 2), f.agent(t, 3)
	writes(t, left, "left/a.txt", "right/b.txt", "right/deep/c.txt", "shared.txt")
	if err := f.finish(t, 2, handoff("left")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, left.ID, provider.PrintExit{})
	s := f.step(t, planID, 2)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonOwnership || s.FinishedAt != nil {
		t.Fatalf("the branch that touched another's files: %s", mustJSON(t, s))
	}
	if want := "its working copy changed files that are another step's (2), so it is not delivered: right/b.txt, right/deep/c.txt (of #3 «Right»). " +
		"Answer it without a text to deliver it as it is, with a text for a fresh agent to put them back as they were, or skip it"; f.told(t, planID, s) != want {
		t.Errorf("the stop:\n got %s\nwant %s", f.told(t, planID, s), want)
	}
	// A client is sent how many files, and of each step whose they are,
	// which.
	stopIs(t, s, texts.CodePlanStopOthersFiles, map[string]any{"files": 2})
	owners, _ := texttest.TextList(s.Stop.Text, "owners")
	if len(owners) != 1 || owners[0].Code != texts.CodePlanStopFilesOfStep {
		t.Fatalf("the steps whose files they are, as a client is sent them: %s", mustJSON(t, s.Stop))
	}
	count, _ := texttest.Int(owners[0], "count")
	number, _ := texttest.Int(owners[0], "number")
	title, _ := texttest.String(owners[0], "title")
	files, _ := texttest.String(owners[0], "files")
	if count != 2 || number != 3 || title != "Right" || files != "right/b.txt, right/deep/c.txt" {
		t.Errorf("the files of the other step, as a client is sent them: %s", mustJSON(t, owners[0]))
	}
	rec := f.get(t, planID)
	planWT := rec.Plan.Run.Worktrees[0].Path
	if exists(filepath.Join(planWT, "left")) || exists(filepath.Join(planWT, "right")) {
		t.Error("the branch that stopped was delivered")
	}
	has(t, "plan_status", plans.StatusReport(&rec, plans.StatusInput{}), "#2 «Left» (it changed files that are another step's): ", "right/b.txt")

	// The other one keeps to its own, and to what nobody declared.
	writes(t, right, "right/d.txt", "notes.txt")
	if err := f.finish(t, 3, handoff("right")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, right.ID, provider.PrintExit{})
	if s := f.step(t, planID, 3); s.FinishedAt == nil || s.Stop != nil || !exists(filepath.Join(planWT, "right", "d.txt")) || !exists(filepath.Join(planWT, "notes.txt")) {
		t.Fatalf("the branch that kept to its own: %s", mustJSON(t, s))
	}
	if got := f.working(); len(got) != 0 {
		t.Fatalf("something goes on with a branch stopped: %v", got)
	}

	// A fresh agent is told which files, and puts them back.
	f.answer(t, planID, "2", "Put them back: #3 does that part.")
	fixer := f.agent(t, 2)
	has(t, "the brief of the agent that puts them back", fixer.Prompt, "This step stopped before with: its working copy changed files that are another step's (2)",
		"right/b.txt, right/deep/c.txt (of #3 «Right»)", "The plan's owner answered (follow it):\nPut them back: #3 does that part.",
		// The first agent had closed the step: the fresh one gets its handoff.
		"The agent before you had closed the step with this handoff", "What it did: left did its part")
	if !exists(filepath.Join(fixer.Dir, "right", "b.txt")) || !exists(filepath.Join(fixer.Dir, "right", "d.txt")) {
		t.Fatal("the fresh agent's copy lacks what the first one did or what the other branch delivered")
	}
	for _, file := range []string{"right/b.txt", "right/deep/c.txt"} {
		if err := os.Remove(filepath.Join(fixer.Dir, file)); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.finish(t, 2, handoff("left again")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, fixer.ID, provider.PrintExit{})
	if st := f.statuses(t, planID); st != "1 done, 2 done, 3 done, 4 running" {
		t.Fatalf("after putting them back: %s (%s)", st, mustJSON(t, f.step(t, planID, 2).Stop))
	}
	for file, want := range map[string]bool{"left/a.txt": true, "shared.txt": true, "right/d.txt": true, "right/b.txt": false, "right/deep/c.txt": false} {
		if exists(filepath.Join(planWT, file)) != want {
			t.Errorf("the plan branch has %s: %v, want %v", file, !want, want)
		}
	}
}

// Its owner may take the branch as it is: it is delivered with the files
// of the other one, and not stopped for them again. A file moved out of
// another's folder counts as changed there, and so does one deleted.
func TestBranchWithAnothersFilesTakenAsItIs(t *testing.T) {
	f := newStepFixture(t)
	write(t, filepath.Join(f.root, "right.txt"), "right\n")
	if err := os.MkdirAll(filepath.Join(f.root, "right"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(f.root, "right", "old.txt"), "a file that is there from the start, long enough to be found again when it is moved\n")
	write(t, filepath.Join(f.root, "right", "gone.txt"), "gone\n")
	gitT(t, f.root, "add", "-A")
	gitT(t, f.root, "commit", "-q", "-m", "the other's files")
	steps := ownedPlan()
	steps[0].Steps[1].Paths = []string{"right", "right.txt"}
	planID := f.launch(t, steps).Plan.ID
	left := f.agent(t, 2)
	gitT(t, left.Dir, "mv", "right/old.txt", "left-old.txt")
	gitT(t, left.Dir, "rm", "-q", "right/gone.txt")
	write(t, filepath.Join(left.Dir, "right.txt"), "left\n")
	if err := f.finish(t, 2, handoff("left")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, left.ID, provider.PrintExit{})
	s := f.step(t, planID, 2)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonOwnership ||
		!strings.Contains(f.told(t, planID, s), "(3), so it is not delivered: right.txt, right/gone.txt, right/old.txt (of #3 «Right»)") {
		t.Fatalf("the branch that moved, deleted and changed another's files: %s", mustJSON(t, s))
	}
	f.answer(t, planID, "2", "")
	if s := f.step(t, planID, 2); s.FinishedAt == nil || s.Stop != nil {
		t.Fatalf("the branch taken as it is: %s", mustJSON(t, s))
	}
	planWT := f.get(t, planID).Plan.Run.Worktrees[0].Path
	if !exists(filepath.Join(planWT, "left-old.txt")) || exists(filepath.Join(planWT, "right", "gone.txt")) {
		t.Error("the branch taken as it is was not delivered")
	}
	// (Not a file in right/: git would take the move of its only file out
	// of it as the folder's, and move this one after it.)
	f.do(t, 3, "right-new.txt")
	if got := f.working(); !slices.Equal(got, []int64{4}) {
		t.Fatalf("at the end of the parallel step: %v (%s)", got, f.statuses(t, planID))
	}
}

// A branch that holds steps is checked when it is closed, with the work of
// all of them; and steps that declare nothing stop nobody.
func TestBranchOfStepsIsCheckedWhenClosed(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{
		{Title: "Build", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
			{Title: "Left", Workspace: true, Paths: []string{"left"}, Steps: []plans.StepInput{{Title: "One"}, {Title: "Two"}}},
			{Title: "Right", Workspace: true},
		}},
	}).Plan.ID
	// Right writes in Left's folder, and stops.
	right := f.agent(t, 5)
	writes(t, right, "left/by-right.txt")
	if err := f.finish(t, 5, handoff("right")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, right.ID, provider.PrintExit{})
	if s := f.step(t, planID, 5); s.Stop == nil || !strings.Contains(f.told(t, planID, s), "left/by-right.txt (of #2 «Left»)") {
		t.Fatalf("the branch that wrote in the other's folder: %s", mustJSON(t, s))
	}
	// Right declares nothing: what Left's steps change of it is nobody's.
	// Left is checked once, when it is closed, and not as each of its
	// steps is.
	one := f.agent(t, 3)
	writes(t, one, "right/one.txt")
	if err := f.finish(t, 3, handoff("one")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, one.ID, provider.PrintExit{})
	if s := f.step(t, planID, 3); s.FinishedAt == nil || s.Stop != nil {
		t.Fatalf("a step inside a branch, with files nobody declared: %s", mustJSON(t, s))
	}
	f.do(t, 4, "two.txt")
	rec := f.get(t, planID)
	planWT := rec.Plan.Run.Worktrees[0].Path
	if s := f.step(t, planID, 2); s.FinishedAt == nil || s.Stop != nil || !exists(filepath.Join(planWT, "right", "one.txt")) {
		t.Fatalf("the branch of steps: %s", mustJSON(t, s))
	}
	if _, _, err := f.runs.SkipStep(planID, "5"); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if rec = f.get(t, planID); rec.Plan.Status != koewire.PlanStatusCompleted || exists(filepath.Join(planWT, "left", "by-right.txt")) {
		t.Errorf("at the end: %s (%s)", rec.Plan.Status, f.statuses(t, planID))
	}
}

// A branch that holds steps has no agent to give an answer to: its stop
// offers to take it as it is or to skip it.
func TestBranchOfStepsWithAnothersFilesHasNoAgent(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{
		{Title: "Build", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
			{Title: "Left", Workspace: true, Steps: []plans.StepInput{{Title: "One"}}},
			{Title: "Right", Workspace: true, Paths: []string{"right"}},
		}},
	}).Plan.ID
	one := f.agent(t, 3)
	writes(t, one, "right/one.txt")
	if err := f.finish(t, 3, handoff("one")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, one.ID, provider.PrintExit{})
	if s := f.step(t, planID, 3); s.FinishedAt == nil {
		t.Fatalf("the step inside the branch: %s", mustJSON(t, s))
	}
	s := f.step(t, planID, 2)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonOwnership ||
		!strings.HasSuffix(f.told(t, planID, s), "right/one.txt (of #4 «Right»). Answer it without a text to deliver it as it is, or skip it") {
		t.Fatalf("the branch of steps that touched another's files: %s", mustJSON(t, s))
	}
	f.answer(t, planID, "2", "")
	planWT := f.get(t, planID).Plan.Run.Worktrees[0].Path
	if s := f.step(t, planID, 2); s.FinishedAt == nil || !exists(filepath.Join(planWT, "right", "one.txt")) {
		t.Fatalf("the branch of steps taken as it is: %s", mustJSON(t, s))
	}
}
