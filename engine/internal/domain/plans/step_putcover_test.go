// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// A step its owner puts with nothing covering it is not held from running by
// a contract step or a review an agent puts over it afterwards. Its owner
// never asked for that cover, so its changes are not refused for it, and the
// plan runs once that agent plans again. A put step counts as lost only a
// cover it had where it was put.
func TestAPutStepPutBareIsNotBlockedByACoverAddedAfter(t *testing.T) {
	yes := true
	rev, con := koewire.PlanStepKindReview, koewire.PlanStepKindContract
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{
		{Title: "Holder", Steps: []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "Tail"}}},
		{Title: "After"}}).Plan.ID
	if err := f.adds(t, 2, "", "", plans.StepInput{Title: "W1"}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 2)
	// Its owner puts a step of its own before Tail, covered by nothing, and
	// sends the planner back to plan with a contract.
	if _, _, err := f.svc.AddSteps(f.user, planID, "Holder", "Tail", []plans.StepInput{{Title: "Mine"}}); err != nil {
		t.Fatalf("putting a step of its own, covered by nothing: %v", err)
	}
	// That it had neither is kept as such, not left out.
	if sp := f.get(t, planID).StepsPrivate[idOf(t, f, planID, "Mine")]; !sp.Put || !isFalse(sp.PutContract) || !isFalse(sp.PutReview) {
		t.Fatalf("Mine was put with no cover: put %v, contract %v, review %v", sp.Put, sp.PutContract, sp.PutReview)
	}
	f.answer(t, planID, "2", "Again, with a contract.")
	// The fresh planner puts a contract step, work and a review that cover Mine.
	if err := f.adds(t, 2, "", "", plans.StepInput{Title: "C2", Kind: con}, plans.StepInput{Title: "W2"},
		plans.StepInput{Title: "R2", Kind: rev}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 2)
	// An unrelated change of its owner is taken, where before every change was
	// refused until Mine took the agent's cover.
	if _, _, err := f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Brief: ptrTo("Wrap up.")}); err != nil {
		t.Fatalf("an unrelated change with a bare put step an agent covered: %v", err)
	}
	// Nor after the engine starts again: what the step had when it was put is
	// in the plan's file, and is not read again from what covers it now.
	f.restartEngine(t)
	if _, _, err := f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Brief: ptrTo("Wrap it up.")}); err != nil {
		t.Fatalf("an unrelated change with a bare put step an agent covered, once the engine started again: %v", err)
	}
	// And the plan runs once the planner plans again.
	f.answer(t, planID, "2", "Once more.")
	rec := f.get(t, planID)
	if err := plans.StepsIssue(&rec.Plan); err != nil {
		t.Fatalf("the plan the engine left cannot run: %v", err)
	}
}

// idOf is the id of the step with that title.
func idOf(t *testing.T, f *stepFixture, planID, title string) string {
	t.Helper()
	rec := f.get(t, planID)
	s, err := rec.ResolveStep(title)
	if err != nil {
		t.Fatalf("no step %q: %v", title, err)
	}
	return s.ID
}

// isFalse says the value is kept, and is false.
func isFalse(v *bool) bool { return v != nil && !*v }

// A step its owner put in a plan that was saved before the engine kept what
// covered it where it was put is as protected as one put since. Its file has
// neither of the two fields, which says nothing of what it had, so the engine
// reads it of what covers the step when it reads the plan: the review its
// owner then removes, leaving the step with one that goes, is refused in the
// plan saved before as in the one saved now.
func TestAPutStepSavedBeforeItsCoverWasKeptIsStillCovered(t *testing.T) {
	const loss = "step #8 «Mine», which you put, would be left without the review that judges it"
	now, planNow := putReviewGoes(t)
	refused(t, "removing the review of a put step, in a plan saved now", third(now.svc.RemoveStep(now.user, planNow, "R1")), loss)

	f, planID := putReviewGoes(t)
	mine := idOf(t, f, planID, "Mine")
	editPlanFile(t, f, planID, func(file map[string]any) {
		private := file["steps_private"].(map[string]any)[mine].(map[string]any)
		if private["put"] != true || private["put_contract"] != true || private["put_review"] != true {
			t.Fatalf("the file of the plan does not keep what covered the put step: %v", private)
		}
		delete(private, "put_contract")
		delete(private, "put_review")
	})
	f.restartEngine(t)
	if sp := f.get(t, planID).StepsPrivate[mine]; !sp.Put || sp.PutContract == nil || !*sp.PutContract || sp.PutReview == nil || !*sp.PutReview {
		t.Fatalf("the put step of a plan saved before was not given what covers it: contract %v, review %v", sp.PutContract, sp.PutReview)
	}
	// And the file says it from then, so it is read once.
	if private := planFile(t, f, planID)["steps_private"].(map[string]any)[mine].(map[string]any); private["put_contract"] != true || private["put_review"] != true {
		t.Fatalf("the file of the plan was not given what covers the put step: %v", private)
	}
	refused(t, "removing the review of a put step, in a plan saved before", third(f.svc.RemoveStep(f.user, planID, "R1")), loss)
}
