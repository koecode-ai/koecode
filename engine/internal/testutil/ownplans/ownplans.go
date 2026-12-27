// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package ownplans is the table of plans for the tests of what Koe
// integrates on its own of the plans made of steps: each case is a plan as
// its file keeps it (its steps and what the plan keeps of each besides),
// with the conditions of the rule it does not meet and the steps they fail
// in. The one table feeds the test of the rule
// (plans.Record.OwnIntegration), the test of what integrate_plan decides
// for Koe in a turn the user did not open and the test of what get_plan
// reads of it, so the three cannot drift apart.
package ownplans

import (
	"strconv"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// Case is a plan and what the rule says of it.
type Case struct {
	Name   string
	Status koewire.PlanStatus
	// Steps are the plan's steps, each parent before its children; none in
	// the case of a plan that has no step.
	Steps []koewire.PlanStep
	// Private is what the plan keeps of its steps besides, by their number:
	// nothing of most.
	Private map[int64]plans.StepPrivate
	// Unmet are the conditions the plan does not meet, in the rule's order,
	// each with the numbers of the steps it fails in: none when Koe may
	// integrate it on its own.
	Unmet []Unmet
}

// Unmet is a condition a case does not meet and the numbers of its steps.
type Unmet struct {
	Condition plans.OwnCondition
	Steps     []int64
}

// Allowed says the case meets the whole rule.
func (c Case) Allowed() bool { return len(c.Unmet) == 0 }

// Into makes the plan of r the one of the case: its status, its steps and
// what the plan keeps of them. Every test of the table puts its cases with
// it, so they all read the same plan.
func (c Case) Into(r *plans.Record) {
	r.Plan.Status, r.Plan.Steps, r.StepsPrivate = c.Status, c.Steps, nil
	for number, private := range c.Private {
		if r.StepsPrivate == nil {
			r.StepsPrivate = map[string]plans.StepPrivate{}
		}
		r.StepsPrivate[id(number)] = private
	}
}

// The numbers of the steps of the cases: a block that holds the work, what
// may come beside it and its review; in the nested case, the block inside
// it with its own work and review; in the parallel cases, the step whose
// two steps run at the same time, each a block with its work and review.
const (
	Block       int64 = 1
	Build       int64 = 2
	Extra       int64 = 3
	Review      int64 = 4
	Fix         int64 = 5
	Again       int64 = 6
	Inner       int64 = 7
	Deep        int64 = 8
	Judge       int64 = 9
	Both        int64 = 10
	Left        int64 = 11
	LeftBuild   int64 = 12
	LeftReview  int64 = 13
	Right       int64 = 14
	RightBuild  int64 = 15
	RightReview int64 = 16
)

var titles = map[int64]string{
	Block: "Block", Build: "Build", Extra: "Extra", Review: "Review", Fix: "Fix", Again: "Review again",
	Inner: "Inner block", Deep: "Inner build", Judge: "Inner review",
	Both: "Both", Left: "Left", LeftBuild: "Left build", LeftReview: "Left review",
	Right: "Right", RightBuild: "Right build", RightReview: "Right review",
}

func id(number int64) string { return "step-" + strconv.FormatInt(number, 10) }

// step is a step of kind with that number inside the step parent (0: the
// plan itself), not started.
func step(number, parent int64, kind koewire.PlanStepKind) koewire.PlanStep {
	s := koewire.PlanStep{ID: id(number), Number: number, Title: titles[number], Kind: kind, Mode: koewire.PlanStepModeSerial, DependsOn: []string{}}
	if parent != 0 {
		s.ParentID = new(id(parent))
	}
	return s
}

// contract is the contract of a block with that criterion.
func contract(criterion string) *koewire.PlanContract {
	return &koewire.PlanContract{Criteria: []koewire.PlanCriterion{{Text: criterion, Check: "go test ./..."}}}
}

// The contract every block of the cases has, as a step keeps it once it is
// frozen and a review once it judged it; and the one a block had before its
// owner changed it.
var (
	agreed = plans.ContractFingerprint(contract("It works"))
	before = plans.ContractFingerprint(contract("It works, and it is fast"))
)

// block is a step that holds others and has the contract its reviews judge.
func block(number, parent int64) koewire.PlanStep {
	s := step(number, parent, koewire.PlanStepKindWork)
	s.Contract = contract("It works")
	s.StartedAt, s.FinishedAt = new(int64(1)), new(int64(9))
	return s
}

// built is a work step an agent did, which left commits in its copy.
func built(number, parent int64) koewire.PlanStep {
	s := step(number, parent, koewire.PlanStepKindWork)
	s.StartedAt, s.FinishedAt = new(int64(2)), new(int64(3))
	s.StartCommit, s.EndCommit = new("base"), new("commit-"+id(number))
	return s
}

// reviewed is a review step that is done: passed, or with a blocking
// finding.
func reviewed(number, parent int64, passed bool) koewire.PlanStep {
	s := step(number, parent, koewire.PlanStepKindReview)
	s.StartedAt, s.FinishedAt = new(int64(4)), new(int64(5))
	s.StartCommit, s.EndCommit = new("commit"), new("commit")
	s.Verdict = &koewire.PlanStepVerdict{Criteria: []koewire.PlanCriterionVerdict{{Met: passed, Evidence: "go test ./..."}}, Findings: []koewire.PlanFinding{}}
	if !passed {
		s.Verdict.Findings = []koewire.PlanFinding{{Kind: koewire.PlanFindingKindBlocking, Text: "It does not work"}}
	}
	return s
}

// skipped is the step s given up by the plan's owner.
func skipped(s koewire.PlanStep) koewire.PlanStep {
	s.FinishedAt, s.SkippedAt = nil, new(int64(6))
	return s
}

// checkpoint is the step s as one its owner accepts before the plan goes
// on.
func checkpoint(s koewire.PlanStep) koewire.PlanStep {
	s.Checkpoint = true
	return s
}

// follows is the step s as one the engine added after the review with that
// number: its correction, or the review of that correction.
func follows(s koewire.PlanStep, review int64) koewire.PlanStep {
	s.Auto, s.ReviewID = true, new(id(review))
	return s
}

// halves is a parallel step inside the step parent and the two blocks it
// holds, which ran at the same time, each in a working copy of its own with
// its work and a review that passed.
func halves(parent int64) []koewire.PlanStep {
	both := step(Both, parent, koewire.PlanStepKindWork)
	both.Mode = koewire.PlanStepModeParallel
	both.StartedAt, both.FinishedAt = new(int64(1)), new(int64(9))
	left, right := block(Left, Both), block(Right, Both)
	left.Workspace, right.Workspace = true, true
	return []koewire.PlanStep{
		both,
		left, built(LeftBuild, Left), reviewed(LeftReview, Left, true),
		right, built(RightBuild, Right), reviewed(RightReview, Right, true),
	}
}

// whole is a block with its work and a review that passed.
func whole() []koewire.PlanStep {
	return []koewire.PlanStep{block(Block, 0), built(Build, Block), reviewed(Review, Block, true)}
}

// Cases are the plans, in a fixed order.
func Cases() []Case {
	pending := step(Review, Block, koewire.PlanStepKindReview)
	open := block(Block, 0)
	open.FinishedAt = nil
	// A step skipped while its agent worked keeps the commits that agent
	// made, and no commit of its end.
	started := skipped(built(Extra, Block))
	started.EndCommit = nil
	return []Case{
		{Name: "completed and reviewed whole", Status: koewire.PlanStatusCompleted, Steps: whole()},
		{
			Name: "completed, a failed review corrected and reviewed again", Status: koewire.PlanStatusCompleted,
			Steps: []koewire.PlanStep{
				block(Block, 0), built(Build, Block), reviewed(Review, Block, false),
				follows(built(Fix, Block), Review), follows(reviewed(Again, Block, true), Review),
			},
		},
		{
			Name: "completed, a step skipped before it started", Status: koewire.PlanStatusCompleted,
			Steps: []koewire.PlanStep{block(Block, 0), built(Build, Block), skipped(step(Extra, Block, koewire.PlanStepKindWork)), reviewed(Review, Block, true)},
			Unmet: []Unmet{{plans.OwnNoStepSkipped, []int64{Extra}}},
		},
		{
			Name: "completed, a step skipped after it left commits", Status: koewire.PlanStatusCompleted,
			Steps: []koewire.PlanStep{block(Block, 0), built(Build, Block), started, reviewed(Review, Block, true)},
			Unmet: []Unmet{{plans.OwnNoStepSkipped, []int64{Extra}}},
		},
		{
			Name: "completed, its review skipped", Status: koewire.PlanStatusCompleted,
			Steps: []koewire.PlanStep{block(Block, 0), built(Build, Block), skipped(pending)},
			Unmet: []Unmet{{plans.OwnNoStepSkipped, []int64{Review}}, {plans.OwnAllReviewed, []int64{Build}}},
		},
		{
			Name: "completed, its only review taken with its blocking findings", Status: koewire.PlanStatusCompleted,
			Steps: []koewire.PlanStep{block(Block, 0), built(Build, Block), reviewed(Review, Block, false)},
			Unmet: []Unmet{{plans.OwnNoReviewTaken, []int64{Review}}, {plans.OwnAllReviewed, []int64{Build}}},
		},
		{
			Name: "completed, an inner review taken with its blocking findings and the outer one passed", Status: koewire.PlanStatusCompleted,
			Steps: []koewire.PlanStep{
				block(Block, 0), block(Inner, Block), built(Deep, Inner), reviewed(Judge, Inner, false), reviewed(Review, Block, true),
			},
			Unmet: []Unmet{{plans.OwnNoReviewTaken, []int64{Judge}}},
		},
		{
			// The review the engine added with the correction is gone from
			// the plan: the outer one judges another contract.
			Name: "completed, an inner review corrected with no review of that correction and the outer one passed", Status: koewire.PlanStatusCompleted,
			Steps: []koewire.PlanStep{
				block(Block, 0), block(Inner, Block), built(Deep, Inner), reviewed(Judge, Inner, false),
				follows(built(Fix, Inner), Judge), reviewed(Review, Block, true),
			},
			Unmet: []Unmet{{plans.OwnNoReviewTaken, []int64{Judge}}},
		},
		{
			// The review reads as passed: only what the step keeps says its
			// owner answered it with a text, which its reviewer was given.
			Name: "completed, a review stopped with blocking findings that its owner answered with a text", Status: koewire.PlanStatusCompleted,
			Steps:   whole(),
			Private: map[int64]plans.StepPrivate{Review: {Rejudged: true}},
			Unmet:   []Unmet{{plans.OwnNoReviewRejudged, []int64{Review}}},
		},
		{
			// It stopped as the checkpoint it is, with its blocking findings
			// and rounds of corrections still to spend.
			Name: "completed, a checkpoint review with blocking findings that its owner answered with a text", Status: koewire.PlanStatusCompleted,
			Steps:   []koewire.PlanStep{block(Block, 0), built(Build, Block), checkpoint(reviewed(Review, Block, true))},
			Private: map[int64]plans.StepPrivate{Review: {Rejudged: true}},
			Unmet:   []Unmet{{plans.OwnNoReviewRejudged, []int64{Review}}},
		},
		{
			// No verdict was set aside: the reviewer of the correction asked
			// before it judged, and the plan is as one corrected and reviewed
			// again but for what the step keeps.
			Name: "completed, the review of a correction whose reviewer asked and its owner answered with a text", Status: koewire.PlanStatusCompleted,
			Steps: []koewire.PlanStep{
				block(Block, 0), built(Build, Block), reviewed(Review, Block, false),
				follows(built(Fix, Block), Review), follows(reviewed(Again, Block, true), Review),
			},
			Private: map[int64]plans.StepPrivate{Again: {Rejudged: true}},
			Unmet:   []Unmet{{plans.OwnNoReviewRejudged, []int64{Again}}},
		},
		{
			// The correction and its review are of the contract as it is now,
			// and cover every change: only the review judged before says the
			// contract was another.
			Name: "completed, the contract changed after a review failed, then corrected and reviewed again", Status: koewire.PlanStatusCompleted,
			Steps: []koewire.PlanStep{
				block(Block, 0), built(Build, Block), reviewed(Review, Block, false),
				follows(built(Fix, Block), Review), follows(reviewed(Again, Block, true), Review),
			},
			Private: map[int64]plans.StepPrivate{Block: {Frozen: agreed}, Review: {Judged: before}, Again: {Judged: agreed}},
			Unmet:   []Unmet{{plans.OwnNoContractChanged, []int64{Review}}},
		},
		{
			Name: "completed, two blocks in parallel each reviewed and a review after them", Status: koewire.PlanStatusCompleted,
			Steps: append(append([]koewire.PlanStep{block(Block, 0)}, halves(Block)...), reviewed(Review, Block, true)),
		},
		{
			// A review covers every step that changed files, each in its
			// copy, and none what the two copies are together.
			Name: "completed, two blocks in parallel each reviewed and no review after them", Status: koewire.PlanStatusCompleted,
			Steps: append([]koewire.PlanStep{block(Block, 0)}, halves(Block)...),
			Unmet: []Unmet{{plans.OwnParallelReviewed, []int64{Both}}},
		},
		{
			Name: "completed, changes after its review that no review covers", Status: koewire.PlanStatusCompleted,
			Steps: []koewire.PlanStep{block(Block, 0), built(Build, Block), reviewed(Review, Block, true), built(Extra, Block)},
			Unmet: []Unmet{{plans.OwnAllReviewed, []int64{Extra}}},
		},
		{
			Name: "completed, with no review at all", Status: koewire.PlanStatusCompleted,
			Steps: []koewire.PlanStep{built(Build, 0)},
			Unmet: []Unmet{{plans.OwnAllReviewed, []int64{Build}}},
		},
		{
			Name: "running, its review still to run", Status: koewire.PlanStatusRunning,
			Steps: []koewire.PlanStep{open, built(Build, Block), pending},
			Unmet: []Unmet{{plans.OwnCompleted, nil}},
		},
		{Name: "paused", Status: koewire.PlanStatusPaused, Steps: whole(), Unmet: []Unmet{{plans.OwnCompleted, nil}}},
		{Name: "stopped for its owner", Status: koewire.PlanStatusNeedsAttention, Steps: whole(), Unmet: []Unmet{{plans.OwnCompleted, nil}}},
		{Name: "aborted", Status: koewire.PlanStatusAborted, Steps: whole(), Unmet: []Unmet{{plans.OwnCompleted, nil}}},
		{Name: "integrated already", Status: koewire.PlanStatusMerged, Steps: whole(), Unmet: []Unmet{{plans.OwnCompleted, nil}}},
		{Name: "completed, with no step", Status: koewire.PlanStatusCompleted, Unmet: []Unmet{{plans.OwnHasSteps, nil}}},
	}
}
