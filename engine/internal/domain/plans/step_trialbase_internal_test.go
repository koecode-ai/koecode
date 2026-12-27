// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// The plan is copied before a change of its owner's only when the refusal
// of that change could try a way out on the copy: a launched plan with a
// step an agent added, or one its owner kept of what an agent added, which
// a change may give back. Any other change copies nothing; every change
// once copied the whole plan, whatever it was.
func TestThePlanIsCopiedBeforeAChangeOnlyWhenAWayOutCouldBeTriedOnIt(t *testing.T) {
	plan := func(status koewire.PlanStatus, addedBy *string) *Record {
		return &Record{Plan: koewire.Plan{Status: status, Steps: []koewire.PlanStep{
			{ID: "planner", Number: 1, Title: "Plan"},
			{ID: "work", Number: 2, Title: "Work", AddedBy: addedBy},
		}}}
	}
	kept := plan(koewire.PlanStatusPaused, nil)
	kept.setStepPrivate("work", func(sp *StepPrivate) { sp.Adopted = "planner" })
	put := plan(koewire.PlanStatusPaused, nil)
	put.setStepPrivate("work", func(sp *StepPrivate) { sp.Put = true })
	for _, c := range []struct {
		name   string
		r      *Record
		copied bool
	}{
		{"a plan that was not launched, with nothing an agent added", plan(koewire.PlanStatusDrafting, nil), false},
		{"a plan that was not launched", plan(koewire.PlanStatusDrafting, new("planner")), false},
		{"a launched plan with nothing an agent added", plan(koewire.PlanStatusPaused, nil), false},
		{"a launched plan with a step its owner put and nothing an agent added", put, false},
		{"a launched plan with a step an agent added", plan(koewire.PlanStatusPaused, new("planner")), true},
		{"a launched plan with a step its owner kept of an agent's", kept, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := c.r.trialBase()
			if !c.copied {
				if base != nil {
					t.Fatal("the plan was copied with nothing to try on the copy")
				}
				return
			}
			if base == nil {
				t.Fatal("the plan was not copied: the refusal of the change would have no plan to try a way out on")
			}
			if base == c.r || !sameJSON(*base, *c.r) {
				t.Fatal("what was set apart is not a copy of the plan as it was")
			}
			// It is the plan before the change: what the change does is not in it.
			c.r.Plan.Steps[1].Title = "Changed"
			c.r.setStepPrivate("work", func(sp *StepPrivate) { sp.Retouched = true })
			if base.Plan.Steps[1].Title != "Work" || base.stepPrivate("work").Retouched {
				t.Fatal("the change reached the plan set apart before it")
			}
		})
	}
}
