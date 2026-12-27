// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/busrec"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// A plan made of steps: its tree, what a save refuses, its edits, and that
// nothing of it runs yet.

// val is what p points at, the zero value when it is nil.
func val[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

func contract(criteria ...string) *koewire.PlanContract {
	c := &koewire.PlanContract{Criteria: []koewire.PlanCriterion{}}
	for _, text := range criteria {
		c.Criteria = append(c.Criteria, koewire.PlanCriterion{Text: text, Check: "go test ./..."})
	}
	return c
}

// sampleSteps is a small plan: an analysis, then the engine and the apps in
// parallel, each in its working copy, then a review of the whole.
//
//	#1 Analysis (planner)
//	#2 Build (parallel)
//	  #3 Engine (workspace, contract)
//	    #4 Protocol
//	    #5 Server (depends on Protocol by its place)
//	  #6 Apps (workspace, depends on Protocol)
//	#7 Review (review)
func sampleSteps() []plans.StepInput {
	return []plans.StepInput{
		{Title: "Analysis", Brief: "Read the code and write the plan.", Deliverable: "The steps of the build.", Planner: true, Template: "software-light"},
		{Title: "Build", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
			{Title: "Engine", Workspace: true, Paths: []string{"daemon/", "./schema"}, Contract: contract("The method answers.", "The schema check passes."),
				Steps: []plans.StepInput{
					{Title: "Protocol", Brief: "Add the method to the schema.", Model: "opus"},
					{Title: "Server", Brief: "Serve it."},
				}},
			{Title: "Apps", Workspace: true, Paths: []string{"App"}, DependsOn: []string{"Protocol"}, Brief: "Show it."},
		}},
		{Title: "Review", Kind: koewire.PlanStepKindReview, Brief: "Judge the whole against the contract."},
	}
}

func (f *svcFixture) stepPlan(t *testing.T, steps []plans.StepInput) plans.Record {
	t.Helper()
	rec, _, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str("Steps"), Goal: str("A goal."), Steps: steps})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// sampleStepsRefusal is why a plan of sampleSteps is not launched.
const sampleStepsRefusal = "step #7 «Review» is a review step and no step that holds it has a contract, which is what a review judges against: " +
	"put it inside the step whose work it reviews, and give that step its contract or a contract step"

// outline is the tree as text, a line per step: its depth, number, title
// and what it depends on.
func outline(p *koewire.Plan) string {
	byID := map[string]*koewire.PlanStep{}
	for i := range p.Steps {
		byID[p.Steps[i].ID] = &p.Steps[i]
	}
	var b strings.Builder
	for i := range p.Steps {
		s := &p.Steps[i]
		depth := 0
		for at := s; at.ParentID != nil; at = byID[*at.ParentID] {
			depth++
		}
		fmt.Fprintf(&b, "%s#%d %s", strings.Repeat("  ", depth), s.Number, s.Title)
		for _, d := range s.DependsOn {
			fmt.Fprintf(&b, " <#%d", byID[d].Number)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A plan is made of steps: one without them is not created, whoever asks
// (create_plan), and the refusal leads to the templates. The
// title is checked first, and nothing is saved.
func TestPlanWithoutStepsIsRefused(t *testing.T) {
	f := newService(t)
	for _, steps := range [][]plans.StepInput{nil, {}} {
		_, _, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str("Web"), Goal: str("The site."), Steps: steps})
		wantErr(t, err, koewire.RPCErrorCodeInvalidParams, plans.NoStepsText)
	}
	if !strings.Contains(plans.NoStepsText, "plan_templates") || !strings.Contains(plans.NoStepsText, "`steps`") {
		t.Errorf("the refusal does not lead to the templates: %q", plans.NoStepsText)
	}
	_, _, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str(" ")})
	wantErr(t, err, koewire.RPCErrorCodeInvalidParams, "missing `title`")
	if got := f.svc.List(projA); len(got) != 0 {
		t.Errorf("a refused plan was saved: %d plans", len(got))
	}
	rec, _, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str("Web"), Steps: []plans.StepInput{{Title: "Build"}}})
	if err != nil || !plans.HasSteps(&rec.Plan) {
		t.Fatalf("a plan with a step: %+v, %v", rec.Plan, err)
	}
	updated, err := f.svc.UpdatePlan(f.user, rec.Plan.ID, plans.PlanFields{Title: str("Renamed"), AgentTimeoutMinutes: ptr(int64(90))})
	if err != nil || updated.Plan.Title != "Renamed" || len(updated.Plan.Steps) != 1 {
		t.Fatalf("edit: %+v %v", updated.Plan, err)
	}
	f.pub.Take()
	if _, _, _, err := f.svc.RemoveStep(f.user, rec.Plan.ID, "#1"); err != nil {
		t.Fatal(err)
	}
	ups := f.upserts(t)
	if len(ups) != 1 || ups[0].StepIDs == nil || len(ups[0].StepIDs) != 0 || len(ups[0].Plan.Steps) != 0 {
		t.Errorf("the event of the last step removed must say no step is left: %s", mustJSON(t, ups))
	}
}

// A plan is created with its tree of steps and read as it was written: the
// store keeps each step whole, the plan's list carries it without its long
// texts and plan.step gives them, and all of it survives a restart.
func TestStepPlanIsReadAsWritten(t *testing.T) {
	f := newService(t)
	f.pub.Take()
	rec := f.stepPlan(t, sampleSteps())
	planID := rec.Plan.ID

	const tree = "#1 Analysis\n#2 Build\n  #3 Engine\n    #4 Protocol\n    #5 Server\n  #6 Apps <#4\n#7 Review\n"
	if got := outline(&rec.Plan); got != tree {
		t.Fatalf("tree:\n%s\nwant:\n%s", got, tree)
	}
	engine, err := rec.ResolveStep("Engine")
	if err != nil {
		t.Fatal(err)
	}
	if !engine.Workspace || !slices.Equal(engine.Paths, []string{"daemon", "schema"}) || len(engine.Contract.Criteria) != 2 ||
		engine.Kind != koewire.PlanStepKindWork || engine.Mode != koewire.PlanStepModeSerial || engine.Auto || engine.Status != nil || engine.HasContract != nil {
		t.Errorf("Engine as saved: %s", mustJSON(t, engine))
	}
	protocol, _ := rec.ResolveStep("#4")
	if val(protocol.Brief) != "Add the method to the schema." || val(protocol.Model) != "opus" || protocol.Agent != nil {
		t.Errorf("Protocol as saved: %s", mustJSON(t, protocol))
	}
	analysis, _ := rec.ResolveStep("1")
	if !analysis.Planner || val(analysis.Template) != "software-light" || val(analysis.Deliverable) != "The steps of the build." {
		t.Errorf("Analysis as saved: %s", mustJSON(t, analysis))
	}

	// The event of the new plan: every step, without its long texts.
	evs := f.pub.Take()
	if len(evs) != 1 {
		t.Fatalf("%d events, want the plan.upsert", len(evs))
	}
	up := evs[0].Frame.(*koewire.PlanUpsert)
	if len(up.StepIDs) != 7 || len(up.Plan.Steps) != 7 {
		t.Fatalf("plan.upsert: %d step ids, %d steps", len(up.StepIDs), len(up.Plan.Steps))
	}
	for _, s := range up.Plan.Steps {
		if s.Brief != nil || s.Deliverable != nil || s.Paths != nil || s.Contract != nil || s.Status == nil || s.HasContract == nil {
			t.Errorf("plan.upsert carries step #%d as %s", s.Number, mustJSON(t, s))
		}
	}

	// The board: the same list, with what each step waits for.
	board := plans.Board(&rec)
	status := map[string]string{}
	for _, s := range board.Steps {
		status[s.Title] = string(*s.Status)
		if want := s.Title == "Engine"; *s.HasContract != want {
			t.Errorf("%s: has_contract %v", s.Title, *s.HasContract)
		}
	}
	// Only the analysis can start: the plan's own steps run in series.
	want := map[string]string{"Analysis": "ready", "Build": "pending", "Engine": "pending", "Protocol": "pending", "Server": "pending", "Apps": "pending", "Review": "pending"}
	if fmt.Sprint(status) != fmt.Sprint(want) {
		t.Errorf("statuses %v, want %v", status, want)
	}
	if sum := plans.Summary(&rec); sum.StepCount == nil || *sum.StepCount != 7 {
		t.Errorf("summary: %s", mustJSON(t, sum))
	}
	full, ok := plans.BoardStep(&rec, engine.ID)
	if !ok || !slices.Equal(full.Paths, []string{"daemon", "schema"}) || full.Contract == nil || !*full.HasContract || *full.Status != koewire.PlanStepStatusPending {
		t.Errorf("the step in full: %s", mustJSON(t, full))
	}

	// A restart of the engine: the same record.
	before := mustJSON(t, rec)
	f.reopen(t)
	if after := mustJSON(t, f.get(t, planID)); after != before {
		t.Errorf("after the restart:\n%s\nbefore:\n%s", after, before)
	}
}

// What starts first: in a parallel step, every child; in a serial one, the
// first; nothing that depends on a step, nor anything it holds.
func TestStepStatuses(t *testing.T) {
	f := newService(t)
	rec := f.stepPlan(t, []plans.StepInput{
		{Title: "Block", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
			{Title: "A", Workspace: true, Steps: []plans.StepInput{{Title: "A1"}, {Title: "A2"}}},
			{Title: "B", Workspace: true},
			{Title: "C", Workspace: true, DependsOn: []string{"B"}, Steps: []plans.StepInput{{Title: "C1"}}},
		}},
		{Title: "After"},
	})
	got := map[string]string{}
	for id, st := range plans.StepStatuses(&rec.Plan) {
		got[rec.Step(id).Title] = string(st)
	}
	want := map[string]string{"Block": "ready", "A": "ready", "A1": "ready", "A2": "pending", "B": "ready", "C": "pending", "C1": "pending", "After": "pending"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("statuses %v\nwant %v", got, want)
	}
}

// chain is n steps, each holding the next.
func chain(n int) []plans.StepInput {
	if n == 0 {
		return nil
	}
	return []plans.StepInput{{Title: fmt.Sprintf("Level %d", n), Steps: chain(n - 1)}}
}

// many is n steps with distinct titles.
func many(n int) []plans.StepInput {
	out := make([]plans.StepInput, n)
	for i := range out {
		out[i] = plans.StepInput{Title: fmt.Sprintf("Step %d", i+1)}
	}
	return out
}

// parallelPaths is a parallel step whose steps A, B, C… declare those
// paths as their own, each in its working copy.
func parallelPaths(paths ...[]string) []plans.StepInput {
	group := plans.StepInput{Title: "Group", Mode: koewire.PlanStepModeParallel}
	for i, own := range paths {
		group.Steps = append(group.Steps, plans.StepInput{Title: string(rune('A' + i)), Workspace: true, Paths: own})
	}
	return []plans.StepInput{group}
}

// Every tree a plan may not keep is refused with an error that says why,
// and nothing is saved.
func TestStepsRefused(t *testing.T) {
	long := func(n int) string { return strings.Repeat("ñ", n) }
	refs := func(n int) (deps []string, steps []plans.StepInput) {
		for i := range n {
			deps = append(deps, fmt.Sprintf("Dep %d", i))
			steps = append(steps, plans.StepInput{Title: fmt.Sprintf("Dep %d", i)})
		}
		return deps, steps
	}
	deps21, depSteps := refs(21)
	paths21 := make([]string, 21)
	for i := range paths21 {
		paths21[i] = fmt.Sprintf("dir%d", i)
	}
	criteria21 := make([]string, 21)
	for i := range criteria21 {
		criteria21[i] = "It holds."
	}
	tests := []struct {
		name  string
		steps []plans.StepInput
		code  koewire.RPCErrorCode
		want  string
	}{
		// Dependency cycles, declared or through the tree.
		{"two steps depend on each other", []plans.StepInput{{Title: "Group", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
			{Title: "A", Workspace: true, DependsOn: []string{"B"}}, {Title: "B", Workspace: true, DependsOn: []string{"A"}}}}},
			koewire.RPCErrorCodeInvalidParams, "dependency cycle: #2 «A» → #3 «B»"},
		{"a step depends on itself", []plans.StepInput{{Title: "A", DependsOn: []string{"A"}}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» depends on itself"},
		{"a step depends on the step that holds it", []plans.StepInput{{Title: "Parent", Steps: []plans.StepInput{{Title: "Child", DependsOn: []string{"Parent"}}}}},
			koewire.RPCErrorCodeInvalidParams, "dependency cycle: #1 «Parent» → #2 «Child»"},
		{"a step depends on a step it holds", []plans.StepInput{{Title: "Parent", DependsOn: []string{"Child"}, Steps: []plans.StepInput{{Title: "Child"}}}},
			koewire.RPCErrorCodeInvalidParams, "dependency cycle: #1 «Parent» → #2 «Child»"},
		{"a step depends on the one after it in a serial parent", []plans.StepInput{{Title: "First", DependsOn: []string{"Second"}}, {Title: "Second"}},
			koewire.RPCErrorCodeInvalidParams, "dependency cycle: #1 «First» → #2 «Second»"},
		// What only some steps take.
		{"a contract step of the plan itself", []plans.StepInput{{Title: "A", Kind: koewire.PlanStepKindContract}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» is a contract step of the plan itself: a contract step writes the contract of the step that holds it, so put it inside that step"},
		{"a planner that holds steps", []plans.StepInput{{Title: "A", Planner: true, Steps: []plans.StepInput{{Title: "B"}}}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» holds other steps and has `planner`, which only a step that an agent does takes: set it on the steps it holds"},
		{"a model on a step that holds steps", []plans.StepInput{{Title: "A", Model: "opus", Steps: []plans.StepInput{{Title: "B"}}}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» holds other steps and has a `model`, which only a step that an agent does takes: set it on the steps it holds"},
		// The tree's limits.
		{"a tree deeper than the limit", chain(plans.MaxStepDepth + 1),
			koewire.RPCErrorCodeInvalidParams, "step #7 «Level 1» would be 7 levels deep: the tree of a plan goes up to 6"},
		{"more steps than a plan holds", many(plans.MaxSteps + 1),
			koewire.RPCErrorCodeInvalidParams, "plan 1 is limited to 200 steps, and this would go over it: put what is left in another plan"},
		// One writer per working copy.
		{"a working copy inside another", []plans.StepInput{{Title: "Outer", Workspace: true, Steps: []plans.StepInput{{Title: "Middle", Steps: []plans.StepInput{{Title: "Inner", Workspace: true}}}}}},
			koewire.RPCErrorCodeInvalidParams, "step #3 «Inner» has a working copy inside the one of #1 «Outer»: a working copy does not hold another"},
		{"a parallel step whose child has no working copy", []plans.StepInput{{Title: "Group", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{{Title: "A", Workspace: true}, {Title: "B"}}}},
			koewire.RPCErrorCodeInvalidParams, "step #3 «B» runs in parallel with the other steps of #1 «Group» and has no working copy of its own: set `workspace` on every step of a parallel step"},
		// A step's own files are no other's.
		{"the same path in two parallel steps", parallelPaths([]string{"daemon", "docs"}, []string{"web"}, []string{"docs"}),
			koewire.RPCErrorCodeInvalidParams, "step #4 «C» declares the path 'docs' as its own, and #2 «A», which runs in parallel with it, declares 'docs': the paths of the steps of a parallel step do not overlap"},
		{"a path inside another parallel step's", parallelPaths([]string{"daemon"}, []string{"daemon/internal/plans"}),
			koewire.RPCErrorCodeInvalidParams, "step #3 «B» declares the path 'daemon/internal/plans' as its own, and #2 «A», which runs in parallel with it, declares 'daemon': the paths of the steps of a parallel step do not overlap"},
		{"a path that holds another parallel step's", parallelPaths([]string{"daemon/docs"}, []string{"daemon"}),
			koewire.RPCErrorCodeInvalidParams, "step #3 «B» declares the path 'daemon' as its own, and #2 «A», which runs in parallel with it, declares 'daemon/docs': the paths of the steps of a parallel step do not overlap"},
		{"the whole copy beside another path", parallelPaths([]string{"."}, []string{"web"}),
			koewire.RPCErrorCodeInvalidParams, "step #3 «B» declares the path 'web' as its own, and #2 «A», which runs in parallel with it, declares '.': the paths of the steps of a parallel step do not overlap"},
		// Each step's form and limits.
		{"no title", []plans.StepInput{{Title: "  "}}, koewire.RPCErrorCodeInvalidParams, "step #1 has no title"},
		{"a title too long", []plans.StepInput{{Title: long(201)}}, koewire.RPCErrorCodeInvalidParams, "step #1 has a title of 201 characters: up to 200"},
		{"a brief too long", []plans.StepInput{{Title: "A", Brief: long(20_001)}}, koewire.RPCErrorCodeInvalidParams, "step #1 «A» has a brief of 20001 characters: up to 20000"},
		{"a deliverable too long", []plans.StepInput{{Title: "A", Deliverable: long(2001)}}, koewire.RPCErrorCodeInvalidParams, "step #1 «A» has a deliverable of 2001 characters: up to 2000"},
		{"a template too long", []plans.StepInput{{Title: "A", Template: long(201)}}, koewire.RPCErrorCodeInvalidParams, "step #1 «A» has a template of 201 characters: up to 200"},
		{"an unknown kind", []plans.StepInput{{Title: "A", Kind: "verify"}}, koewire.RPCErrorCodeInvalidParams, "step #1 «A» has the unknown kind 'verify': use work, contract or review"},
		{"an unknown mode", []plans.StepInput{{Title: "A", Mode: "both"}}, koewire.RPCErrorCodeInvalidParams, "step #1 «A» has the unknown mode 'both': use serial or parallel"},
		{"an unknown level of checks", []plans.StepInput{{Title: "A", Kind: koewire.PlanStepKindReview, CheckLevel: "some"}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» has the unknown check_level 'some': use full, quick or contract, or none for the default"},
		{"a level of checks on a work step", []plans.StepInput{{Title: "A", CheckLevel: koewire.PlanCheckLevelQuick}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» is a work step and has a `check_level`, which only a review step takes"},
		{"a review that holds steps", []plans.StepInput{{Title: "A", Kind: koewire.PlanStepKindReview, Steps: []plans.StepInput{{Title: "B"}}}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» is a review step, which one agent does: it cannot hold other steps"},
		{"too many dependencies", []plans.StepInput{{Title: "Group", Mode: koewire.PlanStepModeSerial, Steps: append(depSteps, plans.StepInput{Title: "Last", DependsOn: deps21})}},
			koewire.RPCErrorCodeInvalidParams, "step #23 «Last» depends on 21 steps: up to 20 (depend on the step that holds them instead)"},
		{"the same dependency twice", []plans.StepInput{{Title: "A"}, {Title: "B", DependsOn: []string{"A", "#1"}}},
			koewire.RPCErrorCodeInvalidParams, "step #2 «B» depends twice on #1 «A»"},
		{"paths without a working copy", []plans.StepInput{{Title: "A", Paths: []string{"daemon"}}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» declares paths of its own without a working copy: set `workspace`"},
		{"too many paths", []plans.StepInput{{Title: "A", Workspace: true, Paths: paths21}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» declares 21 paths: up to 20"},
		{"a path too long", []plans.StepInput{{Title: "A", Workspace: true, Paths: []string{long(201)}}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» has a path of 201 characters: up to 200"},
		{"a path out of the project", []plans.StepInput{{Title: "A", Workspace: true, Paths: []string{"daemon/../../other"}}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» has the path '../other', which is not a path inside the project's folder (relative, with `/`, without `..`)"},
		{"an absolute path", []plans.StepInput{{Title: "A", Workspace: true, Paths: []string{"/etc"}}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» has the path '/etc', which is not a path inside the project's folder (relative, with `/`, without `..`)"},
		{"an empty path", []plans.StepInput{{Title: "A", Workspace: true, Paths: []string{" "}}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» has the path '', which is not a path inside the project's folder (relative, with `/`, without `..`)"},
		{"the same path twice", []plans.StepInput{{Title: "A", Workspace: true, Paths: []string{"daemon", "daemon/"}}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» declares the path 'daemon' twice"},
		{"too many criteria", []plans.StepInput{{Title: "A", Contract: contract(criteria21...)}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» has a contract of 21 criteria: up to 20"},
		{"a criterion without its check", []plans.StepInput{{Title: "A", Contract: &koewire.PlanContract{Criteria: []koewire.PlanCriterion{{Text: "It holds."}}}}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» has criterion 1 without its `text` or its `check`: a criterion says what must hold and how it is checked"},
		{"a criterion too long", []plans.StepInput{{Title: "A", Contract: &koewire.PlanContract{Criteria: []koewire.PlanCriterion{{Text: long(2001), Check: "x"}}}}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» has the text of criterion 1 of 2001 characters: up to 2000"},
		{"a check too long", []plans.StepInput{{Title: "A", Contract: &koewire.PlanContract{Criteria: []koewire.PlanCriterion{{Text: "x", Check: long(2001)}}}}},
			koewire.RPCErrorCodeInvalidParams, "step #1 «A» has the check of criterion 1 of 2001 characters: up to 2000"},
		// References.
		{"a dependency on a step that is not there", []plans.StepInput{{Title: "A", DependsOn: []string{"Nothing"}}},
			koewire.RPCErrorCodeNotFound, "step 'Nothing' not found"},
		{"a dependency by a title two steps have", []plans.StepInput{{Title: "Same"}, {Title: "same"}, {Title: "B", DependsOn: []string{"Same"}}},
			koewire.RPCErrorCodeConflict, "2 steps are titled 'Same' (#1, #2): name the one you mean by its number"},
		// The agents.
		{"an agent the catalogue does not have", []plans.StepInput{{Title: "A", Agent: "nobody"}}, koewire.RPCErrorCodeInvalidParams, ""},
		{"a model the default agent does not take", []plans.StepInput{{Title: "A", Model: "gpt-5"}}, koewire.RPCErrorCodeInvalidParams, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newService(t)
			f.pub.Take()
			_, _, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str("Steps"), Steps: tt.steps})
			if tt.want == "" {
				if rpcCode(err) != tt.code {
					t.Fatalf("err = %v, want %s", err, tt.code)
				}
			} else if re, ok := errors.AsType[*rpc.Error](err); !ok || re.Code != tt.code || !strings.HasPrefix(re.Message, tt.want) {
				t.Fatalf("err = %v,\nwant %s %q", err, tt.code, tt.want)
			}
			if got := f.s.List(projA); len(got) != 0 || len(f.pub.Take()) != 0 {
				t.Errorf("a refused plan was saved or published: %d plans", len(got))
			}
		})
	}
}

// The limits hold for a plan that grows, too: an edit that would go over one
// is refused and leaves the plan as it was.
func TestStepEditsKeepTheLimits(t *testing.T) {
	f := newService(t)
	rec := f.stepPlan(t, many(plans.MaxSteps))
	planID := rec.Plan.ID
	_, _, err := f.svc.AddSteps(f.user, planID, "", "", many(1))
	wantErr(t, err, koewire.RPCErrorCodeInvalidParams, "plan 1 is limited to 200 steps, and this would go over it: put what is left in another plan")

	deep := f.stepPlan(t, chain(plans.MaxStepDepth))
	_, _, err = f.svc.AddSteps(f.user, deep.Plan.ID, "Level 1", "", many(1))
	wantErr(t, err, koewire.RPCErrorCodeInvalidParams, "step #7 «Step 1» would be 7 levels deep: the tree of a plan goes up to 6")

	// A change that closes a cycle, or puts a working copy inside another.
	tree := f.stepPlan(t, []plans.StepInput{{Title: "Outer", Workspace: true, Steps: []plans.StepInput{{Title: "Inner"}}}, {Title: "Next"}})
	_, _, err = f.svc.UpdateStep(f.user, tree.Plan.ID, "Outer", plans.StepChanges{DependsOn: &[]string{"Next"}})
	if re, ok := errors.AsType[*rpc.Error](err); !ok || !strings.HasPrefix(re.Message, "dependency cycle: #1 «Outer» → #3 «Next»") {
		t.Errorf("a cycle through an update: %v", err)
	}
	_, _, err = f.svc.UpdateStep(f.user, tree.Plan.ID, "Inner", plans.StepChanges{Workspace: ptr(true)})
	wantErr(t, err, koewire.RPCErrorCodeInvalidParams, "step #2 «Inner» has a working copy inside the one of #1 «Outer»: a working copy does not hold another")
	if got := outline(ptr(f.get(t, tree.Plan.ID).Plan)); got != "#1 Outer\n  #2 Inner\n#3 Next\n" {
		t.Errorf("the plan changed:\n%s", got)
	}
}

// Steps are added inside a step and among its children, changed and
// removed with what they hold.
func TestStepEdits(t *testing.T) {
	f := newService(t)
	rec := f.stepPlan(t, sampleSteps())
	planID := rec.Plan.ID
	f.pub.Take()

	// Inside Engine, before Server; then at the end of the plan.
	rec, created, err := f.svc.AddSteps(f.user, planID, "Engine", "Server", []plans.StepInput{
		{Title: "Codec", DependsOn: []string{"Protocol"}, Steps: []plans.StepInput{{Title: "Fuzz"}}},
	})
	if err != nil || len(created) != 2 {
		t.Fatalf("add inside: %v %v", created, err)
	}
	if _, _, err := f.svc.AddSteps(f.user, planID, "", "", []plans.StepInput{{Title: "Docs"}}); err != nil {
		t.Fatal(err)
	}
	rec = f.get(t, planID)
	const added = "#1 Analysis\n#2 Build\n  #3 Engine\n    #4 Protocol\n    #8 Codec <#4\n      #9 Fuzz\n    #5 Server\n  #6 Apps <#4\n#7 Review\n#10 Docs\n"
	if got := outline(&rec.Plan); got != added {
		t.Fatalf("after adding:\n%s\nwant:\n%s", got, added)
	}
	// The event of an edit carries only what changed: the new steps, and
	// Server, which no longer follows Protocol but Codec (its status is
	// the same, so it does not travel).
	evs := f.pub.Take()
	up := evs[0].Frame.(*koewire.PlanUpsert)
	var sent []string
	for _, s := range up.Plan.Steps {
		sent = append(sent, s.Title)
	}
	if !slices.Equal(sent, []string{"Codec", "Fuzz"}) || len(up.StepIDs) != 9 {
		t.Errorf("plan.upsert of the edit: steps %v, %d ids", sent, len(up.StepIDs))
	}

	_, _, err = f.svc.AddSteps(f.user, planID, "Engine", "Apps", many(1))
	wantErr(t, err, koewire.RPCErrorCodeInvalidParams, "step #6 «Apps» is not one of the steps the new ones go among: `before` names a step of the same parent")

	// Changing a step: only what is given.
	rec, id, err := f.svc.UpdateStep(f.user, planID, "#6", plans.StepChanges{
		Title: str("Apple apps"), Brief: str("  Show it on the Mac.  "), DependsOn: &[]string{"Server", "Analysis"},
		Paths: &[]string{"App/", "assets"}, Contract: contract("It shows."), Checkpoint: ptr(true), Model: str("sonnet"),
	})
	if err != nil {
		t.Fatal(err)
	}
	apps := rec.Step(id)
	if apps.Title != "Apple apps" || val(apps.Brief) != "Show it on the Mac." || len(apps.DependsOn) != 2 || !apps.Workspace ||
		!slices.Equal(apps.Paths, []string{"App", "assets"}) || len(apps.Contract.Criteria) != 1 || !apps.Checkpoint || val(apps.Model) != "sonnet" {
		t.Errorf("after the update: %s", mustJSON(t, apps))
	}
	rec, _, err = f.svc.UpdateStep(f.user, planID, id, plans.StepChanges{NoContract: true, Model: str(""), Brief: str("")})
	if err != nil {
		t.Fatal(err)
	}
	if apps = rec.Step(id); apps.Contract != nil || apps.Model != nil || apps.Brief != nil || apps.Title != "Apple apps" {
		t.Errorf("after clearing: %s", mustJSON(t, apps))
	}

	// Removing Engine takes what it holds, and the dependencies on it.
	rec, removed, detached, err := f.svc.RemoveStep(f.user, planID, "Engine")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range removed {
		names = append(names, s.Title)
	}
	if !slices.Equal(names, []string{"Engine", "Protocol", "Codec", "Fuzz", "Server"}) || !slices.Equal(detached, []string{id}) {
		t.Errorf("removed %v, detached %v", names, detached)
	}
	if got := outline(&rec.Plan); got != "#1 Analysis\n#2 Build\n  #6 Apple apps <#1\n#7 Review\n#10 Docs\n" {
		t.Errorf("after removing:\n%s", got)
	}
	// A new step never takes the number of one that is there.
	rec, _, err = f.svc.AddSteps(f.user, planID, "", "", many(1))
	if err != nil || rec.Plan.Steps[len(rec.Plan.Steps)-1].Number != 11 {
		t.Errorf("the next number: %v", err)
	}

	_, _, err = f.svc.UpdateStep(f.user, planID, "Engine", plans.StepChanges{Title: str("x")})
	wantErr(t, err, koewire.RPCErrorCodeNotFound, "step 'Engine' not found")
	_, _, _, err = f.svc.RemoveStep(f.user, planID, "#99")
	wantErr(t, err, koewire.RPCErrorCodeNotFound, "step '#99' not found")

	// Its steps change only while the plan is being defined.
	f.setStatus(t, planID, koewire.PlanStatusArchived)
	_, _, err = f.svc.AddSteps(f.user, planID, "", "", many(1))
	wantErr(t, err, koewire.RPCErrorCodeConflict, "plan 1 is archived; its structure can only change while drafting")
}

// A contract step waits for its owner unless whoever plans says otherwise,
// whether it is created one or becomes one: a kind that changes brings its
// default, and `checkpoint`, given with it, wins.
func TestContractStepIsACheckpoint(t *testing.T) {
	f := newService(t)
	rec := f.stepPlan(t, []plans.StepInput{{Title: "Block", Steps: []plans.StepInput{
		{Title: "Contract", Kind: koewire.PlanStepKindContract},
		{Title: "Loose", Kind: koewire.PlanStepKindContract, Checkpoint: ptr(false)},
		{Title: "Work"},
	}}})
	planID := rec.Plan.ID
	checkpoint := func(rec plans.Record, title string) bool {
		t.Helper()
		s, err := rec.ResolveStep(title)
		if err != nil {
			t.Fatal(err)
		}
		return s.Checkpoint
	}
	if !checkpoint(rec, "Contract") || checkpoint(rec, "Loose") || checkpoint(rec, "Work") {
		t.Errorf("as created: %s", mustJSON(t, rec.Plan.Steps))
	}
	update := func(c plans.StepChanges) plans.Record {
		t.Helper()
		rec, _, err := f.svc.UpdateStep(f.user, planID, "Work", c)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	if rec := update(plans.StepChanges{Kind: ptr(koewire.PlanStepKindContract)}); !checkpoint(rec, "Work") {
		t.Error("a step that becomes a contract step is not a checkpoint")
	}
	// The same kind again changes nothing of what was chosen since.
	update(plans.StepChanges{Checkpoint: ptr(false)})
	if rec := update(plans.StepChanges{Kind: ptr(koewire.PlanStepKindContract), Title: str("Work")}); checkpoint(rec, "Work") {
		t.Error("naming the kind it already has made it a checkpoint again")
	}
	update(plans.StepChanges{Checkpoint: ptr(true)})
	if rec := update(plans.StepChanges{Kind: ptr(koewire.PlanStepKindWork)}); checkpoint(rec, "Work") {
		t.Error("a step that stops being a contract step is still a checkpoint")
	}
	if rec := update(plans.StepChanges{Kind: ptr(koewire.PlanStepKindContract), Checkpoint: ptr(false)}); checkpoint(rec, "Work") {
		t.Error("`checkpoint` given with the kind did not win")
	}
}

// The agent of a step is one the catalogue has, with a model it takes.
func TestStepAgents(t *testing.T) {
	f := newService(t)
	svc, err := plans.NewService(plans.ServiceDeps{Store: f.s, Projects: fakeProjects{projA: {ID: projA, Name: "Alpha", RootDirectory: &f.root}},
		Catalog: testCatalog()})
	if err != nil {
		t.Fatal(err)
	}
	second := testCatalog()["codex"]
	create := func(s plans.StepInput) error {
		s.Title = "A"
		_, _, err := svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str("Steps"), Steps: []plans.StepInput{s}})
		return err
	}
	if err := create(plans.StepInput{Agent: second.ID, Model: second.Models[0].ID}); err != nil {
		t.Errorf("an agent of the catalogue with its model: %v", err)
	}
	if err := create(plans.StepInput{Model: "opus"}); err != nil {
		t.Errorf("a model of the default agent: %v", err)
	}
	// An agent that lists no models takes any name, within the limit.
	open := testCatalog()["gemini"]
	if err := create(plans.StepInput{Agent: open.ID, Model: "any-model"}); err != nil {
		t.Errorf("a model of an agent that lists none: %v", err)
	}
	wantErr(t, create(plans.StepInput{Agent: open.ID, Model: strings.Repeat("m", 201)}), koewire.RPCErrorCodeInvalidParams,
		"step #1 «A» has a model of 201 characters: up to 200")
	// No agent does a step that holds others.
	_, _, err = svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str("Steps"), Steps: []plans.StepInput{
		{Title: "A", Agent: second.ID, Steps: []plans.StepInput{{Title: "B"}}}}})
	wantErr(t, err, koewire.RPCErrorCodeInvalidParams,
		"step #1 «A» holds other steps and has an `agent`, which only a step that an agent does takes: set it on the steps it holds")
	for name, s := range map[string]plans.StepInput{
		"an unknown agent":                {Agent: "nobody"},
		"a model of another agent":        {Agent: second.ID, Model: "opus"},
		"another agent's model by itself": {Model: second.Models[0].ID},
	} {
		if err := create(s); rpcCode(err) != koewire.RPCErrorCodeInvalidParams {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A plan made of steps that cannot be run as it is (a review with no
// contract to judge) is not launched: it is refused with that reason, and
// the plan stays as it was.
func TestStepPlanWithLaterPartsIsNotLaunched(t *testing.T) {
	f := newRunFixture(t)
	rec := f.stepPlan(t, sampleSteps())
	_, err := f.runs.Start(rec.Plan.ID, f.user)
	wantErr(t, err, koewire.RPCErrorCodeInvalidParams, fmt.Sprintf("plan %d cannot be started: %s", rec.Plan.Number, sampleStepsRefusal))
	got := f.get(t, rec.Plan.ID)
	if got.Plan.Status != koewire.PlanStatusDrafting || got.Plan.Run != nil || len(f.started) != 0 {
		t.Errorf("after the refusal: status %s, run %v, started %v", got.Plan.Status, got.Plan.Run, f.started)
	}
	if entries, _ := os.ReadDir(f.worktrees); len(entries) != 0 {
		t.Errorf("the refused launch left %d entries in the worktrees' folder", len(entries))
	}
	// Its needs, its items and its end are read as any plan's: nothing.
	if pn := f.runs.Needs(&got); len(pn.Needs) != 0 {
		t.Errorf("needs of a plan of steps being defined: %+v", pn.Needs)
	}
	if _, err := f.svc.Archive(f.user, rec.Plan.ID); err != nil {
		t.Errorf("archiving a plan of steps: %v", err)
	}
}

// A client reads a plan made of steps and never writes one: plan.get gives
// its list of steps, plan.step each one in full, and both survive a
// restart of the engine.
func TestStepPlanThroughTheProtocol(t *testing.T) {
	dir := filepath.Join(t.TempDir(), plans.DirName)
	root := t.TempDir()
	pub := &busrec.Recorder{}
	e := startRestartEngine(t, dir, root, pub)
	rec, _, err := e.svc.CreatePlan(plans.Actor{Kind: plans.ActorSession, SessionID: "s"}, projA, plans.PlanFields{Title: str("Steps"), Steps: sampleSteps()})
	if err != nil {
		t.Fatal(err)
	}
	planID := rec.Plan.ID
	read := func(e *restartEngine) string {
		t.Helper()
		got := restartCall[koewire.PlanGetResult](t, e, koewire.MethodPlanGet, koewire.PlanGetParams{PlanID: planID})
		if len(got.Plan.Steps) != 7 {
			t.Fatalf("plan.get: %d steps", len(got.Plan.Steps))
		}
		out := mustJSON(t, got.Plan)
		for _, s := range got.Plan.Steps {
			if s.Brief != nil || s.Contract != nil || s.Paths != nil || s.Status == nil {
				t.Errorf("plan.get carries step #%d as %s", s.Number, mustJSON(t, s))
			}
			res := rpctest.Dispatch(t, e.reg, device(), &koewire.RPC{ID: "s", Method: koewire.MethodPlanStep, Params: map[string]any{"plan_id": planID, "step_id": s.ID}})
			full := rpctest.Decode[koewire.PlanStepResult](t, res)
			out += "\n" + mustJSON(t, full.Step)
		}
		list := restartCall[koewire.PlanListResult](t, e, koewire.MethodPlanList, koewire.PlanListParams{ProjectID: projA})
		if len(list.Plans) != 1 || val(list.Plans[0].StepCount) != 7 {
			t.Errorf("plan.list: %s", mustJSON(t, list.Plans))
		}
		return out
	}
	before := read(e)
	if !strings.Contains(before, `"brief":"Add the method to the schema."`) || !strings.Contains(before, `"criteria":[{"text":"The method answers."`) {
		t.Errorf("plan.step does not give the brief and the contract:\n%s", before)
	}
	if after := read(startRestartEngine(t, dir, root, pub)); after != before {
		t.Errorf("after the restart:\n%s\nbefore:\n%s", after, before)
	}

	// An unknown step is not found.
	res := rpctest.Dispatch(t, e.reg, device(), &koewire.RPC{ID: "s", Method: koewire.MethodPlanStep, Params: map[string]any{"plan_id": planID, "step_id": planID}})
	wantRPCError(t, "an unknown step", res, koewire.RPCErrorCodeNotFound, "not found")

	res = dispatchRaw(t, e.reg, koewire.MethodPlanStart, koewire.PlanStartParams{PlanID: planID})
	if res.Error == nil {
		t.Error("plan.start of a plan of steps answered without an error")
	}
}

// No method of the protocol writes the tree of steps: a client reads a
// step, and answers or skips a stopped one.
func TestNoMethodWritesSteps(t *testing.T) {
	known := []string{koewire.MethodPlanStep, koewire.MethodPlanAnswerStep, koewire.MethodPlanSkipStep}
	for name := range koewire.Methods {
		if strings.Contains(name, "step") && !slices.Contains(known, name) && !strings.Contains(name, "closing_step") {
			t.Errorf("%s: the protocol's methods on steps are %v", name, known)
		}
	}
}

func TestNumbered(t *testing.T) {
	if got := plans.Numbered(3, "Title"); got != "#3 «Title»" {
		t.Errorf("numbered: %q", got)
	}
}
