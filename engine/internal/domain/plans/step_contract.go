// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// The contract of a step: a
// short list of criteria, each with how it is checked, that the work of
// the step is judged against. Whoever plans gives it written, or puts a
// contract step inside the step: its agent writes it (finish_step with
// `contract`) and, being a checkpoint, it waits for the plan's owner, who
// approves it (answer_step without a text) or sends it back with a reason
// (answer_step with one, which a fresh agent of the contract step gets).
//
// A contract is frozen from the moment the plan runs against it: when the
// plan is launched, one given written; when its contract step is done, one
// an agent wrote. The step then keeps its fingerprint (StepPrivate.Frozen),
// and no save changes it, whoever makes it: Store.Update refuses it
// (frozenKept), which is the one place that decides so. The steps the step
// holds are given it in their brief.

// contractIssue is what is wrong with the contract c, as errStep words it,
// "" when nothing: its criteria within their limits, each with what must
// hold and how it is checked.
func contractIssue(c *koewire.PlanContract) string {
	if c == nil {
		return ""
	}
	if len(c.Criteria) > maxCriteria {
		return "has a contract of " + strconv.Itoa(len(c.Criteria)) + " criteria: up to " + strconv.Itoa(maxCriteria)
	}
	for i, cr := range c.Criteria {
		n := strconv.Itoa(i + 1)
		if strings.TrimSpace(cr.Text) == "" || strings.TrimSpace(cr.Check) == "" {
			return "has criterion " + n + " without its `text` or its `check`: a criterion says what must hold and how it is checked"
		}
		for _, f := range []struct{ what, text string }{{"the text", cr.Text}, {"the check", cr.Check}} {
			if tooLong(f.text, maxStepText) {
				return "has " + f.what + " of criterion " + n + " of " + strconv.Itoa(len([]rune(f.text))) + " characters: up to " + strconv.Itoa(maxStepText)
			}
		}
	}
	return ""
}

// written says the contract has its criteria: it is not one still to write.
func written(c *koewire.PlanContract) bool { return c != nil && len(c.Criteria) > 0 }

// ContractFingerprint is the fingerprint of a contract: the SHA-256 of its
// criteria, in order, as JSON. It is what a step keeps of its frozen
// contract (StepPrivate.Frozen) and a review of the one it judged
// (StepPrivate.Judged).
func ContractFingerprint(c *koewire.PlanContract) string {
	if c == nil {
		return ""
	}
	data, err := json.Marshal(c.Criteria)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ContractFrozen says the contract of the step with that id is frozen.
func (r *Record) ContractFrozen(id string) bool { return r.stepPrivate(id).Frozen != "" }

// freezeContract freezes the contract of the step with that id, when it has
// one written.
func (r *Record) freezeContract(id string) {
	if s := r.Step(id); s != nil && written(s.Contract) {
		r.setStepPrivate(id, func(sp *StepPrivate) { sp.Frozen = ContractFingerprint(s.Contract) })
	}
}

// freezeWritten freezes every contract the plan was launched with written:
// from now it runs against them.
func (r *Record) freezeWritten() {
	for i := range r.Plan.Steps {
		r.freezeContract(r.Plan.Steps[i].ID)
	}
}

// frozenKept is the one rule of a frozen contract: no save changes it. It
// refuses after when a contract frozen in before is not there with the same
// criteria and the same fingerprint, whoever made the change. Two things
// are not a change of it: the contract its owner changed on purpose, which
// is not frozen and says so until it is approved again (changeContract),
// and the one of a step that is removed before it started, which nothing
// was built or judged against.
func frozenKept(before, after *Record) error {
	for id, private := range before.StepsPrivate {
		if private.Frozen == "" {
			continue
		}
		s, now := after.Step(id), after.stepPrivate(id)
		switch was := before.Step(id); {
		case s != nil && now.Frozen == private.Frozen && ContractFingerprint(s.Contract) == private.Frozen:
			continue
		case s != nil && now.Frozen == "" && now.Changed:
			continue
		case s == nil && was != nil && stepProgress(was) == "":
			continue
		}
		name := "a step of plan " + itoa(before.Plan.Number)
		if was := before.Step(id); was != nil {
			name = "step " + StepName(was)
		}
		return rpc.New(koewire.RPCErrorCodeConflict, "the contract of "+name+" is frozen: it was approved, the plan runs against it and nothing changes it")
	}
	return nil
}

// contractStepsIn are the contract steps the step with id parent holds.
func (t StepTree) contractStepsIn(parent string) []*koewire.PlanStep {
	var out []*koewire.PlanStep
	for _, k := range t.kids[parent] {
		if k.Kind == koewire.PlanStepKindContract {
			out = append(out, k)
		}
	}
	return out
}

// contractInHand is the contract step that has the contract of the step s
// in hand: the one of its contract steps that started and is not settled,
// whose agent is writing it or whose owner has not approved yet what it
// wrote. nil when s has none: its contract was given written, is frozen,
// or its contract step has not started.
func (t StepTree) contractInHand(s *koewire.PlanStep) *koewire.PlanStep {
	for _, w := range t.contractStepsIn(s.ID) {
		if w.StartedAt != nil && !stepSettled(w) {
			return w
		}
	}
	return nil
}

// contractInHandIssue refuses a change of the contract of the step s while
// its contract step w has it in hand (contractInHand): it is not frozen,
// so there is nothing to unfreeze, and its step started, so update_step
// does not reach it. It is changed through that step, and how depends on
// where that step is: stopped for the approval of what it wrote, its owner
// answers it with what to change and a fresh agent writes it again, or
// approves it without a text; still at work, there is no stop to answer
// until it has written it; and stopped for anything else, an answer
// without a text approves nothing, it only tries again what stopped it.
func (r *Record) contractInHandIssue(s, w *koewire.PlanStep) *rpc.Error {
	number := "#" + itoa(w.Number)
	withText := "with a text that says what to change (answer_step with `answer`), and a fresh agent writes it again and waits for your " +
		"approval once more"
	var how string
	switch {
	case w.Stop == nil:
		how = "is writing it, and has no stop to answer yet. It is changed through that step: once it has written it, it stops for your " +
			"approval, and you answer " + number + " then " + withText + ", or without a text to approve it as it is"
	case w.Stop.Reason == koewire.PlanStopReasonApproval:
		how = "wrote it and waits for your approval. It is changed through that step: answer " + number + " " + withText +
			"; an answer without a text approves it as it is"
	default:
		how = "is stopped (" + r.stopWords(w) + ") and has not had it approved. It is changed through that step: answer " + number + " " + withText
		if plainRefusal(w) == nil {
			how += "; an answer without a text approves nothing here: what stopped that step is tried again"
		}
	}
	return stepNotEditable(s, "has a contract that is not frozen yet: its contract step "+StepName(w)+" "+how)
}

// stepFault is why a plan made of steps cannot be run as it is: the step
// that keeps it from running, and what is wrong with it. Whoever refuses
// for it says it in its own words: a launch and a change of a launched
// plan (refusal), and a change that would leave the plan so once an agent
// plans again (plannedAgainIssue).
type stepFault struct {
	step *koewire.PlanStep
	why  string
}

// fault is the fault of the step s, which is why.
func fault(s *koewire.PlanStep, why string) *stepFault { return &stepFault{step: s, why: why} }

// told is the fault as a refusal tells it: the step and what is wrong
// with it.
func (f *stepFault) told() string { return StepName(f.step) + " " + f.why }

// refusal is the refusal of a launch of the plan p for the fault, or of a
// change of p once it was launched (stepsRunIssue).
func (f *stepFault) refusal(p *koewire.Plan) *rpc.Error {
	what := " cannot be started: step "
	if p.Status != koewire.PlanStatusDrafting {
		what = " cannot run with that change: step "
	}
	return rpc.New(koewire.RPCErrorCodeInvalidParams, "plan "+itoa(p.Number)+what+f.told())
}

// contractLaunchIssue is why the contracts of the plan p cannot be run as
// they are, nil when they can: a contract is given written or has one
// contract step that writes it, among steps that run in series, so that
// the steps after it wait for it, and before the work of the step it is
// the contract of, which would be done before the contract was written:
// under none, and judged against one written after it. A step that started
// before the contract step was put, such as the planner that added it, is
// not that work. A contract with its criteria and a
// contract step that has not started are one too many: whoever planned
// wrote what that step was to write. Once the contract step started, the
// criteria its step has are the ones its agent wrote: they wait for their
// approval, are being written again, or are frozen, and none of that keeps
// the plan from being changed.
func contractLaunchIssue(p *koewire.Plan, t StepTree) *stepFault {
	for i := range p.Steps {
		s := &p.Steps[i]
		writers := t.contractStepsIn(s.ID)
		switch {
		case len(writers) > 1:
			return fault(s, "holds "+strconv.Itoa(len(writers))+" contract steps ("+StepName(writers[0])+", "+StepName(writers[1])+
				"…): a step has one contract, written by one of them")
		case len(writers) == 1 && s.Mode == koewire.PlanStepModeParallel:
			return fault(writers[0], "is a contract step among steps that run in parallel, which would start without the contract: "+
				"put them in a serial step, after it")
		case len(writers) == 1 && written(s.Contract) && stepProgress(writers[0]) == "":
			return fault(writers[0], "is a contract step, and "+StepName(s)+", whose contract it writes, already has it written: "+
				"remove its criteria, or the contract step")
		case len(writers) == 1 && stepProgress(writers[0]) == "" && t.workBefore(writers[0]) != nil:
			return fault(writers[0], "is a contract step after "+StepName(t.workBefore(writers[0]))+", which would be done before the contract is written: "+
				"a contract step goes before the work of "+StepName(s)+", whose contract it writes")
		case len(writers) == 0 && s.Contract != nil && !written(s.Contract):
			return fault(s, "has a contract with no criteria and no contract step to write them: give its criteria, or put a contract step inside it")
		}
	}
	return nil
}

// workBefore is the first step that has not started of those that come
// before the step s in the step that holds it, which would be done before
// s; nil when none. A review step is not work: one before the contract
// step of what it judges has its own refusal (reviewLaunchIssue).
func (t StepTree) workBefore(s *koewire.PlanStep) *koewire.PlanStep {
	for _, k := range t.kids[parentOf(s)] {
		switch {
		case k.ID == s.ID:
			return nil
		case k.Kind != koewire.PlanStepKindReview && stepProgress(k) == "":
			return k
		}
	}
	return nil
}

// proposeContract takes the contract the agent of the contract step s
// wrote, for the step that holds it: it is that step's contract from now,
// not frozen until s is done.
func (r *Record) proposeContract(s *koewire.PlanStep, c *koewire.PlanContract) error {
	holder := r.Step(parentOf(s))
	if holder == nil {
		return errStepGone()
	}
	if !written(c) {
		return rpc.New(koewire.RPCErrorCodeInvalidParams, "the step is not closed: yours is a contract step and `contract` is missing. "+
			"Give the criteria of "+StepName(holder)+" in `contract`: {criteria: [{text, check}]}, each with what must hold (`text`) and how it is "+
			"checked (`check`). Keep working and call finish_step again.")
	}
	c = cleanContract(c)
	if why := contractIssue(c); why != "" {
		return rpc.New(koewire.RPCErrorCodeInvalidParams, "the step is not closed: step "+StepName(holder)+" "+why+
			". Keep working and call finish_step again.")
	}
	holder.Contract = c
	return nil
}

// maxCriterionTold is the most characters of a criterion, or of a finding,
// in the stop that tells them to the plan's owner; get_plan gives each
// whole.
const maxCriterionTold = 120

// contractWritten is the step whose contract the contract step s wrote,
// which that step has now; nil for a step of another kind, and while that
// contract is not written.
func (r *Record) contractWritten(s *koewire.PlanStep) *koewire.PlanStep {
	if s.Kind != koewire.PlanStepKindContract {
		return nil
	}
	if holder := r.Step(parentOf(s)); holder != nil && written(holder.Contract) {
		return holder
	}
	return nil
}

// approvalStop is what stops the step s for what it waits for the approval
// of (approvalOf): the contract its owner changed, the contract a contract
// step wrote for the step that holds it, or that it is a checkpoint.
func (r *Record) approvalStop(s *koewire.PlanStep) stopCause {
	switch r.approvalOf(s) {
	case koewire.PlanApprovalChangedContract:
		return stopContractChanged(s)
	case koewire.PlanApprovalContract:
		return stopContractWritten(r.contractWritten(s))
	}
	return stopCheckpoint()
}

// toldInOneLine are the n texts a stop tells its owner in one line, each
// with its number and cut to maxCriterionTold: «1) …; 2) …».
func toldInOneLine(n int, text func(i int) string) string {
	told := make([]string, n)
	for i := range told {
		told[i] = strconv.Itoa(i+1) + ") " + oneLine(text(i), maxCriterionTold)
	}
	return strings.Join(told, "; ")
}

// StepContract is a frozen contract an agent is given: that of its own
// step or of a step that holds it.
type StepContract struct {
	Number   int64
	Title    string
	Criteria []koewire.PlanCriterion
}

// contractsOver are the frozen contracts the agent of s works under: that
// of every step that holds it, the outermost first, and its own.
func (r *Record) contractsOver(t StepTree, s *koewire.PlanStep) []StepContract {
	var out []StepContract
	for at := s; at != nil; at = t.byID[parentOf(at)] {
		if r.ContractFrozen(at.ID) && written(at.Contract) {
			out = append([]StepContract{{Number: at.Number, Title: at.Title, Criteria: at.Contract.Criteria}}, out...)
		}
	}
	return out
}

// ContractToWrite is what the agent of a contract step is told of the step
// whose contract it writes.
type ContractToWrite struct {
	Number      int64
	Title       string
	Brief       string
	Deliverable string
	// Steps names the other steps it holds, in order.
	Steps []string
	// Draft is the contract an agent before it wrote, which the plan's
	// owner sent back.
	Draft []koewire.PlanCriterion
}

// contractToWrite is what the agent of the contract step s is told of the
// step that holds it; nil for a step of another kind.
func (r *Record) contractToWrite(t StepTree, s *koewire.PlanStep) *ContractToWrite {
	holder := t.byID[parentOf(s)]
	if s.Kind != koewire.PlanStepKindContract || holder == nil {
		return nil
	}
	out := &ContractToWrite{Number: holder.Number, Title: holder.Title, Brief: deref(holder.Brief), Deliverable: deref(holder.Deliverable)}
	for _, k := range t.kids[holder.ID] {
		if k.ID != s.ID {
			out.Steps = append(out.Steps, StepName(k))
		}
	}
	if holder.Contract != nil {
		out.Draft = holder.Contract.Criteria
	}
	return out
}

// criteriaLines are a contract's criteria as they are listed, each with
// how it is checked: told gives each text, as it was written for the brief
// of an agent that works to them (asWritten) and quoted in the plan's
// document (docQuote); its second argument is where a line under them
// starts.
func criteriaLines(criteria []koewire.PlanCriterion, told func(text, indent string) string) string {
	lines := make([]string, len(criteria))
	for i, c := range criteria {
		lines[i] = strconv.Itoa(i+1) + ". " + told(c.Text, "   ") + "\n   Checked by: " + told(c.Check, "   ")
	}
	return strings.Join(lines, "\n")
}

// asWritten is a text as it was written.
func asWritten(text, _ string) string { return text }
