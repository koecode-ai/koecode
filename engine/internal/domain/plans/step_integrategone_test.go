// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/wire/koewire"
)

// Integrating a completed plan whose branch someone deleted, never merged,
// integrates nothing there and does not claim its work is in the user's
// branch: the note says the branch was gone, and from which repository, the
// one wording a plan found integrated with a gone branch is told in.
func TestIntegrateWithThePlanBranchGoneDoesNotClaimWorkInUsersBranch(t *testing.T) {
	f := newStepFixture(t)
	rec := f.unreviewedPlan(t)
	gitT(t, f.root, "worktree", "remove", "--force", rec.Plan.Run.Worktrees[0].Path)
	gitT(t, f.root, "branch", "-D", rec.Plan.Run.Branch)
	got, err := f.runs.IntegrateAs(rec.Plan.ID, f.user, true)
	if err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if got.Plan.Status != koewire.PlanStatusMerged {
		t.Fatalf("plan %s", got.Plan.Status)
	}
	if exists(filepath.Join(f.root, "build.txt")) {
		t.Fatal("the plan branch was gone, yet its work reached the user's checkout")
	}
	how := got.Integrated
	if how == nil || how.How != plans.IntegratedByEngine || len(how.Gone) != 1 ||
		folderkey.Resolved(how.Gone[0]) != folderkey.Resolved(f.root) {
		t.Fatalf("the plan's file keeps %s of how it was integrated", mustJSON(t, how))
	}
	for what, text := range map[string]string{"the note": got.IntegratedNote(), "the document": f.document(t, rec.Plan.ID)} {
		lacks(t, what+" of a plan integrated with its branch gone", text, "its work is in the user's branch")
		has(t, what+" of a plan integrated with its branch gone", text,
			"It is taken for integrated: the plan branch was no longer in "+how.Gone[0])
	}
}

// Where the plan branch was gone is what the git of the integration read
// when it decided to integrate nothing there, not a second reading made
// after it: a repository git cannot read by then, a disk that went or a git
// that failed, once left the plan with no repository named, and its note
// saying that its work is in the user's branch.
func TestIntegrateWithThePlanBranchGoneSaysSoWhenGitCannotReadAgain(t *testing.T) {
	f := newStepFixture(t)
	rec := f.unreviewedPlan(t)
	gitT(t, f.root, "worktree", "remove", "--force", rec.Plan.Run.Worktrees[0].Path)
	gitT(t, f.root, "branch", "-D", rec.Plan.Run.Branch)
	// Git answers whether the plan branch is there once, to the integration
	// that decides with it, and fails from then on.
	asks := []string{"rev-parse", "--verify", "--quiet", "refs/heads/" + rec.Plan.Run.Branch}
	var asked atomic.Int32
	plans.FailGit(t, func(_ string, args []string) bool { return slices.Equal(args, asks) && asked.Add(1) > 1 })
	got, err := f.runs.IntegrateAs(rec.Plan.ID, f.user, true)
	if err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if asked.Load() == 0 {
		t.Fatal("git was never asked whether the plan branch is there: the test proves nothing")
	}
	how := got.Integrated
	if got.Plan.Status != koewire.PlanStatusMerged || how == nil || len(how.Gone) != 1 ||
		folderkey.Resolved(how.Gone[0]) != folderkey.Resolved(f.root) {
		t.Fatalf("plan %s, and its file keeps %s of how it was integrated", got.Plan.Status, mustJSON(t, how))
	}
	lacks(t, "the note", got.IntegratedNote(), "its work is in the user's branch")
	has(t, "the note", got.IntegratedNote(), "It is taken for integrated: the plan branch was no longer in "+how.Gone[0])
}
