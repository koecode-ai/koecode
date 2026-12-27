// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"slices"
	"strconv"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The edits of a plan's steps: adding a batch of them, changing one and
// removing one with what it holds. Each changes the record only; what a
// plan may not be is checked once, when the store saves it
// (validateSteps), so every edit here and every later one meets the same
// rules.

// errStepNotFound is a reference that names no step of the plan.
func errStepNotFound(ref string) *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeNotFound, "step '"+ref+"' not found", texts.PlanErrorStepNotFound())
}

// ResolveStep is the step ref names: its UUID, its number ("3", "#3") or
// its exact title, case-insensitive, when one step alone has it. The steps
// added earlier in a batch are already in the plan, so a batch resolves its
// own by title too.
func (r *Record) ResolveStep(ref string) (*koewire.PlanStep, error) {
	ref = trimSpaces(ref)
	if ids.IsUUID(ref) {
		if s := r.Step(strings.ToLower(ref)); s != nil {
			return s, nil
		}
		return nil, errStepNotFound(ref)
	}
	if n, ok := refNumber(ref, "#"); ok {
		for i := range r.Plan.Steps {
			if r.Plan.Steps[i].Number == n {
				return &r.Plan.Steps[i], nil
			}
		}
		return nil, errStepNotFound(ref)
	}
	var found *koewire.PlanStep
	var numbers []string
	for i := range r.Plan.Steps {
		if s := &r.Plan.Steps[i]; strings.EqualFold(s.Title, ref) {
			found = s
			numbers = append(numbers, "#"+itoa(s.Number))
		}
	}
	switch len(numbers) {
	case 0:
		return nil, errStepNotFound(ref)
	case 1:
		return found, nil
	}
	return nil, rpc.New(koewire.RPCErrorCodeConflict, strconv.Itoa(len(numbers))+" steps are titled '"+ref+
		"' ("+strings.Join(numbers, ", ")+"): name the one you mean by its number")
}

// stepRefs are the ids of the steps refs name, in order.
func (r *Record) stepRefs(refs []string) ([]string, error) {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		s, err := r.ResolveStep(ref)
		if err != nil {
			return nil, err
		}
		out = append(out, s.ID)
	}
	return out, nil
}

// StepInput is a step to add, with the steps it holds. Its references are
// resolved against the plan once the whole batch is in it.
type StepInput struct {
	Title       string
	Brief       string
	Deliverable string
	// Kind and Mode: "" is work and serial.
	Kind koewire.PlanStepKind
	Mode koewire.PlanStepMode
	// DependsOn are its dependencies: numbers, UUIDs or exact titles.
	DependsOn []string
	// Agent and Model: "" is the default agent of the plan's project
	// (defaultAgent) and its model.
	Agent string
	Model string
	// Checkpoint: nil is the kind's default, which only a contract step
	// has.
	Checkpoint *bool
	Planner    bool
	Workspace  bool
	Paths      []string
	// Contract: nil is none.
	Contract *koewire.PlanContract
	// CheckLevel: "" is the default of a review step (step_check.go).
	CheckLevel koewire.PlanCheckLevel
	Template   string
	// Steps are the steps it holds, in order.
	Steps []StepInput
}

// optText is a text a step may lack: nil when it is empty.
func optText(s string) *string {
	if s = strings.TrimSpace(s); s != "" {
		return &s
	}
	return nil
}

// optLevel is a level of checks a step may lack: nil when it is "".
func optLevel(l koewire.PlanCheckLevel) *koewire.PlanCheckLevel {
	if l = koewire.PlanCheckLevel(strings.TrimSpace(string(l))); l != "" {
		return &l
	}
	return nil
}

// cleanContract is a contract as a step keeps it: each text trimmed.
func cleanContract(c *koewire.PlanContract) *koewire.PlanContract {
	if c == nil {
		return nil
	}
	out := &koewire.PlanContract{Criteria: make([]koewire.PlanCriterion, len(c.Criteria))}
	for i, cr := range c.Criteria {
		out.Criteria[i] = koewire.PlanCriterion{Text: strings.TrimSpace(cr.Text), Check: strings.TrimSpace(cr.Check)}
	}
	return out
}

// cleanStepPaths are paths as a step keeps them (cleanStepPath).
func cleanStepPaths(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = cleanStepPath(p)
	}
	return out
}

// step is the step the input describes, without its dependencies.
func (in *StepInput) step(id string, number int64, parent string) koewire.PlanStep {
	s := koewire.PlanStep{
		ID: id, Number: number, Title: strings.TrimSpace(in.Title),
		Kind: in.Kind, Mode: in.Mode, DependsOn: []string{},
		Agent: optText(in.Agent), Model: optText(in.Model), Template: optText(in.Template),
		Brief: optText(in.Brief), Deliverable: optText(in.Deliverable),
		Planner: in.Planner, Workspace: in.Workspace,
		Paths: cleanStepPaths(in.Paths), Contract: cleanContract(in.Contract), CheckLevel: optLevel(in.CheckLevel),
	}
	if parent != "" {
		s.ParentID = &parent
	}
	if s.Kind == "" {
		s.Kind = koewire.PlanStepKindWork
	}
	s.Checkpoint = checkpointByDefault(s.Kind)
	if in.Checkpoint != nil {
		s.Checkpoint = *in.Checkpoint
	}
	return s
}

// checkpointByDefault says a step of that kind is a checkpoint unless
// whoever plans says otherwise: only a contract step, whose owner reads
// the contract before anything is built against it. A step gets it when it
// is created and when its kind changes.
func checkpointByDefault(kind koewire.PlanStepKind) bool { return kind == koewire.PlanStepKindContract }

// addSteps adds the steps of in, each with those it holds, inside the step
// parentRef names ("": the plan itself), before its child beforeRef names
// ("": after its last one): the whole batch or nothing. It returns the new
// steps' ids, each parent before its children.
//
// In a plan that was launched they are its owner's change of a plan that is
// stopped (requireStepsEditable): they go where nothing has started
// (ownerPlace), a contract given written is frozen with them, for
// whoever adds it is who approves it, and the plan must still be one that
// runs (stepsRunIssue). A step an agent added that they go inside, that
// one of them depends on or that covers one of them, the contract step it
// is put under or the review it is put before, is its owner's from then,
// with its block and what it depends on: it stays when that agent plans
// again (ownerKeeps, ownerPuts). And a step its owner had kept only to
// cover another, which one of the new steps covers now, is that agent's
// again (givenBack).
func (r *Record) addSteps(newID func() string, parentRef, beforeRef string, in []StepInput) ([]string, error) {
	base := r.trialBase()
	if err := r.requireStepsEditable(); err != nil {
		return nil, err
	}
	parent := ""
	if trimSpaces(parentRef) != "" {
		s, err := r.ResolveStep(parentRef)
		if err != nil {
			return nil, err
		}
		parent = s.ID
	}
	before, err := r.stepBefore(parent, beforeRef)
	if err != nil {
		return nil, err
	}
	if r.launched() {
		if err := r.ownerPlace(r.Step(parent), before); err != nil {
			return nil, err
		}
	}
	created, err := r.insertSteps(newID, parent, before, in)
	if err != nil || !r.launched() {
		return created, err
	}
	t := TreeOf(&r.Plan)
	for _, id := range created {
		r.freezeContract(id)
		r.ownerPuts(t, r.Step(id))
	}
	// And what it had kept only to cover a step that one of the new ones
	// covers now is no longer its own.
	r.givenBack()
	return created, r.stepsRunIssue(noStepAdded, base)
}

// SkeletonIssue is why the steps of in are not the steps of a new plan, nil
// when they are: what create_plan refuses of their form, found in a plan
// that is kept nowhere, made and checked as a save makes and checks one.
// It is the check of a template's skeleton (plan_templates), which is read
// to be copied and adapted: the agents its steps name are each engine's
// setting, and what a launch asks of a plan is asked of the plan made from
// it, so neither is looked at here.
func SkeletonIssue(in []StepInput) error {
	r := &Record{Plan: koewire.Plan{Status: koewire.PlanStatusDrafting}}
	n := 0
	newID := func() string { n++; return "skeleton-" + strconv.Itoa(n) }
	if _, err := r.addSteps(newID, "", "", in); err != nil {
		return err
	}
	r.normalize()
	return validate(r)
}

// stepBefore is the child beforeRef names of the step with id parent ("":
// the plan itself), which new steps go before; nil for "", which is after
// its last one.
func (r *Record) stepBefore(parent, beforeRef string) (*koewire.PlanStep, error) {
	if trimSpaces(beforeRef) == "" {
		return nil, nil
	}
	b, err := r.ResolveStep(beforeRef)
	if err != nil {
		return nil, err
	}
	if parentOf(b) != parent {
		return nil, rpc.New(koewire.RPCErrorCodeInvalidParams, "step "+StepName(b)+" is not one of the steps the new ones go among: `before` names a step of the same parent")
	}
	return b, nil
}

// insertSteps puts the steps of in, each with those it holds, inside the
// step with id parent ("": the plan itself) and before its child before
// (nil: after its last one): the whole batch or nothing. It returns the new
// steps' ids, each parent before its children. It is the one way steps
// given by whoever plans get into a plan: its owner's (addSteps) and an
// agent's (growSteps).
func (r *Record) insertSteps(newID func() string, parent string, before *koewire.PlanStep, in []StepInput) ([]string, error) {
	if len(in) == 0 {
		return nil, rpc.New(koewire.RPCErrorCodeInvalidParams, "no steps given")
	}
	at := len(r.Plan.Steps)
	if before != nil {
		at = slices.IndexFunc(r.Plan.Steps, func(s koewire.PlanStep) bool { return s.ID == before.ID })
	}
	next := nextNumber(r.Plan.Steps, func(s *koewire.PlanStep) int64 { return s.Number })
	var batch []koewire.PlanStep
	var deps [][]string
	var add func(parent string, items []StepInput) error
	add = func(parent string, items []StepInput) error {
		for i := range items {
			// Stop at the limit: the save would refuse it anyway, and an
			// input may nest without end.
			if len(r.Plan.Steps)+len(batch) >= MaxSteps {
				return errTooManySteps(&r.Plan)
			}
			s := items[i].step(newID(), next, parent)
			next++
			batch = append(batch, s)
			deps = append(deps, items[i].DependsOn)
			if err := add(s.ID, items[i].Steps); err != nil {
				return err
			}
		}
		return nil
	}
	if err := add(parent, in); err != nil {
		return nil, err
	}
	r.Plan.Steps = slices.Insert(r.Plan.Steps, at, batch...)
	// Dependencies are resolved once the whole batch is in the plan, so its
	// steps can point at each other by title.
	created := make([]string, len(batch))
	for i := range batch {
		created[i] = batch[i].ID
		on, err := r.stepRefs(deps[i])
		if err != nil {
			return nil, err
		}
		r.Step(batch[i].ID).DependsOn = on
	}
	return created, nil
}

// StepChanges are the fields of a step to change: nil leaves one as it is.
type StepChanges struct {
	Title       *string
	Brief       *string
	Deliverable *string
	Kind        *koewire.PlanStepKind
	Mode        *koewire.PlanStepMode
	// DependsOn replaces its dependencies: numbers, UUIDs or exact titles.
	DependsOn *[]string
	// Agent, Model and Template: "" clears one.
	Agent      *string
	Model      *string
	Template   *string
	Checkpoint *bool
	Planner    *bool
	Workspace  *bool
	Paths      *[]string
	// Contract replaces its contract; NoContract removes it.
	Contract   *koewire.PlanContract
	NoContract bool
	// CheckLevel: "" goes back to the default.
	CheckLevel *koewire.PlanCheckLevel
	// Unfreeze says a frozen contract is changed on purpose: it is the
	// step's contract once its owner approves it again (changeContract).
	Unfreeze bool
}

// updateStep changes the step ref names and returns its id, and whether
// anything of it changed. In a plan that was launched it is its owner's
// change of a plan that is stopped (requireStepsEditable): of a step that
// has not started, or, with Unfreeze, of the frozen contract of a step
// that is not finished (changeContract); and the plan must still be one
// that runs (stepsRunIssue). A step an agent added that is changed, or
// depended on, is its owner's from then, with its block and what it
// depends on: it stays when that agent plans again (ownerKeeps); and one
// its owner had kept only for a dependency this change drops is that
// agent's again (givenBack). A call that leaves the step as it was changes
// nothing, and makes nothing its owner's.
func (r *Record) updateStep(ref string, c StepChanges, now int64) (id string, changed bool, err error) {
	base := r.trialBase()
	if err := r.requireStepsEditable(); err != nil {
		return "", false, err
	}
	s, err := r.ResolveStep(ref)
	if err != nil {
		return "", false, err
	}
	if c.Unfreeze {
		// It changes the contract or is refused.
		return s.ID, true, r.changeContract(s, c, now, base)
	}
	if r.launched() {
		if c.Contract != nil || c.NoContract {
			// A contract its contract step has in hand is not changed here, and
			// «the step has started» would not say how it is.
			if w := TreeOf(&r.Plan).contractInHand(s); w != nil {
				return "", false, r.contractInHandIssue(s, w)
			}
		}
		if err := notStartedIssue(s, "changed"); err != nil {
			return "", false, err
		}
		if (c.Contract != nil || c.NoContract) && (r.ContractFrozen(s.ID) || r.stepPrivate(s.ID).Changed) {
			return "", false, stepNotEditable(s, "has its contract frozen: it was approved and the plan runs against it. To change it on purpose give its new "+
				"criteria with `unfreeze`, and it waits for your approval again")
		}
	}
	was := *s
	if id, err = r.changeStep(s, c); err != nil {
		return "", false, err
	}
	if changed = !sameJSON(was, *s); !r.launched() {
		return id, changed, nil
	}
	// A contract its owner writes in a launched plan is approved by
	// writing it.
	r.freezeContract(id)
	if !changed {
		// Nothing of it changed, so its owner put nothing on it: a step an
		// agent added is still that agent's.
		return id, false, nil
	}
	// The step is its owner's as it is now, and what it had kept only for
	// what this change took away is no longer its own.
	r.makeYours(id)
	return id, true, r.stepsRunIssue(stepNotChanged, base)
}

// changeStep applies the changes c to the step s and returns its id.
func (r *Record) changeStep(s *koewire.PlanStep, c StepChanges) (string, error) {
	if c.DependsOn != nil {
		on, err := r.stepRefs(*c.DependsOn)
		if err != nil {
			return "", err
		}
		s.DependsOn = on
	}
	if c.Title != nil {
		// A title given replaces the engine's, in every language.
		s.Title, s.TitleText = strings.TrimSpace(*c.Title), nil
	}
	was := s.Agent
	for _, f := range []struct {
		to   **string
		from *string
	}{
		{&s.Brief, c.Brief}, {&s.Deliverable, c.Deliverable}, {&s.Agent, c.Agent}, {&s.Model, c.Model}, {&s.Template, c.Template},
	} {
		if f.from != nil {
			*f.to = optText(*f.from)
		}
	}
	if c.Agent != nil && c.Model == nil {
		// Another agent runs its own default, not the old one's model.
		s.Model = modelWith(s.Agent, was, s.Model)
	}
	if c.Kind != nil && *c.Kind != s.Kind {
		// A new kind brings its default; `checkpoint`, when given, is
		// applied below and wins.
		s.Kind = *c.Kind
		s.Checkpoint = checkpointByDefault(s.Kind)
	}
	if c.Mode != nil {
		s.Mode = *c.Mode
	}
	for _, f := range []struct{ to, from *bool }{{&s.Checkpoint, c.Checkpoint}, {&s.Planner, c.Planner}, {&s.Workspace, c.Workspace}} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	if c.Paths != nil {
		s.Paths = cleanStepPaths(*c.Paths)
	}
	if c.CheckLevel != nil {
		s.CheckLevel = optLevel(*c.CheckLevel)
	}
	switch {
	case c.NoContract:
		s.Contract = nil
	case c.Contract != nil:
		s.Contract = cleanContract(c.Contract)
	}
	return s.ID, nil
}

// removeStep removes the step ref names with every step it holds. removed
// are those steps, the named one first; detached the ids of the steps left
// that depended on one of them, which no longer do.
// In a plan that was launched it is its owner's change of a plan that is
// stopped (requireStepsEditable), of a step that has not started; and the
// plan must still be one that runs (stepsRunIssue). A step an agent added
// that its owner kept only for what is removed, which it held, which
// depended on it or which it covered, is that agent's again (givenBack).
func (r *Record) removeStep(ref string) (removed []koewire.PlanStep, detached []string, err error) {
	base := r.trialBase()
	if err := r.requireStepsEditable(); err != nil {
		return nil, nil, err
	}
	s, err := r.ResolveStep(ref)
	if err != nil {
		return nil, nil, err
	}
	if r.launched() {
		if err := notStartedIssue(s, "removed"); err != nil {
			return nil, nil, err
		}
	}
	if removed, detached = r.dropStep(s.ID); r.launched() {
		return removed, detached, r.stepsRunIssue(noStepRemoved, base)
	}
	return removed, detached, nil
}

// dropStep takes the step with id out of the plan with every step it holds
// (dropSteps) and, in a plan that was launched, works out again what stays
// its owner's: a step it had kept only for what is removed is that agent's
// again (givenBack). It is the one code of it: remove_step removes with it
// (removeStep), and a way out that removes a step is tried with it
// (removedWorks), so the trial never does anything else than the change it
// stands for.
func (r *Record) dropStep(id string) (removed []koewire.PlanStep, detached []string) {
	removed, detached = r.dropSteps(func(s *koewire.PlanStep) bool { return s.ID == id })
	if r.launched() {
		r.givenBack()
	}
	return removed, detached
}

// stepsWithout are steps without those named says, each with every step it
// holds: kept are the ones left, in order, removed the ones taken out, and
// gone their ids. It changes nothing of steps.
func stepsWithout(steps []koewire.PlanStep, named func(*koewire.PlanStep) bool) (kept, removed []koewire.PlanStep, gone map[string]bool) {
	// A step is after the one that holds it, so one pass finds them all.
	gone = map[string]bool{}
	for i := range steps {
		st := steps[i]
		if named(&st) || gone[parentOf(&st)] {
			gone[st.ID] = true
			removed = append(removed, st)
			continue
		}
		kept = append(kept, st)
	}
	return kept, removed, gone
}

// dropSteps takes out of the plan the steps named says, each with every
// step it holds, and what the record kept of them. removed are those
// steps, in plan order; detached the ids of the steps left that depended
// on one of them, which no longer do.
func (r *Record) dropSteps(named func(*koewire.PlanStep) bool) (removed []koewire.PlanStep, detached []string) {
	kept, removed, gone := stepsWithout(r.Plan.Steps, named)
	if len(removed) == 0 {
		return nil, nil
	}
	for i := range removed {
		delete(r.StepsPrivate, removed[i].ID)
	}
	for i := range kept {
		if left, dropped := withoutDependencies(kept[i].DependsOn, func(d string) bool { return gone[d] }); dropped {
			kept[i].DependsOn = left
			detached = append(detached, kept[i].ID)
		}
	}
	r.Plan.Steps = kept
	return removed, detached
}
