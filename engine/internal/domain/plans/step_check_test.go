// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// Reviewers and the worker fixing a finding must agree on the checks.
func TestReviewCheckLevelsInBriefs(t *testing.T) {
	head := plans.StepBrief{
		PlanNumber: 7, PlanTitle: "Texts", PlanGoal: "Every text once.", ProjectName: "App", Number: 4, Title: "Review",
		Brief:            "Look at the Spanish texts first.",
		WorkingDirectory: "/w/App", WorkingCopy: "/w", Branch: "koe/plan-7", PlanBranch: "koe/plan-7",
		UserCheckout: "/r", BuildOutputDirectory: "/b", TimeLimitMinutes: 60,
	}
	criteria := []koewire.PlanCriterion{{Text: "It builds.", Check: "make"}, {Text: "Its tests pass.", Check: "make test"}}
	blocking := []koewire.PlanFinding{{Kind: koewire.PlanFindingKindBlocking, Text: "TestThing fails."}}
	has(t, "reviewer's rules", plans.ReviewerSystemPrompt(""), "quick one", "full one", "only what proves a criterion", "predate the plan",
		"Style alone is a `note` unless a contract criterion requires it.", "If that requirement is unmet, report a blocking finding.")
	for _, c := range []struct {
		level              koewire.PlanCheckLevel
		first, fix, worker string
	}{
		{koewire.PlanCheckLevelFull, "its full check, once", "run only the tests of packages changed", "tests only the packages you changed"},
		{koewire.PlanCheckLevelQuick, "its quick check, once", "run only the tests of packages changed", "tests only the packages you changed"},
		{koewire.PlanCheckLevelContract, "none. Run what proves each criterion", "none. Run what proves what the correction touched", "what proves the criteria your correction affects"},
	} {
		level := c.level
		first := head
		first.Review = &plans.ReviewBrief{Number: 1, Title: "Block", Criteria: criteria, Base: "abc", Check: level}
		has(t, "first "+string(level), plans.ReviewerPrompt(first), c.first)

		fix := head
		fix.Number, fix.Title = 6, "Review the correction of what #4 found"
		fix.Review = &plans.ReviewBrief{Number: 1, Title: "Block", Criteria: criteria, Base: "abc", Check: level,
			Earlier: &plans.EarlierReview{Number: 4, Blocking: blocking, Unmet: []int{2}, Base: "def"}}
		has(t, "fix "+string(level), plans.ReviewerPrompt(fix), c.fix)

		worker := head
		worker.Number, worker.Title, worker.Brief = 5, "Correct what review #4 found", "Correct the blocking findings of review #4, and nothing else."
		worker.Correction = &plans.CorrectionBrief{Review: 4, Of: "#1 «Block»", Blocking: blocking, Check: level}
		worker.Contracts = []plans.StepContract{{Number: 1, Title: "Block", Criteria: criteria}}
		has(t, "worker "+string(level), plans.WorkerPrompt(worker), c.worker)
	}
}

// The level a review step names reaches its reviewer, and the review of a
// correction takes it from the review it follows: a review that asks for
// the contract's checks alone has its correction told so, and the review
// of that correction runs none of the project's checks either. Without a
// level, the review of a correction runs the quick check (step_review_test).
func TestReviewOfACorrectionKeepsTheLevelOfItsReview(t *testing.T) {
	f := newStepFixture(t)
	plan := reviewPlan()
	plan[0].Steps[1].CheckLevel = koewire.PlanCheckLevelContract
	planID := f.launch(t, plan).Plan.ID
	f.do(t, 2, "build.txt")
	has(t, "the brief of a review that asks for the contract's checks", f.agent(t, 3).Prompt,
		"The project's checks in this review: none. Run what proves each criterion, the way the contract says it is checked")
	f.judges(t, 3, blocking("TestThing fails: thing.go returns nil."))
	if level := f.step(t, planID, 6).CheckLevel; level == nil || *level != koewire.PlanCheckLevelContract {
		t.Fatalf("the review of the correction has the level %v", level)
	}
	has(t, "the correction's brief", f.agent(t, 5).Prompt,
		"A fresh reviewer then judges your correction, and runs what proves the criteria your correction affects. If one of them")
	f.do(t, 5, "fix.txt")
	reviewer := f.agent(t, 6).Prompt
	has(t, "the brief of the review of the correction", reviewer,
		"The project's checks in this review: none. Run what proves what the correction touched",
		"Carry forward only previously met criteria")
	lacks(t, "the brief of the review of the correction", reviewer, "quick check", "full check")
}

// A level is set and cleared with the step's other fields, and a kind
// that is not review does not take one.
func TestCheckLevelIsChangedWithTheStep(t *testing.T) {
	f := newService(t)
	planID := f.stepPlan(t, reviewPlan()).Plan.ID
	rec, _, err := f.svc.UpdateStep(f.user, planID, "#3", plans.StepChanges{CheckLevel: new(koewire.PlanCheckLevelQuick)})
	if err != nil {
		t.Fatal(err)
	}
	if level := rec.Plan.Steps[2].CheckLevel; level == nil || *level != koewire.PlanCheckLevelQuick {
		t.Fatalf("the level after update_step: %v", level)
	}
	_, _, err = f.svc.UpdateStep(f.user, planID, "#3", plans.StepChanges{Kind: new(koewire.PlanStepKindWork)})
	refused(t, "a review with a level made a work step", err, "is a work step and has a `check_level`, which only a review step takes")
	rec, _, err = f.svc.UpdateStep(f.user, planID, "#3", plans.StepChanges{CheckLevel: new(koewire.PlanCheckLevel(""))})
	if err != nil {
		t.Fatal(err)
	}
	if level := rec.Plan.Steps[2].CheckLevel; level != nil {
		t.Errorf("an empty level left %q", *level)
	}
}

func TestCorrectionAfterExplicitFullReview(t *testing.T) {
	f := newStepFixture(t)
	plan := reviewPlan()
	plan[0].Steps[1].CheckLevel = koewire.PlanCheckLevelFull
	id := f.launch(t, plan).Plan.ID
	f.do(t, 2, "build.txt")
	has(t, "first", f.agent(t, 3).Prompt, "its full check, once")
	f.judges(t, 3, blocking("Missing validation"))
	if level := f.step(t, id, 6).CheckLevel; level == nil || *level != koewire.PlanCheckLevelQuick {
		t.Fatalf("correction level %v, want quick", level)
	}
	f.do(t, 5, "another.txt")
	brief := f.agent(t, 6).Prompt
	has(t, "correction", brief, "Missing validation", "run only the tests of packages changed")
	lacks(t, "correction", brief, "its full check", "Its changes, all of them")
	f.judges(t, 6, blocking("Still missing validation"))
	has(t, "next correction", f.agent(t, 7).Prompt, "Still missing validation")
}
