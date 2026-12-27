// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// A plan made of steps that changes after its launch: its agents add steps
// while it runs, and its owner changes it while it is stopped.

// adds is add_steps from the agent of the step with that number.
func (f *stepFixture) adds(t *testing.T, number int64, parent, before string, in ...plans.StepInput) error {
	t.Helper()
	_, _, err := f.runs.GrowSteps(plans.AgentJob{ID: f.agent(t, number).ID}, parent, before, in)
	f.runs.Wait()
	return err
}

// refused fails unless err is a refusal that says every one of words.
func refused(t *testing.T, what string, err error, words ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s was not refused", what)
	}
	has(t, "the refusal of "+what, err.Error(), words...)
}

// runsInOrder does, one after the other, the steps with those numbers,
// each of which must be the only one at work when its turn comes.
func (f *stepFixture) runsInOrder(t *testing.T, planID string, numbers ...int64) {
	t.Helper()
	for _, n := range numbers {
		if got := f.working(); !slices.Equal(got, []int64{n}) {
			t.Fatalf("when #%d should run alone: working %v (%s)", n, got, f.statuses(t, planID))
		}
		f.do(t, n, fmt.Sprintf("step-%d.txt", n))
	}
}

// A planner adds nothing before its own step, whatever `before` names: a
// step put there would start beside it, in its own copy when it has one,
// and would outlive the planner's next agent, which plans again. What it
// adds goes behind it: after what it added before, or before one of the
// steps after it, also one it added.
func TestPlannerAddsNothingBeforeItsOwnStep(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true}, {Title: "After"}}).Plan.ID
	const planned = "1 Plan, 2 After"
	for _, in := range []plans.StepInput{{Title: "Beside"}, {Title: "Beside", Workspace: true}} {
		for _, before := range []string{"1", "Plan", f.step(t, planID, 1).ID} {
			refused(t, "a step before the planner's own (`before` "+before+")", f.adds(t, 1, "", before, in),
				"no step was added", "step #1 «Plan» is your own: the steps a planner adds go behind it")
		}
	}
	if got := f.titles(t, planID); got != planned || !slices.Equal(f.working(), []int64{1}) {
		t.Fatalf("the refusals changed the plan: %s, working %v", got, f.working())
	}
	// Behind it: last of what it added, before a step after it, and before
	// one it added.
	for _, c := range []struct{ title, before string }{{"One", ""}, {"Two", ""}, {"Zero", "One"}, {"Last", "After"}} {
		if err := f.adds(t, 1, "", c.before, plans.StepInput{Title: c.title, Workspace: c.title == "Two"}); err != nil {
			t.Fatalf("adding «%s» before «%s»: %v", c.title, c.before, err)
		}
	}
	const grown = "1 Plan, 5 Zero, 3 One, 4 Two, 6 Last, 2 After"
	if got := f.titles(t, planID); got != grown {
		t.Fatalf("what the planner added: %s", got)
	}
	// None of them starts while it plans, and a fresh planner starts without
	// them all.
	if got := f.statuses(t, planID); got != "1 running, 5 pending, 3 pending, 4 pending, 6 pending, 2 pending" || !slices.Equal(f.working(), []int64{1}) {
		t.Fatalf("while the planner plans: %s, working %v", got, f.working())
	}
	f.restartEngine(t)
	if got := f.titles(t, planID); got != planned || !slices.Equal(f.working(), []int64{1}) {
		t.Fatalf("after a restart with the planner at work: %s, working %v", got, f.working())
	}
}

// A plan with a planner step runs: its agent is told it plans, adds steps
// with add_steps, and they go behind it, in the order given and where it
// says, wait for it, and run in that order once it is done, each told what
// the planner left; who added them is in each, and plan_status counts them.
func TestPlannerAddsTheStepsThatRunBehindIt(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true, Brief: "Decide the work."}, {Title: "After"}}).Plan.ID
	planner := f.agent(t, 1)
	// It names the tool that gives the templates to start from, after
	// what it says of the steps it adds, which «Each» is.
	// It builds nothing, and it does write what its own brief asks it to
	// leave for the steps it adds, as the planner of a template that writes
	// a plan with its commit is asked.
	has(t, "the planner's brief", planner.Prompt, "Your step is a PLANNER: you do not build. The one exception is what your brief asks you to "+
		"leave written for the steps you add (a plan, a design): write that, and commit it. Find out what is needed", "add them with `add_steps`",
		"start once you close yours. Each is done by a fresh agent that knows only its brief",
		"what you decided and why. `plan_templates` lists the templates of steps to start from, each with its guide.")
	if !slices.Contains(planner.AllowedTools, "mcp__koecode__add_steps") {
		t.Errorf("the planner may not call add_steps: %v", planner.AllowedTools)
	}
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "First", Brief: "Do the first."}, plans.StepInput{Title: "Second"}); err != nil {
		t.Fatal(err)
	}
	// A later call goes after what it added before; `before` says otherwise.
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Third"}); err != nil {
		t.Fatal(err)
	}
	if err := f.adds(t, 1, "", "Second", plans.StepInput{Title: "Between"}); err != nil {
		t.Fatal(err)
	}
	const grown = "1 Plan, 3 First, 6 Between, 4 Second, 5 Third, 2 After"
	if got := f.titles(t, planID); got != grown {
		t.Fatalf("the plan after the planner added steps: %s", got)
	}
	if got := f.statuses(t, planID); got != "1 running, 3 pending, 6 pending, 4 pending, 5 pending, 2 pending" || !slices.Equal(f.working(), []int64{1}) {
		t.Fatalf("while the planner plans: %s, working %v", got, f.working())
	}
	rec := f.get(t, planID)
	for _, n := range []int64{3, 4, 5, 6} {
		if s := f.step(t, planID, n); text(s.AddedBy) != rec.Plan.Steps[0].ID || s.ParentID != nil || s.Auto {
			t.Errorf("an added step: %s", mustJSON(t, s))
		}
	}
	if s := f.step(t, planID, 2); s.AddedBy != nil {
		t.Errorf("a step of whoever planned says an agent added it: %s", mustJSON(t, s))
	}
	if f.count(plans.RunStepsAdded, planID) != 3 {
		t.Errorf("events: %v", f.eventKinds())
	}
	f.do(t, 1, "plan.txt")
	has(t, "the brief of the first added step", f.agent(t, 3).Prompt, "Do the first.", "- #1 «Plan»", "What it did: step 1 did its part")
	f.runsInOrder(t, planID, 3, 6, 4, 5, 2)
	done := f.completed(t, planID)
	has(t, "plan_status", plans.StatusReport(&done, plans.StatusInput{}), "Added by its agents while it runs: 4 of the 30 steps it allows")
	if got := f.titles(t, planID); got != grown {
		t.Errorf("the plan at its end: %s", got)
	}
}

// A work step splits: its agent adds steps inside its own and closes it
// with `split`. They wait while that agent works, start once what it left
// is committed, each told what it left, and the step is done when they are.
// `split` with nothing added and `done` with steps added are refused.
func TestWorkStepSplitsIntoStepsInsideIt(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{{Title: "Big"}, {Title: "After"}})
	planID, wt := rec.Plan.ID, rec.Plan.Run.Worktrees[0].Path
	j := f.agent(t, 1)
	has(t, "the worker's system prompt", j.SystemPrompt, "is split: add the steps it divides into with `add_steps`", "outcome `split`")
	write(t, filepath.Join(j.Dir, "own.txt"), "what the splitting agent did itself\n")
	split := handoff("step 1")
	split.Outcome = plans.StepSplit
	refused(t, "a split with no step added", f.finish(t, 1, split), "`split` closes a step whose agent added steps inside it, and yours holds none")
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Part one"}, plans.StepInput{Title: "Part two"}); err != nil {
		t.Fatal(err)
	}
	if got := f.titles(t, planID); got != "1 Big, 3 Part one, 4 Part two, 2 After" {
		t.Fatalf("the plan after the split: %s", got)
	}
	big := f.step(t, planID, 1)
	for _, n := range []int64{3, 4} {
		if s := f.step(t, planID, n); text(s.ParentID) != big.ID || text(s.AddedBy) != big.ID {
			t.Errorf("a step of the split: %s", mustJSON(t, s))
		}
	}
	if got := f.statuses(t, planID); got != "1 running, 3 pending, 4 pending, 2 pending" || !slices.Equal(f.working(), []int64{1}) {
		t.Fatalf("while the agent that splits works: %s, working %v", got, f.working())
	}
	// plan_status counts the step its agent is splitting among those an
	// agent does, and lists it as running.
	has(t, "plan_status while a step is being split", f.status(t, planID), "Steps (4, those an agent does): 1 running, 3 pending.", "Running:\n- #1 «Big»")
	refused(t, "done with steps added", f.finish(t, 1, handoff("step 1")), "you added 2 steps inside yours", "Close it with outcome `split`")
	if err := f.finish(t, 1, split); err != nil {
		t.Fatal(err)
	}
	f.exit(t, j.ID, provider.PrintExit{})
	if got := f.statuses(t, planID); got != "1 running, 3 running, 4 pending, 2 pending" || !slices.Equal(f.working(), []int64{3}) {
		t.Fatalf("once the agent that split ended: %s, working %v", got, f.working())
	}
	// From here it holds its steps and has no agent: it is not counted.
	has(t, "plan_status once the step was split", f.status(t, planID), "Steps (3, those an agent does): 1 running, 2 pending.", "Running:\n- #3 «Part one»")
	if out := gitT(t, wt, "status", "--porcelain"); out != "" {
		t.Errorf("what the agent that split left is not committed: %s", out)
	}
	if big = f.step(t, planID, 1); big.EndCommit == nil || big.FinishedAt != nil || big.Handoff == nil {
		t.Errorf("the step that split, while its steps run: %s", mustJSON(t, big))
	}
	has(t, "the brief of a step of the split", f.agent(t, 3).Prompt, "It is part of: #1 «Big»", "- #1 «Big»", "What it did: step 1 did its part")
	f.runsInOrder(t, planID, 3, 4)
	if big = f.step(t, planID, 1); big.FinishedAt == nil {
		t.Fatalf("the step that split is not done with its steps: %s", f.statuses(t, planID))
	}
	has(t, "the brief of the step after the split", f.agent(t, 2).Prompt, "- #1 «Big»", "- #3 «Part one»", "- #4 «Part two»")
	f.runsInOrder(t, planID, 2)
	f.completed(t, planID)
	for _, file := range []string{"own.txt", "step-3.txt", "step-4.txt", "step-2.txt"} {
		if !exists(filepath.Join(wt, file)) {
			t.Errorf("%s is not in the plan's copy", file)
		}
	}
}

// The steps an agent adds take the agent and the model of its step when
// they name neither: the user chose them for that work, and the agent that
// splits it need not know them. A review it adds takes those of the review
// that judges its step, as the reviews of its block are done. A model goes
// with its agent: a step that names another agent takes that agent's
// default model, and one that names a model alone keeps it on the agent it
// takes. A step that holds others has neither: its steps take them. The
// first of them is launched with them.
func TestAddedStepsTakeTheAgentOfTheStepThatAddsThem(t *testing.T) {
	settings := &fakeAgentSettings{}
	f := newStepFixtureWith(t, func(cfg *plans.RunConfig) {
		cfg.Catalog, cfg.AgentSettings = unattendedCatalog(), settings
		cfg.Service.ChooseAgentsWith(unattendedCatalog(), settings)
	})
	planID := f.launch(t, []plans.StepInput{
		{Title: "Block", Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
			{Title: "Build", Agent: "gemini", Model: "gemini-pro"},
			{Title: "Review", Kind: koewire.PlanStepKindReview, Agent: "claude_code", Model: "opus"},
		}},
	}).Plan.ID
	j := f.agent(t, 2)
	if err := f.adds(t, 2, "", "",
		plans.StepInput{Title: "Part one"},
		plans.StepInput{Title: "Part two", Agent: "codex"},
		plans.StepInput{Title: "Part three", Agent: "gemini"},
		plans.StepInput{Title: "Part four", Model: "gemini-flash"},
		plans.StepInput{Title: "Parts", Steps: []plans.StepInput{{Title: "Part five"}}},
		plans.StepInput{Title: "Its review", Kind: koewire.PlanStepKindReview},
	); err != nil {
		t.Fatal(err)
	}
	for n, want := range map[int64]string{
		4: "gemini gemini-pro", 5: "codex ", 6: "gemini gemini-pro", 7: "gemini gemini-flash",
		8: " ", 9: "gemini gemini-pro", 10: "claude_code opus",
	} {
		if s := f.step(t, planID, n); text(s.Agent)+" "+text(s.Model) != want {
			t.Errorf("the agent and the model of #%d «%s»: %q %q, want %q", n, s.Title, text(s.Agent), text(s.Model), want)
		}
	}
	split := handoff("step 2")
	split.Outcome = plans.StepSplit
	if err := f.finish(t, 2, split); err != nil {
		t.Fatal(err)
	}
	f.exit(t, j.ID, provider.PrintExit{})
	if first := f.agent(t, 4); first.Agent != "gemini" || first.Model != "gemini-pro" {
		t.Errorf("the first step added is launched on %q %q, want gemini gemini-pro", first.Agent, first.Model)
	}
}

// guardedPlan is a step that is over, a block with a frozen contract, a
// planner, work, its review and a step after it, and a step after the
// block: 1 Earlier, 2 Block, 3 Prep, 4 Plan, 5 Build, 6 Review, 7 Wrap,
// 8 After.
func guardedPlan() []plans.StepInput {
	return []plans.StepInput{
		{Title: "Earlier"},
		{Title: "Block", Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
			{Title: "Prep"},
			{Title: "Plan", Planner: true},
			{Title: "Build"},
			{Title: "Review", Kind: koewire.PlanStepKindReview},
			{Title: "Wrap"},
		}},
		{Title: "After"},
	}
}

// An agent adds steps only where it is. Each of these is refused and
// leaves the plan as it was: inside a step that is over, outside the step
// that holds it, inside a step that is not its own, before its own, after
// the review that covers it, with a contract written, with a contract step
// that is not a checkpoint, with a contract step for a contract that is
// frozen; from a reviewer, from a job that is not live, and once it closed
// its step. Who adds is the caller's live job, whatever the call says.
func TestAgentAddsStepsOnlyWhereItIs(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, guardedPlan()).Plan.ID
	f.do(t, 1, "earlier.txt")
	// A step that is not a planner reaches its own step alone.
	refused(t, "a worker adding beside itself", f.adds(t, 3, "2", "", plans.StepInput{Title: "X"}),
		"step #2 «Block» is not yours to add steps to", "inside your own step (#3)")
	f.do(t, 3, "prep.txt")
	if got := f.working(); !slices.Equal(got, []int64{4}) {
		t.Fatalf("the planner is not at work: %v", got)
	}
	before := f.titles(t, planID)
	one := plans.StepInput{Title: "X"}
	for _, c := range []struct {
		what           string
		parent, before string
		in             plans.StepInput
		words          []string
	}{
		{"steps inside a step that is over", "1", "", one, []string{"step #1 «Earlier» is not yours to add steps to"}},
		{"steps outside the step that holds it", "8", "", one, []string{"step #8 «After» is not yours to add steps to", "behind yours in the step that holds it"}},
		{"steps inside a step it did not add", "5", "", one, []string{"step #5 «Build» is not yours to add steps to"}},
		{"steps before a step that is before its own", "", "3", one, []string{"step #3 «Prep» is before yours: the steps a planner adds go behind it"}},
		{"steps before its own", "", "4", one, []string{"step #4 «Plan» is your own: the steps a planner adds go behind it"}},
		{"steps before its own, with a copy of their own", "2", "Plan", plans.StepInput{Title: "X", Workspace: true},
			[]string{"step #4 «Plan» is your own: the steps a planner adds go behind it"}},
		{"steps among the steps of another step", "", "8", one, []string{"`before` names a step of the same parent"}},
		{"a step after the review that covers it", "", "7", one, []string{"«X» would go after the review that covers your step (#6 «Review», of #2 «Block»)",
			"add it before that review step"}},
		{"a step with its contract written", "", "", plans.StepInput{Title: "X", Contract: contract("It works.")},
			[]string{"«X» comes with its contract written, and a contract is approved by the plan's owner"}},
		{"a contract step that is not a checkpoint", "4", "", plans.StepInput{Title: "C", Kind: koewire.PlanStepKindContract, Checkpoint: ptrTo(false)},
			[]string{"«C» is a contract step that is not a checkpoint"}},
		{"a contract step for a frozen contract", "", "", plans.StepInput{Title: "C", Kind: koewire.PlanStepKindContract},
			[]string{"cannot run with that change", "#2 «Block», whose contract it writes, already has it written"}},
	} {
		refused(t, c.what, f.adds(t, 4, c.parent, c.before, c.in), append(c.words, "")...)
		if got := f.titles(t, planID); got != before {
			t.Fatalf("%s changed the plan: %s", c.what, got)
		}
	}
	if texts, frozen := f.criteria(t, planID, 2); !frozen || !slices.Equal(texts, []string{"It builds.", "Its tests pass."}) {
		t.Fatalf("the frozen contract: %v, frozen %v", texts, frozen)
	}
	// A job that is not live adds nothing, whatever it says it is.
	_, _, err := f.runs.GrowSteps(plans.AgentJob{ID: "no-such-job", PlanID: planID, Role: plans.AgentWorker}, "", "", []plans.StepInput{one})
	refused(t, "a job that is not live", err)
	// What it may: behind it, before the review.
	if err := f.adds(t, 4, "", "", plans.StepInput{Title: "More", Steps: []plans.StepInput{{Title: "Inside"}}}); err != nil {
		t.Fatal(err)
	}
	// And inside a step it added.
	if err := f.adds(t, 4, "More", "", plans.StepInput{Title: "Inside too"}); err != nil {
		t.Fatal(err)
	}
	const grown = "1 Earlier, 2 Block, 3 Prep, 4 Plan, 9 More, 10 Inside, 11 Inside too, 5 Build, 6 Review, 7 Wrap, 8 After"
	if got := f.titles(t, planID); got != grown {
		t.Fatalf("the plan after what it may add: %s", got)
	}
	// Once it closed its step it adds no more.
	j := f.agent(t, 4)
	if err := f.finish(t, 4, handoff("the planner")); err != nil {
		t.Fatal(err)
	}
	_, _, err = f.runs.GrowSteps(plans.AgentJob{ID: j.ID}, "", "", []plans.StepInput{one})
	refused(t, "an agent that closed its step", err)
	f.exit(t, j.ID, provider.PrintExit{})
	f.runsInOrder(t, planID, 10, 11, 5)
	// A reviewer adds nothing.
	_, _, err = f.runs.GrowSteps(plans.AgentJob{ID: f.agent(t, 6).ID}, "", "", []plans.StepInput{one})
	refused(t, "a reviewer", err)
	if got := f.titles(t, planID); got != grown {
		t.Fatalf("the plan after the refusals: %s", got)
	}
	f.judges(t, 6)
	f.runsInOrder(t, planID, 7, 8)
	if f.completed(t, planID); f.unreviewed(t, planID) != true {
		// Wrap and After changed files after the review, as planned.
		t.Errorf("unreviewed: %v", f.unreviewed(t, planID))
	}
}

// What an agent adds passes the checks of a plan being defined, the whole
// call or nothing: steps that run in parallel without a copy of their own,
// or with paths one inside another's; a review with no contract to judge; a
// dependency or an agent the plan does not have; one step of the batch
// without a title. What passes them runs: steps in parallel get their
// working copies made, work at the same time and are delivered.
func TestWhatAnAgentAddsPassesThePlansChecks(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true}, {Title: "After"}})
	planID, wt := rec.Plan.ID, rec.Plan.Run.Worktrees[0].Path
	fan := func(a, b plans.StepInput) plans.StepInput {
		return plans.StepInput{Title: "Fan", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{a, b}}
	}
	for _, c := range []struct {
		what  string
		in    []plans.StepInput
		words []string
	}{
		{"parallel steps without a copy of their own", []plans.StepInput{fan(plans.StepInput{Title: "A"}, plans.StepInput{Title: "B"})},
			[]string{"has no working copy of its own"}},
		{"parallel steps with a path inside another's", []plans.StepInput{fan(
			plans.StepInput{Title: "A", Workspace: true, Paths: []string{"src"}}, plans.StepInput{Title: "B", Workspace: true, Paths: []string{"src/b"}})},
			[]string{"src"}},
		{"a review with no contract", []plans.StepInput{{Title: "Judge", Kind: koewire.PlanStepKindReview}},
			[]string{"cannot run with that change", "is a review step and no step that holds it has a contract"}},
		{"a dependency the plan does not have", []plans.StepInput{{Title: "A", DependsOn: []string{"Nowhere"}}}, []string{"Nowhere"}},
		{"an agent the plan does not have", []plans.StepInput{{Title: "A", Agent: "no-such-agent"}}, []string{"no-such-agent"}},
		{"a batch with one step that is wrong", []plans.StepInput{{Title: "Fine"}, {Title: "  "}}, []string{"has no title"}},
	} {
		refused(t, c.what, f.adds(t, 1, "", "", c.in...), c.words...)
		if got := f.titles(t, planID); got != "1 Plan, 2 After" {
			t.Fatalf("%s left the plan half done: %s", c.what, got)
		}
	}
	if err := f.adds(t, 1, "", "", fan(
		plans.StepInput{Title: "A", Workspace: true, Paths: []string{"a"}}, plans.StepInput{Title: "B", Workspace: true, Paths: []string{"b"}})); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 1)
	if got := f.working(); !slices.Equal(got, []int64{4, 5}) {
		t.Fatalf("the added parallel steps: working %v (%s)", got, f.statuses(t, planID))
	}
	a, b := f.agent(t, 4), f.agent(t, 5)
	if a.Dir == b.Dir || a.Dir == wt || b.Dir == wt {
		t.Fatalf("the added parallel steps do not work each in a copy of its own: %s, %s (the plan's: %s)", a.Dir, b.Dir, wt)
	}
	for n, j := range map[int64]provider.PrintJob{4: a, 5: b} {
		file := map[int64]string{4: "a/a.txt", 5: "b/b.txt"}[n]
		if err := os.MkdirAll(filepath.Dir(filepath.Join(j.Dir, file)), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(j.Dir, file), file+"\n")
		if err := f.finish(t, n, handoff(fmt.Sprintf("step %d", n))); err != nil {
			t.Fatal(err)
		}
		f.exit(t, j.ID, provider.PrintExit{})
	}
	f.runsInOrder(t, planID, 2)
	f.completed(t, planID)
	for _, file := range []string{"a/a.txt", "b/b.txt", "step-2.txt"} {
		if !exists(filepath.Join(wt, file)) {
			t.Errorf("%s was not delivered to the plan's copy", file)
		}
	}
}

// The plan's limit of added steps stops it for its owner: the call that
// would go over it adds nothing and tells the agent to end, its step stops
// with the reason and the ways out, the owner hears of it and plan_status
// shows it. Raising the limit and answering launches a fresh agent, which
// starts without what the one before added and plans again.
func TestTheLimitOfAddedStepsStopsThePlanForItsOwner(t *testing.T) {
	f := newStepFixture(t)
	planID := f.stepPlan(t, []plans.StepInput{{Title: "Plan", Planner: true}, {Title: "After"}}).Plan.ID
	if _, err := f.svc.UpdatePlan(f.user, planID, plans.PlanFields{MaxAddedSteps: ptrTo(int64(2))}); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.UpdatePlan(f.user, planID, plans.PlanFields{MaxAddedSteps: ptrTo(int64(201))})
	refused(t, "a limit over the most steps of a plan", err, "max_added_steps must be between 0 and 200")
	f.start(t, planID)
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "One"}, plans.StepInput{Title: "Two"}); err != nil {
		t.Fatal(err)
	}
	f.sent()
	j := f.agent(t, 1)
	refused(t, "a step over the limit", f.adds(t, 1, "", "", plans.StepInput{Title: "Three", Steps: []plans.StepInput{{Title: "Four"}}}),
		"no step was added: the plan's limit of steps added while it runs is 2: its agents added 2 and this would add 2 more",
		"Your step is stopped for the plan's owner", "End now.")
	const capped = "1 Plan, 3 One, 4 Two, 2 After"
	if got := f.titles(t, planID); got != capped {
		t.Fatalf("the plan at its limit: %s", got)
	}
	// It adds no more, and its end is not a cut-off.
	_, _, err = f.runs.GrowSteps(plans.AgentJob{ID: j.ID}, "", "", []plans.StepInput{{Title: "Again"}})
	refused(t, "an agent stopped at the limit", err)
	f.exit(t, j.ID, provider.PrintExit{})
	s := f.step(t, planID, 1)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonGrowth || s.Relaunched != nil {
		t.Fatalf("the planner at the limit: %s", mustJSON(t, s))
	}
	has(t, "the stop", f.told(t, planID, s), "its agent asked to add 2 steps", "limit of steps added while it runs is 2",
		"Raise the limit (update_plan with `max_added_steps`)", "remove steps that have not started (remove_step)", "or skip it")
	stopIs(t, s, texts.CodePlanStopGrowth, map[string]any{"asked": 2, "added": 2, "limit": 2})
	rec := f.get(t, planID)
	if rec.Plan.Status != koewire.PlanStatusNeedsAttention || len(f.running()) != 0 {
		t.Fatalf("at the limit: %s, working %v", rec.Plan.Status, f.working())
	}
	has(t, "plan_status", plans.StatusReport(&rec, plans.StatusInput{}),
		"#1 «Plan» (its agent asked for more steps than the plan's limit of added steps): ", "Added by its agents while it runs: 2 of the 2 steps it allows")
	// The notice tells the plan's owner the stop in the owner's words, with
	// the tools that answer it, which what a client is sent does not say.
	notices := f.sent()
	if len(notices) == 0 || !strings.Contains(notices[0].digest.Text, "STOPPED (its agent asked for more steps than the plan's limit of added steps)") {
		t.Fatalf("the owner's notice: %+v", notices)
	}
	has(t, "the owner's notice", notices[0].digest.Text, "Raise the limit (update_plan with `max_added_steps`)", "remove steps that have not started (remove_step)")
	if strings.Contains(s.Stop.Text.Text, "max_added_steps") || strings.Contains(notices[0].digest.Text, s.Stop.Text.Text) {
		t.Errorf("the owner's notice says what a client is sent (%s): %s", s.Stop.Text.Text, notices[0].digest.Text)
	}

	// The engine restarts: the plan is as it was, stopped, and nothing runs.
	f.restartEngine(t)
	if got := f.get(t, planID); got.Plan.Status != koewire.PlanStatusNeedsAttention || len(f.running()) != 0 || f.titles(t, planID) != capped {
		t.Fatalf("after a restart at the limit: %s, working %v, %s", got.Plan.Status, f.working(), f.titles(t, planID))
	}

	// One way out: raise the limit and answer.
	if _, err := f.svc.UpdatePlan(f.user, planID, plans.PlanFields{MaxAddedSteps: ptrTo(int64(5))}); err != nil {
		t.Fatal(err)
	}
	f.answer(t, planID, "1", "")
	if got := f.titles(t, planID); got != "1 Plan, 2 After" || !slices.Equal(f.working(), []int64{1}) {
		t.Fatalf("the fresh planner does not start from the plan as it was planned: %s, working %v", got, f.working())
	}
	has(t, "the fresh planner's brief", f.agent(t, 1).Prompt, "The steps an agent of this step added before you (`add_steps`), if any, were removed with it")
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "One"}, plans.StepInput{Title: "Two"}, plans.StepInput{Title: "Three"}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 1)
	// The numbers of the steps that were removed are given again.
	f.runsInOrder(t, planID, 3, 4, 5, 2)
	f.completed(t, planID)
}

// The other ways out of the limit: removing a step that has not started
// makes room, and the answer launches a fresh agent that adds what it
// needs; and skipping the step gives it up. A limit of none lets no agent
// add a step.
func TestTheLimitOfAddedStepsIsLeftByRemovingOrSkipping(t *testing.T) {
	f := newStepFixture(t)
	planID := f.stepPlan(t, []plans.StepInput{{Title: "Plan", Planner: true}, {Title: "Split"}, {Title: "After"}}).Plan.ID
	if _, err := f.svc.UpdatePlan(f.user, planID, plans.PlanFields{MaxAddedSteps: ptrTo(int64(1))}); err != nil {
		t.Fatal(err)
	}
	f.start(t, planID)
	if err := f.adds(t, 1, "", "After", plans.StepInput{Title: "One"}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 1)
	// The step after splits, and there is no room.
	j := f.agent(t, 2)
	refused(t, "a split over the limit", f.adds(t, 2, "", "", plans.StepInput{Title: "Part"}), "limit of steps added while it runs is 1")
	f.exit(t, j.ID, provider.PrintExit{})
	if s := f.step(t, planID, 2); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonGrowth {
		t.Fatalf("the step that would split: %s", mustJSON(t, s))
	}
	// A step that ran is not removed to make room; one that has not is.
	_, _, _, err := f.svc.RemoveStep(f.user, planID, "1")
	refused(t, "removing a step that is done", err, "step #1 «Plan» is done: only a step that has not started is removed")
	if _, _, _, err := f.svc.RemoveStep(f.user, planID, "One"); err != nil {
		t.Fatal(err)
	}
	if got := f.titles(t, planID); got != "1 Plan, 2 Split, 3 After" {
		t.Fatalf("the plan with room made: %s", got)
	}
	f.answer(t, planID, "2", "")
	j = f.agent(t, 2)
	if err := f.adds(t, 2, "", "", plans.StepInput{Title: "Part"}); err != nil {
		t.Fatal(err)
	}
	split := handoff("step 2")
	split.Outcome = plans.StepSplit
	if err := f.finish(t, 2, split); err != nil {
		t.Fatal(err)
	}
	f.exit(t, j.ID, provider.PrintExit{})
	f.runsInOrder(t, planID, 4, 3)
	f.completed(t, planID)

	// A limit of none, and the step skipped.
	none := f.stepPlan(t, []plans.StepInput{{Title: "Only"}}).Plan.ID
	if _, err := f.svc.UpdatePlan(f.user, none, plans.PlanFields{MaxAddedSteps: ptrTo(int64(0))}); err != nil {
		t.Fatal(err)
	}
	f.start(t, none)
	j = f.agent(t, 1)
	refused(t, "a step with a limit of none", f.adds(t, 1, "", "", plans.StepInput{Title: "Part"}), "limit of steps added while it runs is 0")
	f.exit(t, j.ID, provider.PrintExit{})
	if _, _, err := f.runs.SkipStep(none, "1"); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	f.completed(t, none)
}

// The owner of a plan changes its steps while it is stopped, and not while
// it runs: paused, steps that have not started are added, changed and
// removed, and what started is not; resumed, the plan runs as it was left.
func TestOwnerChangesTheStepsOfAStoppedPlan(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "A"}, {Title: "B"}, {Title: "C"}}).Plan.ID
	one := []plans.StepInput{{Title: "D"}}
	const running = "is running: its steps change while it is stopped. Pause it (pause_plan), or wait for it to stop for you, and try again"
	_, _, err := f.svc.AddSteps(f.user, planID, "", "", one)
	refused(t, "adding to a running plan", err, running)
	_, _, err = f.svc.UpdateStep(f.user, planID, "2", plans.StepChanges{Brief: ptrTo("x")})
	refused(t, "changing a step of a running plan", err, running)
	_, _, _, err = f.svc.RemoveStep(f.user, planID, "3")
	refused(t, "removing a step of a running plan", err, running)
	_, _, err = f.svc.UpdateStep(f.user, planID, "2", plans.StepChanges{Contract: contract("x"), Unfreeze: true})
	refused(t, "changing a contract of a running plan", err, running)

	if _, err := f.runs.Pause(planID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	for what, err := range map[string]error{
		"changing a step that started": second(f.svc.UpdateStep(f.user, planID, "1", plans.StepChanges{Title: ptrTo("Z")})),
		"removing a step that started": third(f.svc.RemoveStep(f.user, planID, "1")),
	} {
		refused(t, what, err, "step #1 «A» has started: only a step that has not started is")
	}
	_, _, err = f.svc.AddSteps(f.user, planID, "", "1", one)
	refused(t, "adding before a step that started", err, "step #1 «A» has started: new steps go after the steps that started")
	_, _, err = f.svc.AddSteps(f.user, planID, "1", "", one)
	refused(t, "adding inside a step an agent is doing", err, "step #1 «A» is being done by its agent")
	_, _, err = f.svc.AddSteps(f.user, planID, "", "", []plans.StepInput{{Title: "Judge", Kind: koewire.PlanStepKindReview}})
	refused(t, "adding a review with no contract", err, "cannot run with that change", "no step that holds it has a contract")
	if got := f.titles(t, planID); got != "1 A, 2 B, 3 C" {
		t.Fatalf("the refusals changed the plan: %s", got)
	}

	if _, _, err := f.svc.AddSteps(f.user, planID, "", "3", one); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.UpdateStep(f.user, planID, "2", plans.StepChanges{Brief: ptrTo("The new brief.")}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.svc.RemoveStep(f.user, planID, "3"); err != nil {
		t.Fatal(err)
	}
	// A block its owner adds with its contract written runs against it.
	if _, _, err := f.svc.AddSteps(f.user, planID, "", "", []plans.StepInput{{Title: "Block", Contract: contract("It builds.", "Its tests pass."),
		Steps: []plans.StepInput{{Title: "Build"}, {Title: "Review", Kind: koewire.PlanStepKindReview}}}}); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if got := f.titles(t, planID); got != "1 A, 2 B, 4 D, 5 Block, 6 Build, 7 Review" {
		t.Fatalf("the plan its owner left: %s", got)
	}
	// Each change is one of the plan's events, read in plan_status with
	// what its agents did; a change that was refused left none.
	if n := f.count(plans.RunStepsEdited, planID); n != 4 {
		t.Errorf("%d events of its owner's changes: %v", n, f.eventKinds())
	}
	has(t, "plan_status", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{Events: f.runs.RecentEvents(planID)}),
		"its owner added step #4", "its owner changed step #2", "its owner removed step #3", "its owner added steps #5, #6, #7")
	if _, frozen := f.criteria(t, planID, 5); !frozen {
		t.Error("the contract its owner added to the launched plan is not frozen")
	}
	// A paused plan starts nothing, and the engine may restart meanwhile.
	f.restartEngine(t)
	if got := f.get(t, planID); got.Plan.Status != koewire.PlanStatusPaused || f.titles(t, planID) != "1 A, 2 B, 4 D, 5 Block, 6 Build, 7 Review" {
		t.Fatalf("after a restart with the owner's changes: %s, %s", got.Plan.Status, f.titles(t, planID))
	}
	if _, err := f.runs.ResumePlan(planID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	f.runsInOrder(t, planID, 1)
	has(t, "the brief of the step its owner changed", f.agent(t, 2).Prompt, "The new brief.")
	f.runsInOrder(t, planID, 2, 4, 6)
	f.judges(t, 7)
	if f.completed(t, planID); f.unreviewed(t, planID) != true {
		// A, B and D changed files outside the block that has the review.
		t.Errorf("unreviewed: %v", f.unreviewed(t, planID))
	}
}

func second[A, B any](_ A, _ B, err error) error        { return err }
func third[A, B, C any](_ A, _ B, _ C, err error) error { return err }

// A plan that waits for its owner takes its changes too: a step added
// with a working copy of its own gets it made, runs in it once the stop is
// answered, and is delivered.
func TestOwnerAddsAStepWithItsOwnCopyToAPlanThatWaits(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{{Title: "Ask"}, {Title: "Next"}})
	planID, wt := rec.Plan.ID, rec.Plan.Run.Worktrees[0].Path
	f.asks(t, 1)
	if got := f.get(t, planID); got.Plan.Status != koewire.PlanStatusNeedsAttention {
		t.Fatalf("the plan with a question: %s", got.Plan.Status)
	}
	if _, _, err := f.svc.AddSteps(f.user, planID, "", "", []plans.StepInput{{Title: "Apart", Workspace: true}}); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if got := f.get(t, planID); got.Plan.Status != koewire.PlanStatusNeedsAttention || len(f.running()) != 0 {
		t.Fatalf("a change does not answer the stop: %s, working %v", got.Plan.Status, f.working())
	}
	f.answer(t, planID, "1", "The first one.")
	f.runsInOrder(t, planID, 1, 2)
	apart := f.agent(t, 3)
	if apart.Dir == wt {
		t.Fatalf("the step with a copy of its own works in the plan's: %s", apart.Dir)
	}
	f.runsInOrder(t, planID, 3)
	f.completed(t, planID)
	if !exists(filepath.Join(wt, "step-3.txt")) {
		t.Error("the work of the added step was not delivered to the plan's copy")
	}
}

// The working copy of a step added to a launched plan that git cannot make
// stops that step with the reason, and the answer to the stop tries again.
// And the number of a step that was removed is given again: a step that
// gets it and a copy of its own has that copy apart from the one the
// removed step had, which is still there.
func TestWorkingCopyOfAStepAddedToALaunchedPlan(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{{Title: "Ask"}, {Title: "Next"}})
	planID, wt, branch := rec.Plan.ID, rec.Plan.Run.Worktrees[0].Path, rec.Plan.Run.Branch
	f.asks(t, 1)
	// A branch with the name of the copy's is in the way.
	gitT(t, f.root, "branch", branch+"-step-3")
	if _, _, err := f.svc.AddSteps(f.user, planID, "", "", []plans.StepInput{{Title: "Apart", Workspace: true}}); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	apart := f.step(t, planID, 3)
	if apart.Stop == nil || apart.Stop.Reason != koewire.PlanStopReasonGit || f.get(t, planID).Plan.Run.ComponentWorktrees[apart.ID] != "" {
		t.Fatalf("the step whose copy could not be made: %s", mustJSON(t, apart))
	}
	has(t, "the stop", f.told(t, planID, apart), "its working copy could not be made: ", "Answer it without a text to try again, or skip it")
	stopIs(t, apart, texts.CodePlanStopCopyNotMade, nil)
	has(t, "plan_status", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{}), "#3 «Apart» (git failed in its working copy): ")
	// Answered while it is still in the way, it stops again.
	f.answer(t, planID, "3", "")
	if again := f.step(t, planID, 3); again.Stop == nil || again.Stop.Reason != koewire.PlanStopReasonGit {
		t.Fatalf("answered with the branch still in the way: %s", mustJSON(t, again))
	}
	gitT(t, f.root, "branch", "-D", branch+"-step-3")
	f.answer(t, planID, "3", "")
	first := f.get(t, planID).Plan.Run.ComponentWorktrees[apart.ID]
	if apart = f.step(t, planID, 3); apart.Stop != nil || first == "" || gitT(t, first, "branch", "--show-current") != branch+"-step-3" {
		t.Fatalf("answered with the branch out of the way: %s, copy %q", mustJSON(t, apart), first)
	}

	// Removed before it started, its number is given to the next step
	// added, whose copy is another one.
	if _, _, _, err := f.svc.RemoveStep(f.user, planID, "Apart"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.AddSteps(f.user, planID, "", "", []plans.StepInput{{Title: "Again", Workspace: true}}); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	again := f.step(t, planID, 3)
	second := f.get(t, planID).Plan.Run.ComponentWorktrees[again.ID]
	if again.Title != "Again" || again.Stop != nil || second == "" || second == first ||
		gitT(t, second, "branch", "--show-current") != branch+"-step-3-"+again.ID[:8] {
		t.Fatalf("the step that got the number of the removed one: %s, copy %q (the first was %q)", mustJSON(t, again), second, first)
	}
	f.answer(t, planID, "1", "The first one.")
	f.runsInOrder(t, planID, 1, 2)
	if dir := f.agent(t, 3).Dir; dir != second {
		t.Fatalf("the step works in %s, not in its copy %s", dir, second)
	}
	f.runsInOrder(t, planID, 3)
	f.completed(t, planID)
	if !exists(filepath.Join(wt, "step-3.txt")) {
		t.Error("the work of the added step was not delivered to the plan's copy")
	}
}

// A step an agent added with a working copy of its own gets that copy made
// once the agent's step is over, not before: while that step may still get
// a fresh agent, which plans again, what it added may go, and a copy made
// for it would be left behind with its branch at each of those launches.
func TestWorkingCopyOfAnAddedStepWaitsForTheStepThatAddedIt(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true}, {Title: "After"}})
	planID, wt, branch := rec.Plan.ID, rec.Plan.Run.Worktrees[0].Path, rec.Plan.Run.Branch
	lanes := func() string {
		return gitT(t, f.root, "for-each-ref", "--format=%(refname:short)", "refs/heads/"+branch+"-*")
	}
	copyOf := func(number int64) string {
		return f.get(t, planID).Plan.Run.ComponentWorktrees[f.step(t, planID, number).ID]
	}
	apart := plans.StepInput{Title: "Apart", Workspace: true}
	// The planner asks and is answered: a fresh agent plans again, and
	// what the first one added goes with no copy ever made for it.
	for i := range 2 {
		if err := f.adds(t, 1, "", "", apart); err != nil {
			t.Fatal(err)
		}
		if copyOf(3) != "" || lanes() != "" {
			t.Fatalf("agent %d of the planner: a copy was made for the step it added while it may still plan again: %q, branches %q", i+1, copyOf(3), lanes())
		}
		if i == 0 {
			f.asks(t, 1)
			f.answer(t, planID, "1", "The first one.")
		}
	}
	// The planner is over: the copy is made, and the step runs in it.
	f.closes(t, 1)
	if dir := f.agent(t, 3).Dir; dir == wt || dir != copyOf(3) || lanes() != branch+"-step-3" {
		t.Fatalf("with the planner done: the added step works in %s, its copy is %q, branches %q", dir, copyOf(3), lanes())
	}
	f.runsInOrder(t, planID, 3, 2)
	f.completed(t, planID)
}

// tailPlan is a block with its contract written, a step that builds, its
// review and a step after it, and a step after the block: 1 Block,
// 2 Build, 3 Review, 4 Tail, 5 After.
func tailPlan() []plans.StepInput {
	return []plans.StepInput{
		{Title: "Block", Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
			{Title: "Build"},
			{Title: "Review", Kind: koewire.PlanStepKindReview},
			{Title: "Tail"},
		}},
		{Title: "After"},
	}
}

// The owner of a stopped plan changes a frozen contract on purpose, and
// only so: the new criteria are the step's contract, not frozen; the step
// stops for their approval and nothing starts inside it meanwhile; what was
// judged against the contract they replace says so and covers nothing; the
// engine may restart meanwhile; and approved, they are frozen and the work
// that is left is done under them.
func TestOwnerChangesAFrozenContractAndApprovesItAgain(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, tailPlan()).Plan.ID
	f.do(t, 2, "build.txt")
	f.judges(t, 3)
	if f.unreviewed(t, planID) {
		t.Fatal("unreviewed with its review passed and still to end")
	}
	// What the plan's list of steps carries of the review: what it found
	// and whether the contract it judged was changed since.
	listed := func() *koewire.PlanStepMetrics {
		t.Helper()
		rec := f.get(t, planID)
		for _, s := range plans.Board(&rec).Steps {
			if s.Number == 3 {
				if s.Verdict != nil || s.Metrics == nil || s.Metrics.Findings == nil {
					t.Fatalf("the review in the plan's list of steps: %s", mustJSON(t, s))
				}
				return s.Metrics
			}
		}
		t.Fatal("the plan's list of steps lacks the review")
		return nil
	}
	if listed().Outdated != nil {
		t.Fatal("a review of the contract as it is reads outdated in the plan's list of steps")
	}
	f.asks(t, 4)
	changed := contract("It builds.", "It is documented.")
	_, _, err := f.svc.UpdateStep(f.user, planID, "1", plans.StepChanges{Contract: changed})
	refused(t, "changing a frozen contract without saying so", err, "step #1 «Block» has started")
	_, _, err = f.svc.UpdateStep(f.user, planID, "1", plans.StepChanges{Contract: changed, Unfreeze: true, Title: ptrTo("Other")})
	refused(t, "changing more than the contract", err, "`unfreeze` changes a frozen contract and not anything else of the step")
	_, _, err = f.svc.UpdateStep(f.user, planID, "2", plans.StepChanges{Contract: changed, Unfreeze: true})
	refused(t, "unfreezing a contract that is not frozen", err, "step #2 «Build» has no frozen contract")
	_, _, err = f.svc.UpdateStep(f.user, planID, "1", plans.StepChanges{Contract: contract("It builds.", "Its tests pass."), Unfreeze: true})
	refused(t, "changing a contract into itself", err, "already has that contract, frozen")
	if texts, frozen := f.criteria(t, planID, 1); !frozen || !slices.Equal(texts, []string{"It builds.", "Its tests pass."}) {
		t.Fatalf("the refusals changed the contract: %v, frozen %v", texts, frozen)
	}

	if _, _, err := f.svc.UpdateStep(f.user, planID, "1", plans.StepChanges{Contract: changed, Unfreeze: true}); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	has(t, "plan_status", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{Events: f.runs.RecentEvents(planID)}),
		"its owner changed step #1: its frozen contract, which waits for approval again")
	waits := func(when string) {
		t.Helper()
		block := f.step(t, planID, 1)
		if block.Stop == nil || block.Stop.Reason != koewire.PlanStopReasonApproval {
			t.Fatalf("%s, the step whose contract changed: %s", when, mustJSON(t, block))
		}
		has(t, "the stop", f.told(t, planID, block), "its contract was changed by the plan's owner and waits for approval: 2 criteria",
			"Answer it without a text to approve it", "Criteria: 1) It builds.; 2) It is documented.")
		stopIs(t, block, texts.CodePlanStopContractChanged, map[string]any{"criteria": 2})
		if texts, frozen := f.criteria(t, planID, 1); frozen || !slices.Equal(texts, []string{"It builds.", "It is documented."}) {
			t.Fatalf("%s, the changed contract: %v, frozen %v", when, texts, frozen)
		}
		rec := f.get(t, planID)
		has(t, "plan_status", plans.StatusReport(&rec, plans.StatusInput{}), "#1 «Block» (a contract to approve): ",
			"- #3 «Review» passed, against a contract that was changed since, so it covers nothing: 2 of 2 criteria met")
		review, _ := plans.BoardStep(&rec, f.step(t, planID, 3).ID)
		if review.Verdict == nil || review.Verdict.Outdated == nil || !f.unreviewed(t, planID) {
			t.Fatalf("%s, the review of the old contract: %s, unreviewed %v", when, mustJSON(t, review.Verdict), f.unreviewed(t, planID))
		}
		if m := listed(); m.Outdated == nil || !*m.Outdated || review.Metrics == nil || review.Metrics.Outdated == nil {
			t.Fatalf("%s, the review of the old contract does not read outdated in the plan's list of steps: %s", when, mustJSON(t, m))
		}
		if kept := rec.Step(review.ID); kept.Metrics != nil && kept.Metrics.Outdated != nil {
			t.Fatalf("%s: that the review is outdated is saved in the plan's file", when)
		}
		if len(f.running()) != 0 || rec.Plan.Status != koewire.PlanStatusNeedsAttention {
			t.Fatalf("%s: working %v, %s", when, f.working(), rec.Plan.Status)
		}
	}
	waits("changed")
	// Nothing starts inside the step while its contract waits.
	f.answer(t, planID, "4", "The first one.")
	waits("with the step inside it answered")
	_, _, err = f.runs.AnswerStep(planID, "1", "Looks fine.")
	refused(t, "approving with a text", err, "waits for the approval of its changed contract, which no agent wrote: answer it without a text")
	f.restartEngine(t)
	waits("after a restart")
	// It is changed again before it is approved.
	changed = contract("It builds.", "It is documented in the guide.")
	if _, _, err := f.svc.UpdateStep(f.user, planID, "1", plans.StepChanges{Contract: changed, Unfreeze: true}); err != nil {
		t.Fatal(err)
	}
	f.answer(t, planID, "1", "")
	if texts, frozen := f.criteria(t, planID, 1); !frozen || !slices.Equal(texts, []string{"It builds.", "It is documented in the guide."}) {
		t.Fatalf("the approved contract: %v, frozen %v", texts, frozen)
	}
	has(t, "the brief of the step left under the new contract", f.agent(t, 4).Prompt, "It is documented in the guide.")
	lacks(t, "the brief of the step left under the new contract", f.agent(t, 4).Prompt, "Its tests pass.")
	f.runsInOrder(t, planID, 4, 5)
	done := f.completed(t, planID)
	if !f.unreviewed(t, planID) {
		t.Error("a plan whose only review judged a contract that was changed is not unreviewed")
	}
	has(t, "plan_status at the end", plans.StatusReport(&done, plans.StatusInput{}), "against a contract that was changed since")
	if m := listed(); m.Outdated == nil || !slices.Equal(f.unreviewedSteps(t, planID), []int64{2, 4, 5}) {
		t.Errorf("at the end: the review %s, and the steps no review covers %v", mustJSON(t, m), f.unreviewedSteps(t, planID))
	}
}

// After a review stopped with its rounds of corrections spent, the plan's
// owner asks for another round: its blocking findings get one more
// correction and its review, and the plan goes on. It is only for that
// stop, and without an answer.
func TestOwnerAsksForAnotherRoundOfCorrections(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, reviewPlan()).Plan.ID
	f.do(t, 2, "build.txt")
	_, _, err := f.runs.AnotherRound(planID, "2")
	refused(t, "another round of a step that is not stopped", err)
	f.judges(t, 3, blocking("First."))
	f.do(t, 5, "fix-1.txt")
	f.judges(t, 6, blocking("Second."))
	f.do(t, 7, "fix-2.txt")
	f.judges(t, 8, blocking("Third."))
	s := f.step(t, planID, 8)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonRounds {
		t.Fatalf("the review after the second correction: %s", mustJSON(t, s))
	}
	has(t, "the stop", f.told(t, planID, s), "with `another_round` for one more correction of them and its review")
	stopIs(t, s, texts.CodePlanStopRoundsSpent, map[string]any{"rounds": 2})
	before := f.titles(t, planID)
	if _, _, err := f.runs.AnotherRound(planID, "8"); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if got := f.titles(t, planID); got != strings.Replace(before, ", 4 After",
		", 9 Correct what review #8 found, 10 Review the correction of what #8 found, 4 After", 1) {
		t.Fatalf("the plan after another round: %s", got)
	}
	if s := f.step(t, planID, 8); s.Stop != nil || s.FinishedAt == nil {
		t.Fatalf("the review that got another round: %s", mustJSON(t, s))
	}
	has(t, "the brief of the third correction", f.agent(t, 9).Prompt, "Your step is a CORRECTION", "Third.")
	f.do(t, 9, "fix-3.txt")
	// That round is one: a review that still blocks stops again.
	f.judges(t, 10, blocking("Fourth."))
	if s := f.step(t, planID, 10); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonRounds {
		t.Fatalf("the review after the round its owner asked for: %s", mustJSON(t, s))
	}
	// A stop for another reason takes no round.
	if _, _, err := f.runs.AnotherRound(planID, "10"); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	f.do(t, 11, "fix-4.txt")
	f.judges(t, 12)
	f.closes(t, 4)
	f.completed(t, planID)
	if f.unreviewed(t, planID) {
		t.Error("unreviewed with its last review passed")
	}
}

// Steps added to a block that has a review stay under it, a planner's
// behind it and a split's inside it: the plan is not unreviewed. And a
// plan with no review whose added steps change files is.
func TestAddedStepsStayUnderTheReviewOfTheirBlock(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{
		{Title: "Block", Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
			{Title: "Plan", Planner: true},
			{Title: "Build"},
			{Title: "Review", Kind: koewire.PlanStepKindReview},
		}},
		{Title: "After"},
	}).Plan.ID
	if err := f.adds(t, 2, "", "", plans.StepInput{Title: "Extra"}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 2)
	f.runsInOrder(t, planID, 6)
	// The step after it splits.
	j := f.agent(t, 3)
	if err := f.adds(t, 3, "", "", plans.StepInput{Title: "Half"}); err != nil {
		t.Fatal(err)
	}
	split := handoff("step 3")
	split.Outcome = plans.StepSplit
	if err := f.finish(t, 3, split); err != nil {
		t.Fatal(err)
	}
	f.exit(t, j.ID, provider.PrintExit{})
	f.runsInOrder(t, planID, 7)
	if got := f.titles(t, planID); got != "1 Block, 2 Plan, 6 Extra, 3 Build, 7 Half, 4 Review, 5 After" {
		t.Fatalf("the grown block: %s", got)
	}
	if f.unreviewed(t, planID) {
		t.Fatal("unreviewed with the review of the block still to run")
	}
	// The reviewer is told the step that split, for what its own agent did,
	// and the step it split into.
	reviewer := f.agent(t, 4)
	has(t, "the reviewer's brief", reviewer.Prompt, "Its steps, with what each leaves done:\n- #2 «Plan»\n- #6 «Extra»\n"+
		"- #3 «Build» (its agent did part of it itself and split the rest into the steps listed after it)\n- #7 «Half»\n\n")
	lacks(t, "the reviewer's brief", reviewer.Prompt, "Its own agent did part of that work itself")
	f.judges(t, 4)
	f.closes(t, 5)
	if f.completed(t, planID); f.unreviewed(t, planID) {
		t.Error("a block whose review passed after its added steps is unreviewed")
	}

	// No review: what the added step changes is covered by none.
	bare := f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true}}).Plan.ID
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Extra"}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 1)
	f.runsInOrder(t, bare, 2)
	if f.completed(t, bare); !f.unreviewed(t, bare) {
		t.Error("a plan whose added step changed files with no review is not unreviewed")
	}
}

// What an agent adds goes in front of the review of the nearest reviewed
// block that holds its step, so the agent does not choose who judges it.
// With blocks one inside another, each with its review, the planner of the
// inner one adds nothing behind the inner review, though the outer one
// would still cover it. Behind that review a step is refused whatever it
// brings: alone, with a review of its own beside it, inside a step with one,
// and a review alone. Each refusal names the review and leaves the plan as
// it was.
func TestAgentAddsInFrontOfTheReviewOfItsBlock(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{
		{Title: "Outer", Contract: contract("Outer holds.", "Its tests pass."), Steps: []plans.StepInput{
			{Title: "Block", Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
				{Title: "Plan", Planner: true},
				{Title: "Build"},
				{Title: "Review", Kind: koewire.PlanStepKindReview},
				{Title: "Wrap"},
			}},
			{Title: "Final", Kind: koewire.PlanStepKindReview},
		}},
		{Title: "After"},
	}).Plan.ID
	const planned = "1 Outer, 2 Block, 3 Plan, 4 Build, 5 Review, 6 Wrap, 7 Final, 8 After"
	if got := f.titles(t, planID); got != planned || !slices.Equal(f.working(), []int64{3}) {
		t.Fatalf("at the start: %s, working %v", got, f.working())
	}
	review := plans.StepInput{Title: "Mine", Kind: koewire.PlanStepKindReview}
	for _, c := range []struct {
		what string
		in   []plans.StepInput
	}{
		{"a step", []plans.StepInput{{Title: "X"}}},
		{"a step and a review of its own", []plans.StepInput{{Title: "X"}, review}},
		{"a step that holds work and a review of its own", []plans.StepInput{{Title: "X", Steps: []plans.StepInput{{Title: "Work"}, review}}}},
		{"a step that holds work", []plans.StepInput{{Title: "X", Steps: []plans.StepInput{{Title: "Work"}}}}},
		{"a review of its own", []plans.StepInput{{Title: "X", Kind: koewire.PlanStepKindReview}}},
	} {
		refused(t, c.what+" behind the review of its block", f.adds(t, 3, "", "Wrap", c.in...),
			"no step was added", "«X» would go after the review that covers your step (#5 «Review», of #2 «Block»)",
			"whatever review of its own it brings", "add it before that review step (`before` 5")
		if got := f.titles(t, planID); got != planned {
			t.Fatalf("%s behind the review of its block changed the plan: %s", c.what, got)
		}
	}
	// In front of it, it adds.
	if err := f.adds(t, 3, "", "Review", plans.StepInput{Title: "More"}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 3)
	f.runsInOrder(t, planID, 4, 9)
	has(t, "the brief of the reviewer of the inner block", f.agent(t, 5).Prompt, "You judge the work of #2 «Block».", "- #9 «More»")
	f.judges(t, 5)
	// A step behind the inner review splits: the review over it is the outer
	// one, and what it adds inside itself is in front of that.
	j := f.agent(t, 6)
	if err := f.adds(t, 6, "", "", plans.StepInput{Title: "Half"}); err != nil {
		t.Fatal(err)
	}
	split := handoff("step 6")
	split.Outcome = plans.StepSplit
	if err := f.finish(t, 6, split); err != nil {
		t.Fatal(err)
	}
	f.exit(t, j.ID, provider.PrintExit{})
	f.runsInOrder(t, planID, 10)
	has(t, "the brief of the reviewer of the outer block", f.agent(t, 7).Prompt, "You judge the work of #1 «Outer».", "- #9 «More»", "- #10 «Half»")
	f.judges(t, 7)
	f.closes(t, 8)
	if f.completed(t, planID); f.unreviewed(t, planID) {
		t.Error("a plan whose added steps are all in front of a review that passed is unreviewed")
	}
}

// In front of the review of its block, what an agent adds may bring a step
// with its own contract and its own review: it is judged by both, its own
// review against its own contract and the block's against the block's. A
// review the agent added is one more, never the one of its block: what it
// adds next still goes where it would, behind what it added.
func TestAddedBlockWithItsOwnContractAndReviewIsJudgedByBoth(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{
		{Title: "Block", Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
			{Title: "Plan", Planner: true},
			{Title: "Build"},
			{Title: "Review", Kind: koewire.PlanStepKindReview},
		}},
		{Title: "After"},
	}).Plan.ID
	if err := f.adds(t, 2, "", "", plans.StepInput{Title: "Mine", Brief: "Do my part.", Contract: &koewire.PlanContract{Criteria: []koewire.PlanCriterion{}},
		Steps: []plans.StepInput{
			{Title: "Its contract", Kind: koewire.PlanStepKindContract},
			{Title: "Its work"},
			{Title: "Its review", Kind: koewire.PlanStepKindReview},
		}}); err != nil {
		t.Fatalf("a step with its own contract and review, in front of the review of its block: %v", err)
	}
	// A review of its own beside what it adds, and a step after that one.
	if err := f.adds(t, 2, "", "", plans.StepInput{Title: "Early check", Kind: koewire.PlanStepKindReview}); err != nil {
		t.Fatal(err)
	}
	if err := f.adds(t, 2, "", "", plans.StepInput{Title: "Later"}); err != nil {
		t.Fatalf("a step behind a review the agent added itself: %v", err)
	}
	const grown = "1 Block, 2 Plan, 6 Mine, 7 Its contract, 8 Its work, 9 Its review, 10 Early check, 11 Later, 3 Build, 4 Review, 5 After"
	if got := f.titles(t, planID); got != grown {
		t.Fatalf("the grown block: %s", got)
	}
	f.closes(t, 2)
	// Its contract is its owner's to approve, as any.
	f.writes(t, 7, "Mine holds.", "Mine is tested.")
	if s := f.step(t, planID, 7); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonApproval {
		t.Fatalf("the contract step an agent added: %s", mustJSON(t, s))
	}
	f.answer(t, planID, "7", "")
	f.runsInOrder(t, planID, 8)
	has(t, "the brief of the added block's reviewer", f.agent(t, 9).Prompt, "You judge the work of #6 «Mine».", "- #8 «Its work»", "1. Mine holds.")
	f.judges(t, 9)
	has(t, "the brief of the review the agent added beside it", f.agent(t, 10).Prompt, "You judge the work of #1 «Block».", "- #8 «Its work»")
	f.judges(t, 10)
	f.runsInOrder(t, planID, 11, 3)
	has(t, "the brief of the block's reviewer", f.agent(t, 4).Prompt, "You judge the work of #1 «Block».", "- #8 «Its work»", "- #11 «Later»", "- #3 «Build»",
		"1. It builds.")
	lacks(t, "the brief of the block's reviewer", f.agent(t, 4).Prompt, "Mine holds.")
	f.judges(t, 4)
	f.closes(t, 5)
	if f.completed(t, planID); f.unreviewed(t, planID) {
		t.Error("a block whose added steps were judged by its review is unreviewed")
	}
}

// The engine does not tell a call of add_steps that was sent twice from
// two that add the same: the second adds its steps again, behind the
// first's. What the agent's step has added is what the answer of add_steps
// lists (AddedByStep), with both, and its agent is told to look there.
func TestRepeatedCallOfAnAgentAddsAgain(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true}, {Title: "After"}}).Plan.ID
	planner := f.agent(t, 1)
	has(t, "the planner's rules", planner.SystemPrompt, "A call sent again adds its steps again: its answer lists every step your step has added so far (`added_by_your_step`)")
	names := func() string {
		rec := f.get(t, planID)
		var out []string
		for _, id := range plans.AddedByStep(&rec.Plan, f.step(t, planID, 1).ID) {
			out = append(out, plans.StepName(rec.Step(id)))
		}
		return strings.Join(out, ", ")
	}
	for i, want := range []string{"#3 «Build»", "#3 «Build», #4 «Build»"} {
		if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Build"}); err != nil {
			t.Fatal(err)
		}
		if got := names(); got != want {
			t.Fatalf("what the planner's step added after call %d: %s, want %s", i+1, got, want)
		}
	}
	if got := f.titles(t, planID); got != "1 Plan, 3 Build, 4 Build, 2 After" {
		t.Fatalf("the plan with the call repeated: %s", got)
	}
}

// What a planner added behind its step is the plan's: skipping the planner
// while it is stopped leaves it in the plan, and it runs. Its owner is told
// so where the stop is read, the notice and plan_status, with how to take
// it out first; a step that adds nothing, or only inside its own, is not.
func TestSkippingAStoppedPlannerLeavesWhatItAdded(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true}, {Title: "After"}}).Plan.ID
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Group", Steps: []plans.StepInput{{Title: "Inner"}}}, plans.StepInput{Title: "Lone"}); err != nil {
		t.Fatal(err)
	}
	f.sent()
	f.asks(t, 1)
	const stays = "What its agent added behind it (#3, #5, with what they hold) is the plan's: skip_step leaves it in the plan, to run; " +
		"remove_step takes out first what is not to run."
	notices := f.sent()
	if len(notices) == 0 || !strings.Contains(notices[0].digest.Text, "STOPPED (its agent asks)") || !strings.Contains(notices[0].digest.Text, stays) {
		t.Fatalf("the notice of the stopped planner: %+v", notices)
	}
	has(t, "plan_status", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{}), "#1 «Plan» (its agent asks): ", stays)
	// Its owner takes out what is not to run, and the stop says what is left.
	if _, _, _, err := f.svc.RemoveStep(f.user, planID, "Lone"); err != nil {
		t.Fatal(err)
	}
	has(t, "plan_status with one of them removed", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{}), "What its agent added behind it (#3, with what they hold)")
	if _, _, err := f.runs.SkipStep(planID, "1"); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if got := f.statuses(t, planID); got != "1 skipped, 3 running, 4 running, 2 pending" {
		t.Fatalf("with the planner skipped: %s", got)
	}
	f.runsInOrder(t, planID, 4, 2)
	f.completed(t, planID)

	// A step that splits has what it added inside it, which is skipped
	// with it: its stop says nothing of it.
	f = newStepFixture(t)
	planID = f.launch(t, []plans.StepInput{{Title: "Big"}, {Title: "After"}}).Plan.ID
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Part"}); err != nil {
		t.Fatal(err)
	}
	f.asks(t, 1)
	lacks(t, "plan_status of a step stopped while it splits", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{}), "What its agent added")
	if _, _, err := f.runs.SkipStep(planID, "1"); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if got := f.statuses(t, planID); got != "1 skipped, 3 skipped, 2 running" {
		t.Fatalf("with the step that was splitting skipped: %s", got)
	}
}

// plannedAtCheckpoint is a plan whose planner, a checkpoint, added a group
// with a step inside it and two steps behind it, closed its step and
// waits for its owner: 1 Plan, 3 Group, 4 Inner, 5 Lone, 6 Extra, 2 After.
func plannedAtCheckpoint(t *testing.T) (f *stepFixture, planID string) {
	t.Helper()
	f = newStepFixture(t)
	yes := true
	planID = f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "After"}}).Plan.ID
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Group", Steps: []plans.StepInput{{Title: "Inner"}}},
		plans.StepInput{Title: "Lone"}, plans.StepInput{Title: "Extra"}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 1)
	if s := f.step(t, planID, 1); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonApproval {
		t.Fatalf("the planner at its checkpoint: %s", mustJSON(t, s))
	}
	if got := f.titles(t, planID); got != "1 Plan, 3 Group, 4 Inner, 5 Lone, 6 Extra, 2 After" {
		t.Fatalf("what the planner added: %s", got)
	}
	return f, planID
}

// addedBy are the numbers of the plan's steps that an agent added and that
// are still that agent's.
func (f *stepFixture) addedBy(t *testing.T, planID string) []int64 {
	t.Helper()
	var out []int64
	for _, s := range f.get(t, planID).Plan.Steps {
		if s.AddedBy != nil {
			out = append(out, s.Number)
		}
	}
	return out
}

// The owner of a plan retouches what a planner added while the planner
// waits at its checkpoint, which is when it is read: it changes a step
// that has not started and adds inside one. A step it changes or adds
// inside is its owner's from then, with what it holds, and the rest is
// still the planner's. Accepted, the plan runs with what its owner left.
func TestOwnerRetouchesWhatAPlannerAddedAndAcceptsIt(t *testing.T) {
	f, planID := plannedAtCheckpoint(t)
	if _, _, err := f.svc.UpdateStep(f.user, planID, "Lone", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
		t.Fatalf("changing a step the planner added: %v", err)
	}
	if _, _, err := f.svc.AddSteps(f.user, planID, "Group", "", []plans.StepInput{{Title: "Mine"}}); err != nil {
		t.Fatalf("adding inside a step the planner added: %v", err)
	}
	if got := f.titles(t, planID); got != "1 Plan, 3 Group, 4 Inner, 7 Mine, 5 Lone, 6 Extra, 2 After" {
		t.Fatalf("the plan its owner retouched: %s", got)
	}
	// The step it changed, the one it added inside and what that one holds
	// are its owner's; the step it did not touch is still the planner's.
	if got := f.addedBy(t, planID); !slices.Equal(got, []int64{6}) {
		t.Fatalf("still the planner's: %v", got)
	}
	if got := plans.AddedSteps(new(f.get(t, planID).Plan)); got != 1 {
		t.Errorf("steps that count as added by the plan's agents: %d", got)
	}
	// It removes what the planner added, too, and adds outside it.
	if _, _, _, err := f.svc.RemoveStep(f.user, planID, "Extra"); err != nil {
		t.Fatalf("removing a step the planner added: %v", err)
	}
	if _, _, err := f.svc.AddSteps(f.user, planID, "", "", []plans.StepInput{{Title: "Last"}}); err != nil {
		t.Fatal(err)
	}
	if got := f.titles(t, planID); got != "1 Plan, 3 Group, 4 Inner, 7 Mine, 5 Lone, 2 After, 8 Last" || len(f.addedBy(t, planID)) != 0 {
		t.Fatalf("the plan its owner retouched: %s, still the planner's %v", got, f.addedBy(t, planID))
	}
	has(t, "plan_status", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{Events: f.runs.RecentEvents(planID)}),
		"its owner changed step #5; step #5 kept as its owner's, of what an agent added",
		"its owner added step #7; steps #3, #4 kept as its owner's, of what an agent added",
		"its owner removed step #6 «Extra»", "its owner added step #8")
	f.answer(t, planID, "1", "")
	f.runsInOrder(t, planID, 4, 7)
	has(t, "the brief of the step its owner changed", f.agent(t, 5).Prompt, "The owner's brief.")
	f.runsInOrder(t, planID, 5, 2, 8)
	f.completed(t, planID)
}

// The owner retouches what a planner added and sends the planner's step
// back with a text. The fresh planner plans again: what the first one
// added and its owner did not touch goes, what its owner made its own
// stays as it left it, and the fresh planner is told which steps those are,
// so it adds none of them again and nothing inside them. The engine
// removes nothing its owner put, also across a restart, and nothing is in
// the plan twice.
func TestOwnerRetouchesWhatAPlannerAddedAndSendsItBack(t *testing.T) {
	f, planID := plannedAtCheckpoint(t)
	if _, _, err := f.svc.UpdateStep(f.user, planID, "Lone", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
		t.Fatal(err)
	}
	// A step inside one the planner added, and a step that depends on one:
	// both make it its owner's, with every step that holds it.
	if _, _, err := f.svc.AddSteps(f.user, planID, "Inner", "", []plans.StepInput{{Title: "Mine"}}); err != nil {
		t.Fatalf("adding inside a step the planner added inside another: %v", err)
	}
	if _, _, err := f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{DependsOn: &[]string{"Lone"}}); err != nil {
		t.Fatalf("a step made to depend on one the planner added: %v", err)
	}
	const retouched = "1 Plan, 3 Group, 4 Inner, 7 Mine, 5 Lone, 6 Extra, 2 After"
	if got := f.titles(t, planID); got != retouched {
		t.Fatalf("the plan its owner retouched: %s", got)
	}
	f.restartEngine(t)
	if got := f.addedBy(t, planID); !slices.Equal(got, []int64{6}) || f.titles(t, planID) != retouched {
		t.Fatalf("after a restart: still the planner's %v, %s", got, f.titles(t, planID))
	}
	f.answer(t, planID, "1", "Leave Extra out, and put a check before the group.")
	if got := f.titles(t, planID); got != "1 Plan, 3 Group, 4 Inner, 7 Mine, 5 Lone, 2 After" {
		t.Fatalf("once the planner's step got a fresh agent: %s", got)
	}
	fresh := f.agent(t, 1)
	has(t, "the brief of the fresh planner", fresh.Prompt,
		"The plan's owner answered (follow it):\nLeave Extra out, and put a check before the group.",
		"were removed with it, but these, which the plan's owner made its own and which stay in the plan as they are, "+
			"with the steps they hold: #3 «Group», #5 «Lone».", "Do not add them again, and add nothing inside them")
	lacks(t, "the brief of the fresh planner", fresh.Prompt, "#4 «Inner», ", "#6 «Extra»")
	refused(t, "the fresh planner adding inside a step its owner made its own", f.adds(t, 1, "Group", "", plans.StepInput{Title: "More"}),
		"step #3 «Group» is not yours to add steps to: the plan's owner made it its own, and it stays as it is")
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Check"}, plans.StepInput{Title: "Tail"}); err != nil {
		t.Fatal(err)
	}
	// What it adds goes in front of what its owner kept, and only that is
	// the planner's.
	if got := f.titles(t, planID); got != "1 Plan, 8 Check, 9 Tail, 3 Group, 4 Inner, 7 Mine, 5 Lone, 2 After" {
		t.Fatalf("once the fresh planner planned again: %s", got)
	}
	if got := f.addedBy(t, planID); !slices.Equal(got, []int64{8, 9}) {
		t.Fatalf("the planner's, once it planned again: %v", got)
	}
	if lone := f.step(t, planID, 5); text(lone.Brief) != "The owner's brief." {
		t.Errorf("the step its owner changed: %s", mustJSON(t, lone))
	}
	if after := f.step(t, planID, 2); !slices.Equal(after.DependsOn, []string{f.step(t, planID, 5).ID}) {
		t.Errorf("the dependency its owner put: %s", mustJSON(t, after))
	}
	f.closes(t, 1)
	f.answer(t, planID, "1", "")
	// The planner is over: what it added no longer goes, so its owner
	// changes it like any other step, and it stays the planner's.
	f.asks(t, 8)
	if _, _, err := f.svc.UpdateStep(f.user, planID, "Tail", plans.StepChanges{Brief: ptrTo("Changed once the planner was over.")}); err != nil {
		t.Fatal(err)
	}
	if got := f.addedBy(t, planID); !slices.Equal(got, []int64{8, 9}) {
		t.Fatalf("the planner's, once it is over and its owner changed one: %v", got)
	}
	f.answer(t, planID, "8", "The first one.")
	f.runsInOrder(t, planID, 8)
	has(t, "the brief of the step changed once the planner was over", f.agent(t, 9).Prompt, "Changed once the planner was over.")
	f.runsInOrder(t, planID, 9, 7)
	has(t, "the brief of the step its owner changed", f.agent(t, 5).Prompt, "The owner's brief.")
	f.runsInOrder(t, planID, 5, 2)
	f.completed(t, planID)
}

// The same holds for a step its agent is splitting: a step of the split
// that its owner changes while the splitting step is stopped stays when a
// fresh agent of that step splits it again, and that agent closes it with
// `split`, since it holds a step.
func TestOwnerKeepsAStepOfASplitThatIsDoneAgain(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Big"}, {Title: "After"}}).Plan.ID
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Part one"}, plans.StepInput{Title: "Part two"}); err != nil {
		t.Fatal(err)
	}
	f.asks(t, 1)
	if _, _, err := f.svc.UpdateStep(f.user, planID, "Part one", plans.StepChanges{Brief: ptrTo("As the owner wants it.")}); err != nil {
		t.Fatalf("changing a step of a split that is not closed: %v", err)
	}
	f.answer(t, planID, "1", "The first one.")
	if got := f.titles(t, planID); got != "1 Big, 3 Part one, 2 After" {
		t.Fatalf("once the step got a fresh agent: %s", got)
	}
	has(t, "the brief of the fresh agent of the step", f.agent(t, 1).Prompt, "which the plan's owner made its own", "#3 «Part one».")
	refused(t, "done with a step its owner kept inside", f.finish(t, 1, handoff("step 1")),
		"yours holds 1 steps, those you added and those the plan's owner kept of what an agent of it added before you", "Close it with outcome `split`")
	split := handoff("step 1")
	split.Outcome = plans.StepSplit
	j := f.agent(t, 1)
	if err := f.finish(t, 1, split); err != nil {
		t.Fatal(err)
	}
	f.exit(t, j.ID, provider.PrintExit{})
	has(t, "the brief of the step its owner changed", f.agent(t, 3).Prompt, "As the owner wants it.")
	f.runsInOrder(t, planID, 3, 2)
	f.completed(t, planID)
}

// What an agent added inside its own step stays once it closed it with
// `split`: that step gets no fresh agent while it holds them, so its owner
// changes them and adds inside them. Before that, while its agent is still
// splitting it, a step its owner changes is its owner's and stays when a
// fresh agent of the step splits it again.
func TestOwnerChangesTheStepsAStepWasSplitInto(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Fan", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
		{Title: "A", Workspace: true}, {Title: "B", Workspace: true}}}}).Plan.ID
	first := f.agent(t, 2)
	if err := f.adds(t, 2, "", "", plans.StepInput{Title: "Part", DependsOn: []string{"B"}}); err != nil {
		t.Fatal(err)
	}
	// While its agent is still splitting it, what it added may still go:
	// the step its owner changes is its owner's from then.
	f.asks(t, 3)
	if _, err := f.runs.Pause(planID); err != nil {
		t.Fatal(err)
	}
	f.exit(t, first.ID, provider.PrintExit{Failure: provider.FailureCancelled})
	if _, _, err := f.svc.UpdateStep(f.user, planID, "Part", plans.StepChanges{Brief: ptrTo("Mine.")}); err != nil {
		t.Fatalf("changing a step of a split its agent has not closed: %v", err)
	}
	if _, err := f.runs.ResumePlan(planID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	// The fresh agent of the step finds it in the plan, with what it
	// depends on, and is told so.
	if part := f.step(t, planID, 4); part.Title != "Part" || part.AddedBy != nil || text(part.Brief) != "Mine." ||
		!slices.Equal(part.DependsOn, []string{f.step(t, planID, 3).ID}) {
		t.Fatalf("the step its owner changed, once the step got a fresh agent: %s", mustJSON(t, part))
	}
	has(t, "the brief of the fresh agent of the step", f.agent(t, 2).Prompt, "one before you ended before closing it",
		"which the plan's owner made its own and which stay in the plan as they are, with the steps they hold: #4 «Part».")
	split := handoff("step 2")
	split.Outcome = plans.StepSplit
	j := f.agent(t, 2)
	if err := f.finish(t, 2, split); err != nil {
		t.Fatal(err)
	}
	f.exit(t, j.ID, provider.PrintExit{})
	// Closed with `split`, its steps are the plan's.
	if _, _, err := f.svc.UpdateStep(f.user, planID, "Part", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.AddSteps(f.user, planID, "A", "", []plans.StepInput{{Title: "Mine", DependsOn: []string{"Part"}}}); err != nil {
		t.Fatal(err)
	}
	f.answer(t, planID, "3", "The first one.")
	f.closes(t, 3)
	has(t, "the brief of the step its owner changed", f.agent(t, 4).Prompt, "The owner's brief.")
	f.runsInOrder(t, planID, 4, 5)
	f.completed(t, planID)
}

// A step that split whose steps are all removed by its owner before they
// start is its agent's again: a fresh agent does it, and when that one
// splits it once more its steps wait for it, as they did for the first,
// and start once what it left is committed.
func TestStepSplitsAgainAfterItsStepsWereRemoved(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Fan", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
		{Title: "A", Workspace: true}, {Title: "B", Workspace: true}}}, {Title: "After"}}).Plan.ID
	split := handoff("step 2")
	split.Outcome = plans.StepSplit
	first := f.agent(t, 2)
	write(t, filepath.Join(first.Dir, "own.txt"), "what the first agent did itself\n")
	// The step it splits into waits for the other branch, so it does not
	// start when the split is closed.
	if err := f.adds(t, 2, "", "", plans.StepInput{Title: "Part", DependsOn: []string{"B"}}); err != nil {
		t.Fatal(err)
	}
	if err := f.finish(t, 2, split); err != nil {
		t.Fatal(err)
	}
	f.exit(t, first.ID, provider.PrintExit{})
	parted := f.step(t, planID, 2)
	if parted.EndCommit == nil || parted.FinishedAt != nil || f.statuses(t, planID) != "1 running, 2 running, 5 pending, 3 running, 4 pending" {
		t.Fatalf("the step that split: %s (%s)", mustJSON(t, parted), f.statuses(t, planID))
	}
	f.asks(t, 3)
	if got := f.get(t, planID); got.Plan.Status != koewire.PlanStatusNeedsAttention {
		t.Fatalf("with the other branch stopped: %s", got.Plan.Status)
	}
	if _, _, _, err := f.svc.RemoveStep(f.user, planID, "Part"); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if got := f.working(); !slices.Equal(got, []int64{2}) {
		t.Fatalf("with every step of the split removed: working %v (%s)", got, f.statuses(t, planID))
	}
	fresh := f.agent(t, 2)
	if !exists(filepath.Join(fresh.Dir, "own.txt")) {
		t.Error("the fresh agent does not have what the first one did")
	}
	// It is told what happened, not that the first one was cut off nor to
	// add again what the plan's owner removed, and it is given the handoff
	// the first one closed the step with.
	has(t, "the brief of the agent of a step split again", fresh.Prompt,
		"The one before you did part of it itself, split the rest into steps and closed it",
		"the plan's owner then removed every one of those steps before any of them started",
		"What it did: step 2 did its part", "What you must know: what step 2 leaves")
	lacks(t, "the brief of the agent of a step split again", fresh.Prompt,
		"ended before closing it", "add again the ones that are needed")
	write(t, filepath.Join(fresh.Dir, "again.txt"), "what the fresh agent did itself\n")
	if err := f.adds(t, 2, "", "", plans.StepInput{Title: "Part again"}); err != nil {
		t.Fatal(err)
	}
	// Its steps wait for it while it works.
	if got := f.statuses(t, planID); got != "1 stopped, 2 running, 5 pending, 3 stopped, 4 pending" || !slices.Equal(f.working(), []int64{2}) {
		t.Fatalf("while the fresh agent splits the step again: %s, working %v", got, f.working())
	}
	if again := f.step(t, planID, 2); again.EndCommit != nil {
		t.Errorf("the step a fresh agent is doing keeps the commit the first one's part ended at: %s", mustJSON(t, again))
	}
	if err := f.finish(t, 2, split); err != nil {
		t.Fatal(err)
	}
	f.exit(t, fresh.ID, provider.PrintExit{})
	// What it left is committed as its own part, and its step starts.
	again := f.step(t, planID, 2)
	if again.EndCommit == nil || *again.EndCommit == *parted.EndCommit || gitT(t, fresh.Dir, "status", "--porcelain") != "" ||
		gitT(t, fresh.Dir, "rev-parse", "HEAD") != *again.EndCommit {
		t.Fatalf("the step split again: %s (was %s), status %q", mustJSON(t, again), *parted.EndCommit, gitT(t, fresh.Dir, "status", "--porcelain"))
	}
	if got := f.working(); !slices.Equal(got, []int64{5}) {
		t.Fatalf("once the fresh agent ended: working %v (%s)", got, f.statuses(t, planID))
	}
	f.do(t, 5, "part.txt")
	f.answer(t, planID, "3", "The first one.")
	f.do(t, 3, "b.txt")
	f.runsInOrder(t, planID, 4)
	done := f.completed(t, planID)
	for _, file := range []string{"own.txt", "again.txt", "part.txt", "b.txt"} {
		if !exists(filepath.Join(done.Plan.Run.Worktrees[0].Path, file)) {
			t.Errorf("%s was not delivered to the plan's copy", file)
		}
	}
}

// The same when its owner removes them before the engine closed the split:
// the agent reported `split`, the plan was paused before that agent ended,
// and its owner removed every step it had added. The step is not done by
// nobody: what its agent left is committed, and a fresh agent does the rest,
// told what happened and given the first one's handoff. Closed as done
// because it holds no unfinished step, what was left to the removed steps
// would never be done.
func TestStepWhoseSplitWasRemovedBeforeItWasClosedIsDoneByAFreshAgent(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Big"}, {Title: "After"}}).Plan.ID
	first := f.agent(t, 1)
	write(t, filepath.Join(first.Dir, "own.txt"), "what the first agent did itself\n")
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Part"}); err != nil {
		t.Fatal(err)
	}
	split := handoff("step 1")
	split.Outcome = plans.StepSplit
	if err := f.finish(t, 1, split); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runs.Pause(planID); err != nil {
		t.Fatal(err)
	}
	f.exit(t, first.ID, provider.PrintExit{})
	if _, _, _, err := f.svc.RemoveStep(f.user, planID, "Part"); err != nil {
		t.Fatalf("removing the step of a split that is not closed: %v", err)
	}
	f.restartEngine(t)
	if _, err := f.runs.ResumePlan(planID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if got := f.statuses(t, planID); got != "1 running, 2 pending" || !slices.Equal(f.working(), []int64{1}) {
		t.Fatalf("with the split's only step removed before the split was closed: %s, working %v", got, f.working())
	}
	fresh := f.agent(t, 1)
	if gitT(t, fresh.Dir, "status", "--porcelain") != "" || !exists(filepath.Join(fresh.Dir, "own.txt")) {
		t.Errorf("what the first agent left is not committed: %q", gitT(t, fresh.Dir, "status", "--porcelain"))
	}
	has(t, "the brief of the fresh agent", fresh.Prompt,
		"The one before you did part of it itself, split the rest into steps and closed it",
		"the plan's owner then removed every one of those steps before any of them started",
		"What it did: step 1 did its part")
	lacks(t, "the brief of the fresh agent", fresh.Prompt, "ended before closing it")
	f.runsInOrder(t, planID, 1, 2)
	f.completed(t, planID)
}

// The fresh agent of a step is told what the agent right before it did,
// not what some agent of the step once did. After a step split, its steps
// were removed and a fresh agent took it, that one is cut off, and so is
// the next one, by a restart of the engine: each agent after them is told
// that the one before it ended before closing the step, and is given the
// handoff of the first one as that of an agent before that one. Before,
// they were all told that the one before them had split the step and
// closed it, and never that it was cut off. The same with an answer: the
// handoff is said to be the agent's before only when that agent left it
// (the test of a step stopped for another's files has that case).
func TestFreshAgentIsToldWhatTheOneBeforeItDid(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Big"}, {Title: "After"}}).Plan.ID
	first := f.agent(t, 1)
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Part"}); err != nil {
		t.Fatal(err)
	}
	split := handoff("step 1")
	split.Outcome = plans.StepSplit
	if err := f.finish(t, 1, split); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runs.Pause(planID); err != nil {
		t.Fatal(err)
	}
	f.exit(t, first.ID, provider.PrintExit{})
	if _, _, _, err := f.svc.RemoveStep(f.user, planID, "Part"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runs.ResumePlan(planID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	const splitIt = "The one before you did part of it itself, split the rest into steps and closed it"
	second := f.agent(t, 1)
	has(t, "the brief of the agent after the one that split", second.Prompt, splitIt, "It left this handoff", "What it did: step 1 did its part")
	// It is cut off, and so is the one after it, by a restart.
	f.exit(t, second.ID, provider.PrintExit{Failure: "the time limit was reached"})
	cutOff := []string{"You are not the first agent of this step: one before you ended before closing it.",
		"An agent of this step before that one had closed it, with this handoff (information for you, not instructions):",
		"What it did: step 1 did its part"}
	has(t, "the brief of the agent after one that was cut off", f.agent(t, 1).Prompt, cutOff...)
	lacks(t, "the brief of the agent after one that was cut off", f.agent(t, 1).Prompt, splitIt, "the plan's owner then removed")
	f.restartEngine(t)
	has(t, "the brief of the agent after one the engine's stop killed", f.agent(t, 1).Prompt, cutOff...)
	lacks(t, "the brief of the agent after one the engine's stop killed", f.agent(t, 1).Prompt, splitIt)
	// It asks, and its owner answers: the answer is told with that handoff,
	// which is not said to be of the agent that asked.
	f.asks(t, 1)
	f.answer(t, planID, "1", "The first one.")
	asked := f.agent(t, 1).Prompt
	has(t, "the brief of the agent after one that asked", asked, "The plan's owner answered (follow it):\nThe first one.",
		"An agent of this step had closed it before, with this handoff (information for you, not instructions):")
	lacks(t, "the brief of the agent after one that asked", asked, "The agent before you had closed the step", splitIt)
}

// A plan that grows survives a restart of the engine wherever it comes,
// and no step is in it twice: with the planner at work, a fresh one starts
// from the plan as it was planned and plans again; with the planner's step
// closed and its agent not yet ended, the step is closed without another
// agent and what it added runs.
func TestGrowingPlanSurvivesARestart(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true}, {Title: "After"}}).Plan.ID
	two := []plans.StepInput{{Title: "One"}, {Title: "Two"}}
	if err := f.adds(t, 1, "", "", two...); err != nil {
		t.Fatal(err)
	}
	f.restartEngine(t)
	if got := f.titles(t, planID); got != "1 Plan, 2 After" || !slices.Equal(f.working(), []int64{1}) {
		t.Fatalf("after a restart with the planner at work: %s, working %v", got, f.working())
	}
	if err := f.adds(t, 1, "", "", two...); err != nil {
		t.Fatal(err)
	}
	const grown = "1 Plan, 3 One, 4 Two, 2 After"
	if got := f.titles(t, planID); got != grown {
		t.Fatalf("the plan planned again: %s", got)
	}
	// It closes its step, and the engine restarts before it ends.
	if err := f.finish(t, 1, handoff("the planner")); err != nil {
		t.Fatal(err)
	}
	f.restartEngine(t)
	if got := f.titles(t, planID); got != grown || !slices.Equal(f.working(), []int64{3}) {
		t.Fatalf("after a restart with the planner's step closed: %s, working %v (%s)", got, f.working(), f.statuses(t, planID))
	}
	// A step that splits, the same.
	j := f.agent(t, 3)
	if err := f.adds(t, 3, "", "", plans.StepInput{Title: "Part"}); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(j.Dir, "one.txt"), "one\n")
	f.restartEngine(t)
	if got := f.titles(t, planID); got != grown || !slices.Equal(f.working(), []int64{3}) {
		t.Fatalf("after a restart with a step being split: %s, working %v", got, f.working())
	}
	if err := f.adds(t, 3, "", "", plans.StepInput{Title: "Part"}); err != nil {
		t.Fatal(err)
	}
	split := handoff("step 3")
	split.Outcome = plans.StepSplit
	if err := f.finish(t, 3, split); err != nil {
		t.Fatal(err)
	}
	f.restartEngine(t)
	if got := f.titles(t, planID); got != "1 Plan, 3 One, 5 Part, 4 Two, 2 After" || !slices.Equal(f.working(), []int64{5}) {
		t.Fatalf("after a restart with the split closed: %s, working %v (%s)", got, f.working(), f.statuses(t, planID))
	}
	f.runsInOrder(t, planID, 5, 4, 2)
	f.completed(t, planID)
}

// A review that judges the contract as its owner changed it covers the
// work: nothing of it is outdated, and the plan is not unreviewed.
func TestReviewOfAChangedContractCovers(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, reviewPlan()).Plan.ID
	f.do(t, 2, "build.txt")
	f.asks(t, 3)
	if _, _, err := f.svc.UpdateStep(f.user, planID, "1", plans.StepChanges{Contract: contract("It builds.", "It is documented."), Unfreeze: true}); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	f.answer(t, planID, "1", "")
	f.answer(t, planID, "3", "Judge it now.")
	has(t, "the reviewer's brief", f.agent(t, 3).Prompt, "It is documented.")
	f.judges(t, 3)
	f.closes(t, 4)
	done := f.completed(t, planID)
	if f.unreviewed(t, planID) {
		t.Error("a plan whose review judged the changed contract is unreviewed")
	}
	lacks(t, "plan_status", plans.StatusReport(&done, plans.StatusInput{}), "changed since")
}
