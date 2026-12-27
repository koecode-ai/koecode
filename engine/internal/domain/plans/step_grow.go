// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"slices"
	"strconv"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// A plan made of steps changes after it is launched, in two ways.
//
// Its agents make it grow while it runs (growSteps): the agent of a
// `planner` step adds steps behind its own, inside the step that holds it,
// and the agent of any work step splits its work into steps inside its
// own. What an agent adds goes only where that agent is, passes the checks
// of a plan being defined, and counts against the plan's limit of added
// steps, which is a number of steps and not a depth.
//
// Its owner changes it while it is stopped (requireStepsEditable): steps
// that have not started are added, changed and removed, and a frozen
// contract is changed on purpose, to be approved again (changeContract).
// What its owner puts on a step an agent added makes that step its owner's,
// with the whole block that agent added it in, what it depends on and what
// covers it (ownerKeeps, keeping): the engine removes nothing its owner
// put, and what it leaves once the rest of what that agent added is gone is
// a plan that runs, in which nothing its owner kept lost its contract or
// its review (plannedAgainIssue).
//
// Both go through the same insertion (insertSteps) and the same rules of a
// plan that runs (stepsIssue), and nothing here keeps a state of its own:
// who added a step is in the step (added_by).

// DefaultMaxAddedSteps is the most steps the agents of a plan may add to
// it while it runs, when the plan sets no limit of its own.
const DefaultMaxAddedSteps = 30

// MaxAddedSteps is the plan's limit of steps added by its agents.
func MaxAddedSteps(p *koewire.Plan) int {
	if p.MaxAddedSteps != nil {
		return int(*p.MaxAddedSteps)
	}
	return DefaultMaxAddedSteps
}

// AddedSteps is how many of the plan's steps its agents added.
func AddedSteps(p *koewire.Plan) int {
	n := 0
	for i := range p.Steps {
		if p.Steps[i].AddedBy != nil {
			n++
		}
	}
	return n
}

// addsSteps says the agent of the step s may add steps to the plan: that of
// a work step, which splits its own or, a planner, adds the ones behind
// it. The agent of a contract step writes a contract and that of a review
// step judges: neither is told of add_steps nor allowed it (printJob), and
// a call of theirs is refused (growSteps).
func addsSteps(s *koewire.PlanStep) bool {
	return s.Kind == koewire.PlanStepKindWork
}

// AddedByStep are the ids of the plan's steps that the agent of the step
// with id adder added and that are in the plan, in the order they were
// added in. add_steps answers its caller with them: the engine does not
// tell a call that is sent twice from two that add the same, so what it
// adds twice is there to be seen.
func AddedByStep(p *koewire.Plan, adder string) []string {
	var out []string
	for i := range p.Steps {
		if deref(p.Steps[i].AddedBy) == adder {
			out = append(out, p.Steps[i].ID)
		}
	}
	return out
}

// setMaxAddedSteps sets the plan's limit of steps added by its agents,
// while the plan is open, also stopped at that limit: raising it is one of
// the ways out. A negative one goes back to the engine's default.
func (r *Record) setMaxAddedSteps(limit int64) error {
	p := &r.Plan
	switch {
	case !IsOpen(p.Status):
		return rpc.New(koewire.RPCErrorCodeConflict,
			"plan "+itoa(p.Number)+" is "+AppStatus(p.Status)+"; its limit of added steps can only change while it is open")
	case limit < 0:
		p.MaxAddedSteps = nil
	case limit > MaxSteps:
		return rpc.New(koewire.RPCErrorCodeInvalidParams,
			"max_added_steps must be between 0 and "+strconv.Itoa(MaxSteps)+", the most steps a plan holds (-1 uses the default, "+
				strconv.Itoa(DefaultMaxAddedSteps)+")")
	default:
		p.MaxAddedSteps = &limit
	}
	return nil
}

// launched says the plan is past its definition.
func (r *Record) launched() bool { return r.Plan.Status != koewire.PlanStatusDrafting }

// requireStepsEditable is who may change the plan's steps now: whoever
// defines it, and, once it is launched, its owner while it is stopped
// (paused, or waiting for its owner), never while it runs.
func (r *Record) requireStepsEditable() error {
	p := &r.Plan
	if !HasSteps(p) {
		return r.requireDrafting()
	}
	switch p.Status {
	case koewire.PlanStatusDrafting, koewire.PlanStatusPaused, koewire.PlanStatusNeedsAttention:
		return nil
	case koewire.PlanStatusRunning:
		return rpc.New(koewire.RPCErrorCodeConflict, "plan "+itoa(p.Number)+" is running: its steps change while it is stopped. "+
			"Pause it (pause_plan), or wait for it to stop for you, and try again")
	}
	return r.requireDrafting()
}

// What a refusal of a change of the steps of a launched plan says was not
// done, by the change it refuses (stepsRunIssue): the whole change or
// nothing.
const (
	noStepAdded        = "No step was added"
	stepNotChanged     = "The step was not changed"
	noStepRemoved      = "No step was removed"
	contractNotChanged = "Its contract was not changed"
)

// stepsRunIssue is why the plan cannot run with the steps it has, nil when
// it can: the rules a launch checks (stepsIssue), for a change of a plan
// that was launched, now and once what its agents added and may still go
// is gone (plannedAgainIssue). undone is what the change that is refused
// did not do, as its refusal says it. base is the plan as it was before the
// change this refuses, which the change is rolled back to and on which a way
// out the refusal offers is tried (lostCover.told): what trialBase gave
// before the change, nil when no step of the plan could be lost a cover to.
func (r *Record) stepsRunIssue(undone string, base *Record) error {
	if issue := stepsIssue(&r.Plan); issue != nil {
		return issue
	}
	return r.plannedAgainIssue(undone, base)
}

// stepsRunClean says the plan can be left as it is once what its agents
// added and may still go is gone: stepsRunIssue with no refusal built, so a
// trial of a way out (lostCover.told) can ask it of a copy without recursing
// through the refusal it is building.
func (r *Record) stepsRunClean() bool {
	return stepsIssue(&r.Plan) == nil && r.plannedAgainFinding() == nil
}

// madeYours is how the owner of a plan makes its own a step an agent
// added, which a refusal tells it: by changing it, since a call that
// leaves the step as it was keeps nothing.
const madeYours = "update_step; a call that leaves a step as it was keeps nothing"

// plannedAgainIssue is why the plan could not be left as it is once a step
// whose agent added steps gets a fresh agent, nil when it could. That agent
// plans again, and the launch takes out what the ones before it added and
// is still theirs (dropAdded); what the plan's owner made its own stays
// (ownerKeeps). So what stays must be a plan that runs by itself: a change
// of its owner never leaves the plan as one the engine refuses. And no
// step its owner kept is left without the contract or the review that
// cover it (coverLost): what its owner keeps takes them with it, so this
// refuses the change that leaves one of them covered only by a step that
// agent added since and that would go; the same of a step its owner put
// itself (ownerPuts). The refusal says what was not done
// (undone) and the way out, which works for every change: its owner makes
// its own the steps the plan needs of those that would go, and tries
// again.
func (r *Record) plannedAgainIssue(undone string, base *Record) error {
	found := r.plannedAgainFinding()
	if found == nil {
		return nil
	}
	head := "plan " + itoa(r.Plan.Number) + " cannot be left like that: "
	if found.fault != nil {
		ids := make([]string, len(found.gone))
		for k := range found.gone {
			ids[k] = found.gone[k].ID
		}
		return rpc.New(koewire.RPCErrorCodeInvalidParams, head+"what the agent of "+StepName(found.adder)+" added and is not yours ("+
			stepNumbers(r, ids)+") goes when that step gets a fresh agent, which plans again, and the plan would not run without it: "+found.fault.told()+
			". "+undone+". Make yours the ones of them the plan needs, by changing something of each ("+madeYours+"), and try again")
	}
	return rpc.New(koewire.RPCErrorCodeInvalidParams, head+found.lost.told(base, found.adder, undone))
}

// plannedAgain is the one step whose agent may plan again that the plan
// could not be left without, nil when it can be left: a step those an agent
// added and are still its own keep from running (stepsFault), or a step its
// owner kept or put that they would leave without its cover (coverLost). It
// is the single detection both the refusal (plannedAgainIssue) and the trial
// of a way out (stepsRunClean) ask, so both read the plan the same way.
type plannedAgain struct {
	adder *koewire.PlanStep
	gone  []koewire.PlanStep
	fault *stepFault
	lost  *lostCover
}

// plannedAgainFinding is the first plannedAgain of the plan, nil when it can
// be left as it is.
func (r *Record) plannedAgainFinding() *plannedAgain {
	p := &r.Plan
	t := TreeOf(p)
	seen := map[string]bool{}
	for i := range p.Steps {
		adder := t.mayGo(&p.Steps[i])
		if adder == nil || seen[adder.ID] {
			continue
		}
		seen[adder.ID] = true
		left := *p
		var gone []koewire.PlanStep
		left.Steps, gone, _ = stepsWithout(p.Steps, addedBy(adder.ID))
		if fault := stepsFault(&left); fault != nil {
			return &plannedAgain{adder: adder, gone: gone, fault: fault}
		}
		if lost := r.coverLost(t, TreeOf(&left), adder); lost != nil {
			return &plannedAgain{adder: adder, lost: lost}
		}
	}
	return nil
}

// trialBase is the plan as it is, set apart before a change of its owner's
// for the refusal that change may get: the plan it is rolled back to, on
// which the way out of a cover loss is tried (stepsRunIssue, lostCover.told).
// It is nil when no change can get that refusal, so the plan is copied only
// when there is something to try: a plan that was not launched is checked
// against no agent that plans again, and a cover is lost only to an agent
// that takes a step it added, which after a change is a step that was that
// agent's before it (AddedBy) or one its owner had kept and the change gives
// back (StepPrivate.Adopted, givenBack). No change of its owner's makes a
// step an agent's in any other way.
func (r *Record) trialBase() *Record {
	if !r.launched() || !slices.ContainsFunc(r.Plan.Steps, func(s koewire.PlanStep) bool {
		return s.AddedBy != nil || r.stepPrivate(s.ID).Adopted != ""
	}) {
		return nil
	}
	base := jsonfile.Clone(*r)
	return &base
}

// wayWorks says the plan r, with change applied to a copy of it, can be left
// as it is (stepsRunClean): a way out a refusal of a cover loss offers only
// when it is so, since the owner tries it on the plan this refusal rolled
// back to (lostCover.told).
func (r *Record) wayWorks(change func(*Record)) bool {
	clone := jsonfile.Clone(*r)
	change(&clone)
	return clone.stepsRunClean()
}

// makeYours makes the step with id of a launched plan its owner's, for
// itself and not only for the block it is in: what a change of its owner's
// does of the step it changes. It keeps it as it is now, with its block,
// what it now depends on and what covers it (ownerKeeps), marks one that was
// an agent's retouched, and works out again what stays its owner's, since
// what it had kept only for what the change took away, a dependency it
// dropped, is no longer its own (givenBack). It is the one code of it:
// update_step makes the step yours with it (updateStep), and a way out that
// makes a step yours is tried with it (madeYoursWorks), so the trial never
// does anything else than the change it stands for.
func (r *Record) makeYours(id string) {
	s := r.Step(id)
	if s == nil {
		return
	}
	r.ownerKeeps(TreeOf(&r.Plan), s)
	if r.stepPrivate(id).Adopted != "" {
		r.setStepPrivate(id, func(sp *StepPrivate) { sp.Retouched = true })
	}
	r.givenBack()
}

// stepsFault is why the steps of the plan p cannot be run as they are, nil
// when they can: its planners, its contracts and its reviews.
func stepsFault(p *koewire.Plan) *stepFault {
	t := TreeOf(p)
	if fault := plannerLaunchIssue(p, t); fault != nil {
		return fault
	}
	if fault := contractLaunchIssue(p, t); fault != nil {
		return fault
	}
	return reviewLaunchIssue(p, t)
}

// stepsIssue is the refusal of the plan p for what keeps its steps from
// being run as they are (stepsFault), nil when they can. A launch and
// every change of a launched plan check it.
func stepsIssue(p *koewire.Plan) *rpc.Error {
	if fault := stepsFault(p); fault != nil {
		return fault.refusal(p)
	}
	return nil
}

// plannerLaunchIssue is why the planners of the plan p cannot be run as
// they are, nil when they can: a planner is a work step, whose agent adds
// steps behind it, so it is among steps that run in series: in a parallel
// step what it adds would start beside it, before it had finished planning.
func plannerLaunchIssue(p *koewire.Plan, t StepTree) *stepFault {
	for i := range p.Steps {
		s := &p.Steps[i]
		if !s.Planner || stepSettled(s) {
			continue
		}
		if s.Kind != koewire.PlanStepKindWork {
			return fault(s, "is a planner and a "+string(s.Kind)+" step: a planner is a work step, whose agent adds the steps that come after it")
		}
		if parent := t.byID[parentOf(s)]; parent != nil && parent.Mode == koewire.PlanStepModeParallel {
			return fault(s, "is a planner among steps that run in parallel, where the steps it adds would start while it is still planning: "+
				"put it in a serial step, before the work it plans")
		}
	}
	return nil
}

// stepNotEditable is the refusal of a change to the step s of a launched
// plan: what is true of it, and what whoever asked may do instead.
func stepNotEditable(s *koewire.PlanStep, why string) *rpc.Error {
	return rpc.New(koewire.RPCErrorCodeConflict, "step "+StepName(s)+" "+why)
}

// stepProgress is how far the step s got, for a refusal: "has started", "is
// done" or "was skipped"; "" when it has not started.
func stepProgress(s *koewire.PlanStep) string {
	switch {
	case s.SkippedAt != nil:
		return "was skipped"
	case s.FinishedAt != nil:
		return "is done"
	case s.StartedAt != nil:
		return "has started"
	}
	return ""
}

// notStartedIssue refuses to have the step s of a launched plan changed or
// removed (verb) once it started: what ran is the plan's record.
func notStartedIssue(s *koewire.PlanStep, verb string) error {
	if how := stepProgress(s); how != "" {
		return stepNotEditable(s, how+": only a step that has not started is "+verb+" (skip_step gives up one that has)")
	}
	return nil
}

// ownerPlace takes the place the owner of a launched plan adds steps at:
// inside parent (nil: the plan itself) and before its child before (nil:
// last). They go where nothing has started: not inside a step that is over
// or that an agent is doing, and not before a step that started, which in
// a serial step would run them beside it. A step an agent added that they
// go inside is the owner's from then, so it does not go with them
// (ownerKeeps).
func (r *Record) ownerPlace(parent, before *koewire.PlanStep) error {
	if parent != nil {
		t := TreeOf(&r.Plan)
		switch {
		case stepSettled(parent):
			return stepNotEditable(parent, stepProgress(parent)+": nothing is added to it")
		case parent.StartedAt != nil && t.agentStep(parent):
			return stepNotEditable(parent, "is being done by its agent, which is the one that may split it into steps: add them after it, or skip it")
		}
		r.ownerKeeps(t, parent)
	}
	if before != nil {
		if how := stepProgress(before); how != "" {
			return stepNotEditable(before, how+": new steps go after the steps that started (leave `before` out to add them last)")
		}
	}
	return nil
}

// mayGo is the step whose agent added the step s when s may still go: what
// an agent added and has not started is removed when its step gets a fresh
// agent, which plans again (dropAdded), and that may happen until that step
// is over. Once the agent closed its step with `split`, what it added
// inside it stays: only a step left with none of them gets a fresh agent,
// and its owner is who removes them. nil for a step that stays.
func (t StepTree) mayGo(s *koewire.PlanStep) *koewire.PlanStep {
	return t.goesWith(s, deref(s.AddedBy))
}

// goesWith is the step with id adder when its agent may still plan again
// and take the step s, which it added, with it (mayGo); nil otherwise.
func (t StepTree) goesWith(s *koewire.PlanStep, adder string) *koewire.PlanStep {
	by := t.byID[adder]
	if by == nil || stepSettled(by) || stepProgress(s) != "" {
		return nil
	}
	for up := t.byID[parentOf(s)]; up != nil; up = t.byID[parentOf(up)] {
		if up.ID == by.ID {
			if by.EndCommit != nil {
				return nil
			}
			break
		}
	}
	return by
}

// plannedAgain is the step whose agent added the step s, or one that holds
// it, when what it added may still go with all it holds (mayGo); nil
// otherwise.
func (t StepTree) plannedAgain(s *koewire.PlanStep) *koewire.PlanStep {
	for at := s; at != nil; at = t.byID[parentOf(at)] {
		if adder := t.mayGo(at); adder != nil {
			return adder
		}
	}
	return nil
}

// contractOver is the step whose contract the step s is done under and
// judged against: the nearest step that holds it and has a contract,
// written or to be written by its contract step. nil when none has.
func (t StepTree) contractOver(s *koewire.PlanStep) *koewire.PlanStep {
	holder := t.byID[parentOf(s)]
	for holder != nil && holder.Contract == nil && len(t.contractStepsIn(holder.ID)) == 0 {
		holder = t.byID[parentOf(holder)]
	}
	return holder
}

// reviewOf is the review step that judges the step s: the first one after
// it that was not skipped (reviewAfter). nil when none does, and for a
// step that is not work: a contract step writes what a review judges
// against, and a review step judges.
func (t StepTree) reviewOf(s *koewire.PlanStep) *koewire.PlanStep {
	if s.Kind != koewire.PlanStepKindWork {
		return nil
	}
	return t.reviewAfter(s, func(k *koewire.PlanStep) bool { return k.SkippedAt == nil })
}

// covers are the steps that cover the step s, which it was planned with:
// the contract step that writes the contract it is done under
// (contractOver) and the review step that judges it (reviewOf).
func (t StepTree) covers(s *koewire.PlanStep) []*koewire.PlanStep {
	var out []*koewire.PlanStep
	if holder := t.contractOver(s); holder != nil {
		out = append(out, t.contractStepsIn(holder.ID)...)
	}
	if review := t.reviewOf(s); review != nil {
		out = append(out, review)
	}
	return out
}

// keeping is the one rule of what the plan's owner keeps of what an agent
// added, which both readings of it go through: what a change of its owner
// makes its own (ownerKeeps, of the steps that may still go) and what is
// still its owner's once it took something away (givenBack, of the steps
// it had kept). A step it keeps is kept with:
//
//   - its whole block: the highest step of those that holds it, with every
//     step it holds, so what an agent added in one step is whole or is not;
//   - what it depends on (depends_on), and what each step of its block
//     does, so no dependency is dropped with a step that goes;
//   - what covers it and each step of its block (covers): the contract
//     step and the review it was planned with, so it is not left to run
//     with no frozen contract and no review.
//
// And each of those is kept the same way.
type keeping struct {
	t StepTree
	// of says the step is one of those the rule is about.
	of func(*koewire.PlanStep) bool
	// kept are the ids of the ones it keeps.
	kept map[string]bool
}

// step keeps the step s, when it is one of them, with all that goes with
// it.
func (k *keeping) step(s *koewire.PlanStep) {
	if !k.of(s) || k.kept[s.ID] {
		return
	}
	top := s
	for up := k.t.byID[parentOf(s)]; up != nil; up = k.t.byID[parentOf(up)] {
		if k.of(up) {
			top = up
		}
	}
	var block []*koewire.PlanStep
	var whole func(in *koewire.PlanStep)
	whole = func(in *koewire.PlanStep) {
		block = append(block, in)
		k.kept[in.ID] = k.of(in)
		for _, held := range k.t.kids[in.ID] {
			whole(held)
		}
	}
	whole(top)
	for _, in := range block {
		k.needs(in)
		if k.kept[in.ID] {
			k.covered(in)
		}
	}
}

// covered keeps what covers the step s, which is its owner's.
func (k *keeping) covered(s *koewire.PlanStep) {
	for _, c := range k.t.covers(s) {
		k.step(c)
	}
}

// needs keeps what the step s, which is its owner's, depends on.
func (k *keeping) needs(s *koewire.PlanStep) {
	for _, id := range s.DependsOn {
		if on := k.t.byID[id]; on != nil {
			k.step(on)
		}
	}
}

// ownerKeeps is what follows from the step s being its owner's: the owner
// of a launched plan changed it, added a step inside it or had a step
// depend on it, and the engine removes nothing its owner put. When an agent
// added s and it may still go (mayGo), what its owner keeps is s with all
// that goes with it (keeping): its whole block, what it depends on and the
// contract step and the review that cover it, of what that agent added.
// None of them is that agent's from then (added_by); the rest of what that
// agent added is still its own, and goes. Each keeps who had added it
// (StepPrivate.Adopted), which the fresh agent of that step is told
// (keptOf), so it does not add them again. A step of its owner's that no
// agent added keeps what it depends on.
func (r *Record) ownerKeeps(t StepTree, s *koewire.PlanStep) {
	r.adopt(t, func(k *keeping) {
		k.step(s)
		k.needs(s)
	})
}

// ownerPuts is what follows from the plan's owner putting the step s
// itself in a launched plan (StepPrivate.Put): it keeps what it depends on
// and what covers it where it was put, of what an agent added and may
// still go (keeping). So a step its owner puts loose among the steps an
// agent put loose, under that agent's contract step or before its review,
// is not left to run with no frozen contract and no review when that agent
// plans again, like one its owner kept (ownerKeeps); and a review of its
// owner's keeps the contract step of the contract it judges.
func (r *Record) ownerPuts(t StepTree, s *koewire.PlanStep) {
	// What covers it where it is put, read before anything is adopted, is
	// what it counts as lost later (coverLost): a cover an agent puts over it
	// after, which its owner never asked for, is not one it had when put.
	r.setStepPrivate(s.ID, func(sp *StepPrivate) {
		sp.Put = true
		sp.putCovered(t, s)
	})
	r.adopt(t, func(k *keeping) {
		k.needs(s)
		k.covered(s)
	})
}

// putCovered keeps, of the step s its owner put, whether it has a contract
// and a review where it is in the tree t (PutContract, PutReview).
func (sp *StepPrivate) putCovered(t StepTree, s *koewire.PlanStep) {
	sp.PutContract, sp.PutReview = new(t.contractOver(s) != nil), new(t.reviewOf(s) != nil)
}

// putCoversRead gives each step its owner put in a plan saved before what
// covered it was kept (Put with neither PutContract nor PutReview) what
// covers it as the plan is read: there is nothing else to read it from, and
// without it the step would count no cover as lost, and lose a protection it
// had when the plan was saved. It reports whether it changed r. A step put
// since keeps what it had, with nothing too, so it is never read again.
func putCoversRead(r *Record) bool {
	var t StepTree
	changed := false
	for i := range r.Plan.Steps {
		s := &r.Plan.Steps[i]
		if sp := r.stepPrivate(s.ID); !sp.Put || sp.PutContract != nil || sp.PutReview != nil {
			continue
		}
		if !changed {
			t, changed = TreeOf(&r.Plan), true
		}
		r.setStepPrivate(s.ID, func(sp *StepPrivate) { sp.putCovered(t, s) })
	}
	return changed
}

// adopt makes its owner's the steps keep keeps of those an agent added and
// may still go (mayGo), by the one rule of it (keeping), each with who had
// added it (StepPrivate.Adopted).
func (r *Record) adopt(t StepTree, keep func(*keeping)) {
	k := keeping{t: t, of: func(in *koewire.PlanStep) bool { return t.mayGo(in) != nil }, kept: map[string]bool{}}
	keep(&k)
	for i := range r.Plan.Steps {
		in := &r.Plan.Steps[i]
		if !k.kept[in.ID] {
			continue
		}
		adder := t.mayGo(in).ID
		in.AddedBy = nil
		r.setStepPrivate(in.ID, func(sp *StepPrivate) { sp.Adopted = adder })
	}
}

// givenBack makes its agent's again each step its owner had kept
// (ownerKeeps) and no longer keeps for anything, once a change of its
// owner took away what it was kept for: a step it removed, a dependency it
// dropped, or a step it added that covers what the kept one covered, such
// as a review of its own before the one it had kept. Every change of its
// owner's works it out. What is still its owner's is worked out again from what is
// its owner's for itself, by the rule that kept it (keeping): a step its
// owner changed itself (StepPrivate.Retouched), the step that holds one
// its owner put, what a step of its owner's depends on and what covers one
// its owner put itself (StepPrivate.Put), each with its block, what it
// depends on and what covers it. The rest of what it had
// kept is left as it was planned: its owner changed none of it, and
// nothing of its owner's is held by it, depends on it or is covered by it.
// Left as its owner's it would be told to that agent as a step to plan
// around, and would run though nobody asked for it. Each goes back to the
// agent that had added it (StepPrivate.Adopted) while that one may still
// plan again, and goes with the rest of what that agent added; one whose
// agent no longer plans again stays as it is.
func (r *Record) givenBack() {
	// What is kept is read among the steps that stay: a step that would
	// go covers nothing for good.
	stays := r.Plan
	all := TreeOf(&r.Plan)
	stays.Steps, _, _ = stepsWithout(r.Plan.Steps, func(s *koewire.PlanStep) bool { return all.mayGo(s) != nil })
	t := TreeOf(&stays)
	k := keeping{t: t, kept: map[string]bool{}, of: func(s *koewire.PlanStep) bool {
		return t.goesWith(s, r.stepPrivate(s.ID).Adopted) != nil
	}}
	for i := range stays.Steps {
		s := &stays.Steps[i]
		switch {
		case !k.of(s):
			// A step of its owner's: the step that holds it, and what it
			// depends on.
			if holder := t.byID[parentOf(s)]; holder != nil {
				k.step(holder)
			}
			k.needs(s)
			if r.stepPrivate(s.ID).Put {
				k.covered(s)
			}
		case r.stepPrivate(s.ID).Retouched:
			k.step(s)
		}
	}
	for i := range stays.Steps {
		if s := &stays.Steps[i]; k.of(s) && !k.kept[s.ID] {
			adder := r.stepPrivate(s.ID).Adopted
			r.Step(s.ID).AddedBy = &adder
			r.setStepPrivate(s.ID, func(sp *StepPrivate) { sp.Adopted = "" })
		}
	}
}

// lostCover is a step of the plan's owner's that would be left without
// what covers it: the contract step that writes the contract it is done
// under, the review that judges it, or both.
type lostCover struct {
	step           *koewire.PlanStep
	writer, review *koewire.PlanStep
}

// told is the refusal's account of a change that would leave the step
// without what covers it once the agent of the step adder plans again: the
// step and how it is its owner's, what it would lose, every step it has it
// from now, named together, what was not done (undone) and the way out. The
// way out is read on base, the plan this refusal rolls the change back to,
// and each option is offered only when a trial of it there is a plan that
// runs (wayWorks): one step that would go made its owner's, or removed. With
// both covers lost, the one option is making the review its owner's, which
// takes the contract step of the contract it judges along (keeping); neither
// can be removed alone, since the review would then have no contract to judge
// and the step would still lose the other. When what it would lose gives no
// way, the others that cover the step on base are tried the same way, and
// then the rest of what that agent added (otherWay): the change refused may
// itself have taken one of them away, and it is back in the plan its owner
// tries the way on.
func (l *lostCover) told(base *Record, adder *koewire.PlanStep, undone string) string {
	// A step its owner kept took what covered it along, so what covers it
	// now is what that agent added since; one its owner put may have been
	// made what it is since.
	whose, added := ", which you kept of what the agent of "+StepName(adder)+" added,", "that agent added since"
	if base.stepPrivate(l.step.ID).Adopted != adder.ID {
		whose, added = ", which you put,", "the agent of "+StepName(adder)+" added"
	}
	head := "step " + StepName(l.step) + whose + " would be left without "
	if l.writer == nil || l.review == nil {
		what, cover := "the contract it is done under", l.writer
		if cover == nil {
			what, cover = "the review that judges it", l.review
		}
		covering := stepNumbers(base, []string{cover.ID})
		lead := head + what + ". What gives it that now is " + covering + ", which " + added +
			" and is not yours: it goes when that step gets a fresh agent, which plans again. " + undone + "."
		makeYours, remove := base.madeYoursWorks(cover.ID), base.removedWorks(cover.ID)
		switch {
		case makeYours && remove:
			return lead + " Make " + covering + " yours by changing something of it (" + madeYours + "), or remove it (remove_step), and try again"
		case makeYours:
			return lead + " Make " + covering + " yours by changing something of it (" + madeYours + "), and try again"
		case remove:
			return lead + " Remove " + covering + " (remove_step), and try again"
		}
		return lead + l.otherWay(base, adder, cover.ID)
	}
	lead := head + "the contract it is done under and the review that judges it. What gives it those now is " +
		stepNumbers(base, []string{l.writer.ID, l.review.ID}) + ", which " + added +
		" and are not yours: they go when that step gets a fresh agent, which plans again. " + undone + "."
	if base.madeYoursWorks(l.review.ID) {
		return lead + " Make " + stepNumbers(base, []string{l.review.ID}) + " yours by changing something of it (" + madeYours +
			"): the contract step of the contract it judges is yours with it. Then try again"
	}
	return lead + l.otherWay(base, adder, "")
}

// madeYoursWorks and removedWorks say the step with id, made its owner's or
// removed in the plan as it is, leaves a plan that runs (wayWorks): the two
// ways out of a cover loss, each tried with the code the change of its
// owner's that takes it runs (makeYours, dropStep).
func (r *Record) madeYoursWorks(id string) bool {
	return r.wayWorks(func(c *Record) { c.makeYours(id) })
}

func (r *Record) removedWorks(id string) bool {
	return r.wayWorks(func(c *Record) { c.dropStep(id) })
}

// otherWay ends a refusal of a cover loss whose own way out, read of what the
// step would lose, gave none. It tries on base, the plan the change is rolled
// back to, each step that may still go, made its owner's and then removed,
// and names the first that leaves a plan that runs: the steps that cover the
// step there (covers), the review that judges it first, and then the rest of
// what the agent of adder added. They are not always the ones the step would
// lose: its owner that removes the review of a step whose contract step
// would go too is refused for the contract, and on the plan it is rolled
// back to the review is there again, and making it its owner's takes the
// contract step along. tried is the id of a step tried both ways already.
// With none it says so of exactly those, and proposes nothing: each change
// of its owner's is checked alone, so what no one of them mends no first
// change of several would be accepted for.
func (l *lostCover) otherWay(base *Record, adder *koewire.PlanStep, tried string) string {
	t := TreeOf(&base.Plan)
	var ways []*koewire.PlanStep
	covering := map[string]bool{}
	if step := base.Step(l.step.ID); step != nil {
		ways = t.covers(step)
		// covers gives the review last.
		slices.Reverse(ways)
		for _, c := range ways {
			covering[c.ID] = true
		}
	}
	for i := range base.Plan.Steps {
		if s := &base.Plan.Steps[i]; deref(s.AddedBy) == adder.ID && !covering[s.ID] {
			ways = append(ways, s)
		}
	}
	ways = slices.DeleteFunc(ways, func(s *koewire.PlanStep) bool { return s.ID == tried || t.mayGo(s) == nil })
	name := func(s *koewire.PlanStep) string {
		if covering[s.ID] {
			return stepNumbers(base, []string{s.ID}) + ", which covers it too as the plan is,"
		}
		return stepNumbers(base, []string{s.ID}) + ", which that agent added too,"
	}
	for _, s := range ways {
		if base.madeYoursWorks(s.ID) {
			return " Make " + name(s) + " yours by changing something of it (" + madeYours + "), and try again"
		}
	}
	for _, s := range ways {
		if base.removedWorks(s.ID) {
			return " Remove " + name(s) + " with remove_step, and try again"
		}
	}
	return coverNoSingleWayOut
}

// coverNoSingleWayOut ends a refusal of a cover loss that no step that agent
// added, made its owner's or removed alone, mends (otherWay): it says so,
// which is what was tried, and proposes nothing that would be refused in
// turn.
const coverNoSingleWayOut = " No step that agent added, made yours or removed alone, leaves the plan able to run once it plans again: " +
	"no change of one step is proposed"

// coverLost is a step of the plan's owner's that would be left without the
// contract or the review that cover it, once the agent of the step adder
// plans again and the plan is left as the tree after has it: the step,
// with every step it would lose that from. nil when none would be. It is
// asked of the steps its owner kept of what that agent added and of the
// ones its owner put itself. Each took what covered it along (ownerKeeps,
// ownerPuts), so this is a step covered only by one that agent added
// since, which would go. It is a loss when nothing is left in its place: a
// step that would be done under the contract of a step further out, which
// it had before that agent put a contract step nearer, loses nothing.
func (r *Record) coverLost(t, after StepTree, adder *koewire.PlanStep) *lostCover {
	for i := range r.Plan.Steps {
		was := &r.Plan.Steps[i]
		left := after.byID[was.ID]
		private := r.stepPrivate(was.ID)
		if left == nil || private.Adopted != adder.ID && !private.Put {
			continue
		}
		lost := lostCover{step: was}
		// A step its owner put counts as lost only a cover it had when it was
		// put (ownerPuts): a contract or a review an agent puts over it after
		// is one its owner never asked for. A step it kept took its cover
		// along, so for it every kind is checked.
		if !private.Put || deref(private.PutContract) {
			if holder := t.contractOver(was); holder != nil && after.contractOver(left) == nil {
				// Its contract is one a contract step writes: a written one stays
				// with the step that has it.
				if writers := t.contractStepsIn(holder.ID); len(writers) > 0 {
					lost.writer = writers[0]
				}
			}
		}
		if !private.Put || deref(private.PutReview) {
			if review := t.reviewOf(was); review != nil && after.reviewOf(left) == nil {
				lost.review = review
			}
		}
		if lost.writer != nil || lost.review != nil {
			return &lost
		}
	}
	return nil
}

// keptOf are the steps the plan's owner made its own of those the agents
// of the step with id adder added (ownerKeeps), in plan order, each without
// the ones it holds: what a fresh agent of that step finds in the plan and
// must not add again.
func (r *Record) keptOf(adder string) []*koewire.PlanStep {
	var out []*koewire.PlanStep
	for i := range r.Plan.Steps {
		s := &r.Plan.Steps[i]
		if r.stepPrivate(s.ID).Adopted == adder && r.stepPrivate(parentOf(s)).Adopted != adder {
			out = append(out, s)
		}
	}
	return out
}

// changeContract is the one way a frozen contract changes: the owner of a
// plan that is stopped gives the step s new criteria on purpose
// (StepChanges.Unfreeze). They are the step's contract from now and are
// not frozen: the step stops for their approval, nothing starts inside it
// meanwhile, and an answer without a text freezes them (answerStep). What
// was judged against the contract they replace is told so from now, and
// covers nothing (reviewOutdated). It is not for a step that is over, nor
// for one an agent is doing under the contract. base is the plan before the
// change (trialBase), which updateStep took.
func (r *Record) changeContract(s *koewire.PlanStep, c StepChanges, now int64, base *Record) error {
	private := r.stepPrivate(s.ID)
	only := c
	only.Contract, only.Unfreeze = nil, false
	t := TreeOf(&r.Plan)
	if w := t.contractInHand(s); w != nil && r.launched() {
		return r.contractInHandIssue(s, w)
	}
	switch {
	case !r.launched() || (private.Frozen == "" && !private.Changed):
		return stepNotEditable(s, "has no frozen contract: `unfreeze` is for a contract that was approved and the plan runs against. Change this one without it")
	case !written(c.Contract):
		return rpc.New(koewire.RPCErrorCodeInvalidParams, "`unfreeze` changes a frozen contract and not anything else of the step: give its new criteria in `contract`")
	case !sameJSON(only, StepChanges{}):
		return rpc.New(koewire.RPCErrorCodeInvalidParams, "`unfreeze` changes a frozen contract and not anything else of the step: give `contract` alone")
	case stepSettled(s):
		return stepNotEditable(s, stepProgress(s)+": its contract is what its work was judged against, and is not changed")
	case s.Stop != nil && !private.Changed:
		return stepNotEditable(s, "is stopped ("+r.stopWords(s)+"): answer or skip it first, and change its contract then")
	case s.StartedAt != nil && t.agentStep(s):
		return stepNotEditable(s, "is being done by its agent under that contract: it changes before the step starts or, in a step that holds others, between its steps")
	}
	contract := cleanContract(c.Contract)
	if ContractFingerprint(contract) == private.Frozen {
		return stepNotEditable(s, "already has that contract, frozen: nothing changes")
	}
	s.Contract = contract
	r.setStepPrivate(s.ID, func(sp *StepPrivate) { sp.Frozen, sp.Changed = "", true })
	r.setStop(s, r.approvalStop(s), now)
	return r.stepsRunIssue(contractNotChanged, base)
}

// growthError is the refusal of steps an agent asked to add that would go
// over the plan's limit of added steps: the step of that agent stops for
// the plan's owner (stepPlanner.GrowSteps).
type growthError struct {
	asked, added, limit int
}

func (e *growthError) Error() string {
	return "the plan's limit of steps added while it runs is " + strconv.Itoa(e.limit) + ": its agents added " + strconv.Itoa(e.added) +
		" and this would add " + strconv.Itoa(e.asked) + " more"
}

// growRefusal is the refusal of steps an agent asked to add: nothing was
// added, and why.
func growRefusal(why string) *rpc.Error {
	return rpc.New(koewire.RPCErrorCodeInvalidParams, "no step was added: "+why)
}

// countSteps is how many steps in describes, with those each holds.
func countSteps(in []StepInput) int {
	n := len(in)
	for i := range in {
		n += countSteps(in[i].Steps)
	}
	return n
}

// agentInputIssue is what an agent may not give in the steps it adds, ""
// when nothing: a contract is the plan's owner's to approve, so an agent
// gives none written, and the contract step it adds is a checkpoint.
func agentInputIssue(in []StepInput) string {
	for i := range in {
		s := &in[i]
		switch {
		case written(s.Contract):
			return "«" + s.Title + "» comes with its contract written, and a contract is approved by the plan's owner: give it `contract` without " +
				"criteria and a contract step inside it, which writes them and waits for that approval"
		case s.Kind == koewire.PlanStepKindContract && s.Checkpoint != nil && !*s.Checkpoint:
			return "«" + s.Title + "» is a contract step that is not a checkpoint, and a contract is approved by the plan's owner: leave `checkpoint` out"
		}
		if why := agentInputIssue(s.Steps); why != "" {
			return why
		}
	}
	return ""
}

// growSteps adds the steps of in for the agent of the step with id adder,
// the whole batch or nothing (add_steps from a plan agent). The place is
// that agent's own: inside its step, which splits it; inside a step it
// added; and, for a planner, inside the step that holds it, behind its own
// (parentRef "" is a planner's holder and anyone else's own step). Behind a
// planner they go after it and after what it added before, or before the
// step beforeRef names, which is one of the steps after it: never before
// its own, nor before a step that comes before it. Nothing else of the plan is
// within reach: no step that started, no contract, no review. What it adds
// goes in front of the review of the nearest reviewed block that holds its
// step (reviewOver), so that review judges it whatever it brings: behind
// that review it is refused, with a review of its own or without one, and
// in front of it it may bring steps with their own contract and review,
// which are judged by both. With no review over its step it adds where it
// may, and the plan says it is unreviewed. What it adds runs on its own
// step's agent and model unless it names them (inheritAgent). It counts
// against the plan's limit (growthError), and passes the rules of a plan
// that runs (stepsIssue); the save checks the rest (validateSteps).
func (r *Record) growSteps(newID func() string, adder, parentRef, beforeRef string, in []StepInput) ([]string, error) {
	s, err := r.openStep(adder)
	if err != nil || s.Stop != nil {
		return nil, errStepGone()
	}
	if !addsSteps(s) {
		return nil, growRefusal("yours is a " + string(s.Kind) + " step, which adds none")
	}
	if why := agentInputIssue(in); why != "" {
		return nil, growRefusal(why)
	}
	t := TreeOf(&r.Plan)
	target := s.ID
	if s.Planner {
		target = parentOf(s)
	}
	if trimSpaces(parentRef) != "" {
		p, err := r.ResolveStep(parentRef)
		if err != nil {
			return nil, err
		}
		if p.ID != s.ID && deref(p.AddedBy) != s.ID && !(s.Planner && p.ID == parentOf(s)) {
			where := "inside your own step (#" + itoa(s.Number) + ") and inside the steps you added"
			if s.Planner {
				where += ", and, as a planner, behind yours in the step that holds it (leave `parent` out)"
			}
			whose := ""
			if r.stepPrivate(p.ID).Adopted == s.ID {
				whose = ": the plan's owner made it its own, and it stays as it is"
			}
			return nil, growRefusal("step " + StepName(p) + " is not yours to add steps to" + whose + ". You add them " + where)
		}
		target = p.ID
	}
	before, err := r.stepBefore(target, beforeRef)
	if err != nil {
		return nil, err
	}
	if target == parentOf(s) {
		// Behind a planner: the steps of the one that holds it that come
		// after it. `before` names one of those, and without it they go after
		// what the planner added before: before the first of them it did not
		// add.
		behind := t.kids[target]
		behind = behind[slices.IndexFunc(behind, func(k *koewire.PlanStep) bool { return k.ID == s.ID })+1:]
		switch {
		case before == nil:
			// Without `before` the steps go after what the planner added, and
			// after a contract step its owner kept there: a step put before the
			// contract that covers it would be refused, as work done before its
			// contract is written (contractLaunchIssue). before is the first
			// step past those; with none it adds them last.
			if at := slices.IndexFunc(behind, func(k *koewire.PlanStep) bool {
				return deref(k.AddedBy) != s.ID && k.Kind != koewire.PlanStepKindContract
			}); at >= 0 {
				before = behind[at]
			}
		case before.ID == s.ID:
			return nil, growRefusal("step " + StepName(before) + " is your own: the steps a planner adds go behind it, and `before` names one of the steps after yours")
		case !slices.ContainsFunc(behind, func(k *koewire.PlanStep) bool { return k.ID == before.ID }):
			return nil, growRefusal("step " + StepName(before) + " is before yours: the steps a planner adds go behind it")
		}
	}
	review := ""
	if over := t.reviewOver(s); over != nil {
		review = over.ID
	}
	if asked, added, limit := countSteps(in), AddedSteps(&r.Plan), MaxAddedSteps(&r.Plan); added+asked > limit {
		return nil, &growthError{asked: asked, added: added, limit: limit}
	}
	created, err := r.insertSteps(newID, target, before, in)
	if err != nil {
		return nil, err
	}
	t = TreeOf(&r.Plan)
	over := t.byID[review]
	for _, id := range created {
		c := r.Step(id)
		c.AddedBy = new(adder)
		if len(t.kids[id]) == 0 {
			inheritAgent(c, r.Step(adder), over)
		}
		if over != nil && !t.inFrontOf(c, over) {
			of := "the plan"
			if block := t.byID[parentOf(over)]; block != nil {
				of = StepName(block)
			}
			return nil, growRefusal("«" + c.Title + "» would go after the review that covers your step (" + StepName(over) + ", of " + of +
				"), and be left out of it, whatever review of its own it brings: add it before that review step (`before` " +
				itoa(over.Number) + "; get_plan lists the steps)")
		}
	}
	// Nor before a contract step that covers the planner's step and is not one
	// it just added, such as one its owner kept, where it would be work done
	// before its contract is written (contractLaunchIssue): the agent cannot
	// move that step, so the refusal names `before` to put the new step after
	// it. One the agent added itself, which it can reorder, is left to the
	// launch check.
	if own := t.byID[s.ID]; own != nil {
		if over := t.contractOver(own); over != nil {
			if ws := t.contractStepsIn(over.ID); len(ws) > 0 && parentOf(ws[0]) == target && deref(ws[0].AddedBy) != adder {
				if wb := t.workBefore(ws[0]); wb != nil && slices.Contains(created, wb.ID) {
					return nil, growRefusal("«" + wb.Title + "» would go before the contract step that covers your step (" + StepName(ws[0]) +
						"), as work done before its contract is written: add it after that contract (`before` names a step after " + StepName(ws[0]) +
						"; get_plan lists the steps)")
				}
			}
		}
	}
	// What an agent adds is what would go with it, so it changes nothing of
	// what the plan would be left as (plannedAgainIssue): the rules of a
	// plan that runs are checked of the plan as it is.
	if issue := stepsIssue(&r.Plan); issue != nil {
		return nil, issue
	}
	return created, nil
}

// inheritAgent gives the step c, which holds no others and which no person
// planned, the agent and the model it names none of: those of work, the
// step whose work it goes on with, and for a review those of over, the
// review of the block it is in, when there is one, as the reviews of that
// block are done. The user chose them for that work, and whoever adds c,
// a plan agent that splits its step (growSteps, with its own step as work)
// or the engine after a review with blocking findings (addCorrection, with
// the step that last built what the review judged, StepTree.builtBefore),
// need not know them. A model goes with its agent: a step that names
// another agent takes that agent's default model, and one that names a
// model alone keeps it on the agent it takes. It is the one place a step
// that no person planned gets them; whoever plans names them or takes the
// defaults (stepAgent), and every agent of a step, a fresh one included,
// is launched on what the step names (stepPick).
func inheritAgent(c, work, over *koewire.PlanStep) {
	from := work
	if c.Kind == koewire.PlanStepKindReview && over != nil {
		from = over
	}
	if from == nil {
		return
	}
	if c.Agent == nil && from.Agent != nil {
		c.Agent = new(*from.Agent)
	}
	if c.Model == nil {
		c.Model = modelWith(c.Agent, from.Agent, from.Model)
	}
}

// modelWith is the model a step that names agent keeps of model, chosen
// for the agent was: model when agent is was, else none, and agent runs
// its own default. A model goes with its agent and never with another,
// also one that would take any name: the one rule of it, for what a step
// takes of another (inheritAgent) and for a step its owner gives another
// agent (changeStep).
func modelWith(agent, was, model *string) *string {
	if model == nil || deref(agent) != deref(was) {
		return nil
	}
	return new(*model)
}

// reviewOver is the review the agent of the step s is judged by, which what
// it adds stays in front of: the first review step after s among the steps
// of the one that holds it or, when there is none, after the nearest step
// that holds s and has one after it (reviewAfter). It is the review of the
// nearest reviewed block that holds s; nil when no review covers s, and what
// its agent adds goes where it may with nothing more asked. A review that
// was skipped judges nothing, and one that agent added itself is one more
// review of what it added, never the one of its block.
func (t StepTree) reviewOver(s *koewire.PlanStep) *koewire.PlanStep {
	return t.reviewAfter(s, func(k *koewire.PlanStep) bool { return k.SkippedAt == nil && deref(k.AddedBy) != s.ID })
}

// reviewAfter is the first review step that comes after the step s and that
// ok takes: among the steps of the one that holds s, those after s, and
// then, further out, those after each step that holds it among the steps of
// the one that holds that one. nil when there is none. It is the one walk
// both readings of «the review that covers this step» make: the one a step's
// agent adds in front of (reviewOver) and the one that covers its work
// (reviewedAfter).
func (t StepTree) reviewAfter(s *koewire.PlanStep, ok func(*koewire.PlanStep) bool) *koewire.PlanStep {
	for at := s; at != nil; at = t.byID[parentOf(at)] {
		after := false
		for _, k := range t.kids[parentOf(at)] {
			switch {
			case k.ID == at.ID:
				after = true
			case after && k.Kind == koewire.PlanStepKindReview && ok(k):
				return k
			}
		}
	}
	return nil
}

// inFrontOf says the step c is done before the review step is: c, or the
// step that holds it among the steps the review is one of, comes before it
// there. A step that is not inside the step that holds the review is not.
func (t StepTree) inFrontOf(c, review *koewire.PlanStep) bool {
	block := parentOf(review)
	at := c
	for at != nil && parentOf(at) != block {
		at = t.byID[parentOf(at)]
	}
	if at == nil {
		return false
	}
	for _, k := range t.kids[block] {
		switch k.ID {
		case at.ID:
			return true
		case review.ID:
			return false
		}
	}
	return false
}

// addedBy says of a step that the agent of the step with id adder added it
// and it has not started: what goes when that step gets a fresh agent.
func addedBy(adder string) func(*koewire.PlanStep) bool {
	return func(s *koewire.PlanStep) bool { return deref(s.AddedBy) == adder && stepProgress(s) == "" }
}

// dropAdded takes out of the plan the steps the agent of the step with id
// adder added that have not started: a fresh agent of that step plans
// again, and nothing is added twice. None of them started: they wait for
// that step, behind it or inside it. Nothing of the plan's owner goes with
// them: a step its owner changed, added inside or had a step depend on is
// its owner's with its whole block, and no longer that agent's
// (ownerKeeps); and what is left is a plan that runs, which every change
// of its owner checked (plannedAgainIssue).
func (r *Record) dropAdded(adder string) {
	r.dropSteps(addedBy(adder))
}
