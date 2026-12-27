// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// The plan of steps the tests of a plan's owner, its needs and its notices
// run on, and the stop of its step.

// newStepsPlan creates a plan of projA titled title with one step of work,
// «API».
func (f *svcFixture) newStepsPlan(t *testing.T, title string) plans.Record {
	t.Helper()
	rec, _, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str(title), Goal: str("Build the API."),
		Steps: []plans.StepInput{{Title: "API", Brief: "Build the API."}}})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// stopStep stops the first step of the launched plan r with a question,
// as its agent's finish_step leaves it: started at at, stopped at at+1.
func stopStep(r *plans.Record, at int64) {
	s := &r.Plan.Steps[0]
	s.StartedAt, s.SkippedAt = new(at), nil
	s.Stop = &koewire.PlanStop{Reason: koewire.PlanStopReasonQuestion, Text: koewire.Text{Text: "v1 or v2?"}, At: at + 1}
}

// skipStep skips the stopped first step of r at at, as skip_step leaves it.
func skipStep(r *plans.Record, at int64) {
	s := &r.Plan.Steps[0]
	s.Stop, s.SkippedAt = nil, new(at)
}

// stoppedEvent is the owner's event of the stop of the first step of r.
func stoppedEvent(r plans.Record) plans.RunEvent {
	return plans.RunEvent{Kind: plans.RunBlocked, PlanID: r.Plan.ID, WorkStepID: r.Plan.Steps[0].ID, Question: "v1 or v2?"}
}
