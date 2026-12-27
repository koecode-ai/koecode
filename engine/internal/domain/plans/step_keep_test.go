// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// What the owner of a plan keeps of what an agent added, when it retouches
// it while the plan is stopped: a whole block, and a plan that runs.

// blockAtCheckpoint is a plan whose planner, a checkpoint, added a block
// with its contract to write, its contract step, its work and its review,
// and a step behind it, closed its step and waits for its owner: 1 Plan, 3
// Mine, 4 Its contract, 5 Its work, 6 Its review, 7 Lone, 2 After.
func blockAtCheckpoint(t *testing.T) (f *stepFixture, planID string) {
	t.Helper()
	f = newStepFixture(t)
	yes := true
	planID = f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "After"}}).Plan.ID
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Mine", Contract: &koewire.PlanContract{Criteria: []koewire.PlanCriterion{}},
		Steps: []plans.StepInput{
			{Title: "Its contract", Kind: koewire.PlanStepKindContract},
			{Title: "Its work"},
			{Title: "Its review", Kind: koewire.PlanStepKindReview},
		}}, plans.StepInput{Title: "Lone"}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 1)
	if got := f.titles(t, planID); got != "1 Plan, 3 Mine, 4 Its contract, 5 Its work, 6 Its review, 7 Lone, 2 After" {
		t.Fatalf("what the planner added: %s", got)
	}
	return f, planID
}

// Follow the block through a restart, replanning and review. The table in
// TestWhatItsOwnerKeepsIsAPlanThatRuns varies which step the owner changes.
func TestOwnerKeepsTheWholeBlockOfAStepItRetouches(t *testing.T) {
	f, planID := blockAtCheckpoint(t)
	if _, _, err := f.svc.UpdateStep(f.user, planID, "Its work", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
		t.Fatalf("changing a step of a block the planner added: %v", err)
	}
	has(t, "plan_status", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{Events: f.runs.RecentEvents(planID)}),
		"steps #3, #4, #5, #6 kept as its owner's, of what an agent added")
	f.restartEngine(t)
	const block = "3 Mine, 4 Its contract, 5 Its work, 6 Its review"
	if got := f.addedBy(t, planID); !slices.Equal(got, []int64{7}) || f.titles(t, planID) != "1 Plan, "+block+", 7 Lone, 2 After" {
		t.Fatalf("after a restart: still the planner's %v, %s", got, f.titles(t, planID))
	}
	f.answer(t, planID, "1", "Add the docs too.")
	if got := f.titles(t, planID); got != "1 Plan, "+block+", 2 After" {
		t.Fatalf("once the planner's step got a fresh agent: %s", got)
	}
	if err := plans.StepsIssue(new(f.get(t, planID).Plan)); err != nil {
		t.Fatalf("the plan the engine left cannot run: %v", err)
	}
	has(t, "the brief of the fresh planner", f.agent(t, 1).Prompt, "with the steps they hold: #3 «Mine».")
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Docs"}); err != nil {
		t.Fatalf("the fresh planner adding a step: %v", err)
	}
	if got := f.titles(t, planID); got != "1 Plan, 7 Docs, "+block+", 2 After" {
		t.Fatalf("once the fresh planner planned again: %s", got)
	}
	f.closes(t, 1)
	// The plan is its owner's to change, as it was.
	if _, _, err := f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Brief: ptrTo("Wrap up.")}); err != nil {
		t.Fatalf("another change of its owner: %v", err)
	}
	f.answer(t, planID, "1", "")
	f.closes(t, 7)
	// The block runs as the planner laid it out: its contract is
	// written and approved, its work is done under it, and its
	// review judges it.
	f.writes(t, 4, "It builds.", "Its tests pass.")
	f.answer(t, planID, "4", "")
	if criteria, frozen := f.criteria(t, planID, 3); len(criteria) != 2 || !frozen {
		t.Fatalf("the contract of the block: %v, frozen %v", criteria, frozen)
	}
	worker := f.agent(t, 5)
	has(t, "the brief of the block's work", worker.Prompt, "It builds.", "Its tests pass.")
	has(t, "the brief of the step its owner changed", worker.Prompt, "The owner's brief.")
	f.do(t, 5, "work.txt")
	f.judges(t, 6)

	f.closes(t, 2)
	f.completed(t, planID)
	if f.unreviewed(t, planID) {
		t.Errorf("the plan is unreviewed, and its block was judged by its review")
	}
}

// added is a plan stopped with what the agent of its step number added,
// which may still go: a fresh agent of that step plans again.
type added struct {
	make func(t *testing.T) (f *stepFixture, planID string)
	// number is the step whose agent added steps, and titles are theirs.
	number int64
	titles []string
}

// addedPlans are plans in which an agent added steps and stopped, each a
// way of adding: a planner that added a block with its contract and its
// review; one inside a reviewed block, with a review of its own; one that
// put a contract step, work and a review beside it, in the step that holds
// it; and a step that split, with a step that holds another.
func addedPlans() map[string]added {
	yes := true
	return map[string]added{
		"a block with its contract and its review": {make: blockAtCheckpoint, number: 1,
			titles: []string{"Mine", "Its contract", "Its work", "Its review", "Lone"}},
		"inside a reviewed block": {number: 2, titles: []string{"W1", "R1"}, make: func(t *testing.T) (*stepFixture, string) {
			f := newStepFixture(t)
			planID := f.launch(t, []plans.StepInput{
				{Title: "Block", Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
					{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "Build"}, {Title: "Review", Kind: koewire.PlanStepKindReview}}},
				{Title: "After"},
			}).Plan.ID
			if err := f.adds(t, 2, "", "", plans.StepInput{Title: "W1"}, plans.StepInput{Title: "R1", Kind: koewire.PlanStepKindReview}); err != nil {
				t.Fatal(err)
			}
			f.closes(t, 2)
			return f, planID
		}},
		"a contract step, work and a review beside the planner": {number: 2, titles: []string{"C1", "W1", "R1"},
			make: besideThePlanner},
		"steps that depend on one another": {make: chainAtCheckpoint, number: 1, titles: []string{"Schema", "Client", "Docs", "Lone"}},
		"a parallel step whose steps depend on one another": {number: 1, titles: []string{"Par", "Schema", "Client"},
			make: func(t *testing.T) (*stepFixture, string) {
				f := newStepFixture(t)
				planID := f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "After"}}).Plan.ID
				if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Par", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
					{Title: "Schema", Workspace: true}, {Title: "Client", Workspace: true, DependsOn: []string{"Schema"}}}}); err != nil {
					t.Fatal(err)
				}
				f.closes(t, 1)
				return f, planID
			}},
		"a step that split": {number: 1, titles: []string{"Group", "Deep", "Part"}, make: func(t *testing.T) (*stepFixture, string) {
			f := newStepFixture(t)
			planID := f.launch(t, []plans.StepInput{{Title: "Big"}, {Title: "After"}}).Plan.ID
			if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Group", Steps: []plans.StepInput{{Title: "Deep"}}},
				plans.StepInput{Title: "Part"}); err != nil {
				t.Fatal(err)
			}
			f.asks(t, 1)
			return f, planID
		}},
	}
}

// besideThePlanner is a plan whose planner, a checkpoint inside a step
// with no contract, added beside it the contract step of that step, work
// and a review, closed its step and waits: 1 Holder, 2 Plan, 5 C1, 6 W1, 7
// R1, 3 Tail, 4 After. The review needs the contract step, and neither is
// inside a step the planner added.
func besideThePlanner(t *testing.T) (f *stepFixture, planID string) {
	t.Helper()
	f = newStepFixture(t)
	yes := true
	planID = f.launch(t, []plans.StepInput{
		{Title: "Holder", Steps: []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "Tail"}}},
		{Title: "After"},
	}).Plan.ID
	if err := f.adds(t, 2, "", "", plans.StepInput{Title: "C1", Kind: koewire.PlanStepKindContract}, plans.StepInput{Title: "W1"},
		plans.StepInput{Title: "R1", Kind: koewire.PlanStepKindReview}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 2)
	if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 5 C1, 6 W1, 7 R1, 3 Tail, 4 After" {
		t.Fatalf("what the planner added: %s", got)
	}
	return f, planID
}

// The rule every change of its owner keeps: once the engine takes out what
// is left of an agent's, the plan passes the check a launch asks of it.
// Whatever step an agent added its owner retouches, in every way an agent
// adds, the change is taken, since what the step needs is kept with it,
// and leaves a plan that runs when that agent's step gets a fresh agent,
// with the step its owner changed in it.
func TestWhatItsOwnerKeepsIsAPlanThatRuns(t *testing.T) {
	for name, plan := range addedPlans() {
		for _, title := range plan.titles {
			t.Run(name+": "+title, func(t *testing.T) {
				f, planID := plan.make(t)
				if _, _, err := f.svc.UpdateStep(f.user, planID, title, plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
					t.Fatalf("changing a step an agent added: %v", err)
				}
				f.answer(t, planID, itoa(int(plan.number)), "Plan it again.")
				rec := f.get(t, planID)
				if err := plans.StepsIssue(&rec.Plan); err != nil {
					t.Fatalf("the plan the engine left (%s) cannot run: %v", f.titles(t, planID), err)
				}
				kept, err := rec.ResolveStep(title)
				if err != nil || text(kept.Brief) != "The owner's brief." {
					t.Fatalf("the step its owner changed, once the agent's step got a fresh agent: %v, %s", err, f.titles(t, planID))
				}
				if got := f.working(); !slices.Equal(got, []int64{plan.number}) {
					t.Fatalf("working: %v (%s)", got, f.statuses(t, planID))
				}
			})
		}
	}
}

// covered are the three steps an agent added loose, with no step of its
// own around them: a contract step, work and a review; and, by the title
// of the one its owner retouches, the ones that are still that agent's
// after it and the ones its owner keeps, as the change's event names them.
type covered struct {
	contract, work, review int64
	agents                 map[string][]int64
	kept                   map[string]string
}

// runs does what is left of the plan once the agent that added them is
// done: the contract is written, approved and frozen, the work, when it
// stayed, is done under it, and the review judges it. Then the plan's
// last step, and the plan is completed and reviewed.
func (c covered) runs(t *testing.T, f *stepFixture, planID string, holder int64, work bool, last ...int64) {
	t.Helper()
	f.writes(t, c.contract, "It builds.", "Its tests pass.")
	f.answer(t, planID, itoa(int(c.contract)), "")
	if criteria, frozen := f.criteria(t, planID, holder); len(criteria) != 2 || !frozen {
		t.Fatalf("the contract the kept contract step wrote: %v, frozen %v", criteria, frozen)
	}
	if work {
		has(t, "the brief of the work", f.agent(t, c.work).Prompt, "It builds.", "Its tests pass.")
		f.do(t, c.work, "work.txt")
	}
	f.judges(t, c.review)
	for _, n := range last {
		f.closes(t, n)
	}
	f.completed(t, planID)
	if f.unreviewed(t, planID) {
		t.Errorf("the plan is unreviewed, and its work was judged by the review planned with it")
	}
}

// What its owner keeps does not lose what covers it. A planner puts a
// contract step, work and a review beside it, loose in the step that holds
// it, and its owner retouches one of them: the work is kept with the
// contract step that writes the contract it is done under and the review
// that judges it, and the review with its contract step, with no change
// made up to keep them. So when the planner's step gets a fresh agent,
// which adds nothing again, the work runs under a frozen contract and is
// judged, also across a restart; accepted as it is, it runs the same.
func TestOwnerKeepsWhatCoversAStepItRetouches(t *testing.T) {
	c := covered{contract: 5, work: 6, review: 7,
		agents: map[string][]int64{"C1": {6, 7}, "W1": nil, "R1": {6}},
		kept:   map[string]string{"C1": "step #5", "W1": "steps #5, #6, #7", "R1": "steps #5, #7"}}
	left := map[string]string{"C1": "5 C1", "W1": "5 C1, 6 W1, 7 R1", "R1": "5 C1, 7 R1"}
	for _, retouched := range []string{"W1", "R1"} {
		for _, how := range []string{"sent back", "accepted"} {
			t.Run(retouched+", "+how, func(t *testing.T) {
				f, planID := besideThePlanner(t)
				if _, _, err := f.svc.UpdateStep(f.user, planID, retouched, plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
					t.Fatalf("changing %s alone: %v", retouched, err)
				}
				has(t, "plan_status", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{Events: f.runs.RecentEvents(planID)}),
					"its owner changed step #"+itoa(int(map[string]int64{"W1": c.work, "R1": c.review}[retouched]))+"; "+c.kept[retouched]+
						" kept as its owner's, of what an agent added")
				f.restartEngine(t)
				if got := f.addedBy(t, planID); !slices.Equal(got, c.agents[retouched]) {
					t.Fatalf("after a restart: still the planner's %v", got)
				}
				if how == "sent back" {
					f.answer(t, planID, "2", "Go on.")
					if got := f.titles(t, planID); got != "1 Holder, 2 Plan, "+left[retouched]+", 3 Tail, 4 After" {
						t.Fatalf("once the planner's step got a fresh agent: %s", got)
					}
					if err := plans.StepsIssue(new(f.get(t, planID).Plan)); err != nil {
						t.Fatalf("the plan the engine left cannot run: %v", err)
					}
					kept := "#5 «C1», #6 «W1», #7 «R1»."
					if retouched == "R1" {
						kept = "#5 «C1», #7 «R1»."
					}
					has(t, "the brief of the fresh planner", f.agent(t, 2).Prompt, "with the steps they hold: "+kept)
					// It adds nothing again.
					f.closes(t, 2)
				}
				f.answer(t, planID, "2", "")
				c.runs(t, f, planID, 1, retouched == "W1" || how == "accepted", 3, 4)
			})
		}
	}
	// The contract step is covered by nothing: retouched alone, it is kept
	// alone, as the step that holds it has its contract written by it.
	t.Run("C1", func(t *testing.T) {
		f, planID := besideThePlanner(t)
		if _, _, err := f.svc.UpdateStep(f.user, planID, "C1", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
			t.Fatal(err)
		}
		if got := f.addedBy(t, planID); !slices.Equal(got, c.agents["C1"]) {
			t.Fatalf("still the planner's: %v", got)
		}
		f.answer(t, planID, "2", "Go on.")
		if got := f.titles(t, planID); got != "1 Holder, 2 Plan, "+left["C1"]+", 3 Tail, 4 After" {
			t.Fatalf("once the planner's step got a fresh agent: %s", got)
		}
	})
}

// The same of a step that is being split: its agent added a contract step,
// work and a review inside it and has not closed it, so they may still go.
// Its owner retouches one while the plan is paused, and what covers it is
// kept with it: when that agent was cut off, the fresh one finds them,
// closes the step with `split`, and the work runs under a frozen contract
// and is judged; and when the agent had reported `split` before the pause,
// they run the same once the plan goes on. Both across a restart.
func TestOwnerKeepsWhatCoversAStepOfASplitThatIsNotClosed(t *testing.T) {
	c := covered{contract: 3, work: 4, review: 5,
		agents: map[string][]int64{"PW": nil, "PR": {4}},
		kept:   map[string]string{"PW": "steps #3, #4, #5", "PR": "steps #3, #5"}}
	for _, retouched := range []string{"PW", "PR"} {
		for _, how := range []string{"its agent was cut off", "its agent had reported split"} {
			t.Run(retouched+", "+how, func(t *testing.T) {
				f := newStepFixture(t)
				planID := f.launch(t, []plans.StepInput{{Title: "Big"}, {Title: "After"}}).Plan.ID
				first := f.agent(t, 1)
				if err := f.adds(t, 1, "", "", plans.StepInput{Title: "PC", Kind: koewire.PlanStepKindContract}, plans.StepInput{Title: "PW"},
					plans.StepInput{Title: "PR", Kind: koewire.PlanStepKindReview}); err != nil {
					t.Fatal(err)
				}
				split := handoff("step 1")
				split.Outcome = plans.StepSplit
				end := provider.PrintExit{Failure: provider.FailureCancelled}
				if how == "its agent had reported split" {
					if err := f.finish(t, 1, split); err != nil {
						t.Fatal(err)
					}
					end = provider.PrintExit{}
				}
				if _, err := f.runs.Pause(planID); err != nil {
					t.Fatal(err)
				}
				f.exit(t, first.ID, end)
				if _, _, err := f.svc.UpdateStep(f.user, planID, retouched, plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
					t.Fatalf("changing %s alone: %v", retouched, err)
				}
				has(t, "plan_status", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{Events: f.runs.RecentEvents(planID)}),
					c.kept[retouched]+" kept as its owner's, of what an agent added")
				f.restartEngine(t)
				if got := f.addedBy(t, planID); !slices.Equal(got, c.agents[retouched]) {
					t.Fatalf("after a restart: still the agent's %v", got)
				}
				if _, err := f.runs.ResumePlan(planID); err != nil {
					t.Fatal(err)
				}
				f.runs.Wait()
				work := retouched == "PW"
				if how == "its agent was cut off" {
					want := "1 Big, 3 PC, 5 PR, 2 After"
					if work {
						want = "1 Big, 3 PC, 4 PW, 5 PR, 2 After"
					}
					if got := f.titles(t, planID); got != want {
						t.Fatalf("once the step got a fresh agent: %s", got)
					}
					if err := plans.StepsIssue(new(f.get(t, planID).Plan)); err != nil {
						t.Fatalf("the plan the engine left cannot run: %v", err)
					}
					// The fresh agent adds nothing again, and closes the step
					// over the steps its owner kept.
					j := f.agent(t, 1)
					if err := f.finish(t, 1, split); err != nil {
						t.Fatal(err)
					}
					f.exit(t, j.ID, provider.PrintExit{})
				} else {
					work = true
				}
				c.runs(t, f, planID, 1, work, 2)
			})
		}
	}
}

// A step its owner kept is not left with a review that goes. Its owner
// kept the work with what covers it, and the fresh planner put a review of
// its own in front of the one its owner kept: sent back as it is, the work
// is still judged by the kept one. But removing the kept one would leave
// the work with a review that goes when the planner plans again, and it
// would run unreviewed: that is refused, saying which step would lose what
// and the two ways out, each of which works.
func TestKeptStepIsNotLeftWithAReviewThatGoes(t *testing.T) {
	stopped := func(t *testing.T) (*stepFixture, string) {
		f, planID := besideThePlanner(t)
		if _, _, err := f.svc.UpdateStep(f.user, planID, "W1", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
			t.Fatal(err)
		}
		f.answer(t, planID, "2", "Again.")
		if err := f.adds(t, 2, "", "R1", plans.StepInput{Title: "R2", Kind: koewire.PlanStepKindReview}); err != nil {
			t.Fatalf("the fresh planner adding a review of its own: %v", err)
		}
		f.closes(t, 2)
		if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 5 C1, 6 W1, 8 R2, 7 R1, 3 Tail, 4 After" {
			t.Fatalf("what the fresh planner left: %s", got)
		}
		// A change that takes nothing from what its owner kept is taken.
		if _, _, err := f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Brief: ptrTo("Wrap up.")}); err != nil {
			t.Fatalf("an unrelated change: %v", err)
		}
		refused(t, "removing the review its owner kept", third(f.svc.RemoveStep(f.user, planID, "R1")),
			"cannot be left like that: step #6 «W1», which you kept of what the agent of #2 «Plan» added, would be left without "+
				"the review that judges it. What gives it that now is step #8, which that agent added since and is not yours: it goes when "+
				"that step gets a fresh agent, which plans again. No step was removed. Make step #8 yours by changing something of it "+
				"(update_step; a call that leaves a step as it was keeps nothing), or remove it (remove_step), and try again")
		if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 5 C1, 6 W1, 8 R2, 7 R1, 3 Tail, 4 After" {
			t.Fatalf("after the refusal: %s", got)
		}
		return f, planID
	}
	t.Run("the review that goes made its owner's", func(t *testing.T) {
		f, planID := stopped(t)
		if _, _, err := f.svc.UpdateStep(f.user, planID, "R2", plans.StepChanges{Brief: ptrTo("Look at the tests.")}); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := f.svc.RemoveStep(f.user, planID, "R1"); err != nil {
			t.Fatalf("removing the kept review once the other is its owner's: %v", err)
		}
		f.answer(t, planID, "2", "Once more.")
		if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 5 C1, 6 W1, 8 R2, 3 Tail, 4 After" {
			t.Fatalf("once the planner's step got a fresh agent: %s", got)
		}
	})
	t.Run("the review that goes removed", func(t *testing.T) {
		f, planID := stopped(t)
		for _, title := range []string{"R2", "R1"} {
			if _, _, _, err := f.svc.RemoveStep(f.user, planID, title); err != nil {
				t.Fatalf("removing %s: %v", title, err)
			}
		}
	})
	t.Run("sent back as it is", func(t *testing.T) {
		f, planID := stopped(t)
		f.answer(t, planID, "2", "Once more.")
		if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 5 C1, 6 W1, 7 R1, 3 Tail, 4 After" {
			t.Fatalf("once the planner's step got a fresh agent: %s", got)
		}
	})
	// The same of its contract: its owner removed the review and the
	// contract step it had kept with the work, and the fresh planner put a
	// contract step of its own, which the work would now be done under.
	t.Run("a contract step that goes", func(t *testing.T) {
		f, planID := besideThePlanner(t)
		if _, _, err := f.svc.UpdateStep(f.user, planID, "W1", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
			t.Fatal(err)
		}
		for _, title := range []string{"R1", "C1"} {
			if _, _, _, err := f.svc.RemoveStep(f.user, planID, title); err != nil {
				t.Fatalf("removing %s, which its owner had kept: %v", title, err)
			}
		}
		f.answer(t, planID, "2", "Again.")
		if err := f.adds(t, 2, "", "W1", plans.StepInput{Title: "C2", Kind: koewire.PlanStepKindContract}); err != nil {
			t.Fatalf("the fresh planner adding a contract step: %v", err)
		}
		f.closes(t, 2)
		refused(t, "a change that leaves the kept work under a contract that goes",
			second(f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Brief: ptrTo("Wrap up.")})),
			"step #6 «W1», which you kept of what the agent of #2 «Plan» added, would be left without the contract it is done under. "+
				"What gives it that now is step #7, which that agent added since and is not yours",
			"The step was not changed. Make step #7 yours by changing something of it")
		if _, _, err := f.svc.UpdateStep(f.user, planID, "C2", plans.StepChanges{Brief: ptrTo("The owner's.")}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Brief: ptrTo("Wrap up.")}); err != nil {
			t.Fatalf("the change, once the contract step is its owner's: %v", err)
		}
	})
	// Both at once: the fresh planner put the contract step and the review
	// of the work its owner had kept alone. The refusal names the two
	// together and one way out, which works as it is told. None of what it
	// does not offer is a way out either: neither the review nor the contract
	// step can be removed alone, nor the contract step kept alone, and each is
	// refused in its own words, not the same one.
	t.Run("a contract step and a review that go", func(t *testing.T) {
		stopped := func(t *testing.T) (*stepFixture, string) {
			f, planID := besideThePlanner(t)
			if _, _, err := f.svc.UpdateStep(f.user, planID, "W1", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
				t.Fatal(err)
			}
			for _, title := range []string{"R1", "C1"} {
				if _, _, _, err := f.svc.RemoveStep(f.user, planID, title); err != nil {
					t.Fatal(err)
				}
			}
			f.answer(t, planID, "2", "Again.")
			if err := f.adds(t, 2, "", "W1", plans.StepInput{Title: "C2", Kind: koewire.PlanStepKindContract}); err != nil {
				t.Fatal(err)
			}
			if err := f.adds(t, 2, "", "Tail", plans.StepInput{Title: "R2", Kind: koewire.PlanStepKindReview}); err != nil {
				t.Fatal(err)
			}
			f.closes(t, 2)
			if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 7 C2, 6 W1, 8 R2, 3 Tail, 4 After" {
				t.Fatalf("what the fresh planner left: %s", got)
			}
			return f, planID
		}
		const lost = "step #6 «W1», which you kept of what the agent of #2 «Plan» added, would be left without the contract it is done under " +
			"and the review that judges it. What gives it those now is steps #7, #8, which that agent added since and are not yours: " +
			"they go when that step gets a fresh agent, which plans again. "
		const wayOut = " Make step #8 yours by changing something of it (update_step; a call that leaves a step as it was keeps nothing): " +
			"the contract step of the contract it judges is yours with it. Then try again"
		unrelated := func(f *stepFixture, planID string) error {
			return second(f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Brief: ptrTo("Wrap up.")}))
		}
		f, planID := stopped(t)
		refused(t, "a change with the kept work covered only by what goes", unrelated(f, planID), lost+"The step was not changed."+wayOut)
		refused(t, "a step added with the kept work covered only by what goes",
			second(f.svc.AddSteps(f.user, planID, "", "", []plans.StepInput{{Title: "More"}})), lost+"No step was added."+wayOut)
		// What the refusal does not offer is refused in turn, each in its own
		// words: removing the review alone would leave the work without its
		// contract, removing the contract step alone leaves the review judging
		// under none, and keeping the contract step alone leaves the work
		// without its review.
		refused(t, "removing the review alone", third(f.svc.RemoveStep(f.user, planID, "R2")),
			"would be left without the contract it is done under. What gives it that now is step #7")
		refused(t, "removing the contract step alone", third(f.svc.RemoveStep(f.user, planID, "C2")),
			"#8 «R2» is a review step and no step that holds it has a contract")
		refused(t, "keeping the contract step alone", second(f.svc.UpdateStep(f.user, planID, "C2", plans.StepChanges{Brief: ptrTo("Mine.")})),
			"would be left without the review that judges it. What gives it that now is step #8", "Make step #8 yours by changing something of it")
		// The way out, to the letter.
		if _, _, err := f.svc.UpdateStep(f.user, planID, "R2", plans.StepChanges{Brief: ptrTo("Mine.")}); err != nil {
			t.Fatalf("making the review its owner's, as the refusal says: %v", err)
		}
		if got := f.addedBy(t, planID); len(got) != 0 {
			t.Fatalf("still the planner's, once the review is its owner's: %v", got)
		}
		if err := unrelated(f, planID); err != nil {
			t.Fatalf("the change, tried again: %v", err)
		}
		f.answer(t, planID, "2", "Once more.")
		if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 7 C2, 6 W1, 8 R2, 3 Tail, 4 After" {
			t.Fatalf("once the planner's step got a fresh agent: %s", got)
		}
		// And what is its owner's is its owner's to remove.
		g, planG := stopped(t)
		if _, _, err := g.svc.UpdateStep(g.user, planG, "R2", plans.StepChanges{Brief: ptrTo("Mine.")}); err != nil {
			t.Fatal(err)
		}
		for _, title := range []string{"R2", "C2"} {
			if _, _, _, err := g.svc.RemoveStep(g.user, planG, title); err != nil {
				t.Fatalf("removing %s once it is its owner's: %v", title, err)
			}
		}
	})
}

// A step its owner kept loses nothing when it goes back to the contract it
// had. The work was kept under the written contract of a step further out,
// and the fresh planner put a contract step nearer, in the step that holds
// it: once that one goes the work is done under the outer contract again,
// as its owner kept it. So no change of its owner is refused for it, and
// the planner planning again leaves a plan that runs.
func TestKeptStepThatGoesBackToTheContractItHadLosesNothing(t *testing.T) {
	f := newStepFixture(t)
	yes := true
	// 1 Outer, 2 Holder, 3 Plan, 4 Tail, 5 Review, 6 After.
	planID := f.launch(t, []plans.StepInput{
		{Title: "Outer", Contract: contract("It builds."), Steps: []plans.StepInput{
			{Title: "Holder", Steps: []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "Tail"}}},
			{Title: "Review", Kind: koewire.PlanStepKindReview}}},
		{Title: "After"},
	}).Plan.ID
	if err := f.adds(t, 3, "", "", plans.StepInput{Title: "W1"}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 3)
	if _, _, err := f.svc.UpdateStep(f.user, planID, "W1", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
		t.Fatal(err)
	}
	f.answer(t, planID, "3", "Again.")
	if err := f.adds(t, 3, "", "W1", plans.StepInput{Title: "C2", Kind: koewire.PlanStepKindContract}); err != nil {
		t.Fatalf("the fresh planner adding a contract step nearer: %v", err)
	}
	f.closes(t, 3)
	if got := f.titles(t, planID); got != "1 Outer, 2 Holder, 3 Plan, 8 C2, 7 W1, 4 Tail, 5 Review, 6 After" {
		t.Fatalf("what the fresh planner left: %s", got)
	}
	if _, _, err := f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Brief: ptrTo("Wrap up.")}); err != nil {
		t.Fatalf("an unrelated change, with the kept work under a nearer contract that goes: %v", err)
	}
	f.answer(t, planID, "3", "Once more.")
	if got := f.titles(t, planID); got != "1 Outer, 2 Holder, 3 Plan, 7 W1, 4 Tail, 5 Review, 6 After" {
		t.Fatalf("once the planner's step got a fresh agent: %s", got)
	}
	if err := plans.StepsIssue(new(f.get(t, planID).Plan)); err != nil {
		t.Fatalf("the plan the engine left cannot run: %v", err)
	}
	// The work is done under the contract it was kept under, and judged.
	f.closes(t, 3)
	f.answer(t, planID, "3", "")
	has(t, "the brief of the kept work", f.agent(t, 7).Prompt, "It builds.")
}

// What a step needs and is not its owner's is not kept by changing another
// step into one that needs it: a step of the plan as it was launched that
// its owner makes a review would judge the contract the planner's contract
// step writes, and that one goes when the planner plans again. The change
// is refused whole, saying which steps would go, what the plan would lack,
// what was not done, in the words of each kind of change, and the way out,
// which works as it is told: its owner makes the contract step its own by
// changing something of it, since a call that leaves it as it was keeps
// nothing, and makes its change again. A step its owner puts itself keeps
// what covers it, and is not refused
// (TestOwnersOwnStepKeepsWhatCoversIt).
func TestRefusalOfAChangeThatNeedsWhatGoesSaysWhatWorks(t *testing.T) {
	const wayOut = " Make yours the ones of them the plan needs, by changing something of each " +
		"(update_step; a call that leaves a step as it was keeps nothing), and try again"
	changes := map[string]struct {
		change func(f *stepFixture, planID string) error
		// lacks is what the plan would lack, and undone what was not done.
		lacks, undone, left string
	}{
		"a step changed": {undone: "The step was not changed.", left: "1 Holder, 2 Plan, 5 C1, 3 Tail, 4 After",
			lacks: "#3 «Tail» is a review step and no step that holds it has a contract",
			change: func(f *stepFixture, planID string) error {
				return second(f.svc.UpdateStep(f.user, planID, "Tail", plans.StepChanges{Kind: ptrTo(koewire.PlanStepKindReview)}))
			}},
	}
	for name, c := range changes {
		t.Run(name, func(t *testing.T) {
			f, planID := besideThePlanner(t)
			before := mustJSON(t, f.get(t, planID))
			refusal := "cannot be left like that: what the agent of #2 «Plan» added and is not yours (steps #5, #6, #7) goes when " +
				"that step gets a fresh agent, which plans again, and the plan would not run without it: " + c.lacks
			refused(t, "a change that needs the planner's contract step", c.change(f, planID), refusal, c.undone+wayOut)
			if got := mustJSON(t, f.get(t, planID)); got != before {
				t.Fatalf("a refused change changed the plan:\n%s\nit was:\n%s", got, before)
			}
			// A call that leaves the contract step as it was keeps nothing,
			// as the refusal says.
			if _, _, err := f.svc.UpdateStep(f.user, planID, "C1", plans.StepChanges{Title: ptrTo("C1")}); err != nil {
				t.Fatal(err)
			}
			refused(t, "the change again, with the contract step still the planner's", c.change(f, planID), refusal)
			if _, _, err := f.svc.UpdateStep(f.user, planID, "C1", plans.StepChanges{Brief: ptrTo("The owner's.")}); err != nil {
				t.Fatalf("making the contract step its owner's: %v", err)
			}
			if err := c.change(f, planID); err != nil {
				t.Fatalf("the change, once the contract step is its owner's: %v", err)
			}
			f.answer(t, planID, "2", "Again.")
			if got := f.titles(t, planID); got != c.left {
				t.Fatalf("once the planner's step got a fresh agent: %s", got)
			}
			if err := plans.StepsIssue(new(f.get(t, planID).Plan)); err != nil {
				t.Fatalf("the plan the engine left cannot run: %v", err)
			}
		})
	}
	// The refusal of a frozen contract's change says that of it.
	t.Run("a contract changed", func(t *testing.T) {
		f := newStepFixture(t)
		yes := true
		planID := f.launch(t, []plans.StepInput{
			{Title: "Holder", Steps: []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "Tail"}}},
			{Title: "After", Contract: contract("It builds.")},
		}).Plan.ID
		if err := f.adds(t, 2, "", "", plans.StepInput{Title: "W1"}); err != nil {
			t.Fatal(err)
		}
		f.closes(t, 2)
		if _, _, err := f.svc.UpdateStep(f.user, planID, "W1", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
			t.Fatal(err)
		}
		f.answer(t, planID, "2", "Again.")
		if err := f.adds(t, 2, "", "W1", plans.StepInput{Title: "C2", Kind: koewire.PlanStepKindContract}); err != nil {
			t.Fatal(err)
		}
		f.closes(t, 2)
		refused(t, "a contract changed with a kept step under a contract that goes",
			second(f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Contract: contract("It builds.", "Its tests pass."), Unfreeze: true})),
			"step #5 «W1», which you kept of what the agent of #2 «Plan» added, would be left without the contract it is done under",
			"Its contract was not changed. Make step #6 yours by changing something of it")
		if criteria, frozen := f.criteria(t, planID, 4); len(criteria) != 1 || !frozen {
			t.Fatalf("the contract after the refusal: %v, frozen %v", criteria, frozen)
		}
	})
}

// A step its owner puts itself keeps what covers it where it is put. A
// planner put a contract step, work and a review loose beside it, and its
// owner puts a step of its own among them, under that contract step and
// before that review: both are its owner's from then, with no change made
// up to keep them, and the planner's own work is still the planner's. So
// when the planner plans again the owner's step is done under a frozen
// contract and judged, also across a restart; they stay its owner's
// through its other changes while the step is there, and are the
// planner's again once it is removed.
func TestOwnersOwnStepKeepsWhatCoversIt(t *testing.T) {
	put := func(t *testing.T, in plans.StepInput, before string) (*stepFixture, string) {
		f, planID := besideThePlanner(t)
		if _, _, err := f.svc.AddSteps(f.user, planID, "Holder", before, []plans.StepInput{in}); err != nil {
			t.Fatalf("its owner putting a step of its own among the planner's: %v", err)
		}
		return f, planID
	}
	events := func(f *stepFixture, planID string) string {
		return plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{Events: f.runs.RecentEvents(planID)})
	}
	t.Run("work, under the planner's contract step and before its review", func(t *testing.T) {
		f, planID := put(t, plans.StepInput{Title: "Mine"}, "R1")
		if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 5 C1, 6 W1, 8 Mine, 7 R1, 3 Tail, 4 After" {
			t.Fatalf("with its owner's step: %s", got)
		}
		has(t, "plan_status", events(f, planID), "its owner added step #8; steps #5, #7 kept as its owner's, of what an agent added")
		if got := f.addedBy(t, planID); !slices.Equal(got, []int64{6}) {
			t.Fatalf("still the planner's: %v", got)
		}
		// Another change of its owner leaves them as they are.
		if _, _, err := f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Brief: ptrTo("Wrap up.")}); err != nil {
			t.Fatal(err)
		}
		f.restartEngine(t)
		if got := f.addedBy(t, planID); !slices.Equal(got, []int64{6}) {
			t.Fatalf("after another change and a restart, still the planner's: %v", got)
		}
		f.answer(t, planID, "2", "Again.")
		if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 5 C1, 8 Mine, 7 R1, 3 Tail, 4 After" {
			t.Fatalf("once the planner's step got a fresh agent: %s", got)
		}
		has(t, "the brief of the fresh planner", f.agent(t, 2).Prompt, "with the steps they hold: #5 «C1», #7 «R1».")
		f.closes(t, 2)
		f.answer(t, planID, "2", "")
		covered{contract: 5, work: 8, review: 7}.runs(t, f, planID, 1, true, 3, 4)
	})
	t.Run("removed, what it kept is the planner's again", func(t *testing.T) {
		f, planID := put(t, plans.StepInput{Title: "Mine"}, "R1")
		if _, _, _, err := f.svc.RemoveStep(f.user, planID, "Mine"); err != nil {
			t.Fatal(err)
		}
		has(t, "plan_status", events(f, planID),
			"its owner removed step #8 «Mine»; steps #5, #7, kept only for what was removed, left again to the agent that added it")
		if got := f.addedBy(t, planID); !slices.Equal(got, []int64{5, 6, 7}) {
			t.Fatalf("the planner's, once its owner's step is gone: %v", got)
		}
	})
	// A review of its owner's keeps the contract step of the contract it
	// judges, and nothing else: no change of that step is made up for it.
	t.Run("a review, which judges the contract the planner's contract step writes", func(t *testing.T) {
		f, planID := put(t, plans.StepInput{Title: "My review", Kind: koewire.PlanStepKindReview}, "")
		has(t, "plan_status", events(f, planID), "its owner added step #8; step #5 kept as its owner's, of what an agent added")
		f.answer(t, planID, "2", "Again.")
		if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 5 C1, 3 Tail, 8 My review, 4 After" {
			t.Fatalf("once the planner's step got a fresh agent: %s", got)
		}
		if err := plans.StepsIssue(new(f.get(t, planID).Plan)); err != nil {
			t.Fatalf("the plan the engine left cannot run: %v", err)
		}
	})
	// It is not left with a review that goes either: the fresh planner put
	// one of its own in front of the one its owner's step had kept, and
	// removing the kept one is refused with the way out, which works.
	t.Run("not left with a review that goes", func(t *testing.T) {
		f, planID := put(t, plans.StepInput{Title: "Mine"}, "R1")
		f.answer(t, planID, "2", "Again.")
		if err := f.adds(t, 2, "", "R1", plans.StepInput{Title: "R2", Kind: koewire.PlanStepKindReview}); err != nil {
			t.Fatal(err)
		}
		f.closes(t, 2)
		if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 5 C1, 8 Mine, 9 R2, 7 R1, 3 Tail, 4 After" {
			t.Fatalf("what the fresh planner left: %s", got)
		}
		refused(t, "removing the review its owner's step had kept", third(f.svc.RemoveStep(f.user, planID, "R1")),
			"cannot be left like that: step #8 «Mine», which you put, would be left without the review that judges it. What gives it that now is "+
				"step #9, which the agent of #2 «Plan» added and is not yours: it goes when that step gets a fresh agent, which plans again. "+
				"No step was removed. Make step #9 yours by changing something of it (update_step; a call that leaves a step as it was keeps nothing), "+
				"or remove it (remove_step), and try again")
		if _, _, err := f.svc.UpdateStep(f.user, planID, "R2", plans.StepChanges{Brief: ptrTo("Mine.")}); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := f.svc.RemoveStep(f.user, planID, "R1"); err != nil {
			t.Fatalf("removing the kept review once the other is its owner's: %v", err)
		}
	})
}

// chainAtCheckpoint is a plan whose planner, a checkpoint, added steps
// that depend on one another and one that does not, closed its step and
// waits: 1 Plan, 3 Schema, 4 Client (on Schema), 5 Docs (on Client), 6
// Lone, 2 After.
func chainAtCheckpoint(t *testing.T) (f *stepFixture, planID string) {
	t.Helper()
	f = newStepFixture(t)
	yes := true
	planID = f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "After"}}).Plan.ID
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Schema"}, plans.StepInput{Title: "Client", DependsOn: []string{"Schema"}},
		plans.StepInput{Title: "Docs", DependsOn: []string{"Client"}}, plans.StepInput{Title: "Lone"}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 1)
	if got := f.titles(t, planID); got != "1 Plan, 3 Schema, 4 Client, 5 Docs, 6 Lone, 2 After" {
		t.Fatalf("what the planner added: %s", got)
	}
	return f, planID
}

// dependsOn are the numbers of the steps the plan's step with that number
// depends on.
func (f *stepFixture) dependsOn(t *testing.T, planID string, number int64) []int64 {
	t.Helper()
	rec := f.get(t, planID)
	var out []int64
	for _, id := range f.step(t, planID, number).DependsOn {
		out = append(out, rec.Step(id).Number)
	}
	return out
}

// What its owner keeps does not lose what it depends on. A step an agent
// added that its owner keeps, whichever way it keeps it, takes with it the
// step of that agent's it depends on, and what that one depends on: they
// stay when that agent plans again, and no dependency is dropped with a
// step that goes. Its owner keeps a step by changing it, by putting a new
// step that depends on it, and by making a step of its own depend on it.
func TestWhatItsOwnerKeepsKeepsWhatItDependsOn(t *testing.T) {
	ways := map[string]struct {
		keep func(f *stepFixture, planID string) error
		// kept are the steps its owner made its own, as the change's event
		// names them, and left the plan once the planner planned again.
		kept, left string
		// depends are the dependencies that plan must still have: the
		// numbers of the steps a step depends on, by its number.
		depends map[int64][]int64
	}{
		"a step it changes": {kept: "steps #3, #4, #5", left: "1 Plan, 3 Schema, 4 Client, 5 Docs, 2 After",
			depends: map[int64][]int64{4: {3}, 5: {4}},
			keep: func(f *stepFixture, planID string) error {
				return second(f.svc.UpdateStep(f.user, planID, "Docs", plans.StepChanges{Brief: ptrTo("The owner's brief.")}))
			}},
		"a new step that depends on one": {kept: "steps #3, #4", left: "1 Plan, 3 Schema, 4 Client, 2 After, 7 Mine",
			depends: map[int64][]int64{4: {3}, 7: {4}},
			keep: func(f *stepFixture, planID string) error {
				return second(f.svc.AddSteps(f.user, planID, "", "", []plans.StepInput{{Title: "Mine", DependsOn: []string{"Client"}}}))
			}},
		"a step of its own made to depend on one": {kept: "steps #3, #4", left: "1 Plan, 3 Schema, 4 Client, 2 After",
			depends: map[int64][]int64{4: {3}, 2: {4}},
			keep: func(f *stepFixture, planID string) error {
				return second(f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{DependsOn: &[]string{"Client"}}))
			}},
	}
	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			f, planID := chainAtCheckpoint(t)
			if err := way.keep(f, planID); err != nil {
				t.Fatal(err)
			}
			has(t, "plan_status", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{Events: f.runs.RecentEvents(planID)}),
				way.kept+" kept as its owner's, of what an agent added")
			f.restartEngine(t)
			f.answer(t, planID, "1", "Plan it again.")
			if got := f.titles(t, planID); got != way.left {
				t.Fatalf("once the planner's step got a fresh agent: %s", got)
			}
			for number, on := range way.depends {
				if got := f.dependsOn(t, planID, number); !slices.Equal(got, on) {
					t.Errorf("#%d depends on %v, and it depended on %v: a dependency went with a step that was removed", number, got, on)
				}
			}
		})
	}
}

// A step its owner kept only for what it held is the agent's again once
// its owner removes that. Its owner retouches a step inside a group the
// planner added, which makes the group its own with it, and then removes
// the step: the group, left with nothing of its owner's, is the planner's
// again, so it is not told to the fresh planner as a step to plan around,
// goes with the rest when that one plans again, and never runs as a step
// an agent does.
func TestStepKeptForWhatItHeldGoesBackToItsAgent(t *testing.T) {
	f, planID := plannedAtCheckpoint(t)
	if _, _, err := f.svc.UpdateStep(f.user, planID, "Inner", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
		t.Fatal(err)
	}
	if got := f.addedBy(t, planID); !slices.Equal(got, []int64{5, 6}) {
		t.Fatalf("the planner's, once its owner changed a step inside the group: %v", got)
	}
	if _, _, _, err := f.svc.RemoveStep(f.user, planID, "Inner"); err != nil {
		t.Fatal(err)
	}
	if got := f.addedBy(t, planID); !slices.Equal(got, []int64{3, 5, 6}) {
		t.Fatalf("the planner's, once its owner removed that step: %v", got)
	}
	has(t, "plan_status", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{Events: f.runs.RecentEvents(planID)}),
		"its owner removed step #4 «Inner»; step #3, kept only for what was removed, left again to the agent that added it")
	f.restartEngine(t)
	f.answer(t, planID, "1", "Plan it again.")
	if got := f.titles(t, planID); got != "1 Plan, 2 After" {
		t.Fatalf("once the planner's step got a fresh agent: %s", got)
	}
	fresh := f.agent(t, 1).Prompt
	has(t, "the brief of the fresh planner", fresh, "if any, were removed with it")
	lacks(t, "the brief of the fresh planner", fresh, "made its own", "«Group»")
	f.closes(t, 1)
	f.answer(t, planID, "1", "")
	f.runsInOrder(t, planID, 2)
	f.completed(t, planID)
}

// A step its owner kept only for another is the agent's again once its
// owner takes that away, whatever it was kept for: what a step of its
// owner's depended on, when its owner removes that step or drops the
// dependency; what covered a step its owner retouched, when its owner
// removes it; and a whole block, with the steps of it that depend on one
// another, when its owner removes the one step of it it had changed. None
// of them was changed by its owner, and nothing of its owner's is held by
// them, depends on them or is covered by them: they are not told to the
// fresh planner as steps to plan around, and go with the rest.
func TestStepKeptForAnotherGoesBackToItsAgent(t *testing.T) {
	yes := true
	cases := map[string]struct {
		make func(t *testing.T) (*stepFixture, string)
		// keep makes some steps its owner's, and drop takes away what they
		// were kept for.
		keep, drop func(f *stepFixture, planID string) error
		// kept are the planner's once its owner kept them, back once it
		// took that away, and event what the plan's event says of it.
		planner       int64
		kept, back    []int64
		event, left   string
		notToldAsKept []string
	}{
		"what a step its owner removes depended on": {make: chainAtCheckpoint, planner: 1, kept: []int64{5, 6}, back: []int64{3, 4, 5, 6},
			event: "its owner removed step #7 «Mine»; steps #3, #4, kept only for what was removed, left again to the agent that added it",
			left:  "1 Plan, 2 After", notToldAsKept: []string{"«Schema»", "«Client»"},
			keep: func(f *stepFixture, planID string) error {
				return second(f.svc.AddSteps(f.user, planID, "", "", []plans.StepInput{{Title: "Mine", DependsOn: []string{"Client"}}}))
			},
			drop: func(f *stepFixture, planID string) error { return third(f.svc.RemoveStep(f.user, planID, "Mine")) }},
		"what a step of its owner's no longer depends on": {make: chainAtCheckpoint, planner: 1, kept: []int64{5, 6}, back: []int64{3, 4, 5, 6},
			event: "its owner changed step #2; steps #3, #4, kept only for what was changed, left again to the agent that added it",
			left:  "1 Plan, 2 After", notToldAsKept: []string{"«Schema»", "«Client»"},
			keep: func(f *stepFixture, planID string) error {
				return second(f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{DependsOn: &[]string{"Client"}}))
			},
			drop: func(f *stepFixture, planID string) error {
				return second(f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{DependsOn: &[]string{}}))
			}},
		"what covered a step its owner removes": {make: besideThePlanner, planner: 2, kept: nil, back: []int64{5, 7},
			event: "its owner removed step #6 «W1»; steps #5, #7, kept only for what was removed, left again to the agent that added it",
			left:  "1 Holder, 2 Plan, 3 Tail, 4 After", notToldAsKept: []string{"«C1»", "«R1»"},
			keep: func(f *stepFixture, planID string) error {
				return second(f.svc.UpdateStep(f.user, planID, "W1", plans.StepChanges{Brief: ptrTo("The owner's brief.")}))
			},
			drop: func(f *stepFixture, planID string) error { return third(f.svc.RemoveStep(f.user, planID, "W1")) }},
		"a block whose steps depend on one another": {planner: 1, kept: []int64{7}, back: []int64{3, 4, 6, 7},
			event: "its owner removed step #5 «Deep»; steps #3, #4, #6, kept only for what was removed, left again to the agent that added it",
			left:  "1 Plan, 2 After", notToldAsKept: []string{"«Outer»"},
			make: func(t *testing.T) (*stepFixture, string) {
				f := newStepFixture(t)
				planID := f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "After"}}).Plan.ID
				if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Outer", Steps: []plans.StepInput{
					{Title: "Middle", Steps: []plans.StepInput{{Title: "Deep"}}}, {Title: "Sib", DependsOn: []string{"Middle"}}}},
					plans.StepInput{Title: "Lone"}); err != nil {
					t.Fatal(err)
				}
				f.closes(t, 1)
				return f, planID
			},
			keep: func(f *stepFixture, planID string) error {
				return second(f.svc.UpdateStep(f.user, planID, "Deep", plans.StepChanges{Brief: ptrTo("The owner's brief.")}))
			},
			drop: func(f *stepFixture, planID string) error { return third(f.svc.RemoveStep(f.user, planID, "Deep")) }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f, planID := c.make(t)
			if err := c.keep(f, planID); err != nil {
				t.Fatal(err)
			}
			if got := f.addedBy(t, planID); !slices.Equal(got, c.kept) {
				t.Fatalf("the planner's, once its owner kept some of what it added: %v", got)
			}
			if err := c.drop(f, planID); err != nil {
				t.Fatal(err)
			}
			if got := f.addedBy(t, planID); !slices.Equal(got, c.back) {
				t.Fatalf("the planner's, once its owner took away what they were kept for: %v", got)
			}
			has(t, "plan_status", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{Events: f.runs.RecentEvents(planID)}), c.event)
			f.restartEngine(t)
			f.answer(t, planID, itoa(int(c.planner)), "Plan it again.")
			if got := f.titles(t, planID); got != c.left {
				t.Fatalf("once the planner's step got a fresh agent: %s", got)
			}
			lacks(t, "the brief of the fresh planner", f.agent(t, c.planner).Prompt, append([]string{"made its own"}, c.notToldAsKept...)...)
		})
	}
}

// The limit of added steps is on what an agent adds: a step its owner gives
// back to its agent counts again, and may leave the count over the limit.
// Its owner kept a group by changing a step inside it, which took it out
// of the count, and the fresh planner added up to the limit; when its
// owner then removes that step, the group is the planner's again and the
// plan has one step more than the limit allows. The removal is not refused
// for it and nothing stops: the plan says the count, runs on, and no agent
// adds another step until its owner raises the limit or removes some.
func TestStepGivenBackMayLeaveTheCountOverTheLimit(t *testing.T) {
	f := newStepFixture(t)
	yes := true
	planID := f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "After"}}).Plan.ID
	if _, err := f.svc.UpdatePlan(f.user, planID, plans.PlanFields{MaxAddedSteps: ptrTo(int64(3))}); err != nil {
		t.Fatal(err)
	}
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Group", Steps: []plans.StepInput{{Title: "Inner"}}}, plans.StepInput{Title: "Lone"}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 1)
	if _, _, err := f.svc.UpdateStep(f.user, planID, "Inner", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
		t.Fatal(err)
	}
	f.answer(t, planID, "1", "Plan it again.")
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "A"}, plans.StepInput{Title: "B"}, plans.StepInput{Title: "C"}); err != nil {
		t.Fatalf("the fresh planner adding up to the limit: %v", err)
	}
	f.closes(t, 1)
	if _, _, _, err := f.svc.RemoveStep(f.user, planID, "Inner"); err != nil {
		t.Fatalf("removing the step its owner had changed, with the count at the limit: %v", err)
	}
	rec := f.get(t, planID)
	if got, added := f.addedBy(t, planID), plans.AddedSteps(&rec.Plan); !slices.Equal(got, []int64{5, 6, 7, 3}) || added != 4 || plans.MaxAddedSteps(&rec.Plan) != 3 {
		t.Fatalf("once the group is the planner's again: the planner's %v, %d counted as added of %d", got, added, plans.MaxAddedSteps(&rec.Plan))
	}
	has(t, "plan_status", plans.StatusReport(&rec, plans.StatusInput{Events: f.runs.RecentEvents(planID)}),
		"Added by its agents while it runs: 4 of the 3 steps it allows",
		"its owner removed step #4 «Inner»; step #3, kept only for what was removed, left again to the agent that added it")
	if rec.Plan.Status != koewire.PlanStatusNeedsAttention || f.step(t, planID, 1).Stop.Reason != koewire.PlanStopReasonApproval {
		t.Fatalf("the plan over its limit: %s, #1 stopped for %s", rec.Plan.Status, mustJSON(t, f.step(t, planID, 1).Stop))
	}
	// Its owner still changes it.
	if _, _, err := f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Brief: ptrTo("Wrap up.")}); err != nil {
		t.Fatalf("a change of a plan over its limit: %v", err)
	}
	// Accepted, it runs: no agent adds a step, and the one that asks is
	// stopped for its owner like at any limit.
	f.answer(t, planID, "1", "")
	if got := f.working(); !slices.Equal(got, []int64{5}) {
		t.Fatalf("once accepted: working %v (%s)", got, f.statuses(t, planID))
	}
	j := f.agent(t, 5)
	refused(t, "a step added with the count over the limit", f.adds(t, 5, "", "", plans.StepInput{Title: "Part"}),
		"no step was added: the plan's limit of steps added while it runs is 3: its agents added 4 and this would add 1 more")
	f.exit(t, j.ID, provider.PrintExit{})
	if s := f.step(t, planID, 5); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonGrowth {
		t.Fatalf("the step that asked for one more: %s", mustJSON(t, s))
	}
	f.answer(t, planID, "5", "Do it in one go.")
	f.runsInOrder(t, planID, 5, 6, 7, 3, 2)
	f.completed(t, planID)
}

// A step its owner kept only to cover another is the agent's again in the
// change that covers that one otherwise, also when the change adds a step.
// Its owner kept the work with its contract step and its review, and puts
// a review of its own before that one: the work is judged by its owner's
// review from then, so the planner's is the planner's again in that
// add_steps, whose event says it, and not at whatever change comes next,
// with an event about something else. The planner planning again leaves a
// plan that runs, the work judged by its owner's review.
func TestStepKeptOnlyAsCoverGoesBackWhenItsOwnerAddsAnother(t *testing.T) {
	f, planID := besideThePlanner(t)
	if _, _, err := f.svc.UpdateStep(f.user, planID, "W1", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
		t.Fatal(err)
	}
	if got := f.addedBy(t, planID); len(got) != 0 {
		t.Fatalf("the work kept with what covers it: still the planner's %v", got)
	}
	if _, _, err := f.svc.AddSteps(f.user, planID, "Holder", "R1", []plans.StepInput{{Title: "Mine", Kind: koewire.PlanStepKindReview}}); err != nil {
		t.Fatal(err)
	}
	events := func() string {
		return plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{Events: f.runs.RecentEvents(planID)})
	}
	has(t, "plan_status", events(),
		"its owner added step #8; step #7, kept only to cover what a new step covers now, left again to the agent that added it")
	if got := f.addedBy(t, planID); !slices.Equal(got, []int64{7}) {
		t.Fatalf("the planner's, once its owner put a review of its own: %v", got)
	}
	// The next change has nothing to give back, and says nothing of it.
	if _, _, err := f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Brief: ptrTo("Wrap up.")}); err != nil {
		t.Fatal(err)
	}
	if got := events(); strings.Count(got, "left again to the agent that added it") != 1 {
		t.Fatalf("a later change tells of a step given back:\n%s", got)
	}
	f.restartEngine(t)
	f.answer(t, planID, "2", "Again.")
	if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 5 C1, 6 W1, 8 Mine, 3 Tail, 4 After" {
		t.Fatalf("once the planner's step got a fresh agent: %s", got)
	}
	f.closes(t, 2)
	f.answer(t, planID, "2", "")
	covered{contract: 5, work: 6, review: 8}.runs(t, f, planID, 1, true, 3, 4)
}

// What its owner kept for something that is still there stays when it
// takes something else away: the steps of a block beside the one its owner
// changed, what covers a step it changed, and what a step of its own still
// depends on.
func TestStepKeptForWhatIsStillThereStays(t *testing.T) {
	t.Run("the rest of a block", func(t *testing.T) {
		f := newStepFixture(t)
		yes := true
		planID := f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "After"}}).Plan.ID
		if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Group", Steps: []plans.StepInput{{Title: "One"}, {Title: "Two"}, {Title: "Three"}}},
			plans.StepInput{Title: "Lone"}); err != nil {
			t.Fatal(err)
		}
		f.closes(t, 1)
		if _, _, err := f.svc.UpdateStep(f.user, planID, "Two", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := f.svc.RemoveStep(f.user, planID, "One"); err != nil {
			t.Fatal(err)
		}
		if got := f.addedBy(t, planID); !slices.Equal(got, []int64{7}) {
			t.Fatalf("the planner's, once its owner removed another step of the block: %v", got)
		}
		f.answer(t, planID, "1", "Plan it again.")
		if got := f.titles(t, planID); got != "1 Plan, 3 Group, 5 Two, 6 Three, 2 After" {
			t.Fatalf("once the planner's step got a fresh agent: %s", got)
		}
	})
	t.Run("what covers a step its owner changed", func(t *testing.T) {
		f, planID := besideThePlanner(t)
		if _, _, err := f.svc.UpdateStep(f.user, planID, "W1", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := f.svc.RemoveStep(f.user, planID, "Tail"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Brief: ptrTo("Wrap up.")}); err != nil {
			t.Fatal(err)
		}
		if got := f.addedBy(t, planID); len(got) != 0 {
			t.Fatalf("the planner's, once its owner changed and removed other steps: %v", got)
		}
		f.answer(t, planID, "2", "Plan it again.")
		if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 5 C1, 6 W1, 7 R1, 4 After" {
			t.Fatalf("once the planner's step got a fresh agent: %s", got)
		}
	})
	t.Run("what a step of its own still depends on", func(t *testing.T) {
		f, planID := chainAtCheckpoint(t)
		if _, _, err := f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{DependsOn: &[]string{"Client", "Lone"}}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{DependsOn: &[]string{"Client"}}); err != nil {
			t.Fatal(err)
		}
		if got := f.addedBy(t, planID); !slices.Equal(got, []int64{5, 6}) {
			t.Fatalf("the planner's, once its owner dropped one of two dependencies: %v", got)
		}
		has(t, "plan_status", plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{Events: f.runs.RecentEvents(planID)}),
			"its owner changed step #2; step #6, kept only for what was changed, left again to the agent that added it")
	})
}

// What is its owner's for itself stays, emptied or not: a group its owner
// changed itself, one a step of its owner's depends on, and one that still
// holds a step its owner kept. And the steps that hold an emptied one go
// back with it when they hold nothing else.
func TestStepItsOwnerKeptForItselfStaysWhenEmptied(t *testing.T) {
	cases := map[string]struct {
		keep func(f *stepFixture, planID string) error
		// planners are the steps that are the planner's once its owner
		// removed «Inner».
		planners []int64
	}{
		"a group its owner changed itself": {planners: []int64{5, 6}, keep: func(f *stepFixture, planID string) error {
			return second(f.svc.UpdateStep(f.user, planID, "Group", plans.StepChanges{Brief: ptrTo("Do it in one go.")}))
		}},
		"a group a step of its owner's depends on": {planners: []int64{5, 6}, keep: func(f *stepFixture, planID string) error {
			return second(f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{DependsOn: &[]string{"Group"}}))
		}},
		"a group that holds another step its owner kept": {planners: []int64{5, 6}, keep: func(f *stepFixture, planID string) error {
			return second(f.svc.AddSteps(f.user, planID, "Group", "", []plans.StepInput{{Title: "Mine"}}))
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f, planID := plannedAtCheckpoint(t)
			if err := c.keep(f, planID); err != nil {
				t.Fatal(err)
			}
			if _, _, _, err := f.svc.RemoveStep(f.user, planID, "Inner"); err != nil {
				t.Fatal(err)
			}
			if got := f.addedBy(t, planID); !slices.Equal(got, c.planners) {
				t.Fatalf("the planner's, once its owner removed the step inside: %v", got)
			}
			f.answer(t, planID, "1", "Plan it again.")
			if _, err := new(f.get(t, planID)).ResolveStep("Group"); err != nil {
				t.Fatalf("the group its owner kept for itself, once the planner planned again: %v (%s)", err, f.titles(t, planID))
			}
			has(t, "the brief of the fresh planner", f.agent(t, 1).Prompt, "#3 «Group»")
		})
	}
	t.Run("the steps that hold an emptied one", func(t *testing.T) {
		f := newStepFixture(t)
		yes := true
		planID := f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "After"}}).Plan.ID
		if err := f.adds(t, 1, "", "", plans.StepInput{Title: "Outer", Steps: []plans.StepInput{
			{Title: "Middle", Steps: []plans.StepInput{{Title: "Deep"}}}}}); err != nil {
			t.Fatal(err)
		}
		f.closes(t, 1)
		if _, _, err := f.svc.UpdateStep(f.user, planID, "Deep", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
			t.Fatal(err)
		}
		if got := f.addedBy(t, planID); len(got) != 0 {
			t.Fatalf("the planner's, once its owner changed the innermost step: %v", got)
		}
		if _, _, _, err := f.svc.RemoveStep(f.user, planID, "Deep"); err != nil {
			t.Fatal(err)
		}
		if got := f.addedBy(t, planID); !slices.Equal(got, []int64{3, 4}) {
			t.Fatalf("the planner's, once its owner removed it: %v", got)
		}
	})
}

// A change that changes nothing makes nothing its owner's. update_step
// with the values a step already has leaves a step an agent added as that
// agent's: it still counts for the plan's limit of added steps and goes
// when that agent plans again, so its fresh agent adds up to the limit and no
// further.
func TestChangeThatChangesNothingKeepsNothing(t *testing.T) {
	f := newStepFixture(t)
	yes := true
	planID := f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "After"}}).Plan.ID
	if _, err := f.svc.UpdatePlan(f.user, planID, plans.PlanFields{MaxAddedSteps: ptrTo(int64(3))}); err != nil {
		t.Fatal(err)
	}
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "A", Brief: "As planned."}, plans.StepInput{Title: "B"}, plans.StepInput{Title: "C"}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 1)
	same := []plans.StepChanges{{Title: ptrTo("A"), Brief: ptrTo(" As planned. ")}, {Title: ptrTo("B"), DependsOn: &[]string{}}, {Title: ptrTo("C"), Checkpoint: ptrTo(false)}}
	for i, title := range []string{"A", "B", "C"} {
		if _, _, err := f.svc.UpdateStep(f.user, planID, title, same[i]); err != nil {
			t.Fatalf("a change of %s that changes nothing: %v", title, err)
		}
	}
	if got, added := f.addedBy(t, planID), plans.AddedSteps(new(f.get(t, planID).Plan)); !slices.Equal(got, []int64{3, 4, 5}) || added != 3 {
		t.Fatalf("after three changes that change nothing: the planner's %v, %d counted as added", got, added)
	}
	f.answer(t, planID, "1", "Plan it again.")
	if got := f.titles(t, planID); got != "1 Plan, 2 After" {
		t.Fatalf("once the planner's step got a fresh agent: %s", got)
	}
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "D"}, plans.StepInput{Title: "E"}, plans.StepInput{Title: "F"}); err != nil {
		t.Fatalf("the fresh planner adding up to the limit: %v", err)
	}
	refused(t, "one more step than the limit", f.adds(t, 1, "", "", plans.StepInput{Title: "G"}),
		"the plan's limit of steps added while it runs is 3: its agents added 3 and this would add 1 more")
	if got := f.titles(t, planID); got != "1 Plan, 3 D, 4 E, 5 F, 2 After" {
		t.Fatalf("the plan at its limit: %s", got)
	}
}

// What an agent added inside its own step is the plan's once it closed the
// step with `split`: that step gets no fresh agent while it holds them, so
// nothing will remove them and there is nothing to keep them from. A step
// of a closed split its owner changes is still told as that agent's
// (added_by), counts for the plan's limit of added steps, and the event of
// the change does not say it was kept. While the split is not closed it is
// the other way round, which the test of an owner changing the steps of a
// split has.
func TestStepsOfAClosedSplitAreNotKeptFromAnything(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Fan", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
		{Title: "A", Workspace: true}, {Title: "B", Workspace: true}}}}).Plan.ID
	first := f.agent(t, 2)
	if err := f.adds(t, 2, "", "", plans.StepInput{Title: "Part", DependsOn: []string{"B"}}, plans.StepInput{Title: "Other part", DependsOn: []string{"B"}}); err != nil {
		t.Fatal(err)
	}
	split := handoff("step 2")
	split.Outcome = plans.StepSplit
	if err := f.finish(t, 2, split); err != nil {
		t.Fatal(err)
	}
	f.exit(t, first.ID, provider.PrintExit{})
	f.asks(t, 3)
	if _, _, err := f.svc.UpdateStep(f.user, planID, "Part", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
		t.Fatal(err)
	}
	if got, added := f.addedBy(t, planID), plans.AddedSteps(new(f.get(t, planID).Plan)); !slices.Equal(got, []int64{4, 5}) || added != 2 {
		t.Fatalf("the steps of a closed split, once its owner changed one: added by an agent %v, %d counted as added", got, added)
	}
	report := plans.StatusReport(new(f.get(t, planID)), plans.StatusInput{Events: f.runs.RecentEvents(planID)})
	has(t, "plan_status", report, "its owner changed step #4")
	lacks(t, "plan_status", report, "kept as its owner's")
	f.answer(t, planID, "3", "The first one.")
	f.closes(t, 3)
	has(t, "the brief of the step its owner changed", f.agent(t, 4).Prompt, "The owner's brief.")
	f.runsInOrder(t, planID, 4, 5)
	f.completed(t, planID)
}
