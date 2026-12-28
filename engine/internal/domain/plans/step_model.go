// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"koecode.ai/engine/internal/wire/koewire"
)

// A plan made of steps: a tree. A
// step is done by an agent or holds other steps, which run in series or in
// parallel; the plan itself is the root, whose steps run in series.
//
// The plan keeps its steps in one list (Plan.steps), each parent before
// its children and the children of a step in their order. A step is saved
// whole in it; a plan's list of steps travels without each step's long
// texts (stepSender.listed), which plan.step gives.

// The limits of a plan made of steps. A save that goes over one is refused.
const (
	// MaxSteps is the most steps a plan holds.
	MaxSteps = 200
	// MaxStepDepth is how deep the tree goes: a step of the plan itself is
	// at depth 1.
	MaxStepDepth = 6
	// maxStepDependencies is the most steps one step depends on.
	maxStepDependencies = 20
	// maxStepPaths is the most paths a step declares as its own, and
	// maxCriteria the most criteria of a contract.
	maxStepPaths = 20
	maxCriteria  = 20
	// The longest texts of a step, in characters: its title; its brief;
	// its deliverable and each text of a criterion; and each of its short
	// names (its model, its template, a path; its agent is one of the
	// catalogue's).
	maxStepTitle = 200
	maxStepBrief = 20_000
	maxStepText  = 2_000
	maxStepName  = 200
)

// HasSteps says the plan is made of steps.
func HasSteps(p *koewire.Plan) bool { return len(p.Steps) > 0 }

// Step is the plan's step with that id, nil when it has none.
func (r *Record) Step(id string) *koewire.PlanStep {
	for i := range r.Plan.Steps {
		if r.Plan.Steps[i].ID == id {
			return &r.Plan.Steps[i]
		}
	}
	return nil
}

// parentOf is the id of the step that holds s, "" for a step of the plan
// itself.
func parentOf(s *koewire.PlanStep) string { return deref(s.ParentID) }

// StepTree is a plan's steps as a tree: each step by its id, and the
// children of each step in their order ("" holds the plan's own).
type StepTree struct {
	byID map[string]*koewire.PlanStep
	kids map[string][]*koewire.PlanStep
}

// TreeOf is the tree of the plan's steps. The pointers are into p.Steps.
func TreeOf(p *koewire.Plan) StepTree {
	t := StepTree{byID: make(map[string]*koewire.PlanStep, len(p.Steps)), kids: map[string][]*koewire.PlanStep{}}
	for i := range p.Steps {
		s := &p.Steps[i]
		t.byID[s.ID] = s
		t.kids[parentOf(s)] = append(t.kids[parentOf(s)], s)
	}
	return t
}

// Step is the step with that id, nil when the plan has none.
func (t StepTree) Step(id string) *koewire.PlanStep { return t.byID[id] }

// Children are the steps the step with that id holds, in their order: ""
// gives the plan's own.
func (t StepTree) Children(id string) []*koewire.PlanStep { return t.kids[id] }

// serial says the children of the step with that id run one after another:
// the plan's own ("") always do.
func (t StepTree) serial(id string) bool {
	s := t.byID[id]
	return s == nil || s.Mode != koewire.PlanStepModeParallel
}

// preorder is the steps with each parent before its children, the children
// of a step in the order they had: how a plan keeps them. A step whose
// parent is not in the list, or that is inside itself, goes last as it was;
// validateSteps refuses it.
func preorder(steps []koewire.PlanStep) []koewire.PlanStep {
	known := make(map[string]bool, len(steps))
	for i := range steps {
		known[steps[i].ID] = true
	}
	kids := map[string][]int{}
	for i := range steps {
		if parent := parentOf(&steps[i]); parent == "" || known[parent] {
			kids[parent] = append(kids[parent], i)
		}
	}
	out := make([]koewire.PlanStep, 0, len(steps))
	seen := make([]bool, len(steps))
	var walk func(parent string)
	walk = func(parent string) {
		for _, i := range kids[parent] {
			if seen[i] {
				continue
			}
			seen[i] = true
			out = append(out, steps[i])
			walk(steps[i].ID)
		}
	}
	walk("")
	for i := range steps {
		if !seen[i] {
			out = append(out, steps[i])
		}
	}
	return out
}

// normalizeSteps makes the plan's steps as they are saved: in the tree's
// order, with their defaults, no derived field and empty lists rather than
// null. A plan without steps keeps none, not an empty list.
func normalizeSteps(p *koewire.Plan) {
	p.Unreviewed, p.UnreviewedSteps, p.Spend = nil, nil, nil
	if len(p.Steps) == 0 {
		p.Steps = nil
		return
	}
	p.Steps = preorder(p.Steps)
	for i := range p.Steps {
		s := &p.Steps[i]
		s.ReadyReason = nil
		s.Status, s.HasContract, s.Metrics = nil, nil, storedMetrics(s.Metrics)
		if s.Stop != nil {
			s.Stop.Approval, s.Stop.Answers = nil, nil
		}
		if s.Kind == "" {
			s.Kind = koewire.PlanStepKindWork
		}
		if s.Mode == "" {
			s.Mode = koewire.PlanStepModeSerial
		}
		if s.DependsOn == nil {
			s.DependsOn = []string{}
		}
		if len(s.Paths) == 0 {
			s.Paths = nil
		}
		if s.Contract != nil && s.Contract.Criteria == nil {
			s.Contract.Criteria = []koewire.PlanCriterion{}
		}
	}
}

// stepSender makes the steps of a plan as they are sent: each with what
// is derived when sent, its status, whether it has a contract, what it
// took (MetricsOf), what its agent will be launched with (launchOf), of a
// stopped step what its stop waits for and the answers it takes
// (approvalOf, stopAnswers), and of a review whether the contract it
// judged was changed since (reviewOutdated).
type stepSender struct {
	rec     *Record
	tree    StepTree
	status  map[string]koewire.PlanStepStatus
	metrics func(*koewire.PlanStep) *koewire.PlanStepMetrics
	// launch is what a step that has not started would be launched with
	// now; nil: it is not told.
	launch launchOf
}

// senderOf is the stepSender of the steps of the plan of r as they are
// now.
func senderOf(r *Record, launch launchOf) stepSender {
	p := &r.Plan
	return stepSender{rec: r, tree: TreeOf(p), status: StepStatuses(p), metrics: MetricsOf(p), launch: launch}
}

// full is the step as plan.step gives it: whole, with its derived fields.
// What it derives goes in copies: the plan keeps the step as it is saved.
func (v stepSender) full(s koewire.PlanStep) koewire.PlanStep {
	status := v.status[s.ID]
	if reason, ok := v.rec.readyReasons[s.ID]; ok && status == koewire.PlanStepStatusReady && launchedPlan(v.rec) {
		s.ReadyReason = &reason
	}
	s.HasContract, s.Status, s.Metrics = new(s.Contract != nil), &status, v.metrics(&s)
	if v.launch != nil && v.tree.toLaunch(&v.rec.Plan, &s) {
		s.Launch = new(v.launch(&s))
	}
	if s.Stop != nil {
		stop := *s.Stop
		if of := v.rec.approvalOf(&s); of != "" {
			stop.Approval = &of
		}
		stop.Answers = v.rec.stopAnswers(v.tree, &s)
		s.Stop = &stop
	}
	if s.Verdict != nil && v.rec.reviewOutdated(v.tree, &s) {
		// The plan keeps the verdict as it was given: that the contract it
		// judged was changed since is said of it, and of what it found.
		verdict := *s.Verdict
		verdict.Outdated = new(true)
		s.Verdict = &verdict
		if s.Metrics != nil {
			s.Metrics.Outdated = new(true)
		}
	}
	return s
}

// listed is the step as a plan's list of steps carries it: with its
// derived fields and without its long texts (its brief, its deliverable,
// its paths, its contract, its handoff and its verdict), so a whole plan
// fits in a frame.
func (v stepSender) listed(s koewire.PlanStep) koewire.PlanStep {
	s = v.full(s)
	s.Brief, s.Deliverable, s.Paths, s.Contract, s.Handoff, s.Verdict = nil, nil, nil, nil, nil, nil
	return s
}

// listSteps makes the steps of p, the plan of the record r, as clients get
// them (stepSender.listed), and the plan with what is derived from all of
// them (unreviewed and the steps that make it so, which read what the
// record keeps of each review, and spend, the sum of what its agents spent); keep leaves only the steps
// with those ids, nil all of them. A plan without steps is left as it is.
func listSteps(r *Record, p *koewire.Plan, keep func(id string) bool, launch launchOf) {
	if !HasSteps(p) {
		return
	}
	if steps := r.unreviewedSteps(); len(steps) > 0 {
		p.Unreviewed, p.UnreviewedSteps = new(true), make([]string, len(steps))
		for i, s := range steps {
			p.UnreviewedSteps[i] = s.ID
		}
	}
	p.Spend = Spend(p)
	sent := senderOf(r, launch)
	listed := make([]koewire.PlanStep, 0, len(p.Steps))
	for _, s := range p.Steps {
		if keep == nil || keep(s.ID) {
			listed = append(listed, sent.listed(s))
		}
	}
	p.Steps = listed
}

// stepIDs are the ids of the plan's steps, in order: never nil.
func stepIDs(p *koewire.Plan) []string {
	out := make([]string, len(p.Steps))
	for i := range p.Steps {
		out[i] = p.Steps[i].ID
	}
	return out
}

// BoardStep is the plan's step with that id as plan.step gives it, its
// status derived now; false when the plan has no such step.
func BoardStep(r *Record, id string) (koewire.PlanStep, bool) { return boardStep(r, id, nil) }

// boardStep is BoardStep with what launch says it would be launched with
// (Store.launches); nil: that is not told.
func boardStep(r *Record, id string, launch launchOf) (koewire.PlanStep, bool) {
	s := r.Step(id)
	if s == nil {
		return koewire.PlanStep{}, false
	}
	return senderOf(r, launch).full(*s), true
}

// changedSteps are the steps of after that are new, differ from before or
// whose derived fields changed (its status, what it took), in plan order:
// never nil.
func changedSteps(before, after *Record, launch launchOf) []string {
	sb, sa := senderOf(before, launch), senderOf(after, launch)
	out := []string{}
	for i := range after.Plan.Steps {
		s := &after.Plan.Steps[i]
		if old := before.Step(s.ID); old == nil || !sameJSON(sb.full(*old), sa.full(*s)) {
			out = append(out, s.ID)
		}
	}
	return out
}
