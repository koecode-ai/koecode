// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/ownplans"
	"koecode.ai/engine/internal/wire/koewire"
)

// What Koe integrates on its own of the plans made of steps
// (Record.OwnIntegration): a completed plan with no step skipped, no review
// taken with its blocking findings and no change that no review covers.

// unmetOf is what the rule says a plan does not meet, as the table of cases
// writes it: each condition with the numbers of its steps.
func unmetOf(own plans.OwnIntegration) []ownplans.Unmet {
	var out []ownplans.Unmet
	for _, u := range own.Unmet {
		var steps []int64
		for _, s := range u.Steps {
			steps = append(steps, s.Number)
		}
		out = append(out, ownplans.Unmet{Condition: u.Condition, Steps: steps})
	}
	return out
}

func sameUnmet(a, b []ownplans.Unmet) bool {
	return slices.EqualFunc(a, b, func(x, y ownplans.Unmet) bool { return x.Condition == y.Condition && slices.Equal(x.Steps, y.Steps) })
}

// The rule, case by case: which conditions each plan does not meet and in
// which steps, and that only a plan that meets them all is Koe's to
// integrate on its own. What it says of one that is not names each of
// those steps, and it says nothing of one that is.
func TestWhatKoeIntegratesOnItsOwn(t *testing.T) {
	allowed := 0
	for _, c := range ownplans.Cases() {
		t.Run(c.Name, func(t *testing.T) {
			rec := plans.Record{Plan: koewire.Plan{ID: "plan", Number: 7, Title: "Steps"}}
			c.Into(&rec)
			own := rec.OwnIntegration()
			if got := unmetOf(own); !sameUnmet(got, c.Unmet) {
				t.Fatalf("the plan does not meet %v, want %v", got, c.Unmet)
			}
			if own.Allowed() != c.Allowed() {
				t.Fatalf("Koe may integrate it on its own: %v, want %v", own.Allowed(), c.Allowed())
			}
			why := own.Why()
			if c.Allowed() {
				allowed++
				if why != "" {
					t.Fatalf("a plan that meets the rule is said to fail it: %q", why)
				}
				return
			}
			if why == "" {
				t.Fatal("a plan that does not meet the rule is not said why")
			}
			for _, u := range c.Unmet {
				for _, n := range u.Steps {
					if name := fmt.Sprintf("#%d «", n); !strings.Contains(why, name) {
						t.Errorf("what it fails does not name step #%d: %q", n, why)
					}
				}
			}
		})
	}
	if allowed != 3 {
		t.Errorf("%d cases of the table meet the rule, want the 3 that are reviewed whole", allowed)
	}
}

// What a plan fails is said in the rule's order, each condition with its
// steps, the first of them and how many more.
func TestWhatKoeMayNotIntegrateIsSaidInWords(t *testing.T) {
	cases := ownplans.Cases()
	byName := func(name string) *plans.Record {
		for _, c := range cases {
			if c.Name == name {
				rec := &plans.Record{Plan: koewire.Plan{ID: "plan", Number: 7}}
				c.Into(rec)
				return rec
			}
		}
		t.Fatalf("no case %q", name)
		return nil
	}
	for name, want := range map[string]string{
		"completed, its review skipped":                                                                   "steps skipped: #4 «Review»; no review covers what #2 «Build» changed in its repository",
		"completed, its only review taken with its blocking findings":                                     "reviews taken with their blocking findings: #4 «Review»; no review covers what #2 «Build» changed in its repository",
		"completed, an inner review taken with its blocking findings and the outer one passed":            "reviews taken with their blocking findings: #9 «Inner review»",
		"completed, a review stopped with blocking findings that its owner answered with a text":          "reviews their owner answered with a text: #4 «Review»",
		"completed, a checkpoint review with blocking findings that its owner answered with a text":       "reviews their owner answered with a text: #4 «Review»",
		"completed, the review of a correction whose reviewer asked and its owner answered with a text":   "reviews their owner answered with a text: #6 «Review again»",
		"completed, the contract changed after a review failed, then corrected and reviewed again":        "reviews whose contract was changed after they judged it: #4 «Review»",
		"completed, an inner review corrected with no review of that correction and the outer one passed": "reviews taken with their blocking findings: #9 «Inner review»",
		"completed, two blocks in parallel each reviewed and no review after them":                        "parallel steps with no review after them of what their steps changed together: #10 «Both»",
		"running, its review still to run":                                                                "it is not completed",
		"completed, with no step":                                                                         "it has no steps",
	} {
		if got := byName(name).OwnIntegration().Why(); got != want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, want)
		}
	}
	// Many steps are named up to the limit of any list of steps.
	many := plans.Record{Plan: koewire.Plan{ID: "plan", Number: 7, Status: koewire.PlanStatusCompleted}}
	for i := int64(1); i <= 14; i++ {
		many.Plan.Steps = append(many.Plan.Steps, koewire.PlanStep{
			ID: fmt.Sprintf("s-%d", i), Number: i, Title: fmt.Sprintf("Step %d", i), Kind: koewire.PlanStepKindWork, DependsOn: []string{}, SkippedAt: new(int64(1)),
		})
	}
	if got := many.OwnIntegration().Why(); !strings.HasSuffix(got, "#12 «Step 12» and 2 more steps") || strings.Contains(got, "#13 «") {
		t.Errorf("14 skipped steps are said as %q", got)
	}
}

// ownOf is what the rule says of the plan as the engine left it.
func (f *stepFixture) ownOf(t *testing.T, planID string) []ownplans.Unmet {
	t.Helper()
	rec := f.get(t, planID)
	return unmetOf(rec.OwnIntegration())
}

// nestedPlan is a block that holds another, each with its contract and its
// review: 1 Block, 2 Inner, 3 Build, 4 Inner review, 5 Review.
func nestedPlan() []plans.StepInput {
	return []plans.StepInput{
		{Title: "Block", Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
			{Title: "Inner", Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
				{Title: "Build"},
				{Title: "Inner review", Kind: koewire.PlanStepKindReview},
			}},
			{Title: "Review", Kind: koewire.PlanStepKindReview},
		}},
	}
}

// The rule reads the plans the engine itself leaves, not only records made
// by hand: each of these runs to its end with the step planner, and what
// its owner did on the way is what keeps Koe from integrating it.
func TestWhatKoeIntegratesOnItsOwnOfPlansThatRan(t *testing.T) {
	block := reviewPlan()[:1] // 1 Block, 2 Build, 3 Review
	t.Run("reviewed whole", func(t *testing.T) {
		f := newStepFixture(t)
		rec, _ := f.reviewedCopies(t)
		if got := f.ownOf(t, rec.Plan.ID); got != nil {
			t.Fatalf("a completed plan a review covers whole does not meet %v", got)
		}
	})
	t.Run("a failed review corrected and reviewed again", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, block).Plan.ID
		f.do(t, 2, "build.txt")
		if got, want := f.ownOf(t, planID), []ownplans.Unmet{{Condition: plans.OwnCompleted}}; !sameUnmet(got, want) {
			t.Fatalf("while it runs it does not meet %v, want %v", got, want)
		}
		f.judges(t, 3, blocking("First."))
		f.do(t, 4, "fix.txt")
		f.judges(t, 5)
		f.completed(t, planID)
		if got := f.ownOf(t, planID); got != nil {
			t.Fatalf("a plan whose failed review was corrected and passed does not meet %v", got)
		}
	})
	t.Run("no review", func(t *testing.T) {
		f := newStepFixture(t)
		rec := f.unreviewedPlan(t)
		if got, want := f.ownOf(t, rec.Plan.ID), []ownplans.Unmet{{Condition: plans.OwnAllReviewed, Steps: []int64{1, 2}}}; !sameUnmet(got, want) {
			t.Fatalf("it does not meet %v, want %v", got, want)
		}
	})
	t.Run("a step skipped before it started", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, []plans.StepInput{
			{Title: "Block", Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
				{Title: "Build"}, {Title: "Extra"}, {Title: "Review", Kind: koewire.PlanStepKindReview},
			}},
		}).Plan.ID
		if _, _, err := f.runs.SkipStep(planID, "3"); err != nil {
			t.Fatal(err)
		}
		f.do(t, 2, "build.txt")
		f.judges(t, 4)
		f.completed(t, planID)
		if f.unreviewed(t, planID) {
			t.Fatal("a plan with a skipped step and a review that passed is marked unreviewed")
		}
		if got, want := f.ownOf(t, planID), []ownplans.Unmet{{Condition: plans.OwnNoStepSkipped, Steps: []int64{3}}}; !sameUnmet(got, want) {
			t.Fatalf("it does not meet %v, want %v", got, want)
		}
	})
	t.Run("a step skipped after it left commits", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, []plans.StepInput{
			{Title: "Block", Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
				{Title: "Build"}, {Title: "Extra"}, {Title: "Review", Kind: koewire.PlanStepKindReview},
			}},
		}).Plan.ID
		f.do(t, 2, "build.txt")
		extra := f.agent(t, 3)
		write(t, extra.Dir+"/extra.txt", "extra\n")
		gitT(t, extra.Dir, "add", "extra.txt")
		gitT(t, extra.Dir, "commit", "-q", "-m", "extra")
		if _, _, err := f.runs.SkipStep(planID, "3"); err != nil {
			t.Fatal(err)
		}
		f.exit(t, extra.ID, provider.PrintExit{Failure: provider.FailureCancelled})
		f.judges(t, 4)
		f.completed(t, planID)
		if f.unreviewed(t, planID) {
			t.Fatal("the commits of a skipped step, under a review that passed, mark the plan unreviewed")
		}
		if got, want := f.ownOf(t, planID), []ownplans.Unmet{{Condition: plans.OwnNoStepSkipped, Steps: []int64{3}}}; !sameUnmet(got, want) {
			t.Fatalf("it does not meet %v, want %v", got, want)
		}
	})
	t.Run("its review skipped", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, block).Plan.ID
		f.do(t, 2, "build.txt")
		reviewer := f.agent(t, 3)
		if _, _, err := f.runs.SkipStep(planID, "3"); err != nil {
			t.Fatal(err)
		}
		f.exit(t, reviewer.ID, provider.PrintExit{Failure: provider.FailureCancelled})
		f.completed(t, planID)
		want := []ownplans.Unmet{{Condition: plans.OwnNoStepSkipped, Steps: []int64{3}}, {Condition: plans.OwnAllReviewed, Steps: []int64{2}}}
		if got := f.ownOf(t, planID); !sameUnmet(got, want) {
			t.Fatalf("it does not meet %v, want %v", got, want)
		}
	})
	t.Run("an inner review taken with its blocking findings and the outer one passed", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, nestedPlan()).Plan.ID
		f.do(t, 3, "build.txt")
		f.judges(t, 4, blocking("First."))
		f.do(t, 6, "fix-1.txt")
		f.judges(t, 7, blocking("Second."))
		f.do(t, 8, "fix-2.txt")
		f.judges(t, 9, blocking("Third."))
		f.answer(t, planID, "9", "")
		f.judges(t, 5)
		f.completed(t, planID)
		if f.unreviewed(t, planID) {
			t.Fatal("a plan whose outer review passed is marked unreviewed")
		}
		if got, want := f.ownOf(t, planID), []ownplans.Unmet{{Condition: plans.OwnNoReviewTaken, Steps: []int64{9}}}; !sameUnmet(got, want) {
			t.Fatalf("it does not meet %v, want %v", got, want)
		}
	})
	t.Run("its only review taken with its blocking findings", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.stoppedAfterItsRounds(t)
		f.answer(t, planID, "7", "")
		f.completed(t, planID)
		// Nothing covers the work nor its corrections: the reviews before
		// the one taken failed too.
		want := []ownplans.Unmet{{Condition: plans.OwnNoReviewTaken, Steps: []int64{7}}, {Condition: plans.OwnAllReviewed, Steps: []int64{2, 4, 6}}}
		if got := f.ownOf(t, planID); !sameUnmet(got, want) {
			t.Fatalf("it does not meet %v, want %v", got, want)
		}
	})
	t.Run("changes after its review that no review covers", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, reviewPlan()).Plan.ID // 1 Block, 2 Build, 3 Review, 4 After
		f.do(t, 2, "build.txt")
		f.judges(t, 3)
		f.do(t, 4, "after.txt")
		f.completed(t, planID)
		if got, want := f.ownOf(t, planID), []ownplans.Unmet{{Condition: plans.OwnAllReviewed, Steps: []int64{4}}}; !sameUnmet(got, want) {
			t.Fatalf("it does not meet %v, want %v", got, want)
		}
	})
}

// stoppedAfterItsRounds launches a block with its work and its review and
// runs it until the review of its second correction stops with blocking
// findings, which is when its owner is asked: 1 Block, 2 Build, 3 Review,
// 4 and 6 its corrections, 5 and 7 their reviews, the last one stopped.
func (f *stepFixture) stoppedAfterItsRounds(t *testing.T) string {
	t.Helper()
	planID := f.launch(t, reviewPlan()[:1]).Plan.ID
	f.do(t, 2, "build.txt")
	f.judges(t, 3, blocking("First."))
	f.do(t, 4, "fix-1.txt")
	f.judges(t, 5, blocking("Second."))
	f.do(t, 6, "fix-2.txt")
	f.judges(t, 7, blocking("Third."))
	if s := f.step(t, planID, 7); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonRounds {
		t.Fatalf("the review is not stopped after its rounds: %+v (%s)", s.Stop, f.statuses(t, planID))
	}
	return planID
}

// A review its owner answered with a text is the user's from that answer
// on, whatever it had stopped for and whatever becomes of it: its fresh
// reviewer is given the text as something to follow, so it does not judge
// on its own. It reads as passed, and nothing but what the step keeps says
// how it came to. A review that stopped with blocking findings leaves the
// plan to Koe only when what came after was a correction of them and a
// review of that correction.
func TestAReviewItsOwnerAnsweredWithATextIsTheUsers(t *testing.T) {
	answered := func(numbers ...int64) []ownplans.Unmet {
		return []ownplans.Unmet{{Condition: plans.OwnNoReviewRejudged, Steps: numbers}}
	}
	// follows is the fresh reviewer of the review with that number, which
	// is given its owner's text as something to follow.
	follows := func(t *testing.T, f *stepFixture, number int64, text string) {
		t.Helper()
		if again := f.agent(t, number); !strings.Contains(again.Prompt, "The plan's owner answered (follow it):\n"+text) {
			t.Fatalf("the fresh reviewer of #%d is not given its owner's answer as something to follow:\n%s", number, again.Prompt)
		}
	}
	// refused is the completed plan as the rule reads it: it fails for that
	// review alone, which the rule names.
	refused := func(t *testing.T, f *stepFixture, planID string, review int64) {
		t.Helper()
		rec := f.completed(t, planID)
		if got, want := f.ownOf(t, planID), answered(review); !sameUnmet(got, want) {
			t.Fatalf("it does not meet %v, want %v", got, want)
		}
		step := f.step(t, planID, review)
		if why, want := rec.OwnIntegration().Why(), "reviews their owner answered with a text: "+plans.StepName(&step); why != want {
			t.Fatalf("what it fails is said as %q, want %q", why, want)
		}
	}
	// checkpointPlan is the block with its review a checkpoint: 1 Block,
	// 2 Build, 3 Review.
	checkpointPlan := func() []plans.StepInput {
		plan := reviewPlan()[:1]
		plan[0].Steps[1].Checkpoint = new(true)
		return plan
	}
	// atCheckpoint is the review with that number stopped as the checkpoint
	// it is, with the blocking finding of its verdict and rounds of
	// corrections left.
	atCheckpoint := func(t *testing.T, f *stepFixture, planID string, number int64) {
		t.Helper()
		rec, s := f.get(t, planID), f.step(t, planID, number)
		if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonApproval {
			t.Fatalf("the review #%d is not stopped as a checkpoint: %+v (%s)", number, s.Stop, f.statuses(t, planID))
		}
		has(t, "the stop of the checkpoint review", f.told(t, planID, s), "it is finished and is a checkpoint")
		has(t, "the line of the checkpoint review", rec.ReviewLine(rec.Step(s.ID)), "not passed: 1 of 2 criteria met; findings: 1 blocking")
	}
	t.Run("another round that ends passed", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.stoppedAfterItsRounds(t)
		if _, _, err := f.runs.AnotherRound(planID, "7"); err != nil {
			t.Fatal(err)
		}
		f.runs.Wait()
		f.do(t, 8, "fix-3.txt")
		f.judges(t, 9)
		f.completed(t, planID)
		if got := f.ownOf(t, planID); got != nil {
			t.Fatalf("a plan whose last blocking findings were corrected and reviewed does not meet %v", got)
		}
	})
	t.Run("stopped after its rounds, answered with a text, and passed", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.stoppedAfterItsRounds(t)
		f.answer(t, planID, "7", "The third finding is out of scope of this plan: do not count it.")
		follows(t, f, 7, "The third finding is out of scope")
		// It is the user's from the answer, before anyone judges again.
		if got, want := f.ownOf(t, planID), append([]ownplans.Unmet{{Condition: plans.OwnCompleted}}, answered(7)...); !sameUnmet(got, want) {
			t.Fatalf("once answered it does not meet %v, want %v", got, want)
		}
		f.judges(t, 7)
		rec := f.completed(t, planID)
		review := f.step(t, planID, 7)
		if line := rec.ReviewLine(rec.Step(review.ID)); !strings.HasPrefix(line, "passed: ") || f.unreviewed(t, planID) {
			t.Fatalf("the review judged again reads %q, and the plan unreviewed %v", line, f.unreviewed(t, planID))
		}
		refused(t, f, planID, 7)
		// What the plan keeps of its owner's decisions is cut to the last
		// ones: the rule reads the step, and none of them.
		if _, err := f.s.Update(planID, func(r *plans.Record) error {
			r.Decisions = nil
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		refused(t, f, planID, 7)
	})
	t.Run("stopped after its rounds, answered with a text, failed again and then corrected", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.stoppedAfterItsRounds(t)
		f.answer(t, planID, "7", "Look at it again.")
		f.judges(t, 7, blocking("Third, still."))
		if _, _, err := f.runs.AnotherRound(planID, "7"); err != nil {
			t.Fatal(err)
		}
		f.runs.Wait()
		f.do(t, 8, "fix-3.txt")
		f.judges(t, 9)
		refused(t, f, planID, 7)
	})
	// A review of the step that holds it, which passes afterwards, judges
	// another contract and takes nothing away.
	t.Run("an inner review answered with a text, and the outer one passed", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, nestedPlan()).Plan.ID // 1 Block, 2 Inner, 3 Build, 4 Inner review, 5 Review
		f.do(t, 3, "build.txt")
		f.judges(t, 4, blocking("First."))
		f.do(t, 6, "fix-1.txt")
		f.judges(t, 7, blocking("Second."))
		f.do(t, 8, "fix-2.txt")
		f.judges(t, 9, blocking("Third."))
		f.answer(t, planID, "9", "Out of scope.")
		f.judges(t, 9)
		f.judges(t, 5)
		refused(t, f, planID, 9)
	})
	// A review that is a checkpoint stops as one with its blocking findings
	// in its verdict and rounds left, so not for them: answered with a
	// text, a fresh reviewer passes it and that verdict is gone.
	t.Run("a checkpoint with blocking findings, answered with a text", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, checkpointPlan()).Plan.ID
		f.do(t, 2, "build.txt")
		f.judges(t, 3, blocking("The tests fail."))
		atCheckpoint(t, f, planID, 3)
		f.answer(t, planID, "3", "That finding is out of scope of this plan: do not count it.")
		follows(t, f, 3, "That finding is out of scope")
		f.judges(t, 3)
		f.answer(t, planID, "3", "") // the checkpoint, with a verdict that passes, is accepted
		if got := f.titles(t, planID); got != "1 Block, 2 Build, 3 Review" {
			t.Fatalf("a correction was added to a review that passed: %s", got)
		}
		refused(t, f, planID, 3)
	})
	// The review of a correction is a checkpoint when the review it follows
	// is one.
	t.Run("the checkpoint review of a correction, answered with a text", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, checkpointPlan()).Plan.ID
		f.do(t, 2, "build.txt")
		f.judges(t, 3, blocking("First."))
		f.answer(t, planID, "3", "") // accepted: its correction and the review of it follow
		f.do(t, 4, "fix.txt")
		f.judges(t, 5, blocking("Second."))
		atCheckpoint(t, f, planID, 5)
		f.answer(t, planID, "5", "Second is not a real problem.")
		follows(t, f, 5, "Second is not a real problem.")
		f.judges(t, 5)
		f.answer(t, planID, "5", "")
		refused(t, f, planID, 5)
	})
	// A reviewer that asks, or says it cannot judge, gave no verdict: there
	// is none to set aside. What its owner answers is still what the fresh
	// reviewer follows.
	t.Run("its reviewer asks, answered with a text", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, reviewPlan()[:1]).Plan.ID
		f.do(t, 2, "build.txt")
		f.asks(t, 3)
		if s := f.step(t, planID, 3); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonQuestion || s.Verdict != nil {
			t.Fatalf("the review is not stopped for its reviewer's question, with no verdict: %+v", s)
		}
		f.answer(t, planID, "3", "The first one: take criterion 2 as met.")
		follows(t, f, 3, "The first one: take criterion 2 as met.")
		f.judges(t, 3)
		refused(t, f, planID, 3)
	})
	t.Run("the reviewer of a correction says it cannot, answered with a text", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, reviewPlan()[:1]).Plan.ID
		f.do(t, 2, "build.txt")
		f.judges(t, 3, blocking("First."))
		f.do(t, 4, "fix.txt")
		reviewer := f.agent(t, 5)
		if err := f.finish(t, 5, plans.StepReport{Outcome: plans.StepCannot, Reason: "I cannot tell whether what is left of the finding matters."}); err != nil {
			t.Fatal(err)
		}
		f.exit(t, reviewer.ID, provider.PrintExit{})
		if s := f.step(t, planID, 5); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonCannot {
			t.Fatalf("the review of the correction is not stopped for what its reviewer cannot do: %+v", s.Stop)
		}
		f.answer(t, planID, "5", "It does not matter: pass it.")
		follows(t, f, 5, "It does not matter: pass it.")
		f.judges(t, 5)
		refused(t, f, planID, 5)
	})
}

// That its owner answered a review with a text is true of the step for
// good. Nothing that comes after takes it away: another stop of it answered
// with a text or with none, another reviewer that does it again, or the
// step skipped.
func TestThatAReviewWasAnsweredWithATextIsForGood(t *testing.T) {
	answered := func(number int64) ownplans.Unmet {
		return ownplans.Unmet{Condition: plans.OwnNoReviewRejudged, Steps: []int64{number}}
	}
	t.Run("its fresh reviewer asks, and is answered with another text", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.stoppedAfterItsRounds(t)
		f.answer(t, planID, "7", "Look at it again.")
		f.asks(t, 7)
		f.answer(t, planID, "7", "The first one.")
		f.judges(t, 7)
		f.completed(t, planID)
		if got, want := f.ownOf(t, planID), []ownplans.Unmet{answered(7)}; !sameUnmet(got, want) {
			t.Fatalf("it does not meet %v, want %v", got, want)
		}
	})
	t.Run("its fresh reviewer cannot, and is answered with no text", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, reviewPlan()[:1]).Plan.ID
		f.do(t, 2, "build.txt")
		f.asks(t, 3)
		f.answer(t, planID, "3", "The first one.")
		cannot := f.agent(t, 3)
		if err := f.finish(t, 3, plans.StepReport{Outcome: plans.StepCannot, Reason: "The build does not run here."}); err != nil {
			t.Fatal(err)
		}
		f.exit(t, cannot.ID, provider.PrintExit{})
		f.answer(t, planID, "3", "")
		f.judges(t, 3)
		f.completed(t, planID)
		if got, want := f.ownOf(t, planID), []ownplans.Unmet{answered(3)}; !sameUnmet(got, want) {
			t.Fatalf("it does not meet %v, want %v", got, want)
		}
	})
	t.Run("skipped afterwards", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.stoppedAfterItsRounds(t)
		f.answer(t, planID, "7", "Look at it again.")
		f.judges(t, 7, blocking("Third, still."))
		if _, _, err := f.runs.SkipStep(planID, "7"); err != nil {
			t.Fatal(err)
		}
		f.runs.Wait()
		f.completed(t, planID)
		want := []ownplans.Unmet{
			{Condition: plans.OwnNoStepSkipped, Steps: []int64{7}}, answered(7), {Condition: plans.OwnAllReviewed, Steps: []int64{2, 4, 6}},
		}
		if got := f.ownOf(t, planID); !sameUnmet(got, want) {
			t.Fatalf("it does not meet %v, want %v", got, want)
		}
	})
}

// Only a review, and only a text: what its owner answers to any other step
// goes to an agent whose work a reviewer then judges on its own, and an
// answer with no text gives a reviewer nothing to follow. Those plans stay
// Koe's to integrate.
func TestWhatItsOwnerAnswersBesidesATextToAReviewLeavesThePlanToKoe(t *testing.T) {
	t.Run("a text to the work and to a correction", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, reviewPlan()[:1]).Plan.ID
		f.asks(t, 2)
		f.answer(t, planID, "2", "The first one.")
		f.do(t, 2, "build.txt")
		f.judges(t, 3, blocking("First."))
		f.asks(t, 4)
		f.answer(t, planID, "4", "Correct it in build.txt.")
		f.do(t, 4, "fix.txt")
		lacks(t, "the brief of the reviewer of the correction", f.agent(t, 5).Prompt, "The plan's owner answered", "Correct it in build.txt.")
		f.judges(t, 5)
		f.completed(t, planID)
		if got := f.ownOf(t, planID); got != nil {
			t.Fatalf("a plan whose owner answered its work and a correction with a text does not meet %v", got)
		}
	})
	t.Run("a contract sent back with a text", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, []plans.StepInput{
			{Title: "Block", Steps: []plans.StepInput{
				{Title: "Contract", Kind: koewire.PlanStepKindContract}, {Title: "Build"}, {Title: "Review", Kind: koewire.PlanStepKindReview},
			}},
		}).Plan.ID
		f.writes(t, 2, "It builds.")
		f.answer(t, planID, "2", "Add the tests.")
		f.writes(t, 2, "It builds.", "Its tests pass.")
		f.answer(t, planID, "2", "")
		f.do(t, 3, "build.txt")
		f.judges(t, 4)
		f.completed(t, planID)
		if got := f.ownOf(t, planID); got != nil {
			t.Fatalf("a plan whose contract was sent back and written again does not meet %v", got)
		}
	})
	// The way that is left to Koe when a criterion cannot be checked: it
	// changes the contract and answers the review with no text, so the
	// fresh reviewer judges with nothing of its owner's in front.
	t.Run("the contract changed for a reviewer that cannot judge, answered without a text", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, reviewPlan()[:1]).Plan.ID
		f.do(t, 2, "build.txt")
		reviewer := f.agent(t, 3)
		if err := f.finish(t, 3, plans.StepReport{Outcome: plans.StepCannot, Reason: "Criterion 2 cannot be checked: there are no tests."}); err != nil {
			t.Fatal(err)
		}
		f.exit(t, reviewer.ID, provider.PrintExit{})
		if _, _, err := f.svc.UpdateStep(f.user, planID, "1", plans.StepChanges{Contract: contract("It builds."), Unfreeze: true}); err != nil {
			t.Fatal(err)
		}
		f.runs.Wait()
		f.answer(t, planID, "1", "")
		f.answer(t, planID, "3", "")
		again := f.agent(t, 3)
		lacks(t, "the brief of the fresh reviewer", again.Prompt, "The plan's owner answered")
		if err := f.finish(t, 3, plans.StepReport{Outcome: plans.StepDone, Verdict: &plans.StepVerdict{
			Criteria: []plans.CriterionVerdict{{Criterion: 1, Met: new(true), Evidence: "read it"}},
		}}); err != nil {
			t.Fatal(err)
		}
		f.exit(t, again.ID, provider.PrintExit{})
		f.completed(t, planID)
		if got := f.ownOf(t, planID); got != nil {
			t.Fatalf("a plan whose review was answered with no text does not meet %v", got)
		}
	})
}

// A review that failed and whose correction has no review of its own counts
// as taken with its blocking findings, also when a review of the step that
// holds it passed: the owner of the plan, with the plan paused, takes away
// the review the engine added with the correction, and the outer review,
// which judges another contract, is the only one that runs after it. The
// review says so of itself, in the words of the rule.
func TestAReviewWhoseCorrectionNoReviewJudgedCountsAsTaken(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, nestedPlan()).Plan.ID // 1 Block, 2 Inner, 3 Build, 4 Inner review, 5 Review
	f.do(t, 3, "build.txt")
	f.judges(t, 4, blocking("First.")) // 6 its correction, 7 the review of it
	if _, err := f.runs.Pause(planID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if _, removed, _, err := f.svc.RemoveStep(f.user, planID, "7"); err != nil || len(removed) != 1 {
		t.Fatalf("the review of the correction is not removed: %v, %d steps", err, len(removed))
	}
	if _, err := f.runs.ResumePlan(planID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	f.do(t, 6, "fix.txt")
	f.judges(t, 5)
	rec := f.completed(t, planID)
	if f.unreviewed(t, planID) {
		t.Fatalf("with the outer review passed the plan is marked unreviewed: %v", f.unreviewedSteps(t, planID))
	}
	inner := f.step(t, planID, 4)
	has(t, "the line of the inner review", rec.ReviewLine(rec.Step(inner.ID)),
		"not passed, and its correction has no review of its own, so it counts as taken with its blocking findings: 1 of 2 criteria met")
	if got, want := f.ownOf(t, planID), []ownplans.Unmet{{Condition: plans.OwnNoReviewTaken, Steps: []int64{4}}}; !sameUnmet(got, want) {
		t.Fatalf("it does not meet %v, want %v", got, want)
	}
}

// halvesPlan is a parallel step whose two steps are blocks, each in a
// working copy of its own with its contract, its work and its review:
// Both, Left, Build left, Review left, Right, Build right, Review right.
func halvesPlan() plans.StepInput {
	half := func(side string) plans.StepInput {
		return plans.StepInput{Title: side, Workspace: true, Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
			{Title: "Build " + side}, {Title: "Review " + side, Kind: koewire.PlanStepKindReview},
		}}
	}
	return plans.StepInput{Title: "Both", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{half("left"), half("right")}}
}

// What the steps of a parallel step changed, each in its own copy, is one
// change once those copies are delivered, and only a review after the
// parallel step judges it: with two or more of them leaving changes and no
// such review, the plan is the user's, though a review covers every step
// that changed files and the plan is not marked unreviewed.
func TestWhatParallelStepsChangedTogetherAsksForAReviewAfterThem(t *testing.T) {
	t.Run("each reviewed and no review after them", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, []plans.StepInput{halvesPlan()}).Plan.ID // 1 Both, 2 Left, 3, 4, 5 Right, 6, 7
		f.do(t, 3, "left.txt")
		f.do(t, 6, "right.txt")
		f.judges(t, 4)
		f.judges(t, 7)
		f.completed(t, planID)
		if f.unreviewed(t, planID) {
			t.Fatalf("a plan whose every step is under a review is marked unreviewed: %v", f.unreviewedSteps(t, planID))
		}
		if got, want := f.ownOf(t, planID), []ownplans.Unmet{{Condition: plans.OwnParallelReviewed, Steps: []int64{1}}}; !sameUnmet(got, want) {
			t.Fatalf("it does not meet %v, want %v", got, want)
		}
	})
	t.Run("only one of them left changes", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, []plans.StepInput{halvesPlan()}).Plan.ID
		f.do(t, 3, "left.txt")
		f.closes(t, 6)
		f.judges(t, 4)
		f.judges(t, 7)
		f.completed(t, planID)
		if got := f.ownOf(t, planID); got != nil {
			t.Fatalf("with one copy changed, and reviewed, it does not meet %v", got)
		}
	})
	t.Run("each reviewed and a review after them", func(t *testing.T) {
		f := newStepFixture(t)
		planID := f.launch(t, []plans.StepInput{
			{Title: "Block", Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
				halvesPlan(), {Title: "Review", Kind: koewire.PlanStepKindReview},
			}},
		}).Plan.ID // 1 Block, 2 Both, 3 Left, 4, 5, 6 Right, 7, 8, 9 Review
		f.do(t, 4, "left.txt")
		f.do(t, 7, "right.txt")
		f.judges(t, 5)
		f.judges(t, 8)
		f.judges(t, 9)
		f.completed(t, planID)
		if got := f.ownOf(t, planID); got != nil {
			t.Fatalf("with a review of the two copies together it does not meet %v", got)
		}
	})
}

// A review whose contract was changed after it judged it is the user's: the
// owner of a plan whose review stopped with blocking findings gives the
// block another contract, approves it, and what is judged from then on is
// judged against that one. The reviews done before say so, each by its
// step, whether the stopped one is then answered with a text or given
// another round, whose correction and review are of the new contract.
func TestAContractChangedAfterAReviewJudgedItIsTheUsers(t *testing.T) {
	// changed gives the block a contract of one criterion, which its owner
	// approves, with its review still stopped after its rounds.
	changed := func(t *testing.T, f *stepFixture) string {
		t.Helper()
		planID := f.stoppedAfterItsRounds(t)
		if _, _, err := f.svc.UpdateStep(f.user, planID, "1", plans.StepChanges{Contract: contract("Anything goes."), Unfreeze: true}); err != nil {
			t.Fatal(err)
		}
		f.runs.Wait()
		f.answer(t, planID, "1", "")
		if s := f.step(t, planID, 7); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonRounds || len(f.working()) != 0 {
			t.Fatalf("with its contract approved the review is not stopped as it was: %+v, working %v", s.Stop, f.working())
		}
		return planID
	}
	// passes is the whole of a reviewer that finds the one criterion met.
	passes := func(t *testing.T, f *stepFixture, number int64) {
		t.Helper()
		j, yes := f.agent(t, number), true
		if !strings.Contains(j.Prompt, "Anything goes.") {
			t.Fatalf("the reviewer of #%d is not given the changed contract:\n%s", number, j.Prompt)
		}
		if err := f.finish(t, number, plans.StepReport{Outcome: plans.StepDone, Verdict: &plans.StepVerdict{
			Criteria: []plans.CriterionVerdict{{Criterion: 1, Met: &yes, Evidence: "read it"}},
		}}); err != nil {
			t.Fatal(err)
		}
		f.exit(t, j.ID, provider.PrintExit{})
	}
	t.Run("and the stopped review answered with a text", func(t *testing.T) {
		f := newStepFixture(t)
		planID := changed(t, f)
		f.answer(t, planID, "7", "Judge it against the contract as it is now.")
		passes(t, f, 7)
		f.completed(t, planID)
		want := []ownplans.Unmet{
			{Condition: plans.OwnNoReviewRejudged, Steps: []int64{7}}, {Condition: plans.OwnNoContractChanged, Steps: []int64{3, 5}},
		}
		if got := f.ownOf(t, planID); !sameUnmet(got, want) {
			t.Fatalf("it does not meet %v, want %v", got, want)
		}
	})
	t.Run("and another round after the change", func(t *testing.T) {
		f := newStepFixture(t)
		planID := changed(t, f)
		if _, _, err := f.runs.AnotherRound(planID, "7"); err != nil {
			t.Fatal(err)
		}
		f.runs.Wait()
		f.do(t, 8, "fix-3.txt")
		passes(t, f, 9)
		f.completed(t, planID)
		if f.unreviewed(t, planID) {
			t.Fatalf("the review of the last correction covers nothing: %v", f.unreviewedSteps(t, planID))
		}
		want := []ownplans.Unmet{{Condition: plans.OwnNoContractChanged, Steps: []int64{3, 5, 7}}}
		if got := f.ownOf(t, planID); !sameUnmet(got, want) {
			t.Fatalf("it does not meet %v, want %v", got, want)
		}
	})
}

// That its owner answered a review with a text is one more field
// of what the plan keeps of a step: a plan saved before has none, and reads
// as one that was not; and a step with nothing of it saves none.
func TestThatAReviewWasAnsweredWithATextIsKeptBesideTheRest(t *testing.T) {
	var before plans.StepPrivate
	if err := json.Unmarshal([]byte(`{"frozen":"a","judged":"a"}`), &before); err != nil || before.Rejudged {
		t.Fatalf("a step saved before reads %+v, %v", before, err)
	}
	if raw, err := json.Marshal(before); err != nil || string(raw) != `{"frozen":"a","judged":"a"}` {
		t.Fatalf("it is saved as %s, %v", raw, err)
	}
	before.Rejudged = true
	raw, err := json.Marshal(before)
	var after plans.StepPrivate
	if err != nil || json.Unmarshal(raw, &after) != nil || after != before {
		t.Fatalf("saved as %s (%v), it reads %+v", raw, err, after)
	}
}
