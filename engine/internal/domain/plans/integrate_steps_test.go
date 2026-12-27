// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// completeSteps runs to its end a new plan titled title: a block with its
// contract, whose step writes app/core.go in the plan's worktree and whose
// review finds nothing. The project's repository gets a folder app first,
// committed, when it has none. It is a completed plan whose work a review
// covers, which the tests of the integration and the lifecycle start from.
// The plan's worktree is returned with it.
//
//	#1 Block (contract)
//	  #2 Change
//	  #3 Review
func (f *stepFixture) completeSteps(t *testing.T, title string) (plans.Record, string) {
	t.Helper()
	if !isDir(filepath.Join(f.root, "app")) {
		if err := os.MkdirAll(filepath.Join(f.root, "app"), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(f.root, "app", "README.md"), "app\n")
		gitT(t, f.root, "add", "-A")
		gitT(t, f.root, "commit", "-q", "-m", "app")
	}
	rec, _, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str(title), Goal: str("Change the app."), Steps: []plans.StepInput{
		{Title: "Block", Brief: "Change the app.", Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
			{Title: "Change", Brief: "Write app/core.go."},
			{Title: "Review", Kind: koewire.PlanStepKindReview},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	planID := f.start(t, rec.Plan.ID).Plan.ID
	j := f.agent(t, 2)
	if err := os.MkdirAll(filepath.Join(j.Dir, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(j.Dir, "app", "core.go"), "package app\n")
	if err := f.finish(t, 2, handoff("the change")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, j.ID, provider.PrintExit{})
	f.judges(t, 3)
	rec = f.completed(t, planID)
	return rec, rec.Plan.Run.Worktrees[0].Path
}
