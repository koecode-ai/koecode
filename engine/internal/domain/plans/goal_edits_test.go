// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"errors"
	"reflect"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/textedit"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestGoalEdits(t *testing.T) {
	f := newService(t)
	planID := f.newStepsPlan(t, "Edit").Plan.ID
	goal := "Ship the shop.\nPayments through Stripe."
	if _, err := f.svc.UpdatePlan(f.user, planID, plans.PlanFields{Goal: &goal}); err != nil {
		t.Fatal(err)
	}
	rec, err := f.svc.UpdatePlan(f.user, planID, plans.PlanFields{GoalEdits: []textedit.Edit{{Old: "Stripe", New: "Stripe Checkout"}}})
	if err != nil || rec.Plan.Goal != "Ship the shop.\nPayments through Stripe Checkout." {
		t.Fatalf("goal edit: %q %v", rec.Plan.Goal, err)
	}
	if _, err := f.svc.UpdatePlan(f.user, planID, plans.PlanFields{Goal: &goal, GoalEdits: []textedit.Edit{{Old: "shop", New: "store"}}}); !errors.Is(err, textedit.ErrWholeAndEdits) {
		t.Fatalf("goal and edits: %v", err)
	}

	// Refused: nothing of the plan changes, the title passed with it either.
	before, _ := f.s.Get(planID)
	title := "Renamed"
	if _, err := f.svc.UpdatePlan(f.user, planID, plans.PlanFields{Title: &title, GoalEdits: []textedit.Edit{{Old: "", New: "x"}}}); !errors.Is(err, textedit.ErrEmptyOld) {
		t.Fatalf("empty old_string: %v", err)
	}
	if after, _ := f.s.Get(planID); !reflect.DeepEqual(before, after) {
		t.Fatal("a refused edit changed the plan")
	}

	// Only while drafting, as a whole write.
	f.setStatus(t, planID, koewire.PlanStatusRunning)
	_, err = f.svc.UpdatePlan(f.user, planID, plans.PlanFields{GoalEdits: []textedit.Edit{{Old: "Stripe", New: "e-mail"}}})
	wantErr(t, err, koewire.RPCErrorCodeConflict, "plan 1 is running; its structure can only change while drafting")
}
