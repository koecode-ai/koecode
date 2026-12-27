// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/denied"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The integration of a plan made of steps: the plan branch, where every
// working copy of the plan delivered its work, goes into the user's branch
// by the integration of any plan (integrate.go).

// copiesPlan is a block with its contract written, two steps that build
// at once, each in a working copy of its own, and a review of the block:
// 1 Block, 2 Build, 3 Left, 4 Right, 5 Review.
func copiesPlan() []plans.StepInput {
	return []plans.StepInput{
		{Title: "Block", Brief: "Build the thing.", Contract: contract("It builds.", "Its tests pass."), Steps: []plans.StepInput{
			{Title: "Build", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
				{Title: "Left", Workspace: true}, {Title: "Right", Workspace: true},
			}},
			{Title: "Review", Kind: koewire.PlanStepKindReview},
		}},
	}
}

// reviewedCopies runs copiesPlan to its end, with a review that finds
// nothing: a completed plan whose work a review covers. The plan's
// worktree is returned with it.
func (f *stepFixture) reviewedCopies(t *testing.T) (plans.Record, string) {
	t.Helper()
	planID := f.launch(t, copiesPlan()).Plan.ID
	f.do(t, 3, "left.txt")
	f.do(t, 4, "right.txt")
	f.judges(t, 5)
	rec := f.completed(t, planID)
	if f.unreviewed(t, planID) {
		t.Fatal("a plan whose review found nothing is marked unreviewed")
	}
	return rec, rec.Plan.Run.Worktrees[0].Path
}

// integrated checks the plan was integrated whole: it is merged, the
// user's checkout is on its branch, clean and has files, and nothing of
// the plan's workspace is left, neither its worktree and working copies
// nor its branches nor a ref of work set aside.
func (f *stepFixture) integrated(t *testing.T, run *koewire.PlanRunInfo, merged plans.Record, err error, files ...string) {
	t.Helper()
	f.runs.Wait()
	if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
		t.Fatalf("integrate: %v, plan %s", err, merged.Plan.Status)
	}
	for _, file := range files {
		if !exists(filepath.Join(f.root, file)) {
			t.Errorf("the user's branch lacks %s", file)
		}
	}
	if branchAt(t, f.root) != "main" || !gitClean(t, f.root) {
		t.Errorf("the user's checkout is on %s, status %q", branchAt(t, f.root), gitT(t, f.root, "status", "--porcelain"))
	}
	f.workspaceGone(t, run)
}

// workspaceGone checks nothing of the plan's workspace is left: neither its
// worktree and working copies nor its branches nor a ref of work set
// aside.
func (f *stepFixture) workspaceGone(t *testing.T, run *koewire.PlanRunInfo) {
	t.Helper()
	for _, copy := range append([]string{run.Worktrees[0].Path}, lanePaths(run)...) {
		if isDir(copy) {
			t.Errorf("the working copy %s stayed", copy)
		}
	}
	if branches := gitT(t, f.root, "branch", "--format=%(refname:short)"); branches != "main" {
		t.Errorf("branches left in the repository: %q", branches)
	}
	if refs := gitT(t, f.root, "for-each-ref", "refs/koecode"); refs != "" {
		t.Errorf("something of the plan was set aside as left undelivered:\n%s", refs)
	}
	if n := worktreeCount(t, f.root); n != 1 {
		t.Errorf("the repository has %d worktrees, want the user's alone", n)
	}
}

// lanePaths are the folders of the run's lanes.
func lanePaths(run *koewire.PlanRunInfo) []string {
	var out []string
	for _, l := range run.Lanes {
		out = append(out, l.Path)
	}
	return out
}

// A completed plan made of steps is integrated as any plan is: the user's
// branch, which moved meanwhile, goes into the plan branch inside the
// plan's worktree, the user's checkout is fast-forwarded to it with the
// work of every step, and the plan's workspace is removed. One that is not
// completed is not, in the words any plan is told.
func TestStepPlanIsIntegrated(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, copiesPlan()).Plan.ID
	const notCompleted = "only a completed plan can be integrated"
	_, err := f.runs.Integrate(planID)
	wantErr(t, err, koewire.RPCErrorCodeConflict, notCompleted)
	f.do(t, 3, "left.txt")
	f.do(t, 4, "right.txt")
	// A stopped step: the plan waits for its owner, and is not integrated.
	reviewer := f.agent(t, 5)
	if err := f.finish(t, 5, plans.StepReport{Outcome: plans.StepQuestion, Reason: "Which tests?"}); err != nil {
		t.Fatal(err)
	}
	f.exit(t, reviewer.ID, provider.PrintExit{})
	if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusNeedsAttention {
		t.Fatalf("with a stopped step: plan %s", st)
	}
	_, err = f.runs.Integrate(planID)
	wantErr(t, err, koewire.RPCErrorCodeConflict, notCompleted)
	if exists(filepath.Join(f.root, "left.txt")) {
		t.Fatal("the work of a plan that is not completed reached the user's checkout")
	}
	f.answer(t, planID, "5", "All of them.")
	f.judges(t, 5)
	rec := f.completed(t, planID)
	run := rec.Plan.Run

	// What a completed plan says, wherever it is read.
	leaves := "The branch " + run.Branch + " waits for the user's review; integrate it with integrate_plan when they agree, or, Koe on its own, " +
		"when it is a plan Koe may integrate so (it stops on conflicts without touching their checkout)."
	notices := f.sent()
	has(t, "the notice of the plan's end", notices[len(notices)-1].digest.Text, "plan completed: every step done or skipped. "+leaves)
	has(t, "plan_status of a completed plan", plans.StatusReport(&rec, plans.StatusInput{}), "Completed: "+leaves)
	has(t, "the document of a completed plan", f.document(t, planID), "Status: completed. Every step is done or skipped.\n\n- Steps (", "- Completed: "+leaves)
	if got := plans.CompletedLeaves(&rec); got != leaves {
		t.Errorf("what get_plan says of a completed plan: %q", got)
	}

	// The user's branch moved while the plan ran.
	write(t, filepath.Join(f.root, "NOTES.md"), "user\n")
	gitT(t, f.root, "add", "-A")
	gitT(t, f.root, "commit", "-q", "-m", "user's notes")
	merged, err := f.runs.Integrate(planID)
	f.integrated(t, run, merged, err, "left.txt", "right.txt", "NOTES.md")
	doc := f.document(t, planID)
	has(t, "the document of an integrated plan", doc,
		"Status: merged. It is integrated: its work is in the user's branch, and its worktree, its working copies, its builds and its branch were removed.")
	lacks(t, "the document of an integrated plan", doc, "Completed: ", "integrate_plan")
	if got := plans.CompletedLeaves(&merged); got != "" {
		t.Errorf("what get_plan says a completed plan leaves, of an integrated one: %q", got)
	}
	if _, err := f.runs.Integrate(planID); err == nil || err.Error() != notCompleted {
		t.Errorf("an integrated plan integrated again: %v", err)
	}
}

// The working copy of a step that was removed before it started stays in
// the plan's run, on its branch and with nothing to deliver. Integrating
// the plan does not take it for work left undelivered: it goes with the
// rest of the workspace, and nothing is set aside.
func TestIntegrateWithTheCopyOfARemovedStep(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "First"}, {Title: "Extra", Workspace: true}, {Title: "Last"}}).Plan.ID
	if _, err := f.runs.Pause(planID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.svc.RemoveStep(f.user, planID, "Extra"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runs.ResumePlan(planID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	f.do(t, 1, "first.txt")
	f.do(t, 3, "last.txt")
	rec := f.completed(t, planID)
	run := rec.Plan.Run
	if len(run.Lanes) != 1 || !isDir(run.Lanes[0].Path) || !plans.GitBranchExists(run.Lanes[0].Branch, f.root) {
		t.Fatalf("the copy of the removed step: %s", mustJSON(t, run.Lanes))
	}
	// No review covers the plan: whoever integrates it accepts that.
	merged, err := f.runs.IntegrateAs(planID, f.user, true)
	f.integrated(t, run, merged, err, "first.txt", "last.txt")
}

// Nothing of a plan made of steps is integrated while its worktree is off
// the plan branch, as of any plan.
func TestStepPlanOffItsBranchIsNotIntegrated(t *testing.T) {
	f := newStepFixture(t)
	rec, planWT := f.reviewedCopies(t)
	offItsBranch(t, f.buildFixture, rec, planWT)
}

// An engine that stops in the middle of an integration leaves a plan made
// of steps as it leaves any plan: completed, and marked merged at the next
// start when the plan branch is already in the user's.
func TestStepPlanIntegrationSurvivesRestart(t *testing.T) {
	f := newStepFixture(t)
	rec, planWT := f.reviewedCopies(t)
	planID, run := rec.Plan.ID, rec.Plan.Run
	// It stopped before the user's checkout moved: nothing is integrated.
	f.restartEngine(t)
	if got := f.get(t, planID); got.Plan.Status != koewire.PlanStatusCompleted || !isDir(planWT) {
		t.Fatalf("after a restart with nothing integrated: plan %s", got.Plan.Status)
	}
	// It stopped after it moved, before the plan was saved merged.
	gitT(t, f.root, "merge", "-q", "--ff-only", run.Branch)
	f.restartEngine(t)
	got := f.get(t, planID)
	f.integrated(t, run, got, nil, "left.txt", "right.txt")
	if strings.Contains(f.document(t, planID), "Completed: ") {
		t.Error("the document of a plan marked merged at the start still says it waits to be integrated")
	}
}

// unreviewedPlan runs to its end a plan of two steps that change files and
// no review: a completed plan marked unreviewed.
func (f *stepFixture) unreviewedPlan(t *testing.T) plans.Record {
	t.Helper()
	planID := f.launch(t, []plans.StepInput{{Title: "Build"}, {Title: "Polish"}}).Plan.ID
	f.do(t, 1, "build.txt")
	f.do(t, 2, "polish.txt")
	rec := f.completed(t, planID)
	if !f.unreviewed(t, planID) {
		t.Fatal("a plan that changed files with no review is not marked unreviewed")
	}
	return rec
}

// That a plan is unreviewed, and for which steps, is derived when the plan
// is sent and never kept: a save that carries both, as the plan is sent
// with them, leaves neither in the plan's file, and the plan is still sent
// with both.
func TestASaveKeepsNothingOfUnreviewed(t *testing.T) {
	f := newStepFixture(t)
	planID := f.unreviewedPlan(t).Plan.ID
	rec := f.get(t, planID)
	board := plans.Board(&rec)
	if board.Unreviewed == nil || !*board.Unreviewed || len(board.UnreviewedSteps) != 2 {
		t.Fatalf("the plan as it is sent: unreviewed %v, for %v", board.Unreviewed, board.UnreviewedSteps)
	}
	saved, err := f.s.Update(planID, func(r *plans.Record) error {
		r.Plan.Unreviewed, r.Plan.UnreviewedSteps = board.Unreviewed, board.UnreviewedSteps
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Plan.Unreviewed != nil || saved.Plan.UnreviewedSteps != nil {
		t.Errorf("the save kept what is derived when sent: unreviewed %v, for %v", saved.Plan.Unreviewed, saved.Plan.UnreviewedSteps)
	}
	file, err := os.ReadFile(f.s.FilePath(planID))
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"unreviewed"`, `"unreviewed_steps"`} {
		if strings.Contains(string(file), field) {
			t.Errorf("the plan's file has %s", field)
		}
	}
	if !f.unreviewed(t, planID) || !slices.Equal(f.unreviewedSteps(t, planID), []int64{1, 2}) {
		t.Errorf("after the save the plan is sent as unreviewed for %v", f.unreviewedSteps(t, planID))
	}
}

// What an unreviewed plan says of the changes no review covers, the same
// wherever it is said, and how its owner's acceptance of them reads.
const (
	uncovered  = "no review covers what #1 «Build», #2 «Polish» changed in its repository"
	unreviewed = "Unreviewed: " + uncovered + ". integrate_plan integrates nothing of it until whoever asks accepts that: " +
		"tell the user which changes no review covers, and call it with `accept_unreviewed` when they agree."
	acceptedUnreviewed = "Its owner accepted to integrate it unreviewed: " + uncovered + "."
)

// accepted are the times the plan's owner accepted to integrate it
// unreviewed, with the steps each was for.
func accepted(rec plans.Record) []string {
	var out []string
	for _, d := range rec.Decisions {
		if d.Kind == plans.DecisionAcceptedUnreviewed {
			out = append(out, d.Text)
		}
	}
	return out
}

// An unreviewed plan is not integrated until whoever asks accepts what no
// review covers. Its owner is told which steps those are when the plan
// ends, in the words plan_status, get_plan and the plan's document give;
// integrate_plan answers them and integrates nothing; and the acceptance is
// kept among what the plan's owner decided, once, also when the
// integration it was given for stopped.
func TestUnreviewedPlanIsIntegratedOnlyOnceAccepted(t *testing.T) {
	f := newStepFixture(t)
	rec := f.unreviewedPlan(t)
	planID, run := rec.Plan.ID, rec.Plan.Run

	// The warning comes before anyone integrates.
	notices := f.sent()
	has(t, "the notice of the plan's end", notices[len(notices)-1].digest.Text, unreviewed)
	has(t, "plan_status of an unreviewed plan", plans.StatusReport(&rec, plans.StatusInput{}), unreviewed)
	has(t, "the document of an unreviewed plan", f.document(t, planID), unreviewed)
	has(t, "what get_plan says of an unreviewed plan", plans.CompletedLeaves(&rec), unreviewed)

	// Not accepted: nothing is integrated, and the refusal is the warning.
	refusal := fmt.Sprintf("plan %d was not integrated. %s", rec.Plan.Number, unreviewed)
	_, err := f.runs.Integrate(planID)
	wantErr(t, err, koewire.RPCErrorCodeConflict, refusal)
	// A client is told the same steps, each by its number and title: the
	// ones the plan is sent with (Plan.unreviewed_steps), in their order.
	uncovered, _ := texttest.TextList(wantDetail(t, err, texts.CodePlanErrorUnreviewed, nil), "steps")
	var named []string
	for _, ref := range uncovered {
		number, _ := texttest.Int(ref, "number")
		title, _ := texttest.String(ref, "title")
		if ref.Code != texts.CodePlanStepRef {
			t.Fatalf("a step no review covers, as a client is told it: %s", mustJSON(t, ref))
		}
		named = append(named, fmt.Sprintf("#%d «%s»", number, title))
	}
	if !slices.Equal(named, []string{"#1 «Build»", "#2 «Polish»"}) || !slices.Equal(f.unreviewedSteps(t, planID), []int64{1, 2}) {
		t.Fatalf("the steps no review covers: a client is told %v, and the plan is sent with %v", named, f.unreviewedSteps(t, planID))
	}
	has(t, "the refusal an agent reads", refusal, "#1 «Build», #2 «Polish»")
	got := f.get(t, planID)
	if got.Plan.Status != koewire.PlanStatusCompleted || exists(filepath.Join(f.root, "build.txt")) || !isDir(run.Worktrees[0].Path) || len(got.Decisions) != 0 {
		t.Fatalf("an unreviewed plan nobody accepted: plan %s, decisions %s", got.Plan.Status, mustJSON(t, got.Decisions))
	}

	// Accepted, with something of the user's in the way: the integration
	// stops, and the acceptance is kept.
	write(t, filepath.Join(f.root, "build.txt"), "the user's\n")
	if _, err := f.runs.IntegrateAs(planID, f.user, true); err == nil {
		t.Fatal("integrated over an untracked file of the user's")
	}
	got = f.get(t, planID)
	if got.Plan.Status != koewire.PlanStatusCompleted || !slices.Equal(accepted(got), []string{"#1 «Build», #2 «Polish»"}) {
		t.Fatalf("after an accepted integration that stopped: plan %s, decisions %s", got.Plan.Status, mustJSON(t, got.Decisions))
	}
	has(t, "the document of a plan accepted unreviewed", f.document(t, planID), acceptedUnreviewed, unreviewed)
	// Accepting is not remembered for the next call: it is said each time.
	_, err = f.runs.Integrate(planID)
	wantErr(t, err, koewire.RPCErrorCodeConflict, refusal)

	// Accepted again, with nothing in the way: it is integrated, and the
	// plan's document keeps what its owner accepted, once.
	if err := os.Remove(filepath.Join(f.root, "build.txt")); err != nil {
		t.Fatal(err)
	}
	merged, err := f.runs.IntegrateAs(planID, f.user, true)
	f.integrated(t, run, merged, err, "build.txt", "polish.txt")
	if got := accepted(f.get(t, planID)); len(got) != 1 {
		t.Errorf("the acceptance of an unreviewed plan is kept %d times", len(got))
	}
	doc := f.document(t, planID)
	has(t, "the document of a plan integrated unreviewed", doc, "Status: merged.", acceptedUnreviewed)
	if strings.Count(doc, acceptedUnreviewed) != 1 {
		t.Errorf("the document says the acceptance more than once:\n%s", doc)
	}
}

// plan.integrate, the method a client calls, passes what the client said
// and nothing else: an unreviewed plan is refused without accept_unreviewed
// and with it false, in the words integrate_plan gives, and with it true is
// integrated, with the acceptance kept. What is not a boolean is refused
// before the plan is read, never taken for a yes.
func TestPlanIntegrateOverKoeWirePassesTheAcceptance(t *testing.T) {
	f := newStepFixture(t)
	rec := f.unreviewedPlan(t)
	planID, run := rec.Plan.ID, rec.Plan.Run
	reg := rpc.NewRegistry(nil)
	f.runs.Register(reg)
	refusal := fmt.Sprintf("plan %d was not integrated. %s", rec.Plan.Number, unreviewed)

	no, yes := false, true
	wantRPCError(t, "without accept_unreviewed", dispatchRaw(t, reg, koewire.MethodPlanIntegrate, koewire.PlanIntegrateParams{PlanID: planID}),
		koewire.RPCErrorCodeConflict, refusal)
	wantRPCError(t, "with accept_unreviewed false", dispatchRaw(t, reg, koewire.MethodPlanIntegrate, koewire.PlanIntegrateParams{PlanID: planID, AcceptUnreviewed: &no}),
		koewire.RPCErrorCodeConflict, refusal)
	text := rpctest.Dispatch(t, reg, device(), &koewire.RPC{ID: "text", Method: koewire.MethodPlanIntegrate,
		Params: map[string]any{"plan_id": planID, "accept_unreviewed": "true"}})
	if text.Error == nil || text.Error.Code != koewire.RPCErrorCodeInvalidParams {
		t.Errorf("accept_unreviewed as a text: %+v, want %s", text.Error, koewire.RPCErrorCodeInvalidParams)
	}
	f.runs.Wait()
	got := f.get(t, planID)
	if got.Plan.Status != koewire.PlanStatusCompleted || exists(filepath.Join(f.root, "build.txt")) || !isDir(run.Worktrees[0].Path) || len(got.Decisions) != 0 {
		t.Fatalf("after plan.integrate was refused: plan %s, decisions %s", got.Plan.Status, mustJSON(t, got.Decisions))
	}

	res := dispatch[koewire.PlanIntegrateResult](t, reg, koewire.MethodPlanIntegrate, koewire.PlanIntegrateParams{PlanID: planID, AcceptUnreviewed: &yes})
	if res.Plan.Status != koewire.PlanStatusMerged {
		t.Errorf("plan.integrate with accept_unreviewed answers a plan %s", res.Plan.Status)
	}
	got = f.get(t, planID)
	f.integrated(t, run, got, nil, "build.txt", "polish.txt")
	if a := accepted(got); !slices.Equal(a, []string{"#1 «Build», #2 «Polish»"}) {
		t.Errorf("the acceptance given over plan.integrate: %v", a)
	}
	// It was the user, from a client, who accepted: not the plan's owner.
	doc := f.document(t, planID)
	has(t, "the document of a plan the user accepted unreviewed", doc, "The user accepted to integrate it unreviewed: "+uncovered+".")
	lacks(t, "the document of a plan the user accepted unreviewed", doc, "Its owner accepted to integrate it")
}

// Whoever integrates an unreviewed plan accepts what no review covers, its
// owner or not: the plan's file keeps who it was, and its document says it
// of them and of nobody else. When whoever called did not say who they
// are, it is said of nobody. Someone else who accepts the same after an
// integration that stopped is kept too.
func TestAcceptanceOfAnUnreviewedPlanSaysWhoAccepted(t *testing.T) {
	const accepts = " accepted to integrate it unreviewed: " + uncovered + "."
	for name, c := range map[string]struct {
		by   plans.Actor
		want string
		who  *plans.Decider
	}{
		"its owner":       {plans.Actor{Kind: plans.ActorSession, SessionID: "s"}, "Its owner" + accepts, &plans.Decider{Who: plans.SessionOwner("s"), Owner: true}},
		"the user":        {plans.Actor{Kind: plans.ActorUser, DeviceName: "iPad"}, "The user" + accepts, &plans.Decider{Who: plans.UserOwner}},
		"Koe":             {plans.Actor{Kind: plans.ActorOrchestrator, SessionID: "koe"}, "Koe" + accepts, &plans.Decider{Who: plans.KoeOwner}},
		"another session": {plans.Actor{Kind: plans.ActorSession, SessionID: "other"}, "Another session (other)" + accepts, &plans.Decider{Who: plans.SessionOwner("other")}},
		"nobody said who": {plans.Actor{}, "Integrating it unreviewed was accepted: " + uncovered + ".", nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := newStepFixture(t)
			rec := f.unreviewedPlan(t)
			merged, err := f.runs.IntegrateAs(rec.Plan.ID, c.by, true)
			f.integrated(t, rec.Plan.Run, merged, err, "build.txt", "polish.txt")
			var kept []plans.Decision
			for _, d := range f.get(t, rec.Plan.ID).Decisions {
				if d.Kind == plans.DecisionAcceptedUnreviewed {
					kept = append(kept, d)
				}
			}
			if len(kept) != 1 || (kept[0].By == nil) != (c.who == nil) || c.who != nil && *kept[0].By != *c.who {
				t.Fatalf("the acceptance kept: %s, want it once by %s", mustJSON(t, kept), mustJSON(t, c.who))
			}
			doc := f.document(t, rec.Plan.ID)
			has(t, "the document", doc, c.want)
			if c.who == nil || !c.who.Owner {
				lacks(t, "the document", doc, "Its owner accepted to integrate it")
			}
		})
	}
	t.Run("two who accepted the same", func(t *testing.T) {
		f := newStepFixture(t)
		rec := f.unreviewedPlan(t)
		planID := rec.Plan.ID
		// Its owner accepts, twice, and something of the user's is in the way.
		write(t, filepath.Join(f.root, "build.txt"), "the user's\n")
		for range 2 {
			if _, err := f.runs.IntegrateAs(planID, f.user, true); err == nil {
				t.Fatal("integrated over an untracked file of the user's")
			}
		}
		if err := os.Remove(filepath.Join(f.root, "build.txt")); err != nil {
			t.Fatal(err)
		}
		merged, err := f.runs.IntegrateAs(planID, plans.Actor{Kind: plans.ActorUser}, true)
		f.integrated(t, rec.Plan.Run, merged, err, "build.txt", "polish.txt")
		doc := f.document(t, planID)
		for _, line := range []string{"Its owner" + accepts, "The user" + accepts} {
			if n := strings.Count(doc, line); n != 1 {
				t.Errorf("the document says %q %d times, want once", line, n)
			}
		}
	})
}

// A plan a review covers is integrated without anyone accepting anything,
// and accepting what there is not to accept leaves no decision.
func TestReviewedPlanIsIntegratedWithoutAcceptance(t *testing.T) {
	f := newStepFixture(t)
	rec, _ := f.reviewedCopies(t)
	lacks(t, "plan_status of a reviewed plan", plans.StatusReport(&rec, plans.StatusInput{}), "Unreviewed", "accept_unreviewed")
	merged, err := f.runs.IntegrateAs(rec.Plan.ID, f.user, true)
	f.integrated(t, rec.Plan.Run, merged, err, "left.txt", "right.txt")
	if got := accepted(f.get(t, rec.Plan.ID)); len(got) != 0 {
		t.Errorf("a reviewed plan keeps an acceptance: %v", got)
	}
}

// A plan the user integrated by hand is marked merged without anyone
// accepting what no review covers: the engine integrated nothing of it.
func TestUnreviewedPlanIntegratedByHandAsksNothing(t *testing.T) {
	f := newStepFixture(t)
	rec := f.unreviewedPlan(t)
	gitT(t, f.root, "merge", "-q", "--ff-only", rec.Plan.Run.Branch)
	merged, err := f.runs.MarkIntegratedAs(rec.Plan.ID, f.user)
	f.integrated(t, rec.Plan.Run, merged, err, "build.txt", "polish.txt")
	if got := accepted(f.get(t, rec.Plan.ID)); len(got) != 0 {
		t.Errorf("a plan integrated by hand keeps an acceptance: %v", got)
	}
}

// The document of a merged plan says how it came to be integrated, which
// its file keeps, and says that its work is in the user's branch only of
// one the engine integrated or found integrated. Of one marked by hand it
// says who marked it, and that the engine integrated nothing: its branch,
// not in the user's branch, stays.
func TestDocumentSaysHowThePlanWasIntegrated(t *testing.T) {
	const inTheUsers = "its work is in the user's branch"
	marked := " marked it as integrated by hand: the engine integrated nothing of it and does not know where its work is. " +
		"Its worktree, its working copies and its builds were removed, and its branch stays wherever its commits are not in the user's branch."
	for name, c := range map[string]struct {
		by   plans.Actor
		want string
	}{
		"its owner":               {plans.Actor{Kind: plans.ActorSession, SessionID: "s"}, "Status: merged. Its owner" + marked},
		"the user, not its owner": {plans.Actor{Kind: plans.ActorUser, DeviceName: "iPad"}, "Status: merged. The user" + marked},
		"another session":         {plans.Actor{Kind: plans.ActorSession, SessionID: "other"}, "Status: merged. Another session (other)" + marked},
		"nobody said who":         {plans.Actor{}, "Status: merged. It was marked as integrated by hand: the engine integrated nothing of it"},
	} {
		t.Run("by hand, "+name, func(t *testing.T) {
			f := newStepFixture(t)
			rec := f.unreviewedPlan(t)
			merged, err := f.runs.MarkIntegratedAs(rec.Plan.ID, c.by)
			f.runs.Wait()
			if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
				t.Fatalf("by hand: %v, plan %s", err, merged.Plan.Status)
			}
			if exists(filepath.Join(f.root, "build.txt")) || !plans.GitBranchExists(rec.Plan.Run.Branch, f.root) {
				t.Fatal("marking by hand moved the user's checkout, or removed a plan branch that is not in the user's branch")
			}
			doc := f.document(t, rec.Plan.ID)
			has(t, "the document of a plan marked by hand", doc, c.want)
			lacks(t, "the document of a plan marked by hand", doc, inTheUsers, "It is integrated")
			if how := f.get(t, rec.Plan.ID).Integrated; how == nil || how.How != plans.IntegratedByHand || how.At == 0 {
				t.Errorf("the plan's file keeps %s of how it was integrated", mustJSON(t, how))
			}
		})
	}
	t.Run("by the engine", func(t *testing.T) {
		f := newStepFixture(t)
		rec := f.unreviewedPlan(t)
		merged, err := f.runs.IntegrateAs(rec.Plan.ID, plans.Actor{Kind: plans.ActorUser}, true)
		f.integrated(t, rec.Plan.Run, merged, err, "build.txt", "polish.txt")
		has(t, "the document of a plan the engine integrated", f.document(t, rec.Plan.ID),
			"Status: merged. It is integrated: "+inTheUsers+", and its worktree, its working copies, its builds and its branch were removed.")
		if how := f.get(t, rec.Plan.ID).Integrated; how == nil || how.How != plans.IntegratedByEngine || how.By == nil || how.By.Owner {
			t.Errorf("the plan's file keeps %s of how it was integrated", mustJSON(t, how))
		}
	})
	t.Run("found at the start", func(t *testing.T) {
		f := newStepFixture(t)
		rec := f.unreviewedPlan(t)
		gitT(t, f.root, "merge", "-q", "--ff-only", rec.Plan.Run.Branch)
		f.restartEngine(t)
		got := f.get(t, rec.Plan.ID)
		f.integrated(t, rec.Plan.Run, got, nil, "build.txt", "polish.txt")
		has(t, "the document of a plan found integrated", f.document(t, rec.Plan.ID),
			"Status: merged. It is integrated: the engine found its branch in the user's branch when it started, and its worktree, its working copies, its builds and its branch were removed.")
		if how := got.Integrated; how == nil || how.How != plans.IntegratedFound || how.By != nil || how.Gone != nil {
			t.Errorf("the plan's file keeps %s of how it was integrated", mustJSON(t, how))
		}
	})
	// A plan whose branch someone deleted, merged or not, is taken for
	// integrated at the start, as one integrated another way is. It is not
	// said to have its work in the user's branch, where the engine did not
	// see it: it says the branch was gone, and from which repository.
	t.Run("found at the start with the plan branch gone, never merged", func(t *testing.T) {
		f := newStepFixture(t)
		rec := f.unreviewedPlan(t)
		gitT(t, f.root, "worktree", "remove", "--force", rec.Plan.Run.Worktrees[0].Path)
		gitT(t, f.root, "branch", "-D", rec.Plan.Run.Branch)
		f.restartEngine(t)
		f.runs.Wait()
		got := f.get(t, rec.Plan.ID)
		if got.Plan.Status != koewire.PlanStatusMerged || exists(filepath.Join(f.root, "build.txt")) {
			t.Fatalf("plan %s, and its work is in the user's checkout: %v", got.Plan.Status, exists(filepath.Join(f.root, "build.txt")))
		}
		how := got.Integrated
		if how == nil || how.How != plans.IntegratedFound || len(how.Gone) != 1 || folderkey.Resolved(how.Gone[0]) != folderkey.Resolved(f.root) {
			t.Fatalf("the plan's file keeps %s of how it was integrated", mustJSON(t, how))
		}
		for what, text := range map[string]string{"the note": got.IntegratedNote(), "the document": f.document(t, rec.Plan.ID)} {
			has(t, what+" of a plan whose branch was gone", text,
				"It is taken for integrated: the plan branch was no longer in "+how.Gone[0]+
					", so the engine brought none of the work there into the user's branch and cannot tell whether it reached it",
				"Its worktree, its working copies and its builds were removed, and the plan branch wherever it was left.")
			lacks(t, what+" of a plan whose branch was gone", text, "It is integrated", "found its branch in the user's branch", "its work is in the user's branch")
		}
	})
}

// What a merged plan says was removed with it is what was. Its workspace
// is removed before whoever integrated it is answered, and what the removal
// left, a worktree a session is open in or one git could not remove, is
// kept in the plan's file: the answer and the plan's document name it and
// say why, in place of saying that it all went. When the merged plan is
// archived the workspace is removed again, and the plan keeps what is left
// then.
func TestIntegratedPlanSaysWhatItsRemovalLeft(t *testing.T) {
	const allWent = "were removed"
	// stays checks the merged plan says its worktree wt stays, for why,
	// and that it is so.
	stays := func(t *testing.T, f *stepFixture, merged plans.Record, wt, why string) {
		t.Helper()
		if !isDir(wt) || !plans.GitBranchExists(merged.Plan.Run.Branch, f.root) {
			t.Fatal("the worktree that was to stay, or its branch, went")
		}
		left := merged.Integrated.Left
		if len(left) != 1 || left[0].Path != wt || !strings.Contains(left[0].Why, why) {
			t.Fatalf("the plan keeps %s of what its removal left, want %s (%s)", mustJSON(t, left), wt, why)
		}
		for what, text := range map[string]string{"the answer": merged.IntegratedNote(), "the plan's document": f.document(t, merged.Plan.ID)} {
			has(t, what, text, "This stays: "+wt+" (", why, "The rest was removed", "git worktree remove")
			lacks(t, what, text, allWent+".", allWent+",")
		}
		for _, lane := range lanePaths(merged.Plan.Run) {
			if isDir(lane) {
				t.Errorf("the working copy %s, which nothing held, stayed", lane)
			}
		}
	}
	t.Run("a session is open in the plan's worktree", func(t *testing.T) {
		f := newStepFixture(t)
		rec, wt := f.reviewedCopies(t)
		f.mu.Lock()
		f.sessions = map[string]bool{wt: true}
		f.mu.Unlock()
		// The answer is the record Integrate returns: nothing is waited for.
		merged, err := f.runs.Integrate(rec.Plan.ID)
		if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
			t.Fatalf("integrate: %v, plan %s", err, merged.Plan.Status)
		}
		stays(t, f, merged, wt, "a session is open in it")
		has(t, "the answer", merged.IntegratedNote(), "It is integrated: its work is in the user's branch. Not all of its worktree, its working copies, its builds and its branch could be removed.")
		// The session closes and the plan is archived: it all goes, and the
		// plan no longer says that something stays.
		f.mu.Lock()
		f.sessions = nil
		f.mu.Unlock()
		if _, err := f.svc.Archive(f.user, rec.Plan.ID); err != nil {
			t.Fatal(err)
		}
		f.runs.Wait()
		f.workspaceGone(t, rec.Plan.Run)
		if how := f.get(t, rec.Plan.ID).Integrated; how == nil || len(how.Left) != 0 {
			t.Fatalf("the archived plan keeps %s of what the removal left, with nothing left", mustJSON(t, how))
		}
	})
	t.Run("git cannot remove the plan's worktree", func(t *testing.T) {
		f := newStepFixture(t)
		rec, wt := f.reviewedCopies(t)
		// git removes no locked worktree, whatever it is asked with one force.
		gitT(t, f.root, "worktree", "lock", wt)
		merged, err := f.runs.Integrate(rec.Plan.ID)
		if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
			t.Fatalf("integrate: %v, plan %s", err, merged.Plan.Status)
		}
		stays(t, f, merged, wt, "locked")
	})
	t.Run("marked by hand, and found at the start", func(t *testing.T) {
		f := newStepFixture(t)
		rec, wt := f.reviewedCopies(t)
		f.mu.Lock()
		f.sessions = map[string]bool{wt: true}
		f.mu.Unlock()
		merged, err := f.runs.MarkIntegratedAs(rec.Plan.ID, f.user)
		if err != nil {
			t.Fatal(err)
		}
		stays(t, f, merged, wt, "a session is open in it")
		has(t, "the answer", merged.IntegratedNote(), "does not know where its work is. Not all of its worktree, its working copies and its builds could be removed.",
			"The rest was removed, and its branch stays wherever its commits are not in the user's branch.")

		f = newStepFixture(t)
		rec, wt = f.reviewedCopies(t)
		gitT(t, f.root, "merge", "-q", "--ff-only", rec.Plan.Run.Branch)
		f.mu.Lock()
		f.sessions = map[string]bool{wt: true}
		f.mu.Unlock()
		f.restartEngine(t)
		f.runs.Wait()
		found := f.get(t, rec.Plan.ID)
		if found.Plan.Status != koewire.PlanStatusMerged {
			t.Fatalf("plan %s", found.Plan.Status)
		}
		stays(t, f, found, wt, "a session is open in it")
	})
	// With nothing left the plan says it all went, as it did.
	t.Run("nothing left", func(t *testing.T) {
		f := newStepFixture(t)
		rec, _ := f.reviewedCopies(t)
		merged, err := f.runs.Integrate(rec.Plan.ID)
		f.integrated(t, rec.Plan.Run, merged, err, "left.txt", "right.txt")
		if merged.Integrated.Left != nil {
			t.Fatalf("the plan keeps %s of what its removal left", mustJSON(t, merged.Integrated.Left))
		}
		has(t, "the answer", merged.IntegratedNote(), "and its worktree, its working copies, its builds and its branch "+allWent+".")
	})
}

// And whoever integrated it is answered what the removal left also when the
// plan's file could not be given it: the answer is of what was removed, not
// of what was saved. With a session open in the plan's worktree and the save
// that keeps what was left failing, the answer once said that the worktree,
// the working copies, the builds and the branch were removed.
func TestIntegratedPlanAnswersWhatItsRemovalLeftWhenItIsNotSaved(t *testing.T) {
	f := newStepFixture(t)
	rec, wt := f.reviewedCopies(t)
	// The engine asks whether a session is open in a folder while it removes
	// the workspace, after the plan is saved as merged: from then the plans'
	// folder is read-only, so the save of what the removal left fails.
	var removing atomic.Bool
	var once sync.Once
	writable := func() {}
	more := f.more
	f.more = func(cfg *plans.RunConfig) {
		more(cfg)
		cfg.SessionIn = func(dir string) bool {
			if removing.Load() {
				once.Do(func() { writable = denied.Writes(t, f.dir) })
			}
			return dir == wt
		}
	}
	f.restartEngine(t)
	removing.Store(true)
	merged, err := f.runs.Integrate(rec.Plan.ID)
	if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
		t.Fatalf("integrate: %v, plan %s", err, merged.Plan.Status)
	}
	writable()
	if how := f.get(t, rec.Plan.ID).Integrated; how == nil || len(how.Left) != 0 {
		t.Fatalf("the save of what the removal left did not fail: the test proves nothing (%s)", mustJSON(t, how))
	}
	if !isDir(wt) {
		t.Fatal("the worktree a session is open in went")
	}
	left := merged.Integrated.Left
	if len(left) != 1 || left[0].Path != wt || !strings.Contains(left[0].Why, "a session is open in it") {
		t.Fatalf("the answer keeps %s of what the removal left, want %s", mustJSON(t, left), wt)
	}
	has(t, "the answer", merged.IntegratedNote(), "This stays: "+wt+" (", "a session is open in it", "The rest was removed")
	lacks(t, "the answer", merged.IntegratedNote(), "were removed.", "were removed,")
}

// A plan made of steps one of whose blocks was skipped with work committed
// in its copy is integrated without that work, and whoever integrates it is
// told which branch stays and why. The rest of the workspace goes.
func TestIntegratedStepPlanSaysWhichBranchStays(t *testing.T) {
	f := newStepFixture(t)
	// 1 Lane, 2 One, 3 Two, 4 After.
	planID := f.launch(t, []plans.StepInput{
		{Title: "Lane", Workspace: true, Steps: []plans.StepInput{{Title: "One"}, {Title: "Two"}}},
		{Title: "After"},
	}).Plan.ID
	f.do(t, 2, "one.txt")
	two := f.agent(t, 3)
	if _, _, err := f.runs.SkipStep(planID, "1"); err != nil {
		t.Fatal(err)
	}
	f.exit(t, two.ID, provider.PrintExit{Failure: provider.FailureCancelled})
	f.do(t, 4, "after.txt")
	rec := f.completed(t, planID)
	run := rec.Plan.Run
	lane := run.Lanes[0]

	merged, err := f.runs.IntegrateAs(planID, f.user, true)
	f.runs.Wait()
	if err != nil || merged.Plan.Status != koewire.PlanStatusMerged {
		t.Fatalf("integrate: %v, plan %s", err, merged.Plan.Status)
	}
	note := "It is integrated: its work is in the user's branch, and its worktree, its working copies, its builds and its branch were removed." + keptNote(lane.Branch)
	if got := merged.IntegratedNote(); got != note {
		t.Errorf("what whoever integrated it is told:\n got %s\nwant %s", got, note)
	}
	has(t, "the document of the integrated plan", f.document(t, planID), "Status: merged. "+note)
	if !plans.GitBranchExists(lane.Branch, f.root) || gitT(t, f.root, "show", lane.Branch+":one.txt") == "" {
		t.Error("the branch of the skipped block's copy, with its work, did not stay")
	}
	if plans.GitBranchExists(run.Branch, f.root) || isDir(lane.Path) || isDir(run.Worktrees[0].Path) {
		t.Error("the plan branch, the copy or the plan's worktree stayed")
	}
	if !exists(filepath.Join(f.root, "after.txt")) || exists(filepath.Join(f.root, "one.txt")) {
		t.Error("the user's branch lacks the plan's work, or has the work of the skipped block")
	}
}

// deliveredNews are the lines of the notices among sent that tell of a
// block delivered: one per time it was told, however many lines a notice
// carries.
func deliveredNews(sent []delivered) []string {
	var out []string
	for _, n := range sent {
		for line := range strings.SplitSeq(n.digest.Text, "\n") {
			if strings.Contains(line, ": delivered — ") {
				out = append(out, line)
			}
		}
	}
	return out
}

// deliveredBlocks are the blocks those lines name, as each line names its
// step, in the order they were told.
func deliveredBlocks(t *testing.T, lines []string) []string {
	t.Helper()
	var out []string
	for _, line := range lines {
		from := strings.Index(line, "#")
		to := strings.Index(line, ": delivered — ")
		if from < 0 || to < from {
			t.Fatalf("a block delivered that names no step: %q", line)
		}
		out = append(out, line[from:to])
	}
	return out
}

// A step that holds others and has a working copy of its own is a block:
// when it is done and its copy is merged into the plan branch, the plan's
// owner is told which block it is and that it can be tried from the plan
// branch. It is news: the plan needs nothing for it and goes on. It is
// told once per delivery, not again when the engine starts again, and the
// copy of a step that holds nothing is no block.
func TestBlockDeliveredIsNewsForThePlansOwner(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{
		{Title: "Block", Workspace: true, Steps: []plans.StepInput{{Title: "Build"}, {Title: "Polish"}}},
		{Title: "Solo", Workspace: true},
		{Title: "After"},
	})
	planID, planWT := rec.Plan.ID, rec.Plan.Run.Worktrees[0].Path
	f.do(t, 2, "build.txt")
	if news := deliveredNews(f.sent()); len(news) != 0 || exists(filepath.Join(planWT, "build.txt")) {
		t.Fatalf("a block with a step still to do: delivered %v", news)
	}
	f.do(t, 3, "polish.txt")

	// The block is in the plan branch, and its owner hears of it once.
	rec = f.get(t, planID)
	if !exists(filepath.Join(planWT, "build.txt")) || !exists(filepath.Join(planWT, "polish.txt")) {
		t.Fatal("the block's work is not in the plan's worktree")
	}
	news := deliveredNews(f.sent())
	if len(news) != 1 {
		t.Fatalf("a block delivered was told %d times: %v", len(news), news)
	}
	has(t, "the news of a block delivered", news[0], "#1 «Block»: delivered — its work, with that of the steps it holds, is merged into the plan branch "+
		rec.Plan.Run.Branch+" and can be tried from the plan's worktree ("+planWT+"). News: it needs nothing from you, and the plan goes on.")
	// It is news: the plan needs nothing, and goes on.
	if needs := f.runs.Needs(&rec); len(needs.Needs)+len(needs.Info) != 0 || rec.Plan.Status != koewire.PlanStatusRunning {
		t.Fatalf("after a block delivered: plan %s, needs %+v", rec.Plan.Status, needs)
	}
	if got := f.working(); !slices.Equal(got, []int64{4}) {
		t.Fatalf("after a block delivered, working %v", got)
	}
	events := f.runs.RecentEvents(planID)
	if !slices.ContainsFunc(events, func(e plans.RecentEvent) bool {
		return e.Kind == plans.RunDelivered && e.Line == "#1 «Block»: delivered to the plan branch"
	}) {
		t.Errorf("plan_status's events lack the block delivered: %+v", events)
	}

	// The copy of a step an agent does alone is delivered too, and is no
	// block: nothing is told.
	f.do(t, 4, "solo.txt")
	if !exists(filepath.Join(planWT, "solo.txt")) {
		t.Fatal("the work of a step with a copy of its own is not in the plan's worktree")
	}
	if news := deliveredNews(f.sent()); len(news) != 0 {
		t.Fatalf("the copy of a step that holds nothing was told as a block: %v", news)
	}

	// An engine that starts again tells nothing of what was delivered.
	f.restartEngine(t)
	f.do(t, 5, "after.txt")
	f.completed(t, planID)
	sent := f.sent()
	if news := deliveredNews(sent); len(news) != 0 {
		t.Fatalf("a block delivered before the engine stopped was told again: %v", news)
	}
	if len(sent) == 0 || !strings.Contains(sent[len(sent)-1].digest.Text, "plan completed") {
		t.Fatalf("the owner's notices after the restart: %+v", sent)
	}
}

// A block is told as delivered once per copy delivered, and only a block
// with a copy of its own: a step that holds others in the copy of the step
// that holds it delivers nothing of its own when it is done, the blocks of
// two parallel branches are told one each, and an engine that starts again,
// with a block delivered, with one half done or with the plan over, tells
// none of them again.
func TestBlockDeliveredIsToldOncePerCopy(t *testing.T) {
	f := newStepFixture(t)
	// 1 Outer, 2 Inner, 3 I1, 4 I2, 5 O2, 6 Par, 7 A, 8 A1, 9 B, 10 B1, 11 B2.
	planID := f.launch(t, []plans.StepInput{
		{Title: "Outer", Workspace: true, Steps: []plans.StepInput{
			{Title: "Inner", Steps: []plans.StepInput{{Title: "I1"}, {Title: "I2"}}},
			{Title: "O2"},
		}},
		{Title: "Par", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
			{Title: "A", Workspace: true, Steps: []plans.StepInput{{Title: "A1"}}},
			{Title: "B", Workspace: true, Steps: []plans.StepInput{{Title: "B1"}, {Title: "B2"}}},
		}},
	}).Plan.ID
	var told []string
	// tells checks what was told as delivered since the last time it was
	// asked: the blocks want, each once.
	tells := func(when string, want ...string) {
		t.Helper()
		got := deliveredBlocks(t, deliveredNews(f.sent()))
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: told as delivered %q, want %q", when, got, want)
		}
		told = append(told, got...)
	}
	f.do(t, 3, "i1.txt")
	f.do(t, 4, "i2.txt")
	if got := f.statuses(t, planID); !strings.HasPrefix(got, "1 running, 2 done, ") {
		t.Fatalf("Inner is not done: %s", got)
	}
	tells("a step that holds others, done, with no copy of its own")
	f.do(t, 5, "o2.txt")
	tells("the block that holds it", "#1 «Outer»")
	f.restartEngine(t)
	tells("a restart after a block delivered")
	if got := f.working(); !slices.Equal(got, []int64{8, 10}) {
		t.Fatalf("working %v (%s)", got, f.statuses(t, planID))
	}
	f.do(t, 8, "a1.txt")
	tells("one parallel branch", "#7 «A»")
	f.do(t, 10, "b1.txt")
	f.restartEngine(t)
	tells("a restart with a block half done")
	f.do(t, 11, "b2.txt")
	tells("the other parallel branch", "#9 «B»")
	f.completed(t, planID)
	f.restartEngine(t)
	tells("a restart with the plan over")
	if !slices.Equal(told, []string{"#1 «Outer»", "#7 «A»", "#9 «B»"}) {
		t.Errorf("blocks told as delivered, in all: %q", told)
	}
}

// A block is told as delivered only when its copy brought commits to the
// plan branch, which git says: one whose only step was skipped, in whose
// copy nothing was committed, is done and merged, and delivered nothing. A
// block one of whose steps was skipped and another committed is told, once.
func TestBlockThatBroughtNothingIsNotToldAsDelivered(t *testing.T) {
	f := newStepFixture(t)
	// 1 Empty, 2 Build, 3 Half, 4 Kept, 5 Dropped, 6 After.
	planID := f.launch(t, []plans.StepInput{
		{Title: "Empty", Workspace: true, Steps: []plans.StepInput{{Title: "Build"}}},
		{Title: "Half", Workspace: true, Steps: []plans.StepInput{{Title: "Kept"}, {Title: "Dropped"}}},
		{Title: "After"},
	}).Plan.ID
	planWT := f.get(t, planID).Plan.Run.Worktrees[0].Path
	head := gitT(t, planWT, "rev-parse", "HEAD")
	skip := func(number int64) {
		t.Helper()
		agent := f.agent(t, number)
		if _, _, err := f.runs.SkipStep(planID, fmt.Sprint(number)); err != nil {
			t.Fatal(err)
		}
		f.exit(t, agent.ID, provider.PrintExit{Failure: provider.FailureCancelled})
	}

	skip(2)
	if got := f.statuses(t, planID); !strings.HasPrefix(got, "1 done, 2 skipped, 3 running, 4 running, ") {
		t.Fatalf("after the only step of a block was skipped: %s", got)
	}
	if news := deliveredNews(f.sent()); len(news) != 0 {
		t.Errorf("a block that brought nothing to the plan branch was told as delivered: %q", news)
	}
	if got := gitT(t, planWT, "rev-parse", "HEAD"); got != head {
		t.Errorf("the plan branch moved for a block that brought nothing: %s, was %s", got[:12], head[:12])
	}

	f.do(t, 4, "kept.txt")
	skip(5)
	if got := f.statuses(t, planID); !strings.HasPrefix(got, "1 done, 2 skipped, 3 done, 4 done, 5 skipped, 6 running") {
		t.Fatalf("after a block with a step done and one skipped: %s", got)
	}
	if got := deliveredBlocks(t, deliveredNews(f.sent())); !slices.Equal(got, []string{"#3 «Half»"}) {
		t.Errorf("a block that brought commits to the plan branch: told as delivered %q, want it once", got)
	}
	if !exists(filepath.Join(planWT, "kept.txt")) {
		t.Error("the block's work is not in the plan's worktree")
	}
}

// A block whose steps changed nothing is not told as delivered for having
// taken in the plan branch: the plan branch is brought into its copy with
// no commit made, whatever the user's repository says of fast-forwards
// (merge.ff). A merge commit there would be one the plan branch lacks, and
// the block would count as having delivered it.
func TestBlockThatOnlyTookInThePlanBranchIsNotToldAsDelivered(t *testing.T) {
	for _, ff := range []string{"", "false"} {
		t.Run("merge.ff="+ff, func(t *testing.T) {
			f := newStepFixture(t)
			if ff != "" {
				gitT(t, f.root, "config", "merge.ff", ff)
			}
			// 1 Par, 2 A, 3 A1, 4 B, 5 B1, 6 B2, 7 After.
			planID := f.launch(t, []plans.StepInput{
				{Title: "Par", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
					{Title: "A", Workspace: true, Steps: []plans.StepInput{{Title: "A1"}}},
					{Title: "B", Workspace: true, Steps: []plans.StepInput{{Title: "B1"}, {Title: "B2"}}},
				}},
				{Title: "After"},
			}).Plan.ID
			// A is delivered, and the plan branch moves; B1 changes nothing,
			// and B2 starts with the plan branch brought into B's copy.
			f.do(t, 3, "a.txt")
			f.closes(t, 5)
			run := f.get(t, planID).Plan.Run
			lane := f.agent(t, 6).Dir
			if !exists(filepath.Join(lane, "a.txt")) {
				t.Fatal("the plan branch was not brought into the copy of the block")
			}
			if got, want := gitT(t, lane, "rev-parse", "HEAD"), gitT(t, f.root, "rev-parse", run.Branch); got != want {
				t.Errorf("the copy of a block with no commit of its own is at %s, not at the plan branch (%s): a commit was made to take it in", got[:12], want[:12])
			}
			f.closes(t, 6)
			if got := deliveredBlocks(t, deliveredNews(f.sent())); !slices.Equal(got, []string{"#2 «A»"}) {
				t.Errorf("told as delivered: %q, want the block that brought work alone (%s)", got, f.statuses(t, planID))
			}
		})
	}
}

// copiesOfGoneSteps is a launched plan with working copies made for steps
// that then left it: its planner, a checkpoint, added a step with a copy
// of its own that holds another, and a parallel step with two steps that
// have theirs; its owner retouched the held one and one of the parallel
// ones, which makes their copies, removed the other parallel one itself,
// and gave the first back to the planner by removing the step it had kept
// it for, so the planner's fresh agent takes it out. It returns the plan,
// working on its planner's step again, and the lanes of the two steps that
// are gone, which stay in the plan's run: 1 Plan, 5 Par, 7 C, 2 After.
func copiesOfGoneSteps(t *testing.T) (f *stepFixture, planID string, gone []koewire.PlanLane) {
	t.Helper()
	f = newStepFixture(t)
	yes := true
	planID = f.launch(t, []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "After"}}).Plan.ID
	if err := f.adds(t, 1, "", "", plans.StepInput{Title: "A", Workspace: true, Steps: []plans.StepInput{{Title: "A1"}}},
		plans.StepInput{Title: "Par", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{{Title: "B", Workspace: true}, {Title: "C", Workspace: true}}}); err != nil {
		t.Fatal(err)
	}
	f.closes(t, 1)
	for _, title := range []string{"A1", "C"} {
		if _, _, err := f.svc.UpdateStep(f.user, planID, title, plans.StepChanges{Brief: ptrTo("Owner.")}); err != nil {
			t.Fatal(err)
		}
		f.runs.Wait()
	}
	for _, title := range []string{"B", "A1"} {
		if _, _, _, err := f.svc.RemoveStep(f.user, planID, title); err != nil {
			t.Fatal(err)
		}
		f.runs.Wait()
	}
	f.answer(t, planID, "1", "Again.")
	rec := f.get(t, planID)
	for _, l := range rec.Plan.Run.Lanes {
		if rec.Step(l.ComponentID) == nil {
			gone = append(gone, l)
		}
	}
	// What this is about: the copies of the steps that left the plan stay
	// with it until its workspace goes.
	if got := f.titles(t, planID); got != "1 Plan, 5 Par, 7 C, 2 After" || len(gone) != 2 {
		t.Fatalf("the plan is %s, with %d copies of steps that are gone: %s", got, len(gone), mustJSON(t, rec.Plan.Run.Lanes))
	}
	for _, l := range gone {
		if !isDir(l.Path) || !plans.GitBranchExists(l.Branch, f.root) {
			t.Fatalf("the copy of a step that left the plan is not there: %s", mustJSON(t, l))
		}
	}
	return f, planID, gone
}

// The working copies of steps that left a launched plan, taken out by its
// owner or by the planner they were given back to, deliver nothing and
// stay in the plan's run. Integrating the plan does not take them for work
// left undelivered: they go with the rest of its workspace, branches
// included, and nothing is set aside.
func TestIntegrateWithTheCopiesOfStepsThatLeftThePlan(t *testing.T) {
	f, planID, _ := copiesOfGoneSteps(t)
	f.closes(t, 1)
	f.answer(t, planID, "1", "")
	f.do(t, 7, "c.txt")
	f.do(t, 2, "after.txt")
	rec := f.completed(t, planID)
	// No review covers the plan: whoever integrates it accepts that.
	merged, err := f.runs.IntegrateAs(planID, f.user, true)
	f.integrated(t, rec.Plan.Run, merged, err, "c.txt", "after.txt")
}

// An aborted plan keeps its workspace for the user to look at, the copies
// of the steps that left it too; archiving it removes them with the rest.
func TestArchiveRemovesTheCopiesOfStepsThatLeftThePlan(t *testing.T) {
	f, planID, gone := copiesOfGoneSteps(t)
	aborted, err := f.runs.Abort(planID)
	if err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	for _, l := range gone {
		if !isDir(l.Path) || !plans.GitBranchExists(l.Branch, f.root) {
			t.Fatalf("aborting the plan took the copy of a step that left it: %s", mustJSON(t, l))
		}
	}
	if _, err := f.svc.Archive(f.user, planID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	f.workspaceGone(t, aborted.Plan.Run)
}
