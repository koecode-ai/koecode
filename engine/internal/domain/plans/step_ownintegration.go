// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"slices"
	"strings"

	"koecode.ai/engine/internal/wire/koewire"
)

// What Koe integrates on its own of the plans made of steps: the one place that says it. In a turn the user did
// not open, Koe integrates such a plan only when the plan is completed, none
// of its steps was skipped, none of its reviews was taken with its blocking
// findings and no change of it is left that no review covers. Everything
// else is the user's to integrate.
//
// A review that stopped with blocking findings leaves the plan within the
// rule only when what came after was a correction of them and a review of
// that correction. A review its owner answered with a text is the user's,
// whatever it had stopped for and whatever its reviewer found after: that
// reviewer is given the text as something to follow, so it no longer
// judges on its own. So is a review that is done whose contract was changed
// after it judged it, also when another round of corrections came after the
// change: what it found was of a contract the work is no longer held to.
//
// And a change that no review covers is not only that of one step: the
// steps of a parallel step work each in a copy of its own, which may have
// its review, and what two or more of them changed is one change once it is
// delivered, which only a review after that step judges.
//
// It is read from the plan alone and never saved: Koe's check of
// integrate_plan decides with it, and get_plan gives it, so whoever reads
// the plan is told what the engine will decide, in the same words.

// OwnCondition is one of the conditions of the rule.
type OwnCondition string

// The conditions, in the order the rule gives them.
const (
	// OwnHasSteps: the plan is made of steps. The rule is of those plans
	// only, and one with no step meets nothing of it.
	OwnHasSteps OwnCondition = "has_steps"
	// OwnCompleted: the plan is completed, and not integrated yet.
	OwnCompleted OwnCondition = "completed"
	// OwnNoStepSkipped: none of its steps was skipped, whether it had
	// started or not, a review too.
	OwnNoStepSkipped OwnCondition = "no_step_skipped"
	// OwnNoReviewTaken: none of its reviews was taken with its blocking
	// findings (takenAsIs): done with them with no correction, or with one
	// that has no review of its own. Also when a review of a step that
	// holds it passed afterwards.
	OwnNoReviewTaken OwnCondition = "no_review_taken"
	// OwnNoReviewRejudged: none of its reviews was answered with a text by
	// its owner (StepPrivate.Rejudged), whatever it had stopped for and
	// whatever was found of it then.
	OwnNoReviewRejudged OwnCondition = "no_review_rejudged"
	// OwnNoContractChanged: the contract of none of its reviews that are
	// done was changed after the review judged it (reviewOutdated),
	// whatever was judged against the new one.
	OwnNoContractChanged OwnCondition = "no_contract_changed"
	// OwnAllReviewed: a review covers every change of it (unreviewedSteps).
	OwnAllReviewed OwnCondition = "all_reviewed"
	// OwnParallelReviewed: a review after each of its parallel steps covers
	// together what two or more of the steps it holds changed, each in its
	// own copy (unjoinedSteps).
	OwnParallelReviewed OwnCondition = "parallel_reviewed"
)

// OwnUnmet is a condition of the rule the plan does not meet, with the
// steps it fails in, in plan order: none for a condition of the plan as a
// whole.
type OwnUnmet struct {
	Condition OwnCondition
	Steps     []*koewire.PlanStep
}

// OwnIntegration is whether Koe may integrate the plan on its own: Unmet
// are the conditions of the rule it does not meet, in the rule's order,
// none when it may.
type OwnIntegration struct {
	Unmet []OwnUnmet
}

// OwnIntegration reads the rule of the plan of r as it is now.
func (r *Record) OwnIntegration() OwnIntegration {
	p := &r.Plan
	if !HasSteps(p) {
		return OwnIntegration{Unmet: []OwnUnmet{{Condition: OwnHasSteps}}}
	}
	var out OwnIntegration
	if p.Status != koewire.PlanStatusCompleted {
		out.Unmet = append(out.Unmet, OwnUnmet{Condition: OwnCompleted})
	}
	t := TreeOf(p)
	var skipped, taken, rejudged, outdated []*koewire.PlanStep
	for i := range p.Steps {
		s := &p.Steps[i]
		if s.SkippedAt != nil {
			skipped = append(skipped, s)
		}
		if t.takenAsIs(s) {
			taken = append(taken, s)
		}
		if r.stepPrivate(s.ID).Rejudged {
			rejudged = append(rejudged, s)
		}
		if s.FinishedAt != nil && r.reviewOutdated(t, s) {
			outdated = append(outdated, s)
		}
	}
	for _, u := range []OwnUnmet{
		{OwnNoStepSkipped, skipped}, {OwnNoReviewTaken, taken}, {OwnNoReviewRejudged, rejudged},
		{OwnNoContractChanged, outdated}, {OwnAllReviewed, r.unreviewedSteps()}, {OwnParallelReviewed, r.unjoinedSteps(t)},
	} {
		if len(u.Steps) > 0 {
			out.Unmet = append(out.Unmet, u)
		}
	}
	return out
}

// unjoinedSteps are the parallel steps of the plan with no review of what
// their steps changed together, in plan order: two or more of the steps
// one holds left changes, each in its working copy, and no review that
// covers the work before it (covering) comes after the parallel step,
// where those copies are all delivered.
func (r *Record) unjoinedSteps(t StepTree) []*koewire.PlanStep {
	p := &r.Plan
	covers := r.covering(t, p.Status != koewire.PlanStatusAborted)
	var changedIn func(s *koewire.PlanStep) bool
	changedIn = func(s *koewire.PlanStep) bool {
		return r.leftChanges(t, s) || slices.ContainsFunc(t.kids[s.ID], changedIn)
	}
	var out []*koewire.PlanStep
	for i := range p.Steps {
		s := &p.Steps[i]
		if s.Mode != koewire.PlanStepModeParallel {
			continue
		}
		changed := 0
		for _, k := range t.kids[s.ID] {
			if changedIn(k) {
				changed++
			}
		}
		if changed >= 2 && t.reviewAfter(s, covers) == nil {
			out = append(out, s)
		}
	}
	return out
}

// Allowed says the plan meets the whole rule.
func (o OwnIntegration) Allowed() bool { return len(o.Unmet) == 0 }

// Why is what of the plan fails the rule, each condition with its steps
// (stepsNamed); "" when it meets it. It is to be read, and nothing is
// decided from it (Allowed).
func (o OwnIntegration) Why() string {
	parts := make([]string, len(o.Unmet))
	for i, u := range o.Unmet {
		parts[i] = u.words()
	}
	return strings.Join(parts, "; ")
}

// words is the condition the plan does not meet, with its steps.
func (u OwnUnmet) words() string {
	names := stepsNamed(u.Steps)
	switch u.Condition {
	case OwnHasSteps:
		return "it has no steps"
	case OwnCompleted:
		return "it is not completed"
	case OwnNoStepSkipped:
		return "steps skipped: " + names
	case OwnNoReviewTaken:
		return "reviews taken with their blocking findings: " + names
	case OwnNoReviewRejudged:
		return "reviews their owner answered with a text: " + names
	case OwnNoContractChanged:
		return "reviews whose contract was changed after they judged it: " + names
	case OwnParallelReviewed:
		return "parallel steps with no review after them of what their steps changed together: " + names
	}
	return noReviewCovers(names)
}
