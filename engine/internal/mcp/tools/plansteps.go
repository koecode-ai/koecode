// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// The tools of the plans made of steps: create_plan with `steps`,
// add_steps, update_step and remove_step write a plan's tree, and get_plan
// reads it, whole as an outline or one step in full. They are the only way
// to write one: the protocol gives the clients none. Once the plan is
// launched, answer_step and skip_step are its owner's decisions on a
// stopped step, and finish_step (agents.go) the report of a step's agent.

// stepsShape is what `steps` must be.
const stepsShape = toolFailure("`steps` must be an array of {title, brief?, deliverable?, kind?, mode?, depends_on?, agent?, model?, " +
	"checkpoint?, check_level?, planner?, workspace?, paths?, contract?, template?, steps?}")

// contractShape is what `contract` must be.
const contractShape = toolFailure("`contract` must be {criteria: [{text, check}]}")

// objectList is raw as the list of objects an argument gives: none when
// it is missing, and false when it is not an array of objects.
func objectList(raw any) ([]Args, bool) {
	if raw == nil {
		return nil, true
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]Args, len(list))
	for i, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, false
		}
		out[i] = entry
	}
	return out, true
}

// stepsArg is `steps`: the steps to add, each with those it holds.
func stepsArg(raw any) ([]plans.StepInput, error) {
	items, ok := objectList(raw)
	if !ok || raw == nil {
		return nil, stepsShape
	}
	out := make([]plans.StepInput, 0, len(items))
	for _, a := range items {
		in := plans.StepInput{
			Title: a.str("title"), Brief: a.str("brief"), Deliverable: a.str("deliverable"),
			Kind: koewire.PlanStepKind(a.str("kind")), Mode: koewire.PlanStepMode(a.str("mode")),
			DependsOn: refList(a["depends_on"]), Agent: a.str("agent"), Model: a.str("model"),
			Planner: a.flag("planner"), Workspace: a.flag("workspace"), Paths: a.strs("paths"), Template: a.str("template"),
			CheckLevel: koewire.PlanCheckLevel(a.str("check_level")),
		}
		if b, ok := a.boolOK("checkpoint"); ok {
			in.Checkpoint = &b
		}
		if raw := a["contract"]; raw != nil {
			c, err := contractArg(raw)
			if err != nil {
				return nil, err
			}
			in.Contract = c
		}
		if raw := a["steps"]; raw != nil {
			kids, err := stepsArg(raw)
			if err != nil {
				return nil, err
			}
			in.Steps = kids
		}
		out = append(out, in)
	}
	return out, nil
}

// verdictShape is what `verdict` must be.
const verdictShape = toolFailure("`verdict` must be {criteria: [{criterion, met, evidence}], findings: [{kind, text}]}")

// verdictArg is `verdict`: what a reviewer found of each criterion, named
// by its number in the contract, and its findings. What it lacks is the
// run service's to say (plans.StepVerdict): a criterion without `met`
// keeps none, and one without a number is none of the contract's.
func verdictArg(raw any) (*plans.StepVerdict, error) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, verdictShape
	}
	criteria, ok := objectList(obj["criteria"])
	if !ok {
		return nil, verdictShape
	}
	findings, ok := objectList(obj["findings"])
	if !ok {
		return nil, verdictShape
	}
	v := &plans.StepVerdict{}
	for _, c := range criteria {
		entry := plans.CriterionVerdict{Evidence: c.str("evidence")}
		if n, ok := c.integer("criterion"); ok {
			entry.Criterion = int(n)
		}
		if met, ok := c.boolOK("met"); ok {
			entry.Met = &met
		}
		v.Criteria = append(v.Criteria, entry)
	}
	for _, f := range findings {
		v.Findings = append(v.Findings, koewire.PlanFinding{Kind: koewire.PlanFindingKind(f.str("kind")), Text: f.str("text")})
	}
	return v, nil
}

// contractArg is `contract`: its criteria, none when it is still to write.
func contractArg(raw any) (*koewire.PlanContract, error) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, contractShape
	}
	c := &koewire.PlanContract{Criteria: []koewire.PlanCriterion{}}
	criteria, ok := objectList(obj["criteria"])
	if !ok {
		return nil, contractShape
	}
	for _, cr := range criteria {
		c.Criteria = append(c.Criteria, koewire.PlanCriterion{Text: cr.str("text"), Check: cr.str("check")})
	}
	return c, nil
}

// addSteps is add_steps. Who calls decides what it is: from whoever plans
// it adds steps to the plan, anywhere while it is being defined and where
// nothing has started once it is stopped; from the agent of a step it adds
// them where that agent is (plans.RunService.GrowSteps). The agent is the
// caller's live job, by ancestry, never what the call says. An agent is
// answered with every step its step has added so far too
// (`added_by_your_step`): a call sent again adds its steps again, and the
// repetition is read there.
func (t *Tools) addSteps(pc *planCall) (map[string]any, error) {
	in, err := stepsArg(pc.args["steps"])
	if err != nil {
		return nil, err
	}
	parent, before := planRef(pc.args["parent"]), planRef(pc.args["before"])
	var rec plans.Record
	var created []string
	var job plans.AgentJob
	agent := pc.Job != ""
	if agent {
		ok := false
		if job, ok = t.deps.Jobs.Job(pc.Job); !ok || t.deps.Steps == nil {
			return nil, toolFailure("add_steps is only for the agent of a running step")
		}
		rec, created, err = t.deps.Steps.GrowSteps(job, parent, before, in)
	} else {
		rec, created, err = t.deps.Plans.AddSteps(pc.actor(), pc.rec.Plan.ID, parent, before, in)
	}
	if err != nil {
		return nil, err
	}
	out := saved(&rec)
	out["created"] = stepNames(&rec, created)
	if agent {
		out["added_by_your_step"] = stepNames(&rec, plans.AddedByStep(&rec.Plan, job.WorkStepID))
		out["added_steps"], out["max_added_steps"] = plans.AddedSteps(&rec.Plan), plans.MaxAddedSteps(&rec.Plan)
	}
	return out, nil
}

func (t *Tools) updateStep(pc *planCall) (map[string]any, error) {
	ref, ok := planRefOK(pc.args["step"])
	if !ok {
		return nil, toolFailure("missing `step`")
	}
	a := pc.args
	c := plans.StepChanges{
		Title: a.optStr("title"), Brief: a.optStr("brief"), Deliverable: a.optStr("deliverable"),
		Agent: a.optStr("agent"), Model: a.optStr("model"), Template: a.optStr("template"),
	}
	if kind, ok := a.strOK("kind"); ok {
		c.Kind = new(koewire.PlanStepKind(kind))
	}
	if mode, ok := a.strOK("mode"); ok {
		c.Mode = new(koewire.PlanStepMode(mode))
	}
	// `check_level`: "" or null goes back to the default.
	if raw, given := a["check_level"]; given {
		level, ok := raw.(string)
		if !ok && raw != nil {
			return nil, toolFailure("`check_level` must be full, quick or contract, or \"\" for the default")
		}
		c.CheckLevel = new(koewire.PlanCheckLevel(level))
	}
	if _, ok := a["depends_on"]; ok {
		c.DependsOn = new(refList(a["depends_on"]))
	}
	if _, ok := a["paths"]; ok {
		c.Paths = new(a.strs("paths"))
	}
	for key, to := range map[string]**bool{"checkpoint": &c.Checkpoint, "planner": &c.Planner, "workspace": &c.Workspace} {
		if b, ok := a.boolOK(key); ok {
			*to = &b
		}
	}
	// `contract`: an object replaces it, null removes it.
	if raw, given := a["contract"]; given {
		if raw == nil {
			c.NoContract = true
		} else {
			contract, err := contractArg(raw)
			if err != nil {
				return nil, err
			}
			c.Contract = contract
		}
	}
	c.Unfreeze, _ = a.boolOK("unfreeze")
	rec, id, err := t.deps.Plans.UpdateStep(pc.actor(), pc.rec.Plan.ID, ref, c)
	if err != nil {
		return nil, err
	}
	out := saved(&rec)
	out["step"] = stepNames(&rec, []string{id})[0]
	return out, nil
}

func (t *Tools) removeStep(pc *planCall) (map[string]any, error) {
	ref, ok := planRefOK(pc.args["step"])
	if !ok {
		return nil, toolFailure("missing `step`")
	}
	rec, removed, detached, err := t.deps.Plans.RemoveStep(pc.actor(), pc.rec.Plan.ID, ref)
	if err != nil {
		return nil, err
	}
	out := saved(&rec)
	names := make([]string, len(removed))
	for i := range removed {
		names[i] = plans.StepName(&removed[i])
	}
	out["removed"] = names
	if len(detached) > 0 {
		out["dependency_removed_from"] = stepNames(&rec, detached)
	}
	return out, nil
}

// Steps is what the tools need of the plan run service to run the plans
// made of steps (*plans.RunService).
type Steps interface {
	FinishStep(job plans.AgentJob, rep plans.StepReport) error
	GrowSteps(job plans.AgentJob, parentRef, beforeRef string, in []plans.StepInput) (plans.Record, []string, error)
	AnswerStep(planID, stepRef, answer string) (plans.Record, *koewire.PlanStep, error)
	AnotherRound(planID, stepRef string) (plans.Record, *koewire.PlanStep, error)
	SkipStep(planID, stepRef string) (plans.Record, *koewire.PlanStep, error)
}

// answerStep is answer_step: a stopped step goes on, as it is or, with
// `answer`, with a fresh agent that is given it; with `another_round`, a
// review stopped after its rounds of corrections gets one more.
func (t *Tools) answerStep(pc *planCall) (map[string]any, error) {
	answer := pc.args.str("answer")
	if another, _ := pc.args.boolOK("another_round"); another {
		if trimSpaces(answer) != "" {
			return nil, toolFailure("`another_round` goes without `answer`: the correction is of what the review found")
		}
		return t.stepDecision(pc, func(s Steps, ref string) (plans.Record, *koewire.PlanStep, error) {
			return s.AnotherRound(pc.rec.Plan.ID, ref)
		})
	}
	return t.stepDecision(pc, func(s Steps, ref string) (plans.Record, *koewire.PlanStep, error) {
		return s.AnswerStep(pc.rec.Plan.ID, ref, answer)
	})
}

// skipStep is skip_step: a step is given up, with those it holds.
func (t *Tools) skipStep(pc *planCall) (map[string]any, error) {
	return t.stepDecision(pc, func(s Steps, ref string) (plans.Record, *koewire.PlanStep, error) {
		return s.SkipStep(pc.rec.Plan.ID, ref)
	})
}

// stepDecision is what the plan's owner decides on the step `step` names
// of a launched plan: the step and the plan's status after it.
func (t *Tools) stepDecision(pc *planCall, act func(s Steps, ref string) (plans.Record, *koewire.PlanStep, error)) (map[string]any, error) {
	ref, ok := planRefOK(pc.args["step"])
	if !ok {
		return nil, toolFailure("missing `step`")
	}
	if t.deps.Steps == nil {
		return nil, errNoRunner
	}
	rec, step, err := act(t.deps.Steps, ref)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"success": true, "status": plans.AppStatus(rec.Plan.Status)}
	if step != nil {
		out["step"] = plans.StepName(step)
		out["step_status"] = string(plans.StepStatuses(&rec.Plan)[step.ID])
	}
	return out, nil
}

// stepNames are the names of the plan's steps with those ids.
func stepNames(rec *plans.Record, ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if s := rec.Step(id); s != nil {
			out = append(out, plans.StepName(s))
		}
	}
	return out
}

// stepsOutline is the plan's tree in get_plan, from the steps the step
// with id parent holds ("": the whole plan): each step with its number,
// title, status and what decides when it runs, and the steps it holds
// inside it. The long texts of a step are in get_plan with `step`. rec is
// the plan's record, which has what the tree's steps travel without.
func stepsOutline(rec *plans.Record, tree plans.StepTree, parent string) []any {
	kids := tree.Children(parent)
	out := make([]any, 0, len(kids))
	for _, s := range kids {
		item := stepLine(rec, s, tree)
		if len(tree.Children(s.ID)) > 0 {
			item["mode"] = string(s.Mode)
			item["steps"] = stepsOutline(rec, tree, s.ID)
		}
		out = append(out, item)
	}
	return out
}

// stepLine is a step in get_plan without what it holds: only what it has,
// so a plain step is a short line. A review says what it found
// (Record.ReviewLine): its status alone would read «done» whatever it
// found.
func stepLine(rec *plans.Record, s *koewire.PlanStep, tree plans.StepTree) map[string]any {
	item := map[string]any{"number": s.Number, "title": s.Title}
	if s.Status != nil {
		item["status"] = string(*s.Status)
	}
	if s.Kind != koewire.PlanStepKindWork {
		item["kind"] = string(s.Kind)
	}
	if len(s.DependsOn) > 0 {
		deps := make([]any, len(s.DependsOn))
		for i, d := range s.DependsOn {
			if on := tree.Step(d); on != nil {
				deps[i] = on.Number
			}
		}
		item["depends_on"] = deps
	}
	for key, v := range map[string]*string{"agent": s.Agent, "model": s.Model, "template": s.Template} {
		if v != nil {
			item[key] = *v
		}
	}
	if s.CheckLevel != nil {
		item["check_level"] = string(*s.CheckLevel)
	}
	for key, on := range map[string]bool{"checkpoint": s.Checkpoint, "planner": s.Planner, "workspace": s.Workspace, "auto": s.Auto,
		"has_contract": s.HasContract != nil && *s.HasContract, "relaunched": s.Relaunched != nil && *s.Relaunched} {
		if on {
			item[key] = true
		}
	}
	// A step the engine added says which review it follows.
	if s.ReviewID != nil {
		if review := tree.Step(*s.ReviewID); review != nil {
			item["follows_review"] = review.Number
		}
	}
	if found := rec.ReviewLine(rec.Step(s.ID)); found != "" {
		item["review"] = found
	}
	// What it took: its agents and what they spent, the round of a review
	// and the corrections a reviewed step needed.
	if took := rec.TookLine(s, s.Metrics); took != "" {
		item["took"] = took
	}
	// A stopped step says why, and what its owner must know.
	if s.Stop != nil {
		item["stop"] = map[string]any{"reason": string(s.Stop.Reason), "text": plans.StopTold(rec, rec.Step(s.ID))}
	}
	return item
}

// verdictOut is the verdict of a review step in get_plan: each criterion
// of the contract by its number, with whether it is met and what it was
// checked with, and every finding with its kind, those that add nothing
// (notes, preexisting) too.
func verdictOut(v *koewire.PlanStepVerdict) map[string]any {
	criteria := make([]any, len(v.Criteria))
	for i, c := range v.Criteria {
		criteria[i] = map[string]any{"criterion": i + 1, "met": c.Met, "evidence": c.Evidence}
	}
	findings := make([]any, len(v.Findings))
	for i, f := range v.Findings {
		findings[i] = map[string]any{"kind": string(f.Kind), "text": f.Text}
	}
	return map[string]any{"criteria": criteria, "findings": findings}
}

// stepDetail is get_plan with `step`: the step in full, with its brief,
// its deliverable, its paths, its contract, its handoff and its verdict,
// and the steps it holds as an outline.
func (t *Tools) stepDetail(rec *plans.Record, ref string) (map[string]any, error) {
	s, err := rec.ResolveStep(ref)
	if err != nil {
		return nil, err
	}
	full, _ := plans.BoardStep(rec, s.ID)
	board := plans.Board(rec)
	tree := plans.TreeOf(&board)
	item := stepLine(rec, &full, tree)
	item["id"] = full.ID
	item["plan"] = rec.Plan.Number
	if full.ParentID != nil {
		if parent := tree.Step(*full.ParentID); parent != nil {
			item["parent"] = parent.Number
		}
	}
	for key, v := range map[string]*string{"brief": full.Brief, "deliverable": full.Deliverable} {
		if v != nil {
			item[key] = *v
		}
	}
	if len(full.Paths) > 0 {
		item["paths"] = full.Paths
	}
	if full.Contract != nil {
		criteria := make([]any, len(full.Contract.Criteria))
		for i, c := range full.Contract.Criteria {
			criteria[i] = map[string]any{"text": c.Text, "check": c.Check}
		}
		contract := map[string]any{"criteria": criteria}
		if rec.ContractFrozen(full.ID) {
			// The plan runs against it, and nothing changes it.
			contract["frozen"] = true
		}
		item["contract"] = contract
	}
	if h := full.Handoff; h != nil {
		item["handoff"] = map[string]any{"done": h.Done, "deviations": h.Deviations, "doubts": h.Doubts, "next": h.Next}
	}
	if v := full.Verdict; v != nil {
		item["verdict"] = verdictOut(v)
	}
	if held := stepsOutline(rec, tree, full.ID); len(held) > 0 {
		item["mode"], item["steps"] = string(full.Mode), held
	}
	return item, nil
}
