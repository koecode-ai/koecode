// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"koecode.ai/engine/internal/ids"
)

// Koe's plan actions on its own (in a turn the user did not open), judged
// by the plan alone (planrules.go): paused, none; start_plan only for the
// next plan of a series the user approved.

// PlanAction is the plan tool Koe calls.
type PlanAction string

// The plan actions Koe takes on its own.
const (
	PlanActionIntegrate PlanAction = "integrate_plan"
	PlanActionStart     PlanAction = "start_plan"
)

// PlanActionFacts are what the check reads of the plan.
type PlanActionFacts struct {
	PlanID    string
	ProjectID string
	Number    int64
	Title     string
	Steps     StepsFacts
	// AcceptUnreviewed: the call to integrate_plan accepts the changes of
	// the plan that no review covers.
	AcceptUnreviewed bool
	// IsMerged reports whether a plan was integrated, for start_plan (the
	// previous plan of the series). Nil: none is.
	IsMerged func(planID string) bool
}

// StepsFacts are what the check reads of a plan made of steps for
// integrate_plan (plans.Record.OwnIntegration). Its zero value meets
// nothing.
type StepsFacts struct {
	// Meets: the plan meets the whole rule of what Koe integrates on its
	// own.
	Meets bool
	// Unmet is what of the plan does not meet it, in words: it is told with
	// the refusal, and nothing is decided from it.
	Unmet string
}

// PlanActionCheck is why Koe may not take action on its own ("" when it
// may), with the approved series in force.
func (s *DecisionService) PlanActionCheck(action PlanAction, f PlanActionFacts) string {
	paused := s.Paused()
	if action == PlanActionIntegrate {
		return IntegrateRefusal(paused, f)
	}
	isMerged := f.IsMerged
	if isMerged == nil {
		isMerged = func(string) bool { return false }
	}
	book := s.deps.Store.Decisions()
	return StartRefusal(paused, f.PlanID, book.ApprovedSeries(), isMerged)
}

// LogPlanAction writes an action Koe took, or tried, on its own: refused
// with refusal, or done when refusal is "".
func (s *DecisionService) LogPlanAction(action PlanAction, f PlanActionFacts, refusal string) {
	outcome := OutcomeDone
	if refusal != "" {
		outcome = OutcomeRefused
	}
	now := s.deps.Now()
	s.appendLog(LogEntry{At: now, Kind: LogAction, Delegation: &LogDelegationStep{
		ID: ids.UUID(), Action: action, PlanID: f.PlanID,
		Message: PlanLabel(f.Number, f.Title), Outcome: outcome, Refusal: refusal,
	}})
}
