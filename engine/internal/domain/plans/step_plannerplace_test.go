// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
)

// A returned planner that adds a step naming no place puts it after a
// contract step its owner kept, not before it, where it would be refused as
// work done before its contract is written. The default position skips the
// kept contract step, so the add is accepted and the plan runs.
func TestAReturnedPlannerAddsAfterAKeptContractStep(t *testing.T) {
	f, planID := besideThePlanner(t)
	// The owner retouches W1, so C1, W1 and R1 become its own, and sends the
	// planner back to add more.
	if _, _, err := f.svc.UpdateStep(f.user, planID, "W1", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
		t.Fatal(err)
	}
	f.answer(t, planID, "2", "Add the docs too.")
	if err := f.adds(t, 2, "", "", plans.StepInput{Title: "Docs"}); err != nil {
		t.Fatalf("a returned planner adds a step with no `before`: %v (%s)", err, f.titles(t, planID))
	}
	// Docs landed after the kept contract step C1, not before it.
	if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 5 C1, 8 Docs, 6 W1, 7 R1, 3 Tail, 4 After" {
		t.Fatalf("Docs did not land after the kept contract step: %s", got)
	}
	f.closes(t, 2)
	rec := f.get(t, planID)
	if err := plans.StepsIssue(&rec.Plan); err != nil {
		t.Fatalf("the plan the engine left cannot run: %v (%s)", err, f.titles(t, planID))
	}
}

// When a step would still be put before the contract that covers it, by a
// `before` that names the contract step itself, the refusal says so and names
// `before` so the agent can place it after that contract.
func TestAStepPutBeforeItsContractIsRefusedNamingBefore(t *testing.T) {
	f, planID := besideThePlanner(t)
	if _, _, err := f.svc.UpdateStep(f.user, planID, "W1", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
		t.Fatal(err)
	}
	f.answer(t, planID, "2", "Add the docs too.")
	err := f.adds(t, 2, "", "C1", plans.StepInput{Title: "Docs"})
	if err == nil {
		t.Fatalf("a step put before the contract that covers it was accepted: %s", f.titles(t, planID))
	}
	if !strings.Contains(err.Error(), "add it after that contract") || !strings.Contains(err.Error(), "`before`") {
		t.Fatalf("the refusal does not name `before` to place it after the contract: %v", err)
	}
}
