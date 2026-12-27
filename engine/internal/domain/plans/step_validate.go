// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// What a save of a plan made of steps may not break (Store.validate runs it
// on every one, whoever changed the plan): the tree itself, its limits, the
// form of each step, one writer per working copy, and no step that could
// never start.

// StepName names a step for a person, in an error, in a tool's answer or
// in the plan's document: "#3 «Title»".
func StepName(s *koewire.PlanStep) string { return stepName(s.Number, s.Title) }

// stepName is the name of the step with that number and title, the one
// way a step is named: its title is whoever planned's, an agent's too, so
// it is given on one line between its marks, whatever it holds. The form
// itself is the one every unit of a plan is named in (numbered).
func stepName(number int64, title string) string {
	return numbered(number, oneLine(title, maxStepTitle))
}

// errStep is a step the plan cannot keep as it is.
func errStep(s *koewire.PlanStep, why string) *rpc.Error {
	return rpc.New(koewire.RPCErrorCodeInvalidParams, "step "+StepName(s)+" "+why)
}

// refuseStep is errStep with what a person reads of it in a client
// (RpcError.detail): the same refusal, without the tools that go round it.
func refuseStep(s *koewire.PlanStep, why string, detail koewire.Text) *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeInvalidParams, "step "+StepName(s)+" "+why, detail)
}

// stepConflict refuses what was asked of the step s for the state it is
// in: why, for whoever reads the tools, and detail for a person in a
// client (RpcError.detail).
func stepConflict(s *koewire.PlanStep, why string, detail koewire.Text) *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeConflict, "step "+StepName(s)+" "+why, detail)
}

// errStepCycle is steps that would wait for each other for ever: names are
// "#1 «A» → #2 «B»".
func errStepCycle(names string) *rpc.Error {
	return rpc.New(koewire.RPCErrorCodeInvalidParams, "dependency cycle: "+names+
		" (a step also waits for the step before it in a serial parent, for what its parent waits for, and a parent ends with its children)")
}

// errTooManySteps is a plan that would hold more steps than MaxSteps.
func errTooManySteps(p *koewire.Plan) *rpc.Error {
	return rpc.New(koewire.RPCErrorCodeInvalidParams, "plan "+itoa(p.Number)+" is limited to "+strconv.Itoa(MaxSteps)+
		" steps, and this would go over it: put what is left in another plan")
}

// validateSteps checks the plan's steps, nil when they can be saved:
//   - at most MaxSteps, with unique ids and numbers, each inside a step of
//     the plan and none inside itself;
//   - no step deeper than MaxStepDepth;
//   - each step well formed (stepIssue);
//   - no working copy inside another, and every child of a parallel step
//     with a working copy of its own and with paths of its own that are no
//     other child's (workspaceIssue);
//   - no cycle of dependencies (stepCycle).
func validateSteps(p *koewire.Plan) error {
	if len(p.Steps) > MaxSteps {
		return errTooManySteps(p)
	}
	t := TreeOf(p)
	if len(t.byID) != len(p.Steps) {
		return errBrokenGraph("two steps have the same id")
	}
	numbers := map[int64]bool{}
	for i := range p.Steps {
		s := &p.Steps[i]
		if numbers[s.Number] {
			return errBrokenGraph("two steps are #" + itoa(s.Number))
		}
		numbers[s.Number] = true
		if parent := parentOf(s); parent != "" && t.byID[parent] == nil {
			return errBrokenGraph("step #" + itoa(s.Number) + " is inside " + parent + ", which the plan does not have")
		}
	}
	for i := range p.Steps {
		s := &p.Steps[i]
		depth, ok := t.depth(s)
		if !ok {
			return errBrokenGraph("step #" + itoa(s.Number) + " is inside itself")
		}
		if depth > MaxStepDepth {
			return errStep(s, "would be "+strconv.Itoa(depth)+" levels deep: the tree of a plan goes up to "+strconv.Itoa(MaxStepDepth))
		}
	}
	for i := range p.Steps {
		if err := t.stepIssue(&p.Steps[i]); err != nil {
			return err
		}
	}
	for i := range p.Steps {
		if err := t.workspaceIssue(&p.Steps[i]); err != nil {
			return err
		}
	}
	return t.stepCycle(p)
}

// depth is how deep s is in the tree, 1 for a step of the plan itself;
// false when it is inside itself.
func (t StepTree) depth(s *koewire.PlanStep) (int, bool) {
	depth := 1
	for at := s; parentOf(at) != ""; at = t.byID[parentOf(at)] {
		if depth++; depth > len(t.byID) {
			return 0, false
		}
	}
	return depth, true
}

// tooLong says text has more than limit characters.
func tooLong(text string, limit int) bool { return utf8.RuneCountInString(text) > limit }

// stepIssue is what is wrong with the step s alone, nil when nothing: its
// title, its kind and mode, its texts within their limits, its
// dependencies, its paths and its contract.
func (t StepTree) stepIssue(s *koewire.PlanStep) error {
	if strings.TrimSpace(s.Title) == "" {
		return rpc.New(koewire.RPCErrorCodeInvalidParams, "step #"+itoa(s.Number)+" has no title")
	}
	long := func(what, text string, limit int) error {
		if tooLong(text, limit) {
			return errStep(s, "has "+what+" of "+strconv.Itoa(utf8.RuneCountInString(text))+" characters: up to "+strconv.Itoa(limit))
		}
		return nil
	}
	// The title is checked first: the other errors name the step by it.
	if tooLong(s.Title, maxStepTitle) {
		return rpc.New(koewire.RPCErrorCodeInvalidParams, "step #"+itoa(s.Number)+" has a title of "+
			strconv.Itoa(utf8.RuneCountInString(s.Title))+" characters: up to "+strconv.Itoa(maxStepTitle))
	}
	if !s.Kind.Known() {
		return errStep(s, "has the unknown kind '"+string(s.Kind)+"': use work, contract or review")
	}
	if !s.Mode.Known() {
		return errStep(s, "has the unknown mode '"+string(s.Mode)+"': use serial or parallel")
	}
	if s.Kind != koewire.PlanStepKindWork && len(t.kids[s.ID]) > 0 {
		return errStep(s, "is a "+string(s.Kind)+" step, which one agent does: it cannot hold other steps")
	}
	if l := s.CheckLevel; l != nil && !l.Known() {
		return errStep(s, "has the unknown check_level '"+string(*l)+"': use full, quick or contract, or none for the default")
	}
	if s.CheckLevel != nil && s.Kind != koewire.PlanStepKindReview {
		return errStep(s, "is a "+string(s.Kind)+" step and has a `check_level`, which only a review step takes")
	}
	if s.Kind == koewire.PlanStepKindContract && parentOf(s) == "" {
		return errStep(s, "is a contract step of the plan itself: a contract step writes the contract of the step that holds it, so put it inside that step")
	}
	if len(t.kids[s.ID]) > 0 && s.StartCommit == nil {
		// No agent does a step that holds others: theirs do. One that an
		// agent started holds the steps that agent split it into.
		for _, f := range []struct {
			what string
			set  bool
		}{{"`planner`", s.Planner}, {"an `agent`", s.Agent != nil}, {"a `model`", s.Model != nil}} {
			if f.set {
				return errStep(s, "holds other steps and has "+f.what+", which only a step that an agent does takes: set it on the steps it holds")
			}
		}
	}
	for _, f := range []struct {
		what  string
		text  string
		limit int
	}{
		{"a brief", deref(s.Brief), maxStepBrief},
		{"a deliverable", deref(s.Deliverable), maxStepText},
		{"a model", deref(s.Model), maxStepName},
		{"a template", deref(s.Template), maxStepName},
	} {
		if err := long(f.what, f.text, f.limit); err != nil {
			return err
		}
	}
	if len(s.DependsOn) > maxStepDependencies {
		return errStep(s, "depends on "+strconv.Itoa(len(s.DependsOn))+" steps: up to "+strconv.Itoa(maxStepDependencies)+
			" (depend on the step that holds them instead)")
	}
	seen := map[string]bool{}
	for _, d := range s.DependsOn {
		switch {
		case d == s.ID:
			return errStep(s, "depends on itself")
		case t.byID[d] == nil:
			return errBrokenGraph("step #" + itoa(s.Number) + " depends on " + d + ", which the plan does not have")
		case seen[d]:
			return errStep(s, "depends twice on "+StepName(t.byID[d]))
		}
		seen[d] = true
	}
	if err := stepPathsIssue(s); err != nil {
		return err
	}
	if why := contractIssue(s.Contract); why != "" {
		return errStep(s, why)
	}
	return nil
}

// stepPathsIssue is what is wrong with the paths the step declares as its
// own: they go with a working copy, and each is a path inside it.
func stepPathsIssue(s *koewire.PlanStep) error {
	if len(s.Paths) == 0 {
		return nil
	}
	if !s.Workspace {
		return errStep(s, "declares paths of its own without a working copy: set `workspace`")
	}
	if len(s.Paths) > maxStepPaths {
		return errStep(s, "declares "+strconv.Itoa(len(s.Paths))+" paths: up to "+strconv.Itoa(maxStepPaths))
	}
	seen := map[string]bool{}
	for _, p := range s.Paths {
		if tooLong(p, maxStepName) {
			return errStep(s, "has a path of "+strconv.Itoa(utf8.RuneCountInString(p))+" characters: up to "+strconv.Itoa(maxStepName))
		}
		if p != cleanStepPath(p) || p == "" || p == ".." || strings.HasPrefix(p, "../") || strings.HasPrefix(p, "/") || strings.Contains(p, `\`) ||
			filepath.VolumeName(p) != "" {
			return errStep(s, "has the path '"+p+"', which is not a path inside the project's folder (relative, with `/`, without `..`)")
		}
		if seen[p] {
			return errStep(s, "declares the path '"+p+"' twice")
		}
		seen[p] = true
	}
	return nil
}

// cleanStepPath is a path as a step keeps it: trimmed, with no `./` in
// front nor `/` behind; "." is the whole working copy.
func cleanStepPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return path.Clean(p)
}

// workspaceIssue is the rule of working copies broken at s, nil when none:
// one writer per copy. A copy does not hold another, so a step with a
// working copy has no ancestor with one; and the children of a parallel
// step work at the same time, so each has a working copy of its own, and
// the paths one of them declares as its own are no other's: none is the
// same as, or inside, a path of a step that runs in parallel with it.
func (t StepTree) workspaceIssue(s *koewire.PlanStep) error {
	parent := t.byID[parentOf(s)]
	if s.Workspace {
		for at := parent; at != nil; at = t.byID[parentOf(at)] {
			if at.Workspace {
				return errStep(s, "has a working copy inside the one of "+StepName(at)+": a working copy does not hold another")
			}
		}
	}
	if parent == nil || parent.Mode != koewire.PlanStepModeParallel {
		return nil
	}
	if !s.Workspace {
		return errStep(s, "runs in parallel with the other steps of "+StepName(parent)+
			" and has no working copy of its own: set `workspace` on every step of a parallel step")
	}
	// Each pair once, told of the later step.
	for _, other := range t.kids[parent.ID] {
		if other.ID == s.ID {
			break
		}
		for _, mine := range s.Paths {
			for _, theirs := range other.Paths {
				if pathsOverlap(mine, theirs) {
					return errStep(s, "declares the path '"+mine+"' as its own, and "+StepName(other)+", which runs in parallel with it, declares '"+
						theirs+"': the paths of the steps of a parallel step do not overlap")
				}
			}
		}
	}
	return nil
}

// pathsOverlap says two paths of a working copy are the same or one is
// inside the other; "." is the whole copy.
func pathsOverlap(a, b string) bool { return a == "." || b == "." || FoldersOverlap(a, b) }

// stepEvent is a moment of a step: its start or its end.
type stepEvent struct {
	id  string
	end bool
}

// stepCycle fails when some step could never start: when the starts and
// the ends of the plan's steps wait for each other in a circle.
//   - A step starts once the steps it depends on have ended, its parent has
//     started and, in a serial parent, the step before it has ended.
//   - It ends once it has started and its children have ended.
//
// So a step that depends on a step that holds it, or on one after it in its
// serial parent, is a cycle too.
func (t StepTree) stepCycle(p *koewire.Plan) error {
	events := make([]stepEvent, 0, 2*len(p.Steps))
	before := map[string]string{}
	for parent, kids := range t.kids {
		if !t.serial(parent) {
			continue
		}
		for i := 1; i < len(kids); i++ {
			before[kids[i].ID] = kids[i-1].ID
		}
	}
	for i := range p.Steps {
		events = append(events, stepEvent{id: p.Steps[i].ID}, stepEvent{id: p.Steps[i].ID, end: true})
	}
	cycle := cycleIn(events, func(e stepEvent) []stepEvent {
		s := t.byID[e.id]
		var waits []stepEvent
		if e.end {
			waits = append(waits, stepEvent{id: s.ID})
			for _, kid := range t.kids[s.ID] {
				waits = append(waits, stepEvent{id: kid.ID, end: true})
			}
			return waits
		}
		for _, d := range s.DependsOn {
			waits = append(waits, stepEvent{id: d, end: true})
		}
		if parent := parentOf(s); parent != "" {
			waits = append(waits, stepEvent{id: parent})
		}
		if prev := before[s.ID]; prev != "" {
			waits = append(waits, stepEvent{id: prev, end: true})
		}
		return waits
	})
	if cycle == nil {
		return nil
	}
	// A step is named once, whichever of its moments are on the cycle.
	var names []string
	named := map[string]bool{}
	for _, e := range cycle {
		if !named[e.id] {
			named[e.id] = true
			names = append(names, StepName(t.byID[e.id]))
		}
	}
	return errStepCycle(strings.Join(names, " → "))
}
