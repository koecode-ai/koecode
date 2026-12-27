// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The review of a step and its corrections: the one loop of quality of a plan made of steps. It is not a
// state machine of its own but a rule that adds steps, so it reads in the
// plan as any other step does.
//
// A review step is a step of kind `review` that whoever plans puts inside
// the step whose work it judges, after that work. Its agent is a fresh one
// (role reviewer) that is told nothing of what the agents before it said:
// it judges what is in the working copy against the frozen contract of the
// nearest step that holds it, and closes with a verdict (finish_step with
// `verdict`): whether each criterion is met and what it was checked with,
// and its findings, each blocking, a note or preexisting. It writes
// nothing: whatever it left in its copy, committed or not, is discarded
// when it is closed (gitRestore to the commit it started at).
//
// A verdict with no blocking finding closes the review. One with blocking
// findings adds, in the same save that closes it, a correction (a `work`
// step, whose fresh agent is given the contract and those findings and
// nothing else) and a second review of that correction, right after it
// among its parent's steps. A review that still has blocking findings
// after maxCorrectionRounds corrections adds nothing more: it stops
// (`rounds`) for the plan's owner. Notes and preexisting findings are kept
// in the verdict and add nothing.

// maxCorrectionRounds is how many corrections follow a review step, each
// with its review: the review after the last one stops when it still has
// blocking findings.
const maxCorrectionRounds = 2

// maxFindings is the most findings of a verdict.
const maxFindings = 30

// StepVerdict is what the agent of a review step gives with finish_step:
// what it found of each criterion of the contract, named by its number in
// it, and its findings.
type StepVerdict struct {
	Criteria []CriterionVerdict
	Findings []koewire.PlanFinding
}

// CriterionVerdict is what a reviewer found of the criterion with that
// number of the contract, from 1. Met is nil when it did not say.
type CriterionVerdict struct {
	Criterion int
	Met       *bool
	Evidence  string
}

// findingKinds are the kinds of a finding.
var findingKinds = []koewire.PlanFindingKind{koewire.PlanFindingKindBlocking, koewire.PlanFindingKindNote, koewire.PlanFindingKindPreexisting}

// blockingFindings are the findings of the verdict v that ask for a
// correction; none of a step with no verdict.
func blockingFindings(v *koewire.PlanStepVerdict) []koewire.PlanFinding {
	var out []koewire.PlanFinding
	if v != nil {
		for _, f := range v.Findings {
			if f.Kind == koewire.PlanFindingKindBlocking {
				out = append(out, f)
			}
		}
	}
	return out
}

// ReviewLine is what the review step s found, in one line: whether it
// passed (it has no blocking finding), how many criteria of the contract it
// found met, how many findings it has of each kind, and where they are
// read. A review that is done with blocking findings and no correction of
// them says that the plan's owner took the work as it is: it was not
// corrected, and its status alone reads «done»; one whose correction has
// no review of its own says that (takenAsIs). It is the line of a review in plan_status and in get_plan's tree,
// so a review with findings does not read as a plain «done». "" for a step
// that is not a review, and for a review with no verdict in: one not
// judged yet, or one being judged again, whose verdict is the one before.
func (r *Record) ReviewLine(s *koewire.PlanStep) string {
	if s == nil || s.Kind != koewire.PlanStepKindReview || s.Verdict == nil || (s.FinishedAt == nil && !r.stepPrivate(s.ID).Reported) {
		return ""
	}
	met := 0
	for _, c := range s.Verdict.Criteria {
		if c.Met {
			met++
		}
	}
	found := findingCounts(s.Verdict)
	t := TreeOf(&r.Plan)
	result, notes := "passed", "notes"
	if found.Blocking > 0 {
		result = "not passed"
		if t.takenAsIs(s) {
			result = "not passed, and the plan's owner took the work as it is, with its blocking findings"
			if t.correctionOf(s) != nil {
				result = "not passed, and its correction has no review of its own, so it counts as taken with its blocking findings"
			}
		}
	}
	if found.Notes == 1 {
		notes = "note"
	}
	if r.reviewOutdated(t, s) {
		// What it judged is no longer the contract.
		result += ", against a contract that was changed since, so it covers nothing"
	}
	return fmt.Sprintf("%s: %d of %d criteria met; findings: %d blocking, %d %s, %d preexisting (get_plan with `step` %d gives the verdict in full)",
		result, met, len(s.Verdict.Criteria), found.Blocking, found.Notes, notes, found.Preexisting, s.Number)
}

// takenAsIs says the review step s was taken with its blocking findings: it
// is done with them and no review judged a correction of them. Either it
// has no correction, so the plan's owner let the work go on as it was, or
// the review the engine added with its correction is gone from the plan, so
// nothing says they were corrected: a review of a step that holds it
// judges another contract, and does not stand for it. The one reading of
// it: what the review says of itself (ReviewLine) and what keeps Koe from
// integrating the plan on its own (OwnIntegration).
func (t StepTree) takenAsIs(s *koewire.PlanStep) bool {
	return s.Kind == koewire.PlanStepKindReview && s.FinishedAt != nil && len(blockingFindings(s.Verdict)) > 0 &&
		(t.correctionOf(s) == nil || t.addedAfter(s, koewire.PlanStepKindReview) == nil)
}

// reviewOutdated says the verdict of the review step s judged a contract
// that is no longer the one of the step it judges: its owner changed it
// since (changeContract). What it found stays, marked so, and it covers
// nothing. A review judged by an engine that did not record what it judged
// is never taken for one.
func (r *Record) reviewOutdated(t StepTree, s *koewire.PlanStep) bool {
	was := r.stepPrivate(s.ID).Judged
	if s.Kind != koewire.PlanStepKindReview || was == "" {
		return false
	}
	judged := r.judgedStep(t, s)
	return judged == nil || r.stepPrivate(judged.ID).Frozen != was
}

// judgedStep is the step whose contract the review step s judges: the
// nearest step that holds it with a frozen contract, nil when none has.
func (r *Record) judgedStep(t StepTree, s *koewire.PlanStep) *koewire.PlanStep {
	for at := t.byID[parentOf(s)]; at != nil; at = t.byID[parentOf(at)] {
		if r.ContractFrozen(at.ID) && written(at.Contract) {
			return at
		}
	}
	return nil
}

// errVerdict is a verdict that is not taken: the step is not closed, and
// its agent goes on.
func errVerdict(why string) *rpc.Error {
	return rpc.New(koewire.RPCErrorCodeInvalidParams, "the step is not closed: "+why+". Keep working and call finish_step again.")
}

// reviewVerdict is the verdict in of the review step s as the plan keeps
// it, one entry per criterion of the contract it judges, in its order. It
// refuses one that is not whole: a criterion of the contract with no
// verdict, or judged twice; one that is not the contract's; a criterion
// without whether it is met or what it was checked with; a finding without
// its kind or its text; and a criterion that is not met with no blocking
// finding that says what to correct. The other way round nothing is asked:
// a blocking finding with every criterion met is taken, for it may be a
// real failure that no criterion of the contract covers, and it is
// corrected like any other. It gives too the fingerprint of the contract it
// judged, which the review keeps (StepPrivate.Judged).
func (r *Record) reviewVerdict(s *koewire.PlanStep, in *StepVerdict) (verdict *koewire.PlanStepVerdict, fingerprint string, err error) {
	judged := r.judgedStep(TreeOf(&r.Plan), s)
	if judged == nil {
		return nil, "", rpc.New(koewire.RPCErrorCodeConflict, "step "+StepName(s)+" has no frozen contract to judge against")
	}
	verdict, err = checkedVerdict(judged, in)
	return verdict, r.stepPrivate(judged.ID).Frozen, err
}

// checkedVerdict is the verdict in on the contract of the step judged, as
// the plan keeps it (reviewVerdict).
func checkedVerdict(judged *koewire.PlanStep, in *StepVerdict) (*koewire.PlanStepVerdict, error) {
	contract := "the contract of " + StepName(judged)
	n := len(judged.Contract.Criteria)
	if in == nil {
		return nil, errVerdict("yours is a review step and `verdict` is missing. Give it as {criteria: [{criterion, met, evidence}], " +
			"findings: [{kind, text}]}, with one entry of `criteria` per criterion of " + contract + ", by its number (1 to " + strconv.Itoa(n) + ")")
	}
	out := &koewire.PlanStepVerdict{Criteria: make([]koewire.PlanCriterionVerdict, n), Findings: []koewire.PlanFinding{}}
	judgedAt := make([]bool, n)
	unmet := false
	for _, c := range in.Criteria {
		number := strconv.Itoa(c.Criterion)
		evidence := strings.TrimSpace(c.Evidence)
		switch {
		case c.Criterion < 1 || c.Criterion > n:
			return nil, errVerdict("its verdict judges criterion " + number + ", and " + contract + " has " + strconv.Itoa(n) +
				": a verdict judges the criteria of the contract, each by its number in it, and no other")
		case judgedAt[c.Criterion-1]:
			return nil, errVerdict("its verdict judges criterion " + number + " twice")
		case c.Met == nil:
			return nil, errVerdict("criterion " + number + " of its verdict lacks `met`: true when the work meets it, false when it does not")
		case evidence == "":
			return nil, errVerdict("criterion " + number + " of its verdict lacks `evidence`: say what you checked it with, the command you ran " +
				"and what it said or what you read. A criterion you could not check is not met, and its evidence says why")
		case tooLong(evidence, maxStepText):
			return nil, errVerdict("the evidence of criterion " + number + " is longer than " + strconv.Itoa(maxStepText) + " characters: say it in fewer")
		}
		judgedAt[c.Criterion-1] = true
		out.Criteria[c.Criterion-1] = koewire.PlanCriterionVerdict{Met: *c.Met, Evidence: evidence}
		unmet = unmet || !*c.Met
	}
	var missing []string
	for i, done := range judgedAt {
		if !done {
			missing = append(missing, strconv.Itoa(i+1))
		}
	}
	if len(missing) > 0 {
		return nil, errVerdict("its verdict lacks criterion " + strings.Join(missing, ", ") + " of " + contract +
			": every criterion of the contract is judged, each with `met` and `evidence`")
	}
	if len(in.Findings) > maxFindings {
		return nil, errVerdict("its verdict has " + strconv.Itoa(len(in.Findings)) + " findings: up to " + strconv.Itoa(maxFindings) + ", those that matter")
	}
	blocking := false
	for i, f := range in.Findings {
		number := strconv.Itoa(i + 1)
		text := strings.TrimSpace(f.Text)
		switch {
		case !slices.Contains(findingKinds, f.Kind):
			return nil, errVerdict("finding " + number + " of its verdict lacks its `kind`: blocking (the contract is not met until it is corrected), " +
				"note (worth knowing, nothing to correct) or preexisting (it was there before this work)")
		case text == "":
			return nil, errVerdict("finding " + number + " of its verdict lacks its `text`: what is wrong and where")
		case tooLong(text, maxStepText):
			return nil, errVerdict("finding " + number + " is longer than " + strconv.Itoa(maxStepText) + " characters: say it in fewer")
		}
		out.Findings = append(out.Findings, koewire.PlanFinding{Kind: f.Kind, Text: text})
		blocking = blocking || f.Kind == koewire.PlanFindingKindBlocking
	}
	if unmet && !blocking {
		return nil, errVerdict("its verdict has a criterion that is not met and no `blocking` finding: say in one what must be corrected for it to be met, " +
			"which is what the agent that corrects it is given")
	}
	return out, nil
}

// correctionRound is how many corrections came before the review step s:
// 0 for one whoever planned put, 1 for the review of its correction.
func (t StepTree) correctionRound(s *koewire.PlanStep) int {
	round := 0
	for at := s; at != nil && at.ReviewID != nil && round < len(t.byID); at = t.byID[*at.ReviewID] {
		round++
	}
	return round
}

// reviewHold is why the review step s, whose agent closed it, does not go
// on by itself, nil when it does: it has blocking findings that the engine
// will not have corrected, because its rounds are spent or the plan has no
// room for more steps, and its owner has not let it go on with them nor
// asked for one more round (StepPrivate.Round).
func (r *Record) reviewHold(s *koewire.PlanStep) *stopCause {
	blocking := blockingFindings(s.Verdict)
	if s.Kind != koewire.PlanStepKindReview || len(blocking) == 0 || r.stepPrivate(s.ID).Waived {
		return nil
	}
	switch {
	case TreeOf(&r.Plan).correctionRound(s) >= maxCorrectionRounds && !r.stepPrivate(s.ID).Round:
		return new(stopRounds(s, blocking, false))
	case len(r.Plan.Steps)+2 > MaxSteps:
		return new(stopRounds(s, blocking, true))
	}
	return nil
}

// correction is the two steps the engine adds after a review with blocking
// findings: the step that corrects them and the review of that correction.
type correction struct {
	Fix, Review koewire.PlanStep
	Blocking    int
}

// addCorrection adds the correction of the blocking findings of the review
// step with that id and the review of that correction, right after it
// among the steps of its parent, which run in series: the correction waits
// for the review and its review for the correction, and whatever came
// after the review now comes after them. The steps that depended on the
// review depend on the review of its correction instead: what they waited
// for is a review that passes.
func (r *Record) addCorrection(id string, newID func() string) *correction {
	p := &r.Plan
	at := slices.IndexFunc(p.Steps, func(s koewire.PlanStep) bool { return s.ID == id })
	if at < 0 {
		return nil
	}
	review := p.Steps[at]
	next := nextNumber(p.Steps, func(s *koewire.PlanStep) int64 { return s.Number })
	added := koewire.PlanStep{
		ParentID: review.ParentID, Mode: koewire.PlanStepModeSerial, DependsOn: []string{}, Auto: true,
		ReviewID: new(review.ID), Template: review.Template,
	}
	fix, second := added, added
	fix.ID, fix.Number, fix.Kind = newID(), next, koewire.PlanStepKindWork
	// The title is the agents' text; title_text says it to a person in
	// their language.
	fix.Title = fmt.Sprintf("Correct what review #%d found", review.Number)
	fix.TitleText = new(texts.PlanStepCorrectionTitle(int(review.Number)))
	fix.Brief = new(fmt.Sprintf("Correct the blocking findings of review #%d, and nothing else.", review.Number))
	second.ID, second.Number, second.Kind = newID(), next+1, koewire.PlanStepKindReview
	second.Title = fmt.Sprintf("Review the correction of what #%d found", review.Number)
	second.TitleText = new(texts.PlanStepCorrectionReviewTitle(int(review.Number)))
	second.Brief = new(fmt.Sprintf("Judge the correction of the blocking findings of review #%d.", review.Number))
	// The correction runs on the agent and the model of the work it
	// corrects, and its review is done as the first one was (inheritAgent),
	// with checks scoped to the correction.
	built := TreeOf(p).builtBefore(&review)
	inheritAgent(&fix, built, &review)
	inheritAgent(&second, built, &review)
	second.Checkpoint = review.Checkpoint
	if review.CheckLevel != nil {
		second.CheckLevel = new(reviewCheck(review.CheckLevel, true))
	}
	p.Steps = slices.Insert(p.Steps, at+1, fix, second)
	for i := range p.Steps {
		s := &p.Steps[i]
		if s.ID == fix.ID || s.ID == second.ID {
			continue
		}
		for j, dep := range s.DependsOn {
			if dep == review.ID {
				s.DependsOn[j] = second.ID
			}
		}
	}
	return &correction{Fix: fix, Review: second, Blocking: len(blockingFindings(review.Verdict))}
}

// builtBefore is the step that last built what the review step judges,
// whose agent and model its correction runs on: the last work step before
// it among the steps of its block that was not skipped, and, when that
// step holds others and names no agent, the last such step inside it. A
// step an agent started keeps its agent when it splits, and is the one
// taken. For the review of a correction it is that correction. nil when
// the block has none: the correction takes the defaults.
func (t StepTree) builtBefore(review *koewire.PlanStep) *koewire.PlanStep {
	kids := t.kids[parentOf(review)]
	if at := slices.IndexFunc(kids, func(k *koewire.PlanStep) bool { return k.ID == review.ID }); at >= 0 {
		kids = kids[:at]
	}
	for depth := 0; depth < len(t.byID); depth++ {
		var last *koewire.PlanStep
		for _, k := range slices.Backward(kids) {
			if k.Kind != koewire.PlanStepKindContract && k.Kind != koewire.PlanStepKindReview && k.SkippedAt == nil {
				last = k
				break
			}
		}
		if last == nil || last.Agent != nil || len(t.kids[last.ID]) == 0 {
			return last
		}
		kids = t.kids[last.ID]
	}
	return nil
}

// unreviewed says the plan changed files of its repository that no
// review covers (Plan.unreviewed, derived when the plan is sent and never
// saved): a step an agent did left commits in a working copy that is
// delivered, and no review step after it, in its own step or in one that
// holds it, judges them. A review covers what comes before it when it is
// not skipped and, once done, has no blocking finding: one still to run
// covers it while the plan can still run it, and one its owner took with
// blocking findings covers nothing. The engine stops nobody for it: it is
// a mark for whoever integrates the plan, who is told which steps they are
// (UnreviewedLine).
func (r *Record) unreviewed() bool { return len(r.unreviewedSteps()) > 0 }

// unreviewedSteps are the steps of the plan whose changes no review
// covers, in plan order: the one reading of what makes a plan unreviewed.
func (r *Record) unreviewedSteps() []*koewire.PlanStep {
	p := &r.Plan
	t := TreeOf(p)
	var out []*koewire.PlanStep
	for i := range p.Steps {
		if s := &p.Steps[i]; r.leftChanges(t, s) && !r.reviewedAfter(t, s, p.Status != koewire.PlanStatusAborted) {
			out = append(out, s)
		}
	}
	return out
}

// leftChanges says the step s left changes that are delivered: an agent did
// it and left commits in its working copy, which is not the copy of a step
// that was skipped, never delivered. A review step leaves none.
func (r *Record) leftChanges(t StepTree, s *koewire.PlanStep) bool {
	if s.Kind == koewire.PlanStepKindReview || s.StartCommit == nil || s.EndCommit == nil || *s.StartCommit == *s.EndCommit {
		return false
	}
	holder := t.byID[copyUnit(&r.Plan, t, s)]
	return holder == nil || holder.SkippedAt == nil
}

// unreviewedNames names the steps whose changes no review covers
// (stepsNamed); "" when a review covers every change of the plan.
func (r *Record) unreviewedNames() string { return stepsNamed(r.unreviewedSteps()) }

// stepsNamed names steps as «#2 «Build», #4 «After»», the first
// maxStepsNamed of them and how many more; "" for none.
func stepsNamed(steps []*koewire.PlanStep) string {
	named, more := firstOf(steps, maxStepsNamed)
	if len(named) == 0 {
		return ""
	}
	names := make([]string, len(named))
	for i, s := range named {
		names[i] = shortStepName(s)
	}
	out := strings.Join(names, ", ")
	if more > 0 {
		out += " and " + countWords(int64(more), "more step", "more steps")
	}
	return out
}

// noReviewCovers says no review covers what the steps named changed.
func noReviewCovers(names string) string {
	return "no review covers what " + names + " changed in its repository"
}

// UnreviewedLine says the plan is unreviewed and which of its steps
// changed files that no review covers, "" when it is not: the one wording
// of the mark, for plan_status, get_plan, the plan's document, the notice
// of the plan's end and what integrate_plan answers before it integrates.
func (r *Record) UnreviewedLine() string {
	names := r.unreviewedNames()
	if names == "" {
		return ""
	}
	return "Unreviewed: " + noReviewCovers(names) + "."
}

// acceptToIntegrate says how an unreviewed plan is integrated: only once
// whoever asks accepts what no review covers.
const acceptToIntegrate = "integrate_plan integrates nothing of it until whoever asks accepts that: tell the user which changes no review " +
	"covers, and call it with `accept_unreviewed` when they agree."

// unreviewedNotice is what whoever is to integrate the unreviewed plan is
// told before anything is integrated: which steps changed files that no
// review covers, and how it is integrated all the same. "" when a review
// covers every change of the plan.
func (r *Record) unreviewedNotice() string {
	line := r.UnreviewedLine()
	if line == "" {
		return ""
	}
	return line + " " + acceptToIntegrate
}

// notIntegrated is the refusal to integrate the unreviewed plan, which is
// left as it was: for whoever reads the tools, its notice
// (unreviewedNotice), with the tool that accepts it; for a person in a
// client, the same steps (unreviewedSteps), each by its number and title:
// the first maxStepsNamed of them and how many more, as the tools are
// told. Plan.unreviewed_steps gives the id of every one.
func (r *Record) notIntegrated() *rpc.Error {
	named, more := firstOf(r.unreviewedSteps(), maxStepsNamed)
	refs := make([]koewire.Text, len(named), len(named)+1)
	for i, s := range named {
		refs[i] = texts.PlanStepRef(int(s.Number), s.Title)
	}
	return rpc.Fail(koewire.RPCErrorCodeConflict, "plan "+itoa(r.Plan.Number)+" was not integrated. "+r.unreviewedNotice(),
		texts.PlanErrorUnreviewed(andMore(refs, more)))
}

// acceptedUnreviewed keeps, among what was decided of the plan, that by,
// who integrates it (nil: whoever called did not say who they are),
// accepted the changes of it that no review covers, as they are now. It is
// said once of each who accepted them: an integration that stopped and is
// asked again by the same accepts the same.
func (r *Record) acceptedUnreviewed(by *Decider, now int64) {
	names := r.unreviewedNames()
	if slices.ContainsFunc(r.Decisions, func(d Decision) bool {
		return d.Kind == DecisionAcceptedUnreviewed && d.Text == names && sameDecider(d.By, by)
	}) {
		return
	}
	r.decided(Decision{Kind: DecisionAcceptedUnreviewed, Text: names, By: by}, now)
}

// reviewedAfter says a review step covers the work of s: one after it
// among the steps of its parent, or after a step that holds it among
// those of that step's parent; and, for what the agent of s did itself
// before it split it, one among the steps s holds, which all come after
// that work and whose range of changes has it (StepPrivate.Base). pending
// says a review still to run counts (covering).
func (r *Record) reviewedAfter(t StepTree, s *koewire.PlanStep, pending bool) bool {
	covers := r.covering(t, pending)
	return slices.ContainsFunc(t.kids[s.ID], covers) || t.reviewAfter(s, covers) != nil
}

// covering is what says a step is a review that covers the work before it:
// one that was not skipped and, once done, has no blocking finding and
// judged the contract as it still is (reviewOutdated). pending says a
// review still to run counts.
func (r *Record) covering(t StepTree, pending bool) func(*koewire.PlanStep) bool {
	return func(k *koewire.PlanStep) bool {
		switch {
		case k.Kind != koewire.PlanStepKindReview || k.SkippedAt != nil:
			return false
		case k.FinishedAt == nil:
			return pending
		}
		return len(blockingFindings(k.Verdict)) == 0 && !r.reviewOutdated(t, k)
	}
}

// reviewLaunchIssue is why the review steps of the plan p cannot be run as
// they are, nil when they can: a review step judges the contract of a step
// that holds it, after the work and after that contract is written, and
// with all that work in its copy: not from inside one of the steps of a
// parallel step when the contract is of a step that holds them all, whose
// other steps would still be at work, each in its own copy.
func reviewLaunchIssue(p *koewire.Plan, t StepTree) *stepFault {
	place := make(map[string]int, len(p.Steps))
	for i := range p.Steps {
		place[p.Steps[i].ID] = i
	}
	for i := range p.Steps {
		s := &p.Steps[i]
		if s.Kind != koewire.PlanStepKindReview {
			continue
		}
		parent := t.byID[parentOf(s)]
		if parent != nil && parent.Mode == koewire.PlanStepModeParallel {
			return fault(s, "is a review step among steps that run in parallel, which would start with nothing to judge: put it in a serial step, after them")
		}
		holder := t.contractOver(s)
		if holder == nil {
			return fault(s, "is a review step and no step that holds it has a contract, which is what a review judges against: put it inside "+
				"the step whose work it reviews, and give that step its contract or a contract step")
		}
		for at := parent; at != holder; at = t.byID[parentOf(at)] {
			if up := t.byID[parentOf(at)]; up.Mode == koewire.PlanStepModeParallel {
				return fault(s, "is a review step inside "+StepName(at)+", which runs in parallel with other steps of "+StepName(up)+
					", and it judges the contract of "+StepName(holder)+", which holds them all: it would judge while they are still at work, "+
					"and without their work in its copy. Put it after those steps, where they are all delivered, or give "+StepName(at)+
					" a contract of its own")
			}
		}
		if writers := t.contractStepsIn(holder.ID); len(writers) > 0 && place[writers[0].ID] > place[s.ID] {
			return fault(s, "is a review step before "+StepName(writers[0])+", which writes the contract it judges: put it after the work, at the end of "+StepName(holder))
		}
	}
	return nil
}

// ReviewBrief is what the agent of a review step is told of what it
// judges: the step whose contract it is, what that step was asked and what
// its steps leave, the criteria, and the commit its work started from,
// which the step recorded when it started, with its own agent or with the
// first of its steps: so the changes since it are all of the step's,
// whatever order its steps ran in, and what its own agent did before it
// split it too. It is given nothing of what the agents of those steps said.
type ReviewBrief struct {
	Number      int64
	Title       string
	Brief       string
	Deliverable string
	// OwnWork: an agent of its own did part of its work itself and then
	// split the rest into steps, and that part is judged too.
	OwnWork bool
	// Steps are the steps of it that did its work before the review, with
	// what each leaves done: what the review judges.
	Steps    []ReviewedStep
	Criteria []koewire.PlanCriterion
	// Base is the commit its work started from, before anything of it was
	// done (StepPrivate.Base).
	Base string
	// Earlier is the review whose correction this one judges; nil in a
	// first review.
	Earlier *EarlierReview
	// Check is which of the project's checks it runs (stepCheck).
	Check koewire.PlanCheckLevel
}

// ReviewedStep is a step whose work a review judges.
type ReviewedStep struct {
	Number      int64
	Title       string
	Deliverable string
	Skipped     bool
	// Split: its agent did part of it and split the rest into the steps
	// listed after it.
	Split bool
}

// EarlierReview is the review before a review of a correction: its
// blocking findings, the criteria it found not met, by their number, and
// the commit already judged, so intervening changes are included.
type EarlierReview struct {
	Number   int64
	Blocking []koewire.PlanFinding
	Unmet    []int
	Base     string
	Skipped  bool
}

// reviewBrief is what the agent of the review step s is told of what it
// judges; nil when no step that holds it has a frozen contract.
func (r *Record) reviewBrief(t StepTree, s *koewire.PlanStep) *ReviewBrief {
	judged := r.judgedStep(t, s)
	if judged == nil {
		return nil
	}
	out := &ReviewBrief{
		Number: judged.Number, Title: judged.Title, Brief: deref(judged.Brief), Deliverable: deref(judged.Deliverable),
		Criteria: judged.Contract.Criteria, Base: r.stepPrivate(judged.ID).Base,
		OwnWork: judged.StartCommit != nil, Check: stepCheck(s),
	}
	// The steps before the review that an agent did, in plan order: those
	// after it have not run, and it does not judge them. A step its agent
	// split is one of them, for what that agent did itself, and so are the
	// steps it split into.
	reached := false
	var walk func(parent string)
	walk = func(parent string) {
		for _, k := range t.kids[parent] {
			if reached = reached || k.ID == s.ID; reached {
				return
			}
			split := len(t.kids[k.ID]) > 0
			if k.Kind == koewire.PlanStepKindWork && (!split || k.StartCommit != nil) {
				out.Steps = append(out.Steps, ReviewedStep{
					Number: k.Number, Title: k.Title, Deliverable: deref(k.Deliverable), Skipped: k.SkippedAt != nil, Split: split,
				})
			}
			walk(k.ID)
		}
	}
	walk(judged.ID)
	if earlier := t.byID[deref(s.ReviewID)]; earlier != nil {
		e := &EarlierReview{Number: earlier.Number, Blocking: blockingFindings(earlier.Verdict)}
		if earlier.Verdict != nil {
			for i, c := range earlier.Verdict.Criteria {
				if !c.Met {
					e.Unmet = append(e.Unmet, i+1)
				}
			}
		}
		if fix := t.correctionOf(earlier); fix != nil {
			e.Skipped = fix.SkippedAt != nil
			e.Base = deref(earlier.EndCommit)
			if e.Base == "" {
				e.Base = deref(fix.StartCommit)
			}
		}
		out.Earlier = e
	}
	return out
}

// correctionOf is the step that corrects the blocking findings of review.
func (t StepTree) correctionOf(review *koewire.PlanStep) *koewire.PlanStep {
	return t.addedAfter(review, koewire.PlanStepKindWork)
}

// addedAfter is the step of that kind the engine added after review for its
// blocking findings (addCorrection): their correction (work) or the review
// of that correction. nil when the plan has none.
func (t StepTree) addedAfter(review *koewire.PlanStep, kind koewire.PlanStepKind) *koewire.PlanStep {
	for _, k := range t.kids[parentOf(review)] {
		if k.Kind == kind && deref(k.ReviewID) == review.ID {
			return k
		}
	}
	return nil
}

// CorrectionBrief is what the agent of a correction is told: the review
// whose blocking findings it corrects, the step they are of, and those
// findings. With the contracts it works under, it is all it is given.
type CorrectionBrief struct {
	Review   int64
	Of       string
	Blocking []koewire.PlanFinding
	// Check is which of the project's checks the review of the correction
	// runs: the level of the review it corrects, as a correction's.
	Check koewire.PlanCheckLevel
}

// correctionBrief is what the agent of the step s is told when the engine
// added it to correct a review; nil for any other step.
func (r *Record) correctionBrief(t StepTree, s *koewire.PlanStep) *CorrectionBrief {
	review := t.byID[deref(s.ReviewID)]
	if s.Kind != koewire.PlanStepKindWork || review == nil {
		return nil
	}
	out := &CorrectionBrief{Review: review.Number, Blocking: blockingFindings(review.Verdict), Check: reviewCheck(review.CheckLevel, true)}
	if judged := r.judgedStep(t, review); judged != nil {
		out.Of = StepName(judged)
	}
	return out
}

// findingLines are findings as a brief lists them.
func findingLines(findings []koewire.PlanFinding) string {
	lines := make([]string, len(findings))
	for i, f := range findings {
		lines[i] = strconv.Itoa(i+1) + ". " + f.Text
	}
	return strings.Join(lines, "\n")
}
