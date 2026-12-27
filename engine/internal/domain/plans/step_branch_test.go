// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"os"
	"os/exec"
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

// A working copy and its branch, on a real repository: an agent may leave
// its copy on another commit or on another branch, and the work that
// follows must still reach the branch of the copy and the plan's.

// offBranch are the ways an agent leaves its working copy off its branch,
// at the commit at.
var offBranch = map[string]func(t *testing.T, dir, at string){
	"on a detached HEAD":     func(t *testing.T, dir, at string) { gitT(t, dir, "checkout", "-q", "--detach", at) },
	"on a branch of its own": func(t *testing.T, dir, at string) { gitT(t, dir, "checkout", "-q", "-b", "its-own", at) },
}

// branchAt is the branch checked out at dir, "HEAD" when none is.
func branchAt(t *testing.T, dir string) string {
	t.Helper()
	return gitT(t, dir, "rev-parse", "--abbrev-ref", "HEAD")
}

// branchHas says the branch of the repository at dir has file.
func branchHas(dir, branch, file string) bool {
	return exec.Command("git", "-C", dir, "cat-file", "-e", "refs/heads/"+branch+":"+file).Run() == nil
}

// copyBranch is the branch of the plan's working copy at dir: its lane's,
// or the plan branch, by the engine's own rule.
func copyBranch(run *koewire.PlanRunInfo, dir string) string { return plans.CopyBranch(run, dir) }

// wantBranches fails when one of the branches lacks one of the files.
func wantBranches(t *testing.T, repo string, branches []string, files ...string) {
	t.Helper()
	for _, b := range branches {
		for _, file := range files {
			if !branchHas(repo, b, file) {
				t.Errorf("the branch %s lacks %s", b, file)
			}
		}
	}
}

// A reviewer that leaves its copy on another commit or on another branch
// (it checked out the block's base to see whether a failure was there
// before, and did not come back) loses nothing of what follows: the copy
// is put back on its branch at the commit the review started at, before
// its second agent, when it is closed and when it is skipped, so the
// correction and the steps after it are on the block's branch and on the
// plan's.
func TestWorkAfterAReviewerOffItsBranchIsOnTheBranch(t *testing.T) {
	for where, lane := range map[string]bool{"in the plan's copy": false, "in the block's own copy": true} {
		for how, leave := range offBranch {
			t.Run(where+", "+how, func(t *testing.T) {
				f := newStepFixture(t)
				steps := reviewPlan()
				steps[0].Workspace = lane
				planID := f.launch(t, steps).Plan.ID
				f.do(t, 2, "build.txt")
				base := text(f.step(t, planID, 2).StartCommit)
				run := f.get(t, planID).Plan.Run
				dir := f.agent(t, 3).Dir
				own := copyBranch(run, dir)
				begun := gitT(t, dir, "rev-parse", "HEAD")
				// away is what a reviewer does: it goes to the block's base,
				// and commits there something of its own.
				away := func() {
					t.Helper()
					leave(t, dir, base)
					write(t, filepath.Join(dir, "probe.txt"), "by the reviewer\n")
					gitT(t, dir, "add", "-A")
					gitT(t, dir, "commit", "-q", "-m", "the reviewer's")
					if how == "on a branch of its own" {
						// So the next one can take the same name.
						gitT(t, dir, "branch", "-M", "its-own-"+gitT(t, dir, "rev-parse", "--short", "HEAD"))
					}
				}
				back := func(what string) {
					t.Helper()
					if got, head := branchAt(t, dir), gitT(t, dir, "rev-parse", "HEAD"); got != own || head != begun {
						t.Fatalf("%s: the copy is on %s at %s, want its branch %s at %s", what, got, head, own, begun)
					}
					if exists(filepath.Join(dir, "probe.txt")) || gitT(t, dir, "status", "--porcelain") != "" {
						t.Fatalf("%s: the copy keeps what the reviewer left", what)
					}
				}
				// Its first agent is cut off there: the second starts on the branch.
				away()
				f.exit(t, f.agent(t, 3).ID, provider.PrintExit{Failure: "the time limit was reached"})
				back("before the second reviewer")
				away()
				f.judges(t, 3, blocking("the second criterion is not met: fix.txt is missing"))
				back("after the review")
				f.do(t, 5, "fix.txt")
				begun = gitT(t, dir, "rev-parse", "HEAD")
				away()
				f.judges(t, 6)
				back("after the review of the correction")
				f.do(t, 4, "after.txt")
				rec := f.get(t, planID)
				if rec.Plan.Status != koewire.PlanStatusCompleted {
					t.Fatalf("at the end: %s (%s)", rec.Plan.Status, f.statuses(t, planID))
				}
				wantBranches(t, f.root, []string{own, run.Branch}, "build.txt", "fix.txt")
				wantBranches(t, f.root, []string{run.Branch}, "after.txt")
				for _, b := range []string{own, run.Branch} {
					if branchHas(f.root, b, "probe.txt") {
						t.Errorf("the branch %s has what a reviewer committed", b)
					}
				}
				for _, wt := range []string{dir, run.Worktrees[0].Path} {
					if got, want := branchAt(t, wt), copyBranch(run, wt); got != want {
						t.Errorf("%s is left on %s, want its branch %s", wt, got, want)
					}
				}
			})
		}
	}
}

// A review that is skipped while its reviewer is off the branch puts the
// copy back too: the step after it works on the branch.
func TestSkippedReviewerOffItsBranchIsPutBack(t *testing.T) {
	for how, leave := range offBranch {
		t.Run(how, func(t *testing.T) {
			f := newStepFixture(t)
			planID := f.launch(t, reviewPlan()).Plan.ID
			f.do(t, 2, "build.txt")
			reviewer := f.agent(t, 3)
			run := f.get(t, planID).Plan.Run
			begun := gitT(t, reviewer.Dir, "rev-parse", "HEAD")
			leave(t, reviewer.Dir, text(f.step(t, planID, 2).StartCommit))
			if _, _, err := f.runs.SkipStep(planID, "3"); err != nil {
				t.Fatal(err)
			}
			f.exit(t, reviewer.ID, provider.PrintExit{Failure: provider.FailureCancelled})
			if got, head := branchAt(t, reviewer.Dir), gitT(t, reviewer.Dir, "rev-parse", "HEAD"); got != run.Branch || head != begun {
				t.Fatalf("after the skip the copy is on %s at %s, want %s at %s", got, head, run.Branch, begun)
			}
			f.do(t, 4, "after.txt")
			if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusCompleted {
				t.Fatalf("at the end: %s (%s)", st, f.statuses(t, planID))
			}
			wantBranches(t, f.root, []string{run.Branch}, "build.txt", "after.txt")
		})
	}
}

// An agent that builds and leaves its copy off its branch stops its step
// for its owner (git): what it committed there would never reach the
// branch. Nothing is committed, merged or moved: its commits stay where
// they are, what it left uncommitted too, and the branch where it was.
// Nothing starts in that copy, a fresh agent neither, until its owner put
// it back on its branch; then the step goes on and all of it is delivered.
func TestBuilderOffItsBranchStopsItsStep(t *testing.T) {
	for where, lane := range map[string]bool{"in the plan's copy": false, "in a copy of its own": true} {
		for how, leave := range offBranch {
			t.Run(where+", "+how, func(t *testing.T) {
				f := newStepFixture(t)
				planID := f.launch(t, []plans.StepInput{
					{Title: "Block", Workspace: lane, Steps: []plans.StepInput{{Title: "Build"}, {Title: "Next"}}},
					{Title: "After"},
				}).Plan.ID
				builder := f.agent(t, 2)
				dir := builder.Dir
				run := f.get(t, planID).Plan.Run
				own := copyBranch(run, dir)
				start := gitT(t, dir, "rev-parse", "HEAD")
				leave(t, dir, "HEAD")
				write(t, filepath.Join(dir, "built.txt"), "built\n")
				gitT(t, dir, "add", "-A")
				gitT(t, dir, "commit", "-q", "-m", "the builder's")
				write(t, filepath.Join(dir, "loose.txt"), "loose\n")
				off := gitT(t, dir, "rev-parse", "HEAD")
				if err := f.finish(t, 2, handoff("the builder")); err != nil {
					t.Fatal(err)
				}
				f.exit(t, builder.ID, provider.PrintExit{})
				// stopped: the step waits for its owner, and nothing was touched.
				stopped := func(what string) {
					t.Helper()
					s := f.step(t, planID, 2)
					if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonGit || s.FinishedAt != nil {
						t.Fatalf("%s: the step is not stopped for git: %s", what, mustJSON(t, s))
					}
					has(t, what+": the stop", f.told(t, planID, s), "is not on its branch "+own, dir,
						"put it back on it and answer without a text", "one with a text starts nothing meanwhile")
					// A client is sent where the copy is, and nothing of
					// how an agent answers it.
					if how == "on a branch of its own" {
						stopIs(t, s, texts.CodePlanCopyOnOtherBranch, map[string]any{"path": dir, "branch": own, "other": "its-own"})
					} else {
						stopIs(t, s, texts.CodePlanCopyDetached, map[string]any{"path": dir, "branch": own, "commit": off[:12]})
					}
					// plan_status cuts a stop's text short: how to go on is
					// read there too, whatever the copy's path is.
					has(t, what+": plan_status", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{}),
						"(git failed in its working copy)", "put it back on it and answer without a text (one with a text starts nothing meanwhile)")
					if got := f.working(); len(got) != 0 {
						t.Fatalf("%s: agents work on %v", what, got)
					}
					if head := gitT(t, dir, "rev-parse", "HEAD"); head != off || !exists(filepath.Join(dir, "loose.txt")) {
						t.Fatalf("%s: the copy was moved to %s (it was at %s), or lost what was uncommitted", what, head, off)
					}
					if tip := gitT(t, dir, "rev-parse", "refs/heads/"+own); tip != start {
						t.Fatalf("%s: the branch %s was moved to %s (it was at %s)", what, own, tip, start)
					}
				}
				stopped("when it is closed")
				if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusNeedsAttention || !slices.Contains(f.eventKinds(), plans.RunBlocked) {
					t.Fatalf("the plan is %s, events %v", st, f.eventKinds())
				}
				answer := func(text string) {
					t.Helper()
					if _, _, err := f.runs.AnswerStep(planID, "2", text); err != nil {
						t.Fatal(err)
					}
					f.runs.Wait()
				}
				// Trying again as it is stops it again.
				answer("")
				stopped("answered as it is")
				again := how == "on a branch of its own"
				if again {
					// And no fresh agent starts there.
					answer("carry on")
					stopped("answered with a text")
				}
				// Its owner puts the copy back on its branch, with what was
				// committed off it.
				gitT(t, dir, "checkout", "-q", "-B", own)
				answer("")
				if again {
					// The step was given to a fresh agent, which starts now.
					f.do(t, 2, "more.txt")
				}
				if s := f.step(t, planID, 2); s.FinishedAt == nil || s.Stop != nil {
					t.Fatalf("once back on its branch: %s", mustJSON(t, s))
				}
				f.do(t, 3, "next.txt")
				f.do(t, 4, "after.txt")
				if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusCompleted {
					t.Fatalf("at the end: %s (%s)", st, f.statuses(t, planID))
				}
				wantBranches(t, f.root, []string{own, run.Branch}, "built.txt", "loose.txt", "next.txt")
				wantBranches(t, f.root, []string{run.Branch}, "after.txt")
			})
		}
	}
}

// Skipping a step whose copy is off its branch sets nothing aside there:
// the skipped step stops, and the next one starts once the copy is back.
func TestSkippedBuilderOffItsBranchStartsNothing(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Given up"}, {Title: "Next"}}).Plan.ID
	given := f.agent(t, 1)
	dir, branch := given.Dir, f.get(t, planID).Plan.Run.Branch
	gitT(t, dir, "checkout", "-q", "--detach")
	write(t, filepath.Join(dir, "built.txt"), "built\n")
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "the builder's")
	write(t, filepath.Join(dir, "loose.txt"), "loose\n")
	off := gitT(t, dir, "rev-parse", "HEAD")
	if _, _, err := f.runs.SkipStep(planID, "1"); err != nil {
		t.Fatal(err)
	}
	f.exit(t, given.ID, provider.PrintExit{Failure: provider.FailureCancelled})
	s := f.step(t, planID, 1)
	if s.SkippedAt == nil || s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonGit {
		t.Fatalf("the skipped step: %s", mustJSON(t, s))
	}
	has(t, "the stop", f.told(t, planID, s), "could not be set aside", "is not on its branch "+branch)
	// A client is told both too: that it could not be set aside, and where
	// the copy is.
	stopIs(t, s, texts.CodePlanStopLeftoversOffBranch, nil)
	place, _ := texttest.Text(s.Stop.Text, "place")
	sentIs(t, "where the copy is", place, texts.CodePlanCopyDetached, map[string]any{"path": dir, "branch": branch, "commit": off[:12]})
	if len(f.running()) != 0 || gitT(t, dir, "rev-parse", "HEAD") != off || !exists(filepath.Join(dir, "loose.txt")) {
		t.Fatalf("something started or moved in a copy off its branch: working %v", f.working())
	}
	gitT(t, dir, "checkout", "-q", branch)
	if _, _, err := f.runs.AnswerStep(planID, "1", ""); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if s := f.step(t, planID, 1); s.Stop != nil || exists(filepath.Join(dir, "loose.txt")) {
		t.Fatalf("after the answer: %s", mustJSON(t, s))
	}
	if got := f.working(); !slices.Equal(got, []int64{2}) || branchAt(t, dir) != branch {
		t.Errorf("after the answer: working %v, on %s", got, branchAt(t, dir))
	}
	// What it committed off the branch was not moved: it is where it was.
	if gitT(t, dir, "cat-file", "-t", off) != "commit" || branchHas(f.root, branch, "built.txt") {
		t.Error("the commit made off the branch is gone, or was moved to the branch")
	}
}

// An agent cut off with its copy off its branch gets no second agent
// there: the step stops, for a relaunched one would build on a commit that
// is not on the branch.
func TestRelaunchInACopyOffItsBranchStops(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Only"}, {Title: "After"}}).Plan.ID
	first := f.agent(t, 1)
	gitT(t, first.Dir, "checkout", "-q", "--detach")
	f.exit(t, first.ID, provider.PrintExit{Failure: "the time limit was reached"})
	s := f.step(t, planID, 1)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonGit || !strings.Contains(f.told(t, planID, s), "is not on its branch") {
		t.Fatalf("the step: %s", mustJSON(t, s))
	}
	stopIs(t, s, texts.CodePlanCopyDetached, map[string]any{"path": first.Dir})
	if got := f.working(); len(got) != 0 || len(f.runner.launched) != 1 {
		t.Fatalf("a second agent was launched: working %v, launched %d", got, len(f.runner.launched))
	}
}

// A reviewer leaves nothing in its copy, also what was ignored where it
// left it: the block stops ignoring a folder, the reviewer goes back to
// the block's base, which ignores it, and writes a file there. The copy is
// cleaned once it is back on its branch, by what that commit ignores, so
// the file is gone and the step after the review does not commit it.
func TestWhatAReviewerLeftWhereItWasIgnoredIsDiscarded(t *testing.T) {
	for name, lane := range map[string]bool{"in the plan's copy": false, "in the block's own copy": true} {
		t.Run(name, func(t *testing.T) {
			f := newStepFixture(t)
			write(t, filepath.Join(f.root, ".gitignore"), "tmp/\n")
			gitT(t, f.root, "add", "-A")
			gitT(t, f.root, "commit", "-q", "-m", "ignore tmp")
			steps := reviewPlan()
			steps[0].Workspace = lane
			steps[0].Steps = append(steps[0].Steps, plans.StepInput{Title: "Next"})
			planID := f.launch(t, steps).Plan.ID
			// 1 Block, 2 Build, 3 Review, 4 Next, 5 After. The builder stops
			// ignoring tmp/.
			write(t, filepath.Join(f.agent(t, 2).Dir, ".gitignore"), "")
			f.do(t, 2, "build.txt")
			dir := f.agent(t, 3).Dir
			run := f.get(t, planID).Plan.Run
			gitT(t, dir, "checkout", "-q", "--detach", text(f.step(t, planID, 2).StartCommit))
			if err := os.MkdirAll(filepath.Join(dir, "tmp"), 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(dir, "tmp", "scratch.txt"), "by the reviewer\n")
			if dirty := gitT(t, dir, "status", "--porcelain"); dirty != "" {
				t.Fatalf("the base does not ignore tmp/: %q", dirty)
			}
			f.judges(t, 3)
			if exists(filepath.Join(dir, "tmp", "scratch.txt")) || gitT(t, dir, "status", "--porcelain") != "" {
				t.Fatalf("the copy keeps what the reviewer left: %q", gitT(t, dir, "status", "--porcelain"))
			}
			f.do(t, 4, "next.txt")
			f.do(t, 5, "after.txt")
			if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusCompleted {
				t.Fatalf("at the end: %s (%s)", st, f.statuses(t, planID))
			}
			for _, b := range []string{copyBranch(run, dir), run.Branch} {
				if branchHas(f.root, b, "tmp/scratch.txt") {
					t.Errorf("the branch %s has what the reviewer left", b)
				}
			}
			wantBranches(t, f.root, []string{run.Branch}, "build.txt", "next.txt", "after.txt")
		})
	}
}

// Neither merge of a lane is made in a copy that is not on its branch:
// bringing the plan branch into a lane that is off its own, and merging a
// lane into a plan worktree that is off the plan branch. Each fails saying
// where the copy is, and moves nothing.
func TestLaneMergesRefuseACopyOffItsBranch(t *testing.T) {
	for how, leave := range offBranch {
		t.Run(how, func(t *testing.T) {
			repo := filepath.Join(t.TempDir(), "repo")
			newRepo(t, repo)
			planWT, laneWT := filepath.Join(t.TempDir(), "plan"), filepath.Join(t.TempDir(), "lane")
			gitT(t, repo, "worktree", "add", "-q", "-b", "the-plan", planWT)
			gitT(t, repo, "worktree", "add", "-q", "-b", "the-lane", laneWT, "the-plan")
			for wt, file := range map[string]string{planWT: "plan.txt", laneWT: "lane.txt"} {
				write(t, filepath.Join(wt, file), file+"\n")
				gitT(t, wt, "add", "-A")
				gitT(t, wt, "commit", "-q", "-m", file)
			}
			tips := func() string {
				return gitT(t, repo, "rev-parse", "refs/heads/the-plan") + " " + gitT(t, repo, "rev-parse", "refs/heads/the-lane")
			}
			before := tips()
			refused := func(what, wt, branch string, err error) {
				t.Helper()
				if err == nil || !strings.Contains(err.Error(), wt+" is not on its branch "+branch) {
					t.Errorf("%s in a copy off its branch: %v", what, err)
				}
				if head := gitT(t, wt, "rev-parse", "HEAD"); gitT(t, wt, "log", "--merges", "--format=%H", "-1") != "" || tips() != before {
					t.Errorf("%s in a copy off its branch merged something: HEAD %s, branches %s (were %s)", what, head, tips(), before)
				}
			}
			leave(t, laneWT, "HEAD")
			conflicts, err := plans.GitBringIn("the-plan", laneWT, "the-lane")
			refused("bringing the plan branch into a lane", laneWT, "the-lane", err)
			if len(conflicts) != 0 || exists(filepath.Join(laneWT, "plan.txt")) {
				t.Errorf("the lane off its branch got the plan branch: conflicts %v", conflicts)
			}
			gitT(t, laneWT, "checkout", "-q", "the-lane")
			if how == "on a branch of its own" {
				// So the plan worktree can take the same name.
				gitT(t, repo, "branch", "-q", "-D", "its-own")
			}
			leave(t, planWT, "HEAD")
			refused("merging a lane into the plan worktree", planWT, "the-plan", plans.GitMerge("the-lane", planWT, "the-plan"))
			if exists(filepath.Join(planWT, "lane.txt")) {
				t.Error("the plan worktree off its branch got the lane")
			}
			// Back on their branches, both are made.
			gitT(t, planWT, "checkout", "-q", "the-plan")
			if err := plans.GitMerge("the-lane", planWT, "the-plan"); err != nil || !exists(filepath.Join(planWT, "lane.txt")) {
				t.Errorf("merging the lane on the plan branch: %v", err)
			}
		})
	}
}
