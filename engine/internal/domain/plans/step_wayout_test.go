// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"strconv"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// A refusal of a change that would leave a step its owner kept or put
// without its cover offers only a way out that works. The owner tries it on
// the plan the refused change was rolled back to, so each way is read there,
// and offered only when a trial of it is a plan that runs. A refusal that
// offers none says so only of what was tried.

// stepAfter is the number the message gives right after marker; "" when it
// names none there.
func stepAfter(msg, marker string) string {
	i := strings.Index(msg, marker)
	if i < 0 {
		return ""
	}
	rest := msg[i+len(marker):]
	j := strings.IndexFunc(rest, func(r rune) bool { return r < '0' || r > '9' })
	if j <= 0 {
		return ""
	}
	return rest[:j]
}

// wayScenario brings a launched plan to a stopped state where a change of
// its owner (act) would leave a kept or put step without its cover, and is
// refused.
type wayScenario struct {
	setup func(t *testing.T) (*stepFixture, string)
	act   func(f *stepFixture, planID string) error
}

// keptReviewGoes: the owner keeps W1, the fresh planner puts a review of its
// own in front of the one it kept, and the owner removes the kept one.
func keptReviewGoes(t *testing.T) (*stepFixture, string) {
	t.Helper()
	f, planID := besideThePlanner(t)
	if _, _, err := f.svc.UpdateStep(f.user, planID, "W1", plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
		t.Fatal(err)
	}
	f.answer(t, planID, "2", "Again.")
	if err := f.adds(t, 2, "", "R1", plans.StepInput{Title: "R2", Kind: koewire.PlanStepKindReview}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 2)
	return f, planID
}

// keptContractGoes: the owner keeps W1 with nothing covering it, and the
// fresh planner puts a contract step in front of it.
func keptContractGoes(t *testing.T) (*stepFixture, string) {
	t.Helper()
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
	f.closes(t, 2)
	return f, planID
}

// bothCoversGo: the fresh planner puts, in one round, the contract step and
// the review of the work its owner kept alone.
func bothCoversGo(t *testing.T) (*stepFixture, string) {
	t.Helper()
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
	return f, planID
}

// contractAReviewNeeds: the fresh planner puts a contract step, work of its
// own and a review of that work, all before the kept step; removing the
// contract step would leave that work reviewed with no contract.
func contractAReviewNeeds(t *testing.T) (*stepFixture, string) {
	t.Helper()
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
	if err := f.adds(t, 2, "", "W1", plans.StepInput{Title: "C2", Kind: koewire.PlanStepKindContract}, plans.StepInput{Title: "X"},
		plans.StepInput{Title: "R2", Kind: koewire.PlanStepKindReview}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 2)
	return f, planID
}

// putReviewGoes: the owner puts a step of its own under the planner's
// contract step and before its review, and the fresh planner puts a review
// of its own in front of that one; the owner removes the planner's first
// review.
func putReviewGoes(t *testing.T) (*stepFixture, string) {
	t.Helper()
	f, planID := besideThePlanner(t)
	if _, _, err := f.svc.AddSteps(f.user, planID, "Holder", "R1", []plans.StepInput{{Title: "Mine"}}); err != nil {
		t.Fatal(err)
	}
	f.answer(t, planID, "2", "Again.")
	if err := f.adds(t, 2, "", "R1", plans.StepInput{Title: "R2", Kind: koewire.PlanStepKindReview}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 2)
	return f, planID
}

// twoKeptOneReviewEach: the owner keeps two works the planner put loose, with
// nothing covering them, and the fresh planner puts a contract step before
// both and a review after each. Making its own the review of the first leaves
// the second with a review that goes; the one step that mends both is the
// last review, which judges the two once the first one is gone.
func twoKeptOneReviewEach(t *testing.T) (*stepFixture, string) {
	t.Helper()
	f := newStepFixture(t)
	yes := true
	planID := f.launch(t, []plans.StepInput{
		{Title: "Holder", Steps: []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "Tail"}}},
		{Title: "After"},
	}).Plan.ID
	if err := f.adds(t, 2, "", "", plans.StepInput{Title: "W1"}, plans.StepInput{Title: "W2"}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 2)
	for _, title := range []string{"W1", "W2"} {
		if _, _, err := f.svc.UpdateStep(f.user, planID, title, plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
			t.Fatal(err)
		}
	}
	f.answer(t, planID, "2", "Again.")
	for _, add := range []struct{ before, title string }{{"W1", "C2"}, {"W2", "Ra"}, {"Tail", "Rb"}} {
		kind := koewire.PlanStepKindReview
		if add.title == "C2" {
			kind = koewire.PlanStepKindContract
		}
		if err := f.adds(t, 2, "", add.before, plans.StepInput{Title: add.title, Kind: kind}); err != nil {
			t.Fatal(err)
		}
	}
	f.closes(t, 2)
	if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 7 C2, 5 W1, 8 Ra, 6 W2, 9 Rb, 3 Tail, 4 After" {
		t.Fatalf("what the fresh planner added: %s", got)
	}
	return f, planID
}

// twoPlannersCoverAKeptStep: two planners, each in a block of its own, whose
// owner kept the one work each had put, with nothing covering it; the fresh
// agent of each puts a contract step and a review around the work its owner
// kept. What mends the step of one block leaves the step of the other with
// covers that go, and each change of its owner's is checked alone: no change
// of one step is accepted.
func twoPlannersCoverAKeptStep(t *testing.T) (*stepFixture, string) {
	t.Helper()
	f := newStepFixture(t)
	yes := true
	planID := f.launch(t, []plans.StepInput{
		{Title: "Par", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
			{Title: "A", Workspace: true, Steps: []plans.StepInput{{Title: "PA", Planner: true, Checkpoint: &yes}, {Title: "ATail"}}},
			{Title: "B", Workspace: true, Steps: []plans.StepInput{{Title: "PB", Planner: true, Checkpoint: &yes}, {Title: "BTail"}}}}},
		{Title: "After"}}).Plan.ID
	blocks := []struct {
		planner int64
		name    string
	}{{3, "A"}, {6, "B"}}
	for _, b := range blocks {
		if err := f.adds(t, b.planner, "", "", plans.StepInput{Title: "W" + b.name}); err != nil {
			t.Fatal(err)
		}
		f.closes(t, b.planner)
	}
	for _, b := range blocks {
		if _, _, err := f.svc.UpdateStep(f.user, planID, "W"+b.name, plans.StepChanges{Brief: ptrTo("The owner's brief.")}); err != nil {
			t.Fatal(err)
		}
	}
	for _, b := range blocks {
		f.answer(t, planID, strconv.FormatInt(b.planner, 10), "Again.")
	}
	for _, b := range blocks {
		if err := f.adds(t, b.planner, "", "W"+b.name, plans.StepInput{Title: "C" + b.name, Kind: koewire.PlanStepKindContract}); err != nil {
			t.Fatal(err)
		}
		if err := f.adds(t, b.planner, "", b.name+"Tail", plans.StepInput{Title: "R" + b.name, Kind: koewire.PlanStepKindReview}); err != nil {
			t.Fatal(err)
		}
		f.closes(t, b.planner)
	}
	if got := f.titles(t, planID); got != "1 Par, 2 A, 3 PA, 11 CA, 9 WA, 12 RA, 4 ATail, 5 B, 6 PB, 13 CB, 10 WB, 14 RB, 7 BTail, 8 After" {
		t.Fatalf("what the fresh planners added: %s", got)
	}
	return f, planID
}

func unrelatedChange(f *stepFixture, planID string) error {
	return second(f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Brief: ptrTo("Wrap up.")}))
}

func removes(title string) func(f *stepFixture, planID string) error {
	return func(f *stepFixture, planID string) error { return third(f.svc.RemoveStep(f.user, planID, title)) }
}

// noWayOut is what a cover refusal that offers no way out says in its place.
const noWayOut = "No step that agent added, made yours or removed alone, leaves the plan able to run once it plans again: no change of one step is proposed"

// What a cover refusal says of the way out is so, tried as it says it: the
// step it says to make yours is made so, the one it says to remove is
// removed, each on the plan the refused change was rolled back to; and the
// one that names no way is right that no step that agent added, made its
// owner's or removed alone, is accepted. No refusal has a form but those.
func TestWhatACoverRefusalSaysOfTheWayOutIsSo(t *testing.T) {
	scenarios := map[string]wayScenario{
		"a kept review that goes":              {keptReviewGoes, removes("R1")},
		"a kept contract that goes":            {keptContractGoes, unrelatedChange},
		"a contract and a review":              {bothCoversGo, unrelatedChange},
		"the review of a contract that goes":   {bothCoversGo, removes("R2")},
		"a contract a review needs":            {contractAReviewNeeds, unrelatedChange},
		"a put step's review that goes":        {putReviewGoes, removes("R1")},
		"two kept steps, a review of each":     {twoKeptOneReviewEach, unrelatedChange},
		"two planners that cover a kept step":  {twoPlannersCoverAKeptStep, unrelatedChange},
		"two planners, the review of one goes": {twoPlannersCoverAKeptStep, removes("RA")},
	}
	makeYours := func(f *stepFixture, planID, number string) error {
		return second(f.svc.UpdateStep(f.user, planID, number, plans.StepChanges{Brief: ptrTo("Mine.")}))
	}
	remove := func(f *stepFixture, planID, number string) error {
		return third(f.svc.RemoveStep(f.user, planID, number))
	}
	for name, sc := range scenarios {
		t.Run(name, func(t *testing.T) {
			f, planID := sc.setup(t)
			err := sc.act(f, planID)
			if err == nil {
				t.Fatal("the change was not refused")
			}
			msg := err.Error()
			if !strings.Contains(msg, "would be left without") {
				t.Fatalf("not a refusal of a cover loss: %v", err)
			}
			// try does way with the step of that number on the plan as the
			// refused change left it, which is as it was.
			try := func(way func(*stepFixture, string, string) error, number string) error {
				g, planG := sc.setup(t)
				return way(g, planG, number)
			}
			yours, removed := stepAfter(msg, " Make step #"), stepAfter(msg, " Remove step #")
			orRemove := strings.Contains(msg, "or remove it (remove_step)")
			switch {
			case yours != "":
				if e := try(makeYours, yours); e != nil {
					t.Errorf("the refusal says to make step #%s yours, and it is refused: %v\n  refusal: %s", yours, e, msg)
				}
				if orRemove {
					if e := try(remove, yours); e != nil {
						t.Errorf("the refusal says to remove step #%s, and it is refused: %v\n  refusal: %s", yours, e, msg)
					}
				}
			case removed != "":
				if e := try(remove, removed); e != nil {
					t.Errorf("the refusal says to remove step #%s, and it is refused: %v\n  refusal: %s", removed, e, msg)
				}
			case strings.Contains(msg, noWayOut):
				// «That agent» is the one the refusal names: each step it added
				// is tried both ways.
				adder := stepAfter(msg, "the agent of #")
				rec := f.get(t, planID)
				tried := 0
				for _, s := range rec.Plan.Steps {
					if s.AddedBy == nil || strconv.FormatInt(rec.Step(*s.AddedBy).Number, 10) != adder {
						continue
					}
					tried++
					number := strconv.FormatInt(s.Number, 10)
					if e := try(makeYours, number); e == nil {
						t.Errorf("the refusal says no step that agent added works made yours, and step #%s does\n  refusal: %s", number, msg)
					}
					if e := try(remove, number); e == nil {
						t.Errorf("the refusal says no step that agent added works removed, and step #%s does\n  refusal: %s", number, msg)
					}
				}
				if tried == 0 {
					t.Fatalf("the agent of #%s, which the refusal names, added no step", adder)
				}
			default:
				t.Fatalf("a cover refusal that neither offers a way out nor says there is none: %s", msg)
			}
			if strings.Contains(msg, "make yours what covers it") {
				t.Errorf("the refusal still says to make yours what covers the step, which no single change does: %s", msg)
			}
		})
	}
}

// Its owner kept the work with nothing covering it, the fresh planner put a
// contract step and a review of the block, and its owner removes the review.
// The work is then left under a contract that goes, and neither making that
// contract step its own nor removing it mends it, since on the plan the
// change is rolled back to the review is there again and goes too. The way
// is the review itself, which covers the work on that plan: the refusal
// names it, making it its owner's is accepted and takes the contract step
// along, and then the review is removed.
func TestACoverRefusalOffersTheCoverTheRefusedChangeTookAway(t *testing.T) {
	f, planID := bothCoversGo(t)
	err := third(f.svc.RemoveStep(f.user, planID, "R2"))
	refused(t, "removing the review that leaves the work under a contract that goes", err,
		"step #6 «W1», which you kept of what the agent of #2 «Plan» added, would be left without the contract it is done under",
		"What gives it that now is step #7", "No step was removed.",
		"Make step #8, which covers it too as the plan is, yours by changing something of it (update_step")
	lacks(t, "the refusal", err.Error(), "Make step #7", "or remove it (remove_step)", "No step that agent added")
	// The ways through the contract step, which it does not name, are refused.
	if e := third(f.svc.RemoveStep(f.user, planID, "7")); e == nil {
		t.Error("removing the contract step was accepted, and it leaves the work with the review that goes")
	}
	g, planG := bothCoversGo(t)
	if e := second(g.svc.UpdateStep(g.user, planG, "7", plans.StepChanges{Brief: ptrTo("Mine.")})); e == nil {
		t.Error("making the contract step its owner's was accepted, and it leaves the work with the review that goes")
	}
	// The one it names is accepted, and then the change is.
	if _, _, e := f.svc.UpdateStep(f.user, planID, "8", plans.StepChanges{Brief: ptrTo("Mine.")}); e != nil {
		t.Fatalf("making the review its owner's, as the refusal says: %v", e)
	}
	if got := f.addedBy(t, planID); len(got) != 0 {
		t.Fatalf("the contract step did not come along with the review: the agent's are %v", got)
	}
	if _, _, _, e := f.svc.RemoveStep(f.user, planID, "R2"); e != nil {
		t.Fatalf("removing the review once it is its owner's: %v", e)
	}
	if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 7 C2, 6 W1, 3 Tail, 4 After" {
		t.Fatalf("the plan after the change: %s", got)
	}
}
