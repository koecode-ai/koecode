// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"strings"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// What a plan made of steps records of a step as it runs, and what follows
// from it. Everything the step planner decides (step_planner.go) it reads
// here, from the plan's record: which steps may start, which ones wait for
// the engine and which for their owner. Nothing is kept in memory, so an
// engine that restarts carries a plan on from its file.
//
// A step that an agent does goes through these marks:
//
//   - started_at: its agent was launched. Until its agent closes it, a step
//     with no live agent is launched again: after a restart of the engine
//     or a failure that is not its agent's, as many times as it takes;
//     after a cut-off, once (relaunched), and the second one stops it.
//   - Reported (private): its agent closed it with its handoff or, in a
//     review step, with its verdict. What is left is the engine's:
//     committing what the agent left (end_commit) or, of a reviewer,
//     discarding it; its checkpoint; the delivery of its working copy; and,
//     after a review with blocking findings, the steps of their correction
//     (step_review.go).
//   - finished_at: done. skipped_at: its owner gave it up.
//   - stop: it waits for its owner, at any point of the above.
//
// A step that holds others has no agent: it starts with the first of
// theirs, and once they are all done or skipped it is closed the same way,
// without the commit.
//
// A step an agent does may come to hold others: its agent added them
// (step_grow.go) and closed it with `split`. Until what that agent left is
// committed (end_commit) the step is still its agent's, and the steps it
// holds wait (ownWorkOpen); from then it is a step that holds others.

// StepPrivate is the part of a step that no frame carries: what only the
// step planner needs to carry it on.
type StepPrivate struct {
	// Reported: its agent closed it (finish_step, done) and the engine has
	// not finished closing it yet.
	Reported bool `json:"reported,omitempty"`
	// Split: the report of its agent was `split`: it added steps inside the
	// step and left the rest of it to them. Kept until the engine closes
	// that agent's part, which is when it reads whether those steps are
	// still there (closedStep).
	Split bool `json:"split,omitempty"`
	// Closed: its last agent closed it, so the handoff the step has is that
	// agent's. It goes when another agent of the step is launched
	// (beginStep), which is the one given that handoff as the one before
	// it: the agents after that one are given it as an earlier agent's.
	Closed bool `json:"closed,omitempty"`
	// Stopped: its last agent stopped it for its owner (finish_step with
	// a question or `cannot`) instead of closing it. It goes, as Closed
	// does, when another agent of the step is launched, which is told the
	// one before it stopped the step rather than ended without closing it.
	Stopped bool `json:"stopped,omitempty"`
	// Untold: how many of its agents told no turn (stepLaunched) and, of
	// those that told some of their tokens, how many did not tell each
	// count (addStepSpend). It is of what the step took, and stays with it
	// once it is settled.
	Untold Untold `json:"untold,omitzero"`
	// Accepted: its owner accepted its checkpoint.
	Accepted bool `json:"accepted,omitempty"`
	// Waived: its owner let it go on with what the engine stopped it for
	// and does not correct by itself: a review with blocking findings
	// (`rounds`), which is done as it is with no correction, or a working
	// copy that changed files of another step (`ownership`), which is
	// delivered as it is.
	Waived bool `json:"waived,omitempty"`
	// Asked and Answer are what its last stop told its owner (stopTold)
	// and what its owner answered, for its next agent. Asked alone is a
	// stop its owner let go on without an answer (`cannot`): its next
	// agent is told what stopped the one before it.
	Asked  string `json:"asked,omitempty"`
	Answer string `json:"answer,omitempty"`
	// Told is what its stop tells the plan's owner through the tools, with
	// how it is answered, when the stop's own text, which a client shows a
	// person, does not say it (setStop). It goes with the stop (liftStop).
	Told string `json:"told,omitempty"`
	// Leftovers: it was skipped after it started, and what its agent left
	// uncommitted in its working copy has not been set aside yet. Nothing
	// starts in that copy, and nothing is committed there, until it is.
	Leftovers bool `json:"leftovers,omitempty"`
	// Frozen is the fingerprint of its contract once it is frozen
	// (step_contract.go): no save changes the contract from then, and the
	// step keeps it whatever becomes of it.
	Frozen string `json:"frozen,omitempty"`
	// Base is the commit the step's work started from: where its working
	// copy was when the step started, before anything of it was done. A
	// step starts with its own agent or, when it holds others, with the
	// first of its steps to start, whichever of them it is; one its agent
	// did part of and then split started with that agent. A review of the
	// step is given the changes since it (reviewBrief): all of the step's,
	// its own agent's and its steps'.
	Base string `json:"base,omitempty"`
	// Changed: its contract was frozen and the plan's owner changed it. It
	// is not frozen again, and nothing starts inside the step, until its
	// owner approves it (the step is stopped for `approval` meanwhile).
	Changed bool `json:"changed,omitempty"`
	// Round: its owner asked for one more round of corrections of a review
	// stopped after its rounds (`rounds`): its blocking findings get their
	// correction once more.
	Round bool `json:"round,omitempty"`
	// Judged is, in a review step, the fingerprint of the contract its
	// verdict judged: a review whose contract was changed since says so, and
	// covers nothing (reviewOutdated).
	Judged string `json:"judged,omitempty"`
	// Rejudged: in a review step, its owner answered a stop of it with a
	// text, whatever it had stopped for, so a fresh reviewer judged it with
	// that answer in front as something to follow (answerStep). It is
	// recorded when the answer is taken and read from nothing else, it is
	// true of the step for good, whatever that reviewer found and whatever
	// became of the step after, and it leaves the plan to the user to
	// integrate (OwnIntegration).
	Rejudged bool `json:"rejudged,omitempty"`
	// Adopted is the id of the step whose agent added this one, once the
	// plan's owner made it its own (ownerKeeps): the step is its owner's
	// from then, as if its owner had put it (PlanStep.added_by is gone), so
	// it stays when that agent's step gets a fresh agent, which plans again
	// and is told that it stays.
	Adopted string `json:"adopted,omitempty"`
	// Retouched: its owner changed the step itself once it was its own
	// (Adopted), and did not only keep it with another: with its block, as
	// what one depends on or as what covers one. It stays its owner's
	// whatever becomes of the rest; one kept only with another is that
	// agent's again once its owner takes away what it was kept for
	// (Record.givenBack).
	Retouched bool `json:"retouched,omitempty"`
	// Put: the plan's owner put the step itself in the plan once it was
	// launched (addSteps). It is its owner's like one it kept of an agent's,
	// with the contract step and the review that cover it where it was put
	// (Record.ownerPuts): those stay its owner's while it is there
	// (Record.givenBack), and it is not left with ones that go
	// (Record.coverLost).
	Put bool `json:"put,omitempty"`
	// PutContract, PutReview: of a step its owner put (Put), whether it had a
	// contract and a review where it was put (Record.ownerPuts). A put step
	// counts as lost only a cover it had when it was put: one put with no
	// contract, or no review, is not held from running by one an agent puts
	// over it after, which its owner never asked for (Record.coverLost). A
	// step kept of an agent's took its cover along, so this is read of put
	// steps alone. Each is kept as it was, also when it had none: nil is a
	// step put before they were kept, which says nothing of what it had, and
	// is given what covers it when its plan is read (putCoversRead).
	PutContract *bool `json:"put_contract,omitempty"`
	PutReview   *bool `json:"put_review,omitempty"`
}

// cleared is the private part of a step that is settled: nothing of how it
// ran, and what is true of it for good: its frozen contract, the contract
// its verdict judged, that its owner answered it with a text and the counts
// its agents left untold.
func (sp StepPrivate) cleared() StepPrivate {
	return StepPrivate{Frozen: sp.Frozen, Judged: sp.Judged, Rejudged: sp.Rejudged, Untold: sp.Untold}
}

// stepPrivate is the private part of the step with that id.
func (r *Record) stepPrivate(id string) StepPrivate { return r.StepsPrivate[id] }

// setStepPrivate changes the private part of the step with that id; a step
// with nothing in it keeps none.
func (r *Record) setStepPrivate(id string, change func(*StepPrivate)) {
	sp := r.StepsPrivate[id]
	change(&sp)
	if sp == (StepPrivate{}) {
		delete(r.StepsPrivate, id)
		return
	}
	if r.StepsPrivate == nil {
		r.StepsPrivate = map[string]StepPrivate{}
	}
	r.StepsPrivate[id] = sp
}

// stepSettled says the plan no longer waits for the step: it is done, or
// its owner skipped it.
func stepSettled(s *koewire.PlanStep) bool { return s.FinishedAt != nil || s.SkippedAt != nil }

// settled says every one of steps is settled.
func settled(steps []*koewire.PlanStep) bool {
	for _, s := range steps {
		if !stepSettled(s) {
			return false
		}
	}
	return true
}

// ownWorkOpen says the step s is still its own agent's: an agent of its
// own started it and what that agent left is not committed yet. It is what
// tells a step an agent is splitting, which holds steps that must wait,
// from a step that holds others, which never had an agent or whose agent's
// part is closed.
func ownWorkOpen(s *koewire.PlanStep) bool {
	return s.StartCommit != nil && s.EndCommit == nil && !stepSettled(s)
}

// agentStep says an agent does the step s: it holds no steps, or it holds
// the ones its own agent is splitting it into and is still that agent's
// (ownWorkOpen). Any other step holds others and has no agent: it is done
// when they are.
func (t StepTree) agentStep(s *koewire.PlanStep) bool {
	return len(t.kids[s.ID]) == 0 || ownWorkOpen(s)
}

// insideStopped says a step that holds s is stopped: nothing starts inside
// a stopped step.
func (t StepTree) insideStopped(s *koewire.PlanStep) bool {
	for at := t.byID[parentOf(s)]; at != nil; at = t.byID[parentOf(at)] {
		if at.Stop != nil {
			return true
		}
	}
	return false
}

// StepStatuses is the derived status of every step of the plan, by its id.
// A step waits for the steps it depends on, for the step before it in a
// serial parent, and for whatever its parent waits for: until they are
// settled (done or skipped) it is pending, and ready then. Once it started
// it is running until it is done, skipped or stopped. A step with children
// takes its status from theirs: stopped when one of them is, running once
// one of them started, ready when one of them is. The steps a step holds
// also wait while it is stopped, and while it is still its own agent's
// (ownWorkOpen): they start once that agent's part is closed.
func StepStatuses(p *koewire.Plan) map[string]koewire.PlanStepStatus {
	out := make(map[string]koewire.PlanStepStatus, len(p.Steps))
	t := TreeOf(p)
	var walk func(parent string, held bool)
	walk = func(parent string, held bool) {
		serial := t.serial(parent)
		before := true // every step before this one is settled
		for _, s := range t.kids[parent] {
			waits := held || (serial && !before) || !t.dependenciesSettled(s)
			walk(s.ID, waits || s.Stop != nil || ownWorkOpen(s))
			out[s.ID] = stepStatus(t, s, out, waits)
			before = before && stepSettled(s)
		}
	}
	walk("", false)
	return out
}

// dependenciesSettled says every step s depends on is settled.
func (t StepTree) dependenciesSettled(s *koewire.PlanStep) bool {
	for _, id := range s.DependsOn {
		if d := t.byID[id]; d == nil || !stepSettled(d) {
			return false
		}
	}
	return true
}

// stepStatus is the status of s, a step of the tree t whose children
// already have theirs in st; waits says it waits for something outside
// itself.
func stepStatus(t StepTree, s *koewire.PlanStep, st map[string]koewire.PlanStepStatus, waits bool) koewire.PlanStepStatus {
	switch {
	case s.Stop != nil:
		return koewire.PlanStepStatusStopped
	case s.SkippedAt != nil:
		return koewire.PlanStepStatusSkipped
	case s.FinishedAt != nil:
		return koewire.PlanStepStatusDone
	}
	if t.agentStep(s) {
		// A step an agent does, also while that agent splits it.
		switch {
		case s.StartedAt != nil:
			return koewire.PlanStepStatusRunning
		case waits:
			return koewire.PlanStepStatusPending
		}
		return koewire.PlanStepStatusReady
	}
	begun, ready := s.StartedAt != nil, false
	for _, k := range t.kids[s.ID] {
		switch st[k.ID] {
		case koewire.PlanStepStatusStopped:
			return koewire.PlanStepStatusStopped
		case koewire.PlanStepStatusReady:
			ready = true
		case koewire.PlanStepStatusPending:
		default:
			begun = true
		}
	}
	switch {
	case begun:
		return koewire.PlanStepStatusRunning
	case ready:
		return koewire.PlanStepStatusReady
	}
	return koewire.PlanStepStatusPending
}

// stepWork is what the steps of a launched plan have to do next, each list
// in plan order: the one reading both the scheduler and the plan's status
// start from.
type stepWork struct {
	// launch are the steps whose agent must be launched, unless it is
	// working: those that can start, and those that started and that no
	// agent closed.
	launch []*koewire.PlanStep
	// closing are the steps whose work is done and that the engine has to
	// close: an agent closed them, or every step they hold is settled.
	closing []*koewire.PlanStep
	// leftovers are the skipped steps whose working copy still holds what
	// their agent left; those of them that are not stopped are to be set
	// aside.
	leftovers []*koewire.PlanStep
}

// moving says something of it goes on by itself: nothing of it waits for
// the plan's owner.
func (w stepWork) moving() bool {
	for _, s := range w.leftovers {
		if s.Stop == nil {
			return true
		}
	}
	return len(w.launch)+len(w.closing) > 0
}

// stepWorkOf is what the steps of the plan rec have to do next.
func stepWorkOf(rec *Record, t StepTree) stepWork {
	var w stepWork
	st := StepStatuses(&rec.Plan)
	for i := range rec.Plan.Steps {
		s := &rec.Plan.Steps[i]
		private := rec.stepPrivate(s.ID)
		if private.Leftovers {
			w.leftovers = append(w.leftovers, s)
		}
		if s.Stop != nil || stepSettled(s) {
			continue
		}
		switch {
		case !t.agentStep(s):
			if settled(t.kids[s.ID]) {
				w.closing = append(w.closing, s)
			}
		case private.Reported:
			w.closing = append(w.closing, s)
		case t.insideStopped(s):
			// Nothing starts inside a stopped step.
		case st[s.ID] == koewire.PlanStepStatusReady || st[s.ID] == koewire.PlanStepStatusRunning:
			w.launch = append(w.launch, s)
		}
	}
	return w
}

// stepsUnderway says a step of the launched plan p started and is not
// settled nor stopped: an agent works on it, or the engine is between two.
func stepsUnderway(p *koewire.Plan) bool {
	for i := range p.Steps {
		if s := &p.Steps[i]; s.StartedAt != nil && s.Stop == nil && !stepSettled(s) {
			return true
		}
	}
	return false
}

// settleSteps closes or reopens the launched plan (planner.settle): it is
// completed when every step of the plan itself is settled, nothing of it
// is stopped and no working copy holds what a skipped step left; it needs
// attention when it is not and nothing of it goes on by itself. active
// says an agent of it still runs, parking that git works in one of its
// copies: nothing is final until they end. It says whether the status
// changed.
func (r *Record) settleSteps(now int64, active, parking bool) bool {
	p := &r.Plan
	if p.Status != koewire.PlanStatusRunning && p.Status != koewire.PlanStatusNeedsAttention {
		return false
	}
	before := p.Status
	t := TreeOf(p)
	work := stepWorkOf(r, t)
	done := settled(t.kids[""]) && len(work.leftovers) == 0
	for i := range p.Steps {
		if p.Steps[i].Stop != nil {
			done = false
		}
	}
	switch {
	case done && !active && !parking:
		p.Status = koewire.PlanStatusCompleted
		p.FinishedAt = new(now)
	case done || active || parking || work.moving():
		p.Status = koewire.PlanStatusRunning
	default:
		p.Status = koewire.PlanStatusNeedsAttention
	}
	return p.Status != before
}

// The record's changes of a step that runs. Each is made inside
// Store.Update and refuses a plan that no longer runs steps or a step that
// is no longer where its caller left it, so a decision taken outside the
// store's lock is never written over a newer one.

// errStepGone: the step, or its plan, is no longer running.
func errStepGone() *rpc.Error {
	return rpc.New(koewire.RPCErrorCodeNotFound, "the step, its plan or its working copy no longer exists")
}

// notLaunched refuses what was asked of a step (done: "answered",
// "skipped") of a plan that no longer holds its working copies.
func (r *Record) notLaunched(done string) *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeConflict, "plan "+itoa(r.Plan.Number)+" is "+AppStatus(r.Plan.Status)+": only a step of a launched plan is "+done,
		texts.PlanErrorPlanNotLaunched())
}

// openStep is the step with that id of a plan that holds its working
// copies, when the step is neither settled nor stopped.
func (r *Record) openStep(id string) (*koewire.PlanStep, error) {
	s := r.Step(id)
	if s == nil || !r.holdsCopies() || stepSettled(s) || s.Stop != nil {
		return nil, errStepGone()
	}
	return s, nil
}

// beginStep records the launch of the step's agent: the step started now,
// at commit head of its working copy, when it had not, and so did every
// step that holds it and had not. The work of each of them starts from
// that commit (StepPrivate.Base), the step's own as that of the steps that
// hold it: nothing of it was done before, and a copy the step has to itself
// has only the plan branch in it by then. An agent that is not the step's
// first starts without the steps the ones before it added (dropAdded): it
// plans again, so nothing is added twice. And the step is that agent's
// from now, whatever the one before it closed: a step whose agent split it,
// and whose steps its owner then removed before they started, keeps the
// commit that agent's part ended at, and with it the steps a fresh agent
// split it into again would not wait for that agent (ownWorkOpen); and the
// handoff the step has is no longer its last agent's (StepPrivate.Closed).
// The launch is counted in the step, with its agent and its model
// (stepLaunched): in the same save, so each launch counts once whatever
// comes after.
func (r *Record) beginStep(id string, now int64, head string, launch koewire.PlanStepLaunch) error {
	s, err := r.openStep(id)
	if err != nil || r.stepPrivate(id).Reported {
		return errStepGone()
	}
	r.stepLaunched(id, launch)
	if s.StartedAt == nil {
		s.StartCommit = new(head)
	} else {
		r.dropAdded(id)
		s = r.Step(id)
		s.EndCommit = nil
		r.setStepPrivate(id, func(sp *StepPrivate) { sp.Closed, sp.Stopped = false, false })
	}
	for at := s; at != nil; at = r.Step(parentOf(at)) {
		if at.StartedAt == nil {
			at.StartedAt = new(now)
			r.setStepPrivate(at.ID, func(sp *StepPrivate) { sp.Base = head })
		}
	}
	return nil
}

// stopStep stops the step for cause. A step that is settled (done, or
// skipped by its owner) or stopped already is left as it is: the one stop
// a skipped step takes is that of what it left (leftoversAside).
func (r *Record) stopStep(id string, cause stopCause, now int64) error {
	s, err := r.openStep(id)
	if err != nil {
		return err
	}
	r.setStop(s, cause, now)
	return nil
}

// cutOffStep records that the step's agent ended without closing it, for
// why: the first time the step is launched again (relaunched), and the
// second it stops. It says whether it stopped.
func (r *Record) cutOffStep(id string, why koewire.Text, now int64) (stopped bool, err error) {
	s, err := r.openStep(id)
	if err != nil {
		return false, err
	}
	if !deref(s.Relaunched) {
		s.Relaunched = new(true)
		return false, nil
	}
	return true, r.stopStep(id, stopCutOff(why), now)
}

// StepOutcome is how an agent closes its step (finish_step).
type StepOutcome string

// The outcomes of a step.
const (
	// StepDone: it did the step, and leaves its handoff.
	StepDone StepOutcome = "done"
	// StepQuestion: it needs an answer that is not its own to give.
	StepQuestion StepOutcome = "question"
	// StepCannot: the step cannot be done as asked.
	StepCannot StepOutcome = "cannot"
	// StepSplit: it added steps inside its own (add_steps) and leaves its
	// handoff: the step is done when they are.
	StepSplit StepOutcome = "split"
)

// StepReport is an agent's finish_step: its outcome, with its handoff when
// it did the step and its reason otherwise. Contract is what the agent of
// a contract step wrote, which only it gives. Verdict is what the agent of
// a review step found, which only it gives, and gives in place of a
// handoff: its verdict is all it leaves.
type StepReport struct {
	Outcome  StepOutcome
	Handoff  koewire.PlanHandoff
	Reason   string
	Contract *koewire.PlanContract
	Verdict  *StepVerdict
}

// maxHandoffPart is the most characters of each part of a handoff, and of
// the reason of a step that was not done.
const maxHandoffPart = 4000

// check refuses a report that does not say what its outcome must: the four
// parts of a handoff, or a reason. Its texts are trimmed. The agent of a
// review step (review) leaves no handoff: its verdict is checked against
// the contract it judges (reviewVerdict).
func (rep *StepReport) check(review bool) error {
	bad := func(msg string) error { return rpc.New(koewire.RPCErrorCodeInvalidParams, msg) }
	long := func(name, s string) error {
		if len([]rune(s)) > maxHandoffPart {
			return bad("`" + name + "` is longer than " + itoa(maxHandoffPart) + " characters: say it in fewer")
		}
		return nil
	}
	h := &rep.Handoff
	h.Done, h.Deviations, h.Doubts, h.Next = strings.TrimSpace(h.Done), strings.TrimSpace(h.Deviations), strings.TrimSpace(h.Doubts), strings.TrimSpace(h.Next)
	rep.Reason = strings.TrimSpace(rep.Reason)
	switch rep.Outcome {
	case StepDone, StepSplit:
		if review {
			return nil
		}
		parts := []struct{ name, text string }{{"done", h.Done}, {"deviations", h.Deviations}, {"doubts", h.Doubts}, {"next", h.Next}}
		var missing []string
		for _, p := range parts {
			if p.text == "" {
				missing = append(missing, "`"+p.name+"`")
			}
			if err := long(p.name, p.text); err != nil {
				return err
			}
		}
		if len(missing) > 0 {
			return bad("the step is not closed: its handoff lacks " + strings.Join(missing, ", ") +
				". A handoff says what you did (`done`), where you left the brief (`deviations`), what you are not sure of (`doubts`) " +
				"and what the next step must know (`next`); when there is nothing to say in one, say so in it. Keep working and call finish_step again.")
		}
	case StepQuestion, StepCannot:
		if rep.Reason == "" {
			return bad("the step is not closed: `reason` is missing. Say what you need to know, or why the step cannot be done as asked.")
		}
		return long("reason", rep.Reason)
	default:
		return bad("`outcome` must be done, split, question or cannot")
	}
	return nil
}

// finishStep takes the report of the step's agent: done, the step keeps
// its handoff and the engine closes it; otherwise it stops with the
// agent's reason. The agent of a contract step gives, done, the contract it
// wrote (proposeContract), and that of a review step its verdict, which it
// leaves in place of a handoff (reviewVerdict); no other agent gives
// either. A report that lacks what it must say is refused, and is not the
// agent's one report.
func (r *Record) finishStep(id string, rep StepReport, now int64) error {
	s, err := r.openStep(id)
	if err != nil || s.StartedAt == nil || r.stepPrivate(id).Reported {
		return errStepGone()
	}
	review := s.Kind == koewire.PlanStepKindReview
	if err := rep.check(review); err != nil {
		return err
	}
	if rep.Contract != nil && s.Kind != koewire.PlanStepKindContract {
		return rpc.New(koewire.RPCErrorCodeInvalidParams, "the step is not closed: only the agent of a contract step gives a `contract`, "+
			"and yours is not one. Call finish_step again without it.")
	}
	if rep.Verdict != nil && !review {
		return rpc.New(koewire.RPCErrorCodeInvalidParams, "the step is not closed: only the agent of a review step gives a `verdict`, "+
			"and yours is not one. Call finish_step again without it.")
	}
	held := len(TreeOf(&r.Plan).kids[id])
	switch {
	case rep.Outcome == StepSplit && held == 0:
		return rpc.New(koewire.RPCErrorCodeInvalidParams, "the step is not closed: `split` closes a step whose agent added steps inside it, "+
			"and yours holds none. Add them first (add_steps), or close it with outcome `done`.")
	case rep.Outcome == StepDone && held > 0:
		whose := "you added " + itoa(int64(held)) + " steps inside yours"
		if len(r.keptOf(id)) > 0 {
			whose = "yours holds " + itoa(int64(held)) + " steps, those you added and those the plan's owner kept of what an agent of it added before you"
		}
		return rpc.New(koewire.RPCErrorCodeInvalidParams, "the step is not closed: "+whose+", so it is done "+
			"when they are. Close it with outcome `split` and the same handoff: what you did yourself, and what they must know.")
	}
	switch rep.Outcome {
	case StepDone, StepSplit:
		if review {
			verdict, judged, err := r.reviewVerdict(s, rep.Verdict)
			if err != nil {
				return err
			}
			s.Verdict = verdict
			r.setStepPrivate(id, func(sp *StepPrivate) { sp.Reported, sp.Asked, sp.Answer, sp.Judged = true, "", "", judged })
			return nil
		}
		if s.Kind == koewire.PlanStepKindContract {
			if err := r.proposeContract(s, rep.Contract); err != nil {
				return err
			}
		}
		h := rep.Handoff
		s.Handoff = &h
		r.setStepPrivate(id, func(sp *StepPrivate) {
			sp.Reported, sp.Closed, sp.Split, sp.Asked, sp.Answer = true, true, rep.Outcome == StepSplit, "", ""
		})
		return nil
	}
	cause := stopCannot(rep.Reason)
	if rep.Outcome == StepQuestion {
		cause = stopQuestion(rep.Reason)
	}
	if err := r.stopStep(id, cause, now); err != nil {
		return err
	}
	r.setStepPrivate(id, func(sp *StepPrivate) { sp.Stopped = true })
	return nil
}

// closedStep records how far the engine got in closing the step: head is
// the commit of its working copy with what its agent left, "" for a step
// that holds others. A step its agent split is, from here, a step that
// holds others (parted): its agent's part is committed, the steps it holds
// may start, and the rest of its closing waits for them. One its agent
// split and that holds none by now, because its owner removed them before
// that agent's part was closed, is parted the same way and not done: what
// was left to those steps is still to do, and with no step in it the step
// is its agent's again, as it is when its owner removes them later
// (beginStep). A review whose blocking findings the engine will not have
// corrected stops here (reviewHold), and so does a checkpoint its owner has
// not accepted; it says whether it stopped.
func (r *Record) closedStep(id, head string, now int64) (stopped, parted bool, err error) {
	s, err := r.openStep(id)
	if err != nil {
		return false, false, err
	}
	if head != "" {
		s.EndCommit = new(head)
	}
	if held := TreeOf(&r.Plan).kids[id]; !settled(held) || (len(held) == 0 && r.stepPrivate(id).Split) {
		r.setStepPrivate(id, func(sp *StepPrivate) { sp.Reported, sp.Split, sp.Asked, sp.Answer = false, false, "", "" })
		return false, true, nil
	}
	if hold := r.reviewHold(s); hold != nil {
		return true, false, r.stopStep(id, *hold, now)
	}
	if s.Checkpoint && !r.stepPrivate(id).Accepted {
		return true, false, r.stopStep(id, r.approvalStop(s), now)
	}
	return false, false, nil
}

// doneStep records the step as done. A contract step done freezes the
// contract it wrote for the step that holds it: its owner approved it, or
// whoever planned asked for no approval. A review step done with blocking
// findings its owner did not waive gets, in this same save, the steps of
// their correction (addCorrection, with newID for their ids), which it
// returns: so a review is never done with a correction still to add, and
// none is added twice.
func (r *Record) doneStep(id string, now int64, newID func() string) (*correction, error) {
	s, err := r.openStep(id)
	if err != nil {
		return nil, err
	}
	if r.reviewHold(s) != nil {
		// The plan ran out of room for its correction since closedStep
		// looked: it is not done, and closing it again stops it.
		return nil, errStepGone()
	}
	corrects := s.Kind == koewire.PlanStepKindReview && len(blockingFindings(s.Verdict)) > 0 && !r.stepPrivate(id).Waived
	s.FinishedAt = new(now)
	r.setStepPrivate(id, func(sp *StepPrivate) { *sp = sp.cleared() })
	if s.Kind == koewire.PlanStepKindContract {
		r.freezeContract(parentOf(s))
	}
	if corrects {
		return r.addCorrection(id, newID), nil
	}
	return nil, nil
}

// holdsCopies says the plan is launched and holds its working copies: its
// steps run, and are answered and skipped.
func (r *Record) holdsCopies() bool {
	return r.Plan.Run != nil && HoldsFolders(r.Plan.Status)
}

// approvalOf is what the step s waits for the approval of, when it stops
// for `approval` and while it is stopped for it: its own contract, which
// the plan's owner changed, the contract it wrote for the step that holds
// it, a contract step, or a checkpoint to accept. "" for a step stopped
// for anything else. It is the one reading of it: what stops the step
// (approvalStop), what an answer does (answerStep), what its owner is told
// (stopWords, decidedOn) and what a client is (PlanStop.approval).
func (r *Record) approvalOf(s *koewire.PlanStep) koewire.PlanApproval {
	switch {
	case s.Stop != nil && s.Stop.Reason != koewire.PlanStopReasonApproval:
		return ""
	case r.stepPrivate(s.ID).Changed:
		return koewire.PlanApprovalChangedContract
	case r.contractWritten(s) != nil:
		return koewire.PlanApprovalContract
	}
	return koewire.PlanApprovalCheckpoint
}

// textAnswer is why an answer with a text is not taken for the stopped
// step s of the tree t, nil when it is: a fresh agent does the step again and is given
// the text. A step that was skipped and is stopped for what it left
// (leftoversAside) takes none, since no agent does it again; nor a changed
// contract that waits for approval, which no agent wrote; nor a step that
// holds others, which has no agent.
func (r *Record) textAnswer(t StepTree, s *koewire.PlanStep) *rpc.Error {
	switch {
	case s.SkippedAt != nil:
		return refuseStep(s, "was skipped, and is stopped for what it left uncommitted in its working copy, which no agent does again: "+
			"answer it without a text to try to set it aside again", texts.PlanErrorStepAlreadySkipped(int(s.Number), s.Title))
	case r.approvalOf(s) == koewire.PlanApprovalChangedContract:
		return refuseStep(s, "waits for the approval of its changed contract, which no agent wrote: answer it without a text to approve it, "+
			"or change it again (update_step with `contract` and `unfreeze`)", texts.PlanErrorAnswerChangedContract(int(s.Number), s.Title))
	case !t.agentStep(s):
		return refuseStep(s, "holds other steps, so it has no agent to give an answer to: answer it without a text to let it go on, or skip it",
			texts.PlanErrorAnswerHoldsSteps(int(s.Number), s.Title))
	}
	return nil
}

// skipRefusal is why the step s of the tree t is not skipped, nil when it
// is: it is over, or it writes the contract of the step that holds it,
// which is approved or sent back, since the steps after it are not built
// without it.
func skipRefusal(t StepTree, s *koewire.PlanStep) *rpc.Error {
	switch {
	case s.FinishedAt != nil:
		return stepConflict(s, "is already done", texts.PlanErrorStepAlreadyDone(int(s.Number), s.Title))
	case s.SkippedAt != nil:
		return stepConflict(s, "is already skipped", texts.PlanErrorStepAlreadySkipped(int(s.Number), s.Title))
	}
	if holder := t.byID[parentOf(s)]; s.Kind == koewire.PlanStepKindContract && holder != nil {
		return stepConflict(s, "writes the contract of "+StepName(holder)+", whose steps are not built without it: answer it, or skip "+StepName(holder)+" whole",
			texts.PlanErrorSkipContractStep(int(s.Number), s.Title, int(holder.Number), holder.Title))
	}
	return nil
}

// stopAnswers are the answers the engine takes for the stopped step s of
// the tree t now (PlanStop.answers), never nil: the ones answerStep and
// skipStep do not refuse, read from what they read. None in a plan that
// no longer holds its copies.
func (r *Record) stopAnswers(t StepTree, s *koewire.PlanStep) []koewire.PlanStopAnswer {
	out := []koewire.PlanStopAnswer{}
	if !r.holdsCopies() {
		return out
	}
	if plainRefusal(s) == nil {
		out = append(out, koewire.PlanStopAnswerAsIs)
	}
	if r.textAnswer(t, s) == nil {
		out = append(out, koewire.PlanStopAnswerText)
	}
	if skipRefusal(t, s) == nil {
		out = append(out, koewire.PlanStopAnswerSkip)
	}
	return out
}

// StepAnswer is the owner's answer to a stopped step: Text is for its next
// agent, "" to let the step go on as it is; AnotherRound asks for one more
// round of corrections of a review stopped after its rounds.
type StepAnswer struct {
	Text         string
	AnotherRound bool
}

// answerStep is the owner's answer to the stopped step ref names. Without
// a text it goes on as it is: a checkpoint is accepted, a contract its
// owner changed is approved and frozen again, a review is taken with the
// blocking findings it stopped for, a working copy is delivered
// with the files of another step it changed, and what stopped it is tried
// again. With one, a fresh agent does the step again and is
// given it; a step that holds others has no agent to give it to, unless it
// is still its own agent's (agentStep); and a review keeps that its owner
// answered it with a text, whatever it had stopped for
// (StepPrivate.Rejudged). With AnotherRound, a review
// stopped after its rounds of corrections gets one more: its blocking
// findings are corrected again, and that correction reviewed. What its
// owner decided is kept with the stop it answers (Record.decided).
func (r *Record) answerStep(ref string, a StepAnswer, now int64) (*koewire.PlanStep, error) {
	answer := a.Text
	if !r.holdsCopies() {
		return nil, r.notLaunched("answered")
	}
	s, err := r.ResolveStep(ref)
	if err != nil {
		return nil, err
	}
	if s.Stop == nil {
		return nil, stepConflict(s, "is not stopped: there is nothing to answer", texts.PlanErrorStepNotStopped(int(s.Number), s.Title))
	}
	answer = strings.TrimSpace(answer)
	if len([]rune(answer)) > maxStepBrief {
		return nil, refuseStep(s, "has an answer longer than "+itoa(maxStepBrief)+" characters", texts.PlanErrorAnswerTooLong(maxStepBrief))
	}
	stop, told := *s.Stop, r.stopTold(s)
	changed := r.approvalOf(s) == koewire.PlanApprovalChangedContract
	if a.AnotherRound {
		if stop.Reason != koewire.PlanStopReasonRounds || answer != "" {
			return nil, errStep(s, "is not asked for another round: `another_round`, without an answer, is for a review stopped after its rounds of corrections ("+
				"this one is stopped for: "+r.stopWords(s)+")")
		}
		r.decided(r.decidedOn(s, DecisionAnotherRound, ""), now)
		r.liftStop(s)
		r.setStepPrivate(s.ID, func(sp *StepPrivate) { sp.Round = true })
		return s, nil
	}
	if answer != "" {
		if refusal := r.textAnswer(TreeOf(&r.Plan), s); refusal != nil {
			return nil, refusal
		}
		r.decided(r.decidedOn(s, DecisionAnswered, answer), now)
		r.liftStop(s)
		s.Relaunched = nil
		r.setStepPrivate(s.ID, func(sp *StepPrivate) {
			sp.Reported, sp.Split, sp.Accepted, sp.Waived = false, false, false, false
			sp.Asked, sp.Answer = told, answer
			// The reviewer of a review is given what its owner says as
			// something to follow, whatever the step had stopped for: the
			// step keeps that for good.
			if s.Kind == koewire.PlanStepKindReview {
				sp.Rejudged = true
			}
		})
		return s, nil
	}
	if refusal := plainRefusal(s); refusal != nil {
		return nil, refusal
	}
	r.decided(r.decidedOn(s, DecisionLetGo, ""), now)
	r.liftStop(s)
	switch stop.Reason {
	case koewire.PlanStopReasonApproval:
		if changed {
			// The contract its owner changed is approved: frozen again.
			r.setStepPrivate(s.ID, func(sp *StepPrivate) { sp.Changed = false })
			r.freezeContract(s.ID)
			break
		}
		r.setStepPrivate(s.ID, func(sp *StepPrivate) { sp.Accepted = true })
	case koewire.PlanStopReasonRounds, koewire.PlanStopReasonOwnership:
		r.setStepPrivate(s.ID, func(sp *StepPrivate) { sp.Waived = true })
	case koewire.PlanStopReasonCutOff:
		s.Relaunched = nil
	case koewire.PlanStopReasonCannot:
		// Tried again, its owner having changed what stood in the way: its
		// next agent is told what stopped the one before it.
		r.setStepPrivate(s.ID, func(sp *StepPrivate) { sp.Asked, sp.Answer = told, "" })
	}
	return s, nil
}

// plainRefusal is why the stopped step s takes no answer without a text,
// nil when it takes one: a question of its agent is answered with a text
// or the step is skipped, since a fresh agent would only ask it again. A
// skipped step is stopped for what it left, whatever the reason, and that
// is tried again.
func plainRefusal(s *koewire.PlanStep) *rpc.Error {
	if s.Stop.Reason != koewire.PlanStopReasonQuestion || s.SkippedAt != nil {
		return nil
	}
	return refuseStep(s, "is stopped for a question of its agent, which an answer without a text leaves unanswered: answer it with a text, or skip it",
		texts.PlanErrorAnswerQuestionNeedsText(int(s.Number), s.Title))
}

// skipStep gives up the step ref names and every step it holds that is not
// done: the plan goes on without them. Those that had started may have
// left something uncommitted in their working copy (Leftovers). It returns
// the step and the ids of every step it skipped. It is one of the
// decisions of its owner the plan keeps (Record.decided).
func (r *Record) skipStep(ref string, now int64) (*koewire.PlanStep, []string, error) {
	if !r.holdsCopies() {
		return nil, nil, r.notLaunched("skipped")
	}
	s, err := r.ResolveStep(ref)
	if err != nil {
		return nil, nil, err
	}
	t := TreeOf(&r.Plan)
	if err := skipRefusal(t, s); err != nil {
		return nil, nil, err
	}
	decision := r.decidedOn(s, DecisionSkipped, "")
	var skipped []string
	var skip func(s *koewire.PlanStep)
	skip = func(s *koewire.PlanStep) {
		if stepSettled(s) {
			return
		}
		// What its own agent left is in its copy: of a step an agent does,
		// and of one its agent was still splitting.
		started := s.StartedAt != nil && t.agentStep(s)
		r.liftStop(s)
		s.SkippedAt = new(now)
		r.setStepPrivate(s.ID, func(sp *StepPrivate) { *sp = sp.cleared(); sp.Leftovers = started })
		skipped = append(skipped, s.ID)
		for _, k := range t.kids[s.ID] {
			skip(k)
		}
	}
	skip(s)
	if held := len(skipped) - 1; held > 0 {
		decision.Text = "with the " + countWords(int64(held), "step", "steps") + " it held that were not done"
	}
	r.decided(decision, now)
	return s, skipped, nil
}

// leftoversAside records that what the skipped step left in its working
// copy was set aside, or, with failure, that it could not be: the step,
// skipped as it is, stops for its owner, and its copy stays out of use
// until an answer tries again.
func (r *Record) leftoversAside(id string, failure *stopCause, now int64) error {
	s := r.Step(id)
	if s == nil || !r.stepPrivate(id).Leftovers {
		return errStepGone()
	}
	if failure != nil {
		if !r.holdsCopies() || s.Stop != nil {
			return errStepGone()
		}
		r.setStop(s, *failure, now)
		return nil
	}
	r.setStepPrivate(id, func(sp *StepPrivate) { sp.Leftovers = false })
	return nil
}
