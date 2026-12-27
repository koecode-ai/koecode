// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The step planner on a temporary repository with the fake runner: the
// plans made of steps run from their launch to their end.

type stepFixture struct {
	*buildFixture
	box     *inbox
	notices *plans.Notices
}

// sent are the notices the plan's owner got since the last call.
func (f *stepFixture) sent() []delivered {
	f.notices.Flush()
	return f.box.take()
}

// newStepFixture is a build fixture whose project is a repository, with
// the notices of the plan's owner (the session "s") recorded.
func newStepFixture(t *testing.T) *stepFixture {
	t.Helper()
	return newStepFixtureWith(t, nil)
}

// newStepFixtureWith is newStepFixture with more set on its run service's
// configuration.
func newStepFixtureWith(t *testing.T, more func(*plans.RunConfig)) *stepFixture {
	t.Helper()
	f := &stepFixture{box: newInbox()}
	f.buildFixture = newBuildFixtureWith(t, plans.Settings{AgentsPerProject: 6, AgentsTotal: 6}, func(cfg *plans.RunConfig) {
		f.notices = manual(f.box, cfg.Now)
		cfg.Notices = f.notices
		cfg.SessionProject = func(id string) (string, bool) { return projA, id == "s" }
		if more != nil {
			more(cfg)
		}
	})
	newRepo(t, f.root)
	return f
}

// launch creates a plan of steps and starts it.
func (f *stepFixture) launch(t *testing.T, steps []plans.StepInput) plans.Record {
	t.Helper()
	return f.start(t, f.stepPlan(t, steps).Plan.ID)
}

// told is what the stop of the step s of the plan tells the plan's owner
// through the tools, with how it is answered ("" when it is not stopped):
// what plan_status, get_plan and the notice of the stop say of it. What a
// client is sent of the stop is its text (stopIs).
func (f *stepFixture) told(t *testing.T, planID string, s koewire.PlanStep) string {
	t.Helper()
	rec := f.get(t, planID)
	return plans.StopTold(&rec, rec.Step(s.ID))
}

// stopIs checks what a client is sent of the stop of the step s: the code
// of the catalogue with those arguments, each a string or a whole number,
// in an English that names no tool an agent answers it with (sentIs).
func stopIs(t *testing.T, s koewire.PlanStep, code string, args map[string]any) {
	t.Helper()
	if s.Stop == nil {
		t.Fatalf("the step is not stopped: a client is not sent %s", code)
	}
	sentIs(t, "the stop", s.Stop.Text, code, args)
}

// A plan of three steps in a row, the second with parallel branches, runs
// to its end in order: a step starts when the one before it is done, the
// branches run at once each in its own working copy, a step that depends
// on another branch waits for it and finds its work, every agent gets what
// the steps it waited for left, and the user's checkout is never touched.
func TestStepPlanRunsInOrder(t *testing.T) {
	f := newStepFixture(t)
	head := gitT(t, f.root, "rev-parse", "HEAD")
	rec := f.launch(t, []plans.StepInput{
		{Title: "Analysis", Brief: "Read the code."},
		{Title: "Build", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
			{Title: "Engine", Workspace: true, Steps: []plans.StepInput{
				{Title: "Protocol", Brief: "Add the method."},
				{Title: "Server", Brief: "Serve it."},
			}},
			{Title: "Apps", Workspace: true, Brief: "Show it."},
			{Title: "Docs", Workspace: true, DependsOn: []string{"Engine"}, Brief: "Write it up."},
		}},
		{Title: "Wrap-up", Brief: "Close the work."},
	})
	planID, run := rec.Plan.ID, rec.Plan.Run
	if rec.Plan.Status != koewire.PlanStatusRunning || len(run.Worktrees) != 1 || len(run.Lanes) != 3 {
		t.Fatalf("launched: status %s, worktrees %d, lanes %d", rec.Plan.Status, len(run.Worktrees), len(run.Lanes))
	}
	planWT := run.Worktrees[0].Path
	if note := plans.LaunchNote(); !strings.Contains(note, "when a step stops and waits for you (answer_step or skip_step)") || strings.Contains(note, "task") {
		t.Errorf("what the launcher of a plan of steps is told: %s", note)
	}
	// 1 Analysis, 2 Build, 3 Engine, 4 Protocol, 5 Server, 6 Apps, 7 Docs, 8 Wrap-up.
	if got := f.working(); !slices.Equal(got, []int64{1}) {
		t.Fatalf("at the start: %v", got)
	}
	analysis := f.agent(t, 1)
	if analysis.Dir != planWT || analysis.Role != "worker" {
		t.Errorf("the first step works in %s as %s, want the plan's worktree %s as worker", analysis.Dir, analysis.Role, planWT)
	}
	if !strings.Contains(analysis.Prompt, "Read the code.") || !slices.Contains(analysis.AllowedTools, "mcp__koecode__finish_step") {
		t.Errorf("the agent's brief or tools:\n%s\n%v", analysis.Prompt, analysis.AllowedTools)
	}
	f.do(t, 1, "analysis.txt")
	if got := f.working(); !slices.Equal(got, []int64{4, 6}) {
		t.Fatalf("after the analysis: %v (%s)", got, f.statuses(t, planID))
	}
	protocol, apps := f.agent(t, 4), f.agent(t, 6)
	if protocol.Dir == apps.Dir || protocol.Dir == planWT || apps.Dir == planWT {
		t.Errorf("the branches work in %s and %s, the plan in %s: each must have its own copy", protocol.Dir, apps.Dir, planWT)
	}
	for _, j := range []provider.PrintJob{protocol, apps} {
		if !exists(filepath.Join(j.Dir, "analysis.txt")) {
			t.Errorf("%s starts without the analysis's work", j.Name)
		}
		if !strings.Contains(j.Prompt, "what step 1 leaves") {
			t.Errorf("%s was not given the handoff of the step before its branch:\n%s", j.Name, j.Prompt)
		}
	}
	f.do(t, 6, "apps.txt")
	if !exists(filepath.Join(planWT, "apps.txt")) {
		t.Error("the finished branch was not merged into the plan branch")
	}
	// Docs waits for the engine, which is not done.
	if got := f.working(); !slices.Equal(got, []int64{4}) {
		t.Fatalf("with the apps done: %v (%s)", got, f.statuses(t, planID))
	}
	f.do(t, 4, "protocol.txt")
	server := f.agent(t, 5)
	if server.Dir != protocol.Dir {
		t.Errorf("the second step of the branch works in %s, want its branch's copy %s", server.Dir, protocol.Dir)
	}
	if !strings.Contains(server.Prompt, "what step 4 leaves") || strings.Contains(server.Prompt, "what step 6 leaves") {
		t.Errorf("the step gets the handoff of the one before it, not another branch's:\n%s", server.Prompt)
	}
	if exists(filepath.Join(planWT, "protocol.txt")) {
		t.Error("a branch was merged before it was done")
	}
	f.do(t, 5, "server.txt")
	if got := f.working(); !slices.Equal(got, []int64{7}) {
		t.Fatalf("with the engine done: %v (%s)", got, f.statuses(t, planID))
	}
	docs := f.agent(t, 7)
	for _, file := range []string{"protocol.txt", "server.txt", "apps.txt"} {
		if !exists(filepath.Join(docs.Dir, file)) {
			t.Errorf("the step that depends on the engine starts without %s", file)
		}
	}
	if !strings.Contains(docs.Prompt, "what step 5 leaves") {
		t.Errorf("the step was not given the handoffs of the branch it depends on:\n%s", docs.Prompt)
	}
	f.do(t, 7, "docs.txt")
	wrap := f.agent(t, 8)
	if wrap.Dir != planWT {
		t.Errorf("the last step works in %s, want the plan's worktree", wrap.Dir)
	}
	f.do(t, 8, "wrap.txt")

	got := f.get(t, planID)
	if got.Plan.Status != koewire.PlanStatusCompleted || len(f.running()) != 0 {
		t.Fatalf("at the end: %s, working %v (%s)", got.Plan.Status, f.working(), f.statuses(t, planID))
	}
	if st := f.statuses(t, planID); strings.Contains(st, "running") || strings.Contains(st, "ready") || strings.Contains(st, "pending") {
		t.Errorf("steps at the end: %s", st)
	}
	// The two branches start at once, in any order.
	var order []string
	for _, j := range f.runner.launched {
		order = append(order, j.Name)
	}
	slices.Sort(order[1:3])
	if want := "Step #1, Step #4, Step #6, Step #5, Step #7, Step #8"; strings.Join(order, ", ") != want {
		t.Errorf("order of the agents: %s, want %s", strings.Join(order, ", "), want)
	}
	for _, file := range []string{"analysis.txt", "protocol.txt", "server.txt", "apps.txt", "docs.txt", "wrap.txt"} {
		if !exists(filepath.Join(planWT, file)) {
			t.Errorf("the plan branch lacks %s", file)
		}
		if exists(filepath.Join(f.root, file)) {
			t.Errorf("%s reached the user's checkout", file)
		}
	}
	if gitT(t, planWT, "status", "--porcelain") != "" {
		t.Error("the plan's worktree is left with uncommitted work")
	}
	if now := gitT(t, f.root, "rev-parse", "HEAD"); now != head || gitT(t, f.root, "status", "--porcelain") != "" ||
		gitT(t, f.root, "rev-parse", "--abbrev-ref", "HEAD") != "main" {
		t.Errorf("the user's checkout changed: HEAD %s (was %s), status %q", now, head, gitT(t, f.root, "status", "--porcelain"))
	}
	// plan_status counts the steps an agent does (6); the summary, every
	// step of the tree (8).
	sum := plans.Summary(&got)
	if sum.StepCount == nil || *sum.StepCount != 8 || sum.DoneStepCount == nil || *sum.DoneStepCount != 8 {
		t.Errorf("summary: %s", mustJSON(t, sum))
	}
	if s := f.step(t, planID, 4); s.Handoff == nil || s.EndCommit == nil || s.StartCommit == nil || s.FinishedAt == nil {
		t.Errorf("a done step keeps its handoff and its commits: %s", mustJSON(t, s))
	}
	if !slices.Contains(f.eventKinds(), plans.RunFinished) {
		t.Errorf("no event of the plan's end: %v", f.eventKinds())
	}
	if line := plans.StatusLine(&got, "Alpha", "s"); !strings.Contains(line, "6/6 steps done or skipped") {
		t.Errorf("status line: %s", line)
	}
}

// An agent that ends without closing its step is launched again once; the
// second time the step stops and its owner hears of it. Answering it lets
// it try again.
func TestStepCutOffRelaunchedOnce(t *testing.T) {
	var deleting atomic.Bool
	f := newStepFixtureWith(t, func(cfg *plans.RunConfig) {
		lookup := cfg.SessionProject
		cfg.SessionProject = func(id string) (string, bool) {
			if id == "deleted" {
				return projA, !deleting.Swap(true)
			}
			return lookup(id)
		}
	})
	rec := f.launch(t, []plans.StepInput{{Title: "Only", Brief: "Do it."}, {Title: "After"}})
	planID := rec.Plan.ID
	first := f.agent(t, 1)
	if strings.Contains(first.Prompt, "not the first agent") {
		t.Errorf("the first agent is told it is not:\n%s", first.Prompt)
	}
	write(t, filepath.Join(first.Dir, "half.txt"), "half\n")
	f.exit(t, first.ID, provider.PrintExit{Failure: "the time limit was reached"})
	second := f.agent(t, 1)
	if second.ID == first.ID || len(f.runner.launched) != 2 {
		t.Fatalf("after the first cut-off: %d agents launched", len(f.runner.launched))
	}
	if !strings.Contains(second.Prompt, "not the first agent") || !exists(filepath.Join(second.Dir, "half.txt")) {
		t.Errorf("the relaunched agent is not told, or lost what the first left:\n%s", second.Prompt)
	}
	if s := f.step(t, planID, 1); s.Relaunched == nil || !*s.Relaunched || s.Stop != nil {
		t.Errorf("after the first cut-off: %s", mustJSON(t, s))
	}
	if !slices.Contains(f.eventKinds(), plans.RunStepRelaunched) || slices.Contains(f.eventKinds(), plans.RunBlocked) {
		t.Errorf("events after the first cut-off: %v", f.eventKinds())
	}
	if len(f.sent()) != 0 {
		t.Error("a relaunch reached the plan's owner")
	}

	f.exit(t, second.ID, provider.PrintExit{Failure: "the time limit was reached"})
	if len(f.running()) != 0 || len(f.runner.launched) != 2 {
		t.Fatalf("after the second cut-off: %d agents launched, working %v", len(f.runner.launched), f.working())
	}
	s := f.step(t, planID, 1)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonCutOff || !strings.Contains(f.told(t, planID, s), "the time limit was reached") {
		t.Fatalf("after the second cut-off: %s", mustJSON(t, s))
	}
	// A client is sent the agent's own failure as the last one's reason.
	stopIs(t, s, texts.CodePlanStopCutOff, nil)
	if last, _ := texttest.Text(s.Stop.Text, "reason"); last.Code != texts.CodePlanAgentFailure || last.Text != "the time limit was reached" {
		t.Errorf("the last cut-off a client is sent: %s", mustJSON(t, s.Stop))
	}
	got := f.get(t, planID)
	if got.Plan.Status != koewire.PlanStatusNeedsAttention {
		t.Errorf("status %s, want needs_attention", got.Plan.Status)
	}
	if ev := f.lastEvent(); ev.Kind != plans.RunFinished || ev.Status != koewire.PlanStatusNeedsAttention {
		t.Errorf("last event: %+v", ev)
	}
	// Its owner hears of it by the notices of any plan, and it is one of
	// the plan's needs and of what plan_status shows.
	notices := f.sent()
	if len(notices) == 0 || notices[0].session != "s" || !strings.Contains(notices[0].digest.Text, "STOPPED (its agent was cut off twice)") ||
		!strings.Contains(notices[0].digest.Text, "answer_step") {
		t.Errorf("the owner's notice: %+v", notices)
	}
	needs := f.runs.Needs(&got)
	if len(needs.Needs) != 1 || needs.Needs[0].Kind != plans.NeedStepStopped || needs.Needs[0].WorkStepID != s.ID {
		t.Errorf("needs: %+v", needs.Needs)
	}
	// The session disappears between resolving the owner and routing its need.
	run := *got.Plan.Run
	run.StartedBy = ptr("deleted")
	orphan := got
	orphan.Plan.Run = &run
	if n := f.runs.Needs(&orphan).Needs; len(n) != 1 || n[0].Responsible != plans.KoeOwner {
		t.Errorf("need after session deletion: %+v", n)
	}
	report := plans.StatusReport(&got, plans.StatusInput{})
	for _, want := range []string{"Steps (2, those an agent does): 1 stopped, 1 pending.", "Stopped (answer_step or skip_step):", "#1 «Only» (its agent was cut off twice)"} {
		if !strings.Contains(report, want) {
			t.Errorf("plan_status lacks %q:\n%s", want, report)
		}
	}

	// Answered without a text, it is tried again, with a relaunch to spend.
	if _, _, err := f.runs.AnswerStep(planID, "1", ""); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	third := f.agent(t, 1)
	if s := f.step(t, planID, 1); s.Stop != nil || s.Relaunched != nil {
		t.Errorf("after the answer: %s", mustJSON(t, s))
	}
	if f.get(t, planID).Plan.Status != koewire.PlanStatusRunning {
		t.Error("the answered plan is not running")
	}
	f.exit(t, third.ID, provider.PrintExit{Failure: "cut"})
	if len(f.running()) != 1 {
		t.Errorf("the answered step has no relaunch: working %v", f.working())
	}
}

// A step is not closed without its whole handoff, and an agent closes its
// step once.
func TestStepNeedsItsHandoff(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{{Title: "First"}, {Title: "Second"}})
	planID := rec.Plan.ID
	for _, lack := range []string{"done", "deviations", "doubts", "next"} {
		rep := handoff("first")
		switch lack {
		case "done":
			rep.Handoff.Done = " "
		case "deviations":
			rep.Handoff.Deviations = ""
		case "doubts":
			rep.Handoff.Doubts = ""
		case "next":
			rep.Handoff.Next = "\n"
		}
		err := f.finish(t, 1, rep)
		if err == nil || !strings.Contains(err.Error(), "its handoff lacks `"+lack+"`") {
			t.Errorf("a handoff without %s: %v", lack, err)
		}
	}
	if err := f.finish(t, 1, plans.StepReport{Outcome: "finished"}); err == nil {
		t.Error("an unknown outcome was taken")
	}
	if err := f.finish(t, 1, plans.StepReport{Outcome: plans.StepQuestion}); err == nil {
		t.Error("a question without its text was taken")
	}
	if s := f.step(t, planID, 1); s.Handoff != nil || s.Stop != nil || s.FinishedAt != nil {
		t.Fatalf("a refused report changed the step: %s", mustJSON(t, s))
	}
	// The whole handoff closes it; the agent still runs, so the step is
	// not done yet and nothing else starts.
	if err := f.finish(t, 1, handoff("first")); err != nil {
		t.Fatal(err)
	}
	if got := f.working(); !slices.Equal(got, []int64{1}) {
		t.Errorf("before the agent ends: %v", got)
	}
	if err := f.runs.FinishStep(plans.AgentJob{ID: f.agent(t, 1).ID}, handoff("again")); err == nil {
		t.Error("a second report of the same agent was taken")
	}
	f.exit(t, f.agent(t, 1).ID, provider.PrintExit{})
	s := f.step(t, planID, 1)
	if s.FinishedAt == nil || s.Handoff == nil || s.Handoff.Done != "first did its part" || s.Handoff.Next != "what first leaves" {
		t.Fatalf("the closed step: %s", mustJSON(t, s))
	}
	next := f.agent(t, 2)
	for _, want := range []string{"#1 «First»", "What it did: first did its part", "Where it left its brief: none",
		"What it is not sure of: none", "What you must know: what first leaves"} {
		if !strings.Contains(next.Prompt, want) {
			t.Errorf("the next step's brief lacks %q:\n%s", want, next.Prompt)
		}
	}
	// A handoff travels in plan.step, not in the list of the plan.
	board := plans.Board(new(f.get(t, planID)))
	if board.Steps[0].Handoff != nil {
		t.Error("the list of steps carries a handoff")
	}
	if full, ok := plans.BoardStep(new(f.get(t, planID)), s.ID); !ok || full.Handoff == nil {
		t.Error("plan.step lacks the handoff")
	}
}

// What a step's agent asks, or says it cannot do, has a limit, the one of
// each part of a handoff: past it the report is refused and the agent says
// it in fewer words, so a stop tells its two readers what the agent said
// and never a cut of it. At the limit it is taken whole.
func TestAStepsQuestionHasALimit(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{{Title: "Ask"}})
	planID := rec.Plan.ID
	whole := strings.Repeat("ñ", plans.MaxSaid)
	for _, outcome := range []plans.StepOutcome{plans.StepQuestion, plans.StepCannot} {
		err := f.finish(t, 1, plans.StepReport{Outcome: outcome, Reason: whole + "ñ"})
		wantErr(t, err, koewire.RPCErrorCodeInvalidParams, fmt.Sprintf("`reason` is longer than %d characters: say it in fewer", plans.MaxSaid))
		if s := f.step(t, planID, 1); s.Stop != nil {
			t.Fatalf("a refused report stopped the step: %s", mustJSON(t, s))
		}
	}
	if err := f.finish(t, 1, plans.StepReport{Outcome: plans.StepQuestion, Reason: whole}); err != nil {
		t.Fatal(err)
	}
	s := f.step(t, planID, 1)
	if s.Stop == nil || f.told(t, planID, s) != whole {
		t.Fatalf("a question of as many characters as the limit is not told whole to its owner")
	}
	stopIs(t, s, texts.CodePlanStopQuestion, map[string]any{"question": whole})
}

// A step's question stops it and reaches its owner; the steps after it
// wait. The answer goes to a fresh agent, and a skipped step lets the
// steps that waited for it carry on, with what it left set aside.
func TestStepQuestionAnswerAndSkip(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{{Title: "Ask"}, {Title: "Given up"}, {Title: "Last"}})
	planID := rec.Plan.ID
	asker := f.agent(t, 1)
	if err := f.finish(t, 1, plans.StepReport{Outcome: plans.StepQuestion, Reason: "Which database?"}); err != nil {
		t.Fatal(err)
	}
	s := f.step(t, planID, 1)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonQuestion || f.told(t, planID, s) != "Which database?" {
		t.Fatalf("the asking step: %s", mustJSON(t, s))
	}
	// A client is sent the agent's words as they are, and shows them so.
	stopIs(t, s, texts.CodePlanStopQuestion, map[string]any{"question": "Which database?"})
	if s.Stop.Text.Text != "Which database?" {
		t.Errorf("the question a client shows: %q", s.Stop.Text.Text)
	}
	if ev := f.lastEvent(); ev.Kind != plans.RunBlocked || ev.WorkStepID != s.ID || ev.Question != "Which database?" {
		t.Errorf("the event of the question: %+v", ev)
	}
	f.exit(t, asker.ID, provider.PrintExit{})
	if len(f.running()) != 0 || f.get(t, planID).Plan.Status != koewire.PlanStatusNeedsAttention {
		t.Fatalf("with the question pending: working %v, %s", f.working(), f.get(t, planID).Plan.Status)
	}
	if st := f.statuses(t, planID); st != "1 stopped, 2 pending, 3 pending" {
		t.Errorf("statuses: %s", st)
	}
	notices := f.sent()
	if len(notices) == 0 || notices[0].session != "s" || !strings.Contains(notices[0].digest.Text, "Which database?") ||
		!strings.Contains(notices[0].digest.Text, "STOPPED (its agent asks)") {
		t.Errorf("the owner's notice: %+v", notices)
	}

	// Only a stopped step is answered.
	_, _, err := f.runs.AnswerStep(planID, "2", "x")
	wantErr(t, err, koewire.RPCErrorCodeConflict, "step #2 «Given up» is not stopped: there is nothing to answer")
	wantDetail(t, err, texts.CodePlanErrorStepNotStopped, map[string]any{"number": 2, "title": "Given up"})
	if _, step, err := f.runs.AnswerStep(planID, "Ask", "Postgres."); err != nil || step == nil || step.Stop != nil {
		t.Fatalf("the answer: %v %v", step, err)
	}
	f.runs.Wait()
	answered := f.agent(t, 1)
	if answered.ID == asker.ID {
		t.Fatal("the answer went to no fresh agent")
	}
	for _, want := range []string{"This step stopped before with: Which database?", "The plan's owner answered (follow it):\nPostgres."} {
		if !strings.Contains(answered.Prompt, want) {
			t.Errorf("the answered agent's brief lacks %q:\n%s", want, answered.Prompt)
		}
	}
	if f.get(t, planID).Plan.Status != koewire.PlanStatusRunning {
		t.Error("the answered plan is not running")
	}
	f.do(t, 1, "ask.txt")

	// The second step is skipped while its agent works.
	given := f.agent(t, 2)
	write(t, filepath.Join(given.Dir, "leftover.txt"), "left\n")
	if _, step, err := f.runs.SkipStep(planID, "2"); err != nil || step == nil || step.SkippedAt == nil {
		t.Fatalf("the skip: %v %v", step, err)
	}
	f.runs.Wait()
	if !slices.Contains(f.runner.cancelled, given.ID) {
		t.Error("the skipped step's agent was not stopped")
	}
	// Nothing starts in its copy until its agent is gone and what it left
	// is set aside.
	if got := f.working(); !slices.Equal(got, []int64{2}) {
		t.Errorf("before the skipped agent ends: %v", got)
	}
	if err := f.runs.FinishStep(plans.AgentJob{ID: given.ID}, handoff("late")); err == nil {
		t.Error("a late report of a skipped step was taken")
	}
	f.exit(t, given.ID, provider.PrintExit{Failure: provider.FailureCancelled})
	if exists(filepath.Join(given.Dir, "leftover.txt")) {
		t.Error("what the skipped step left is still in the working copy")
	}
	if refs := gitT(t, given.Dir, "for-each-ref", "refs/koecode/"); !strings.Contains(refs, "/step-2") {
		t.Errorf("what the skipped step left was not kept on a ref: %q", refs)
	}
	last := f.agent(t, 3)
	if !strings.Contains(last.Prompt, "#2 «Given up»: SKIPPED by the plan's owner") || !strings.Contains(last.Prompt, "what step 1 leaves") {
		t.Errorf("the step after a skipped one is not told:\n%s", last.Prompt)
	}
	_, _, err = f.runs.SkipStep(planID, "2")
	wantErr(t, err, koewire.RPCErrorCodeConflict, "step #2 «Given up» is already skipped")
	wantDetail(t, err, texts.CodePlanErrorStepAlreadySkipped, map[string]any{"number": 2, "title": "Given up"})
	f.do(t, 3, "last.txt")
	got := f.get(t, planID)
	if got.Plan.Status != koewire.PlanStatusCompleted || f.statuses(t, planID) != "1 done, 2 skipped, 3 done" {
		t.Errorf("at the end: %s (%s)", got.Plan.Status, f.statuses(t, planID))
	}
	if sum := plans.Summary(&got); *sum.DoneStepCount != 3 {
		t.Errorf("summary: %s", mustJSON(t, sum))
	}
}

// A step that cannot be done stops with its reason; a checkpoint stops
// when it is finished and goes on once accepted; skipping a step that
// holds others skips those that are not done.
func TestStepCannotCheckpointAndSkippedBranch(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{
		{Title: "Gate", Checkpoint: new(true)},
		{Title: "Block", Steps: []plans.StepInput{{Title: "One"}, {Title: "Two"}, {Title: "Three"}}},
		{Title: "End"},
	})
	planID := rec.Plan.ID
	f.do(t, 1, "gate.txt")
	gate := f.step(t, planID, 1)
	if gate.Stop == nil || gate.Stop.Reason != koewire.PlanStopReasonApproval || gate.FinishedAt != nil || gate.EndCommit == nil {
		t.Fatalf("the finished checkpoint: %s", mustJSON(t, gate))
	}
	if len(f.running()) != 0 {
		t.Fatalf("the plan went past a checkpoint: %v", f.working())
	}
	if _, _, err := f.runs.AnswerStep(planID, "1", ""); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if gate = f.step(t, planID, 1); gate.FinishedAt == nil || gate.Stop != nil || len(f.runner.launched) != 2 {
		t.Fatalf("the accepted checkpoint: %s, %d agents", mustJSON(t, gate), len(f.runner.launched))
	}
	// 2 Block, 3 One, 4 Two, 5 Three, 6 End.
	f.do(t, 3, "one.txt")
	two := f.agent(t, 4)
	if err := f.finish(t, 4, plans.StepReport{Outcome: plans.StepCannot, Reason: "The API it needs does not exist."}); err != nil {
		t.Fatal(err)
	}
	f.exit(t, two.ID, provider.PrintExit{})
	if s := f.step(t, planID, 4); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonCannot {
		t.Fatalf("the step that cannot be done: %s", mustJSON(t, s))
	}
	if st := f.statuses(t, planID); st != "1 done, 2 stopped, 3 done, 4 stopped, 5 pending, 6 pending" {
		t.Errorf("statuses: %s", st)
	}
	// plan_status counts the steps an agent does: one stop, not the block
	// that holds it too.
	stopped := f.get(t, planID)
	if report := plans.StatusReport(&stopped, plans.StatusInput{}); !strings.Contains(report, "Steps (5, those an agent does): 2 done, 1 stopped, 2 pending.") {
		t.Errorf("plan_status with a stop inside a block:\n%s", report)
	}
	if line := plans.StatusLine(&stopped, "Alpha", "s"); !strings.Contains(line, "2/5 steps done or skipped, 0 running, 1 stopped") {
		t.Errorf("status line with a stop inside a block: %s", line)
	}
	// The stop is of the step inside the block, not the block's.
	_, _, err := f.runs.AnswerStep(planID, "Block", "x")
	wantErr(t, err, koewire.RPCErrorCodeConflict, "step #2 «Block» is not stopped: there is nothing to answer")
	if _, _, err := f.runs.SkipStep(planID, "Block"); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if st := f.statuses(t, planID); st != "1 done, 2 skipped, 3 done, 4 skipped, 5 skipped, 6 running" {
		t.Errorf("after skipping the block: %s", st)
	}
	end := f.agent(t, 6)
	if !strings.Contains(end.Prompt, "what step 3 leaves") || !strings.Contains(end.Prompt, "#4 «Two»: SKIPPED") {
		t.Errorf("the step after the skipped block:\n%s", end.Prompt)
	}
	f.do(t, 6, "end.txt")
	if got := f.get(t, planID); got.Plan.Status != koewire.PlanStatusCompleted {
		t.Errorf("at the end: %s", got.Plan.Status)
	}
}

// A step done inside a working copy whose step was then skipped: its work
// never reaches the plan branch, and the steps after it are told so, not
// that it is still to be delivered.
func TestStepAfterASkippedCopyIsTold(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{
		{Title: "Block", Workspace: true, Steps: []plans.StepInput{{Title: "One"}, {Title: "Two"}}},
		{Title: "Other", Workspace: true, Steps: []plans.StepInput{{Title: "Three"}, {Title: "Four", DependsOn: []string{"One"}}}},
	})
	planID := rec.Plan.ID
	// 1 Block, 2 One, 3 Two, 4 Other, 5 Three, 6 Four.
	f.do(t, 2, "one.txt")
	if _, _, err := f.runs.SkipStep(planID, "Block"); err != nil {
		t.Fatal(err)
	}
	f.exit(t, f.agent(t, 3).ID, provider.PrintExit{Failure: provider.FailureCancelled})
	three := f.agent(t, 5)
	if exists(filepath.Join(three.Dir, "one.txt")) {
		t.Fatal("the work of a skipped copy reached another one")
	}
	if !strings.Contains(three.Prompt, "What it did: step 2 did its part") || !strings.Contains(three.Prompt, "will not be: it is in another one, whose step the plan's owner skipped") ||
		strings.Contains(three.Prompt, "delivered to the plan branch when the step that holds it is done") {
		t.Errorf("the step after a skipped copy:\n%s", three.Prompt)
	}
}

// Two branches that change the same file: the second cannot be merged, so
// its step stops, and its answer goes to a fresh agent that is handed the
// conflict in its own copy.
func TestStepBranchesInConflict(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{{Title: "Build", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
		{Title: "Left", Workspace: true}, {Title: "Right", Workspace: true},
	}}})
	planID := rec.Plan.ID
	planWT := rec.Plan.Run.Worktrees[0].Path
	left, right := f.agent(t, 2), f.agent(t, 3)
	write(t, filepath.Join(left.Dir, "README.md"), "left\n")
	write(t, filepath.Join(right.Dir, "README.md"), "right\n")
	f.do(t, 2, "left.txt")
	f.do(t, 3, "right.txt")
	s := f.step(t, planID, 3)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonGit || !strings.Contains(f.told(t, planID, s), "README.md") {
		t.Fatalf("the branch in conflict: %s", mustJSON(t, s))
	}
	stopIs(t, s, texts.CodePlanStopMergeConflict, map[string]any{"files": "README.md"})
	if gitT(t, planWT, "status", "--porcelain") != "" || exists(filepath.Join(planWT, "right.txt")) {
		t.Error("the failed merge left the plan's worktree dirty")
	}
	if _, _, err := f.runs.AnswerStep(planID, "3", "Keep both lines."); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	fixer := f.agent(t, 3)
	if fixer.Dir != right.Dir || !strings.Contains(fixer.Prompt, "the merge stopped on conflicts in: README.md") ||
		!strings.Contains(fixer.Prompt, "Keep both lines.") {
		t.Fatalf("the agent that resolves the conflict:\n%s", fixer.Prompt)
	}
	write(t, filepath.Join(fixer.Dir, "README.md"), "left\nright\n")
	gitT(t, fixer.Dir, "add", "-A")
	gitT(t, fixer.Dir, "commit", "-q", "-m", "Merge the plan branch")
	if err := f.finish(t, 3, handoff("fixer")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, fixer.ID, provider.PrintExit{})
	got := f.get(t, planID)
	if got.Plan.Status != koewire.PlanStatusCompleted {
		t.Fatalf("at the end: %s (%s)", got.Plan.Status, f.statuses(t, planID))
	}
	if text, _ := os.ReadFile(filepath.Join(planWT, "README.md")); string(text) != "left\nright\n" || !exists(filepath.Join(planWT, "right.txt")) {
		t.Errorf("the plan branch after the merge: %q", text)
	}
	if gitT(t, f.root, "status", "--porcelain") != "" {
		t.Error("the user's checkout changed")
	}
}

// conflictedLane is a plan whose second branch could not be merged and was
// answered: its fresh agent, in its lane, with the merge of the plan branch
// stopped on README.md.
func conflictedLane(t *testing.T) (f *stepFixture, planID string, fixer provider.PrintJob) {
	t.Helper()
	return conflictedLaneWith(t, true)
}

// conflictedLaneWith is conflictedLane, whose branches also add a file each
// (files) or change nothing but the file in conflict.
func conflictedLaneWith(t *testing.T, files bool) (f *stepFixture, planID string, fixer provider.PrintJob) {
	t.Helper()
	f = newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{{Title: "Build", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
		{Title: "Left", Workspace: true}, {Title: "Right", Workspace: true},
	}}})
	planID = rec.Plan.ID
	for number, side := range map[int64]string{2: "left", 3: "right"} {
		write(t, filepath.Join(f.agent(t, number).Dir, "README.md"), side+"\n")
	}
	for _, number := range []int64{2, 3} {
		if files {
			f.do(t, number, map[int64]string{2: "left.txt", 3: "right.txt"}[number])
			continue
		}
		j := f.agent(t, number)
		if err := f.finish(t, number, handoff(fmt.Sprintf("step %d", number))); err != nil {
			t.Fatal(err)
		}
		f.exit(t, j.ID, provider.PrintExit{})
	}
	if _, _, err := f.runs.AnswerStep(planID, "3", "Keep both lines."); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	fixer = f.agent(t, 3)
	if !strings.Contains(fixer.Prompt, "the merge stopped on conflicts in: README.md") {
		t.Fatalf("the agent is not handed the conflict:\n%s", fixer.Prompt)
	}
	return f, planID, fixer
}

// An agent that resolved the merge of the plan branch and was cut off
// before committing it loses nothing: what it resolved, and the new files
// it had staged, are committed as the merge before its relief starts, which
// is handed no conflict.
func TestStepCutOffKeepsAResolvedMerge(t *testing.T) {
	f, planID, fixer := conflictedLane(t)
	write(t, filepath.Join(fixer.Dir, "README.md"), "left\nright\n")
	write(t, filepath.Join(fixer.Dir, "both.txt"), "new, staged\n")
	gitT(t, fixer.Dir, "add", "-A")
	f.exit(t, fixer.ID, provider.PrintExit{Failure: "the time limit was reached"})

	relief := f.agent(t, 3)
	if relief.ID == fixer.ID || relief.Dir != fixer.Dir {
		t.Fatalf("the relief: %s in %s, want a fresh agent in %s", relief.ID, relief.Dir, fixer.Dir)
	}
	if text, _ := os.ReadFile(filepath.Join(relief.Dir, "README.md")); string(text) != "left\nright\n" {
		t.Errorf("the resolved file was lost: %q", text)
	}
	if !exists(filepath.Join(relief.Dir, "both.txt")) {
		t.Error("the new file staged with the resolution was lost")
	}
	if parents := strings.Fields(gitT(t, relief.Dir, "rev-list", "--parents", "-n", "1", "HEAD")); len(parents) != 3 {
		t.Errorf("the resolved merge was not concluded as a merge: HEAD has %d parents", len(parents)-1)
	}
	if gitT(t, relief.Dir, "status", "--porcelain") != "" {
		t.Errorf("the lane is left dirty: %q", gitT(t, relief.Dir, "status", "--porcelain"))
	}
	if strings.Contains(relief.Prompt, "the merge stopped on conflicts") {
		t.Errorf("the relief is handed a conflict that was resolved:\n%s", relief.Prompt)
	}
	f.do(t, 3, "done.txt")
	got := f.get(t, planID)
	planWT := got.Plan.Run.Worktrees[0].Path
	if got.Plan.Status != koewire.PlanStatusCompleted {
		t.Fatalf("at the end: %s (%s)", got.Plan.Status, f.statuses(t, planID))
	}
	if text, _ := os.ReadFile(filepath.Join(planWT, "README.md")); string(text) != "left\nright\n" || !exists(filepath.Join(planWT, "both.txt")) {
		t.Errorf("the plan branch lacks what was resolved: %q", text)
	}
}

// An agent that resolved the merge keeping its own side, so that no file
// differs from its last commit, and was cut off before committing it: the
// merge is concluded all the same, since its commit is what says the plan
// branch is in. Its relief is handed no conflict, and the lane is delivered
// without meeting the same conflict again.
func TestStepCutOffKeepsAMergeResolvedAsItWas(t *testing.T) {
	f, planID, fixer := resolvedAsItWas(t)
	f.exit(t, fixer.ID, provider.PrintExit{Failure: "the time limit was reached"})

	relief := f.agent(t, 3)
	if strings.Contains(relief.Prompt, "the merge stopped on conflicts") {
		t.Errorf("the relief is handed a conflict that was resolved:\n%s", relief.Prompt)
	}
	mergedAsItWas(t, f, planID, relief.Dir)
	f.do(t, 3, "done.txt")
	deliveredAsItWas(t, f, planID)
}

// The same merge, resolved keeping its own side, by an agent that closes
// its step without committing it: closing the step concludes it, and the
// lane is delivered.
func TestStepClosedConcludesAMergeResolvedAsItWas(t *testing.T) {
	f, planID, fixer := resolvedAsItWas(t)
	if err := f.finish(t, 3, handoff("fixer")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, fixer.ID, provider.PrintExit{})
	mergedAsItWas(t, f, planID, fixer.Dir)
	deliveredAsItWas(t, f, planID)
}

// resolvedAsItWas is a lane whose agent resolved the merge of the plan
// branch keeping its own side and staged it, without committing: no file
// differs from its last commit, and the merge is still in progress.
func resolvedAsItWas(t *testing.T) (f *stepFixture, planID string, fixer provider.PrintJob) {
	t.Helper()
	f, planID, fixer = conflictedLaneWith(t, false)
	write(t, filepath.Join(fixer.Dir, "README.md"), "right\n")
	gitT(t, fixer.Dir, "add", "-A")
	if gitT(t, fixer.Dir, "status", "--porcelain") != "" {
		t.Fatalf("the resolution left something to commit, so the case is not the one under test: %q", gitT(t, fixer.Dir, "status", "--porcelain"))
	}
	return f, planID, fixer
}

// mergedAsItWas checks that the lane at dir concluded the merge of the plan
// branch that its agent resolved keeping its own side: a merge commit, no
// merge left in progress and nothing uncommitted.
func mergedAsItWas(t *testing.T, f *stepFixture, planID, dir string) {
	t.Helper()
	if parents := strings.Fields(gitT(t, dir, "rev-list", "--parents", "-n", "1", "HEAD")); len(parents) != 3 {
		t.Fatalf("the resolved merge was not concluded as a merge: HEAD has %d parents (%s)", len(parents)-1, f.statuses(t, planID))
	}
	if exists(filepath.Join(gitT(t, dir, "rev-parse", "--absolute-git-dir"), "MERGE_HEAD")) || gitT(t, dir, "status", "--porcelain") != "" {
		t.Errorf("the lane is left with a merge in progress or dirty: %q", gitT(t, dir, "status", "--porcelain"))
	}
	if text, _ := os.ReadFile(filepath.Join(dir, "README.md")); string(text) != "right\n" {
		t.Errorf("the lane's side of the file was lost: %q", text)
	}
}

// deliveredAsItWas checks that the plan ended with the lane delivered, with
// the side its agent kept.
func deliveredAsItWas(t *testing.T, f *stepFixture, planID string) {
	t.Helper()
	got := f.get(t, planID)
	if s := f.step(t, planID, 3); got.Plan.Status != koewire.PlanStatusCompleted || s.Stop != nil {
		t.Fatalf("at the end: %s (%s), step 3 %s", got.Plan.Status, f.statuses(t, planID), mustJSON(t, s))
	}
	planWT := got.Plan.Run.Worktrees[0].Path
	if text, _ := os.ReadFile(filepath.Join(planWT, "README.md")); string(text) != "right\n" {
		t.Errorf("the plan branch after the delivery: README.md %q", text)
	}
}

// An agent cut off with the merge still in conflict leaves it as it is:
// nothing is committed over the conflict markers, and its relief is handed
// the same files.
func TestStepCutOffLeavesAConflictedMerge(t *testing.T) {
	f, _, fixer := conflictedLane(t)
	head := gitT(t, fixer.Dir, "rev-parse", "HEAD")
	write(t, filepath.Join(fixer.Dir, "half.txt"), "half\n")
	f.exit(t, fixer.ID, provider.PrintExit{Failure: "the time limit was reached"})

	relief := f.agent(t, 3)
	if !strings.Contains(relief.Prompt, "the merge stopped on conflicts in: README.md") {
		t.Errorf("the relief is not handed the conflict left:\n%s", relief.Prompt)
	}
	if now := gitT(t, relief.Dir, "rev-parse", "HEAD"); now != head {
		t.Errorf("something was committed over a merge in conflict: HEAD %s, was %s", now, head)
	}
	if !exists(filepath.Join(relief.Dir, "half.txt")) || gitT(t, relief.Dir, "diff", "--name-only", "--diff-filter=U") != "README.md" {
		t.Error("the merge in conflict, or what the agent left with it, is gone")
	}
}

func TestStepClosedWithAFailedCommitStops(t *testing.T) {
	f := newStepFixture(t)
	id := f.launch(t, []plans.StepInput{{Title: "Only"}}).Plan.ID
	job := f.agent(t, 1)
	file := filepath.Join(job.Dir, "work.txt")
	write(t, file, "work")
	if err := f.finish(t, 1, handoff("done")); err != nil {
		t.Fatal(err)
	}
	plans.FailGit(t, func(dir string, args []string) bool {
		return len(args) > 0 && args[0] == "commit" && sameDir(dir, job.Dir)
	})
	f.exit(t, job.ID, provider.PrintExit{})
	s := f.step(t, id, 1)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonGit || s.FinishedAt != nil || s.EndCommit != nil || !exists(file) {
		t.Fatalf("step after failed commit: %s", mustJSON(t, s))
	}
}

// An agent that closes its step with the merge still in conflict does not
// get the conflict markers committed: the step stops for its owner, and its
// answer goes to a fresh agent that is handed the same conflict.
func TestStepClosedWithAConflictStops(t *testing.T) {
	f, planID, fixer := conflictedLane(t)
	head := gitT(t, fixer.Dir, "rev-parse", "HEAD")
	if err := f.finish(t, 3, handoff("fixer")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, fixer.ID, provider.PrintExit{})
	s := f.step(t, planID, 3)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonGit || s.FinishedAt != nil || s.EndCommit != nil ||
		!strings.Contains(f.told(t, planID, s), "a merge still in conflict in "+fixer.Dir+": README.md") {
		t.Fatalf("the step closed with a conflict: %s", mustJSON(t, s))
	}
	stopIs(t, s, texts.CodePlanStopMergeUnresolved, map[string]any{"path": fixer.Dir, "files": "README.md"})
	if now := gitT(t, fixer.Dir, "rev-parse", "HEAD"); now != head {
		t.Errorf("the conflict was committed: HEAD %s, was %s", now, head)
	}
	if got := f.get(t, planID); got.Plan.Status != koewire.PlanStatusNeedsAttention || len(f.running()) != 0 {
		t.Errorf("the plan: %s, working %v", got.Plan.Status, f.working())
	}
	// Tried again as it is, it stops the same way: the conflict is still there.
	if _, _, err := f.runs.AnswerStep(planID, "3", ""); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if s := f.step(t, planID, 3); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonGit || gitT(t, fixer.Dir, "rev-parse", "HEAD") != head {
		t.Fatalf("tried again with the conflict still there: %s", mustJSON(t, s))
	}
	if _, _, err := f.runs.AnswerStep(planID, "3", "Keep both lines."); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if again := f.agent(t, 3); again.ID == fixer.ID || !strings.Contains(again.Prompt, "the merge stopped on conflicts in: README.md") {
		t.Errorf("the fresh agent is not handed the conflict:\n%s", again.Prompt)
	}
}

// A step its owner skipped is settled: nothing stops it afterwards. Here
// its agent turns out not to be runnable once the step is already skipped,
// and the plan goes on without asking its owner anything about it.
func TestSkippedStepIsNotStopped(t *testing.T) {
	f := newStepFixture(t)
	planID := f.stepPlan(t, []plans.StepInput{{Title: "Given up"}, {Title: "Next"}}).Plan.ID
	gate, entered := make(chan struct{}), make(chan struct{}, 4)
	f.runner.mu.Lock()
	f.runner.gate, f.runner.entered = gate, entered
	f.runner.fail = fmt.Errorf("spawn: %w", provider.ErrCannotRun)
	f.runner.mu.Unlock()
	if _, err := f.runs.Start(planID, f.user); err != nil {
		t.Fatal(err)
	}
	<-entered // the launch of the first step is in the runner, which will fail it
	f.runner.mu.Lock()
	f.runner.fail = nil
	f.runner.mu.Unlock()
	if _, _, err := f.runs.SkipStep(planID, "1"); err != nil {
		t.Fatal(err)
	}
	close(gate)
	f.runs.Wait()
	s := f.step(t, planID, 1)
	if s.SkippedAt == nil || s.Stop != nil {
		t.Fatalf("the skipped step: %s", mustJSON(t, s))
	}
	got := f.get(t, planID)
	if needs := f.runs.Needs(&got); len(needs.Needs) != 0 || got.Plan.Status != koewire.PlanStatusRunning {
		t.Errorf("the plan asks for a skipped step: %s, needs %+v", got.Plan.Status, needs.Needs)
	}
	if slices.Contains(f.eventKinds(), plans.RunBlocked) {
		t.Errorf("the owner was told of a stop: %v", f.eventKinds())
	}
	if st := f.statuses(t, planID); st != "1 skipped, 2 running" {
		t.Errorf("statuses: %s", st)
	}
}

// The one stop of a skipped step: what it left uncommitted could not be
// set aside. Its copy starts nothing until its owner answers it, which
// tries again.
func TestSkippedStepStopsWhenItsLeftoversStay(t *testing.T) {
	for _, name := range []string{"update-ref", "clean"} {
		t.Run(name, func(t *testing.T) {
			f := newStepFixture(t)
			planID := f.launch(t, []plans.StepInput{{Title: "Given up"}, {Title: "Next"}}).Plan.ID
			given := f.agent(t, 1)
			write(t, filepath.Join(given.Dir, "leftover.txt"), "left\n")
			restore := plans.FailGit(t, func(dir string, args []string) bool { return len(args) > 0 && args[0] == name })
			if _, _, err := f.runs.SkipStep(planID, "1"); err != nil {
				t.Fatal(err)
			}
			f.exit(t, given.ID, provider.PrintExit{Failure: provider.FailureCancelled})
			s := f.step(t, planID, 1)
			if s.SkippedAt == nil || s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonGit || !strings.Contains(f.told(t, planID, s), "could not be set aside") {
				t.Fatalf("the skipped step whose leftovers stay: %s", mustJSON(t, s))
			}
			stopIs(t, s, texts.CodePlanStopLeftoversNotSetAside, map[string]any{"path": given.Dir})
			if len(f.running()) != 0 || !exists(filepath.Join(given.Dir, "leftover.txt")) {
				t.Fatalf("something started in a copy with leftovers: %v", f.working())
			}
			restore()
			if _, _, err := f.runs.AnswerStep(planID, "1", ""); err != nil {
				t.Fatal(err)
			}
			f.runs.Wait()
			if s := f.step(t, planID, 1); s.Stop != nil || s.SkippedAt == nil || exists(filepath.Join(given.Dir, "leftover.txt")) {
				t.Errorf("after the answer: %s", mustJSON(t, s))
			}
			if got := f.working(); !slices.Equal(got, []int64{2}) {
				t.Errorf("after the answer: working %v", got)
			}
		})
	}
}

// The agent after one that was cut off is told so also when the step's
// owner had answered a stop of it before. The step's agent asks, its
// owner answers, and the agent that answer launches is cut off: the one
// after it is told that the one before it ended before closing the step,
// that what it did is in the working copy, committed or not, and what its
// owner answered, which still holds. The question and the answer alone would
// read as if the agent before it had asked. The same after the engine's stop
// killed it.
func TestAgentAfterACutOffIsToldSoAlsoAfterAnAnswer(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "One"}, {Title: "Two"}}).Plan.ID
	f.asks(t, 1)
	f.answer(t, planID, "1", "The first one.")
	const cutOff = "You are not the first agent of this step: one before you ended before closing it. What it did is in the working copy, " +
		"committed or not: look at `git status` and `git log` first, check that it builds, and carry on from there instead of starting over."
	answered := []string{cutOff, "This step stopped before with: Which one?", "The plan's owner answered (follow it):\nThe first one."}
	second := f.agent(t, 1)
	// The agent its owner's answer launched comes after one that stopped
	// the step, not one that ended without closing it.
	has(t, "the brief of the agent its owner's answer launched", second.Prompt,
		"You are not the first agent of this step: the one before you stopped it for the plan's owner instead of closing it.",
		"This step stopped before with: Which one?", "The plan's owner answered (follow it):\nThe first one.",
		"What the step's earlier agent did is in the working copy")
	lacks(t, "the brief of the agent its owner's answer launched", second.Prompt, "ended before closing it")
	write(t, filepath.Join(second.Dir, "half.txt"), "half\n")
	f.exit(t, second.ID, provider.PrintExit{Failure: "the time limit was reached"})
	has(t, "the brief of the agent after one that was cut off", f.agent(t, 1).Prompt, answered...)
	f.restartEngine(t)
	has(t, "the brief of the agent after one the engine's stop killed", f.agent(t, 1).Prompt, answered...)
	f.do(t, 1, "one.txt")
	f.runsInOrder(t, planID, 2)
	f.completed(t, planID)
}

// A step whose agent says it cannot be done as asked, which its owner lets
// go on without an answer, is tried again by a fresh agent told why the
// one before it stopped and that its owner let it go on: it checks that
// what stood in the way still holds, and stops again if it does. Before,
// it was told nothing of the stop, and that the one before it had ended
// without closing the step. A question takes no answer without a text: it
// stays stopped until it is answered or skipped.
func TestCannotLetGoTellsTheNextAgentWhy(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "One"}, {Title: "Two"}}).Plan.ID
	first := f.agent(t, 1)
	write(t, filepath.Join(first.Dir, "half.txt"), "half\n")
	if err := f.finish(t, 1, plans.StepReport{Outcome: plans.StepCannot, Reason: "Go's build cache is not writable here."}); err != nil {
		t.Fatal(err)
	}
	f.exit(t, first.ID, provider.PrintExit{})
	if s := f.step(t, planID, 1); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonCannot {
		t.Fatalf("the step its agent could not do: %s", mustJSON(t, s))
	}
	f.answer(t, planID, "1", "")
	again := f.agent(t, 1)
	if again.ID == first.ID {
		t.Fatal("no fresh agent tries the step again")
	}
	has(t, "the brief of the agent after a «cannot» let go", again.Prompt,
		"You are not the first agent of this step: the one before you stopped it for the plan's owner instead of closing it.",
		"This step stopped before with: Go's build cache is not writable here.",
		"The plan's owner let it go on without an answer: they changed what stood in the way, so check first whether it still holds.",
		"close the step again with outcome `cannot`",
		"What the step's earlier agent did is in the working copy")
	lacks(t, "the brief of the agent after a «cannot» let go", again.Prompt, "ended before closing it", "The plan's owner answered")

	// Cut off, the agent after it is told so, and still of the stop.
	f.exit(t, again.ID, provider.PrintExit{Failure: "the time limit was reached"})
	third := f.agent(t, 1)
	has(t, "the brief of the agent after one that was cut off", third.Prompt, "one before you ended before closing it",
		"This step stopped before with: Go's build cache is not writable here.", "The plan's owner let it go on without an answer")

	// A question stays stopped with an answer without a text, and is
	// told without that answer.
	f.asks(t, 1)
	if _, _, err := f.runs.AnswerStep(planID, "1", ""); err == nil || !strings.Contains(err.Error(), "answer it with a text, or skip it") {
		t.Fatalf("a question let go without a text: %v", err)
	}
	if s := f.step(t, planID, 1); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonQuestion {
		t.Fatalf("the question after an answer without a text: %s", mustJSON(t, s))
	}
	f.answer(t, planID, "1", "The first one.")
	has(t, "the brief of the agent of the answered question", f.agent(t, 1).Prompt,
		"This step stopped before with: Which one?", "The plan's owner answered (follow it):\nThe first one.")
	f.do(t, 1, "one.txt")
	f.runsInOrder(t, planID, 2)
	f.completed(t, planID)
}

// stopEngine stops the run service as the engine's shutdown does: nothing
// more is launched, and its agents are killed.
func (f *stepFixture) stopEngine(t *testing.T) {
	t.Helper()
	f.runs.Stop()
	for _, j := range f.running() {
		f.runner.exit(t, j.ID, provider.PrintExit{Failure: provider.FailureCancelled})
	}
	f.runs.Wait()
}

// A plan survives a restart of the engine in the middle: a step whose
// agent the stop killed gets one agent again, without spending its
// relaunch; a step its agent had closed is closed without another; and
// nothing runs twice.
func TestStepPlanSurvivesRestart(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{
		{Title: "First"},
		{Title: "Build", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
			{Title: "Left", Workspace: true}, {Title: "Right", Workspace: true},
		}},
		{Title: "Last"},
	})
	planID := rec.Plan.ID
	first := f.agent(t, 1)
	write(t, filepath.Join(first.Dir, "half.txt"), "half\n")
	f.stopEngine(t)
	if s := f.step(t, planID, 1); s.StartedAt == nil || s.Relaunched != nil || s.Stop != nil {
		t.Fatalf("the step after the stop: %s", mustJSON(t, s))
	}
	f.restart(t)
	if got := f.working(); !slices.Equal(got, []int64{1}) || len(f.runner.launched) != 1 {
		t.Fatalf("after the restart: working %v, %d agents launched", got, len(f.runner.launched))
	}
	again := f.agent(t, 1)
	if !strings.Contains(again.Prompt, "not the first agent") || !exists(filepath.Join(again.Dir, "half.txt")) {
		t.Errorf("the agent after the restart:\n%s", again.Prompt)
	}
	if s := f.step(t, planID, 1); s.Relaunched != nil {
		t.Error("the restart spent the step's relaunch")
	}
	f.do(t, 1, "first.txt")

	// Both branches work; one closed its step and has not ended.
	left, right := f.agent(t, 3), f.agent(t, 4)
	write(t, filepath.Join(left.Dir, "left.txt"), "left\n")
	if err := f.finish(t, 3, handoff("left")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(right.Dir, "right-half.txt"), "half\n")
	f.stopEngine(t)
	f.restart(t)
	// The closed step is closed by the engine, with no agent; the other
	// gets its one agent, in its own copy.
	if got := f.working(); !slices.Equal(got, []int64{4}) || len(f.runner.launched) != 1 {
		t.Fatalf("after the second restart: working %v, %d agents launched", got, len(f.runner.launched))
	}
	if s := f.step(t, planID, 3); s.FinishedAt == nil || s.Handoff == nil || s.Handoff.Done != "left did its part" {
		t.Errorf("the step closed before the restart: %s", mustJSON(t, s))
	}
	planWT := f.get(t, planID).Plan.Run.Worktrees[0].Path
	if !exists(filepath.Join(planWT, "left.txt")) {
		t.Error("the closed branch was not merged after the restart")
	}
	if j := f.agent(t, 4); j.Dir != right.Dir || !exists(filepath.Join(j.Dir, "right-half.txt")) {
		t.Errorf("the other branch after the restart works in %s, want %s with what it had", j.Dir, right.Dir)
	}
	// A restart with nothing running launches nothing twice.
	f.stopEngine(t)
	f.restart(t)
	f.runs.ResumeAfterStart()
	f.runs.Wait()
	if got := f.working(); !slices.Equal(got, []int64{4}) || len(f.runner.launched) != 1 {
		t.Fatalf("after the third restart: working %v, %d agents launched", got, len(f.runner.launched))
	}
	f.do(t, 4, "right.txt")
	f.do(t, 5, "last.txt")
	got := f.get(t, planID)
	if got.Plan.Status != koewire.PlanStatusCompleted || f.statuses(t, planID) != "1 done, 2 done, 3 done, 4 done, 5 done" {
		t.Errorf("at the end: %s (%s)", got.Plan.Status, f.statuses(t, planID))
	}
	for _, file := range []string{"half.txt", "first.txt", "left.txt", "right-half.txt", "right.txt", "last.txt"} {
		if !exists(filepath.Join(planWT, file)) {
			t.Errorf("the plan branch lacks %s", file)
		}
	}
}

// An agent that cannot work through no fault of its own spends nothing of
// the step, and one that cannot be run at all stops it.
func TestStepAgentFailuresThatAreNotItsOwn(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{{Title: "Only"}})
	planID := rec.Plan.ID
	f.exit(t, f.agent(t, 1).ID, provider.PrintExit{Failure: "usage limit", External: true,
		RetryAt: time.UnixMilli(1_800_000_000_000).Add(time.Hour)})
	s := f.step(t, planID, 1)
	if s.Relaunched != nil || s.Stop != nil || len(f.running()) != 0 {
		t.Fatalf("after an external failure: %s, working %v", mustJSON(t, s), f.working())
	}
	got := f.get(t, planID)
	if len(got.Plan.Run.Holds) != 1 || got.Plan.Status != koewire.PlanStatusRunning {
		t.Errorf("the plan waits for its agent: holds %d, %s", len(got.Plan.Run.Holds), got.Plan.Status)
	}

	g := newStepFixture(t)
	g.runner.fail = fmt.Errorf("spawn: %w", provider.ErrCannotRun)
	rec = g.launch(t, []plans.StepInput{{Title: "Only"}})
	g.runs.Wait()
	s = g.step(t, rec.Plan.ID, 1)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonAgent || g.runner.tries != 1 {
		t.Errorf("an agent that cannot be run: %s, %d tries", mustJSON(t, s), g.runner.tries)
	}
	if !errors.Is(g.runner.fail, provider.ErrCannotRun) {
		t.Fatal("the fixture's error")
	}
}

// A plan of steps is launched only in a repository, not with a planner
// that is not a work step among steps in series, and not with a contract
// it could not run against.
func TestStepPlanLaunchRefusals(t *testing.T) {
	f := newBuildFixture(t, plans.Settings{})
	rec := f.stepPlan(t, []plans.StepInput{{Title: "Only"}})
	_, err := f.runs.Start(rec.Plan.ID, f.user)
	wantErr(t, err, koewire.RPCErrorCodeInvalidParams, "the folder of project 'Alpha' ("+f.root+") is not in a git repository: a plan made of steps works in one")
	if got := f.get(t, rec.Plan.ID); got.Plan.Status != koewire.PlanStatusDrafting || got.Plan.Run != nil {
		t.Errorf("after the refusal: %s", got.Plan.Status)
	}
	newRepo(t, f.root)
	refused := func(steps []plans.StepInput, code koewire.RPCErrorCode, why string) {
		t.Helper()
		rec, _, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str("P"), Steps: steps})
		if err != nil {
			t.Fatalf("%s: %v", why, err)
		}
		_, err = f.runs.Start(rec.Plan.ID, f.user)
		wantErr(t, err, code, "plan "+fmt.Sprint(rec.Plan.Number)+" "+why)
		if got := f.get(t, rec.Plan.ID); got.Plan.Status != koewire.PlanStatusDrafting || got.Plan.Run != nil {
			t.Errorf("%s: after the refusal the plan is %s", why, got.Plan.Status)
		}
	}
	// A planner is a work step among steps that run in series.
	refused([]plans.StepInput{{Title: "B", Contract: contract("It works."), Steps: []plans.StepInput{{Title: "A", Kind: koewire.PlanStepKindReview, Planner: true}}}},
		koewire.RPCErrorCodeInvalidParams, "cannot be started: step #2 «A» is a planner and a review step: a planner is a work step, whose agent adds the steps that come after it")
	refused([]plans.StepInput{{Title: "P", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
		{Title: "A", Planner: true, Workspace: true}, {Title: "B", Workspace: true}}}},
		koewire.RPCErrorCodeInvalidParams, "cannot be started: step #2 «A» is a planner among steps that run in parallel, where the steps it adds would start "+
			"while it is still planning: put it in a serial step, before the work it plans")
	writer := plans.StepInput{Title: "C", Kind: koewire.PlanStepKindContract}
	review := plans.StepInput{Title: "R", Kind: koewire.PlanStepKindReview}
	// A review step judges the contract of a step that holds it, after the
	// work and after that contract is written.
	for what, steps := range map[string][]plans.StepInput{
		"step #2 «R» is a review step and no step that holds it has a contract, which is what a review judges against: put it inside " +
			"the step whose work it reviews, and give that step its contract or a contract step": {{Title: "A"}, review},
		"step #3 «R» is a review step among steps that run in parallel, which would start with nothing to judge: put it in a serial step, after them": {
			{Title: "B", Contract: contract("It works."), Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
				{Title: "A", Workspace: true}, {Title: "R", Kind: koewire.PlanStepKindReview, Workspace: true}}}},
		"step #2 «R» is a review step before #3 «C», which writes the contract it judges: put it after the work, at the end of #1 «B»": {
			{Title: "B", Steps: []plans.StepInput{review, writer, {Title: "A"}}}},
		// A review inside one branch of a parallel step, judging the
		// contract of a step that holds all the branches.
		"step #4 «R» is a review step inside #2 «L», which runs in parallel with other steps of #1 «B», and it judges the contract of #1 «B», " +
			"which holds them all: it would judge while they are still at work, and without their work in its copy. Put it after those steps, " +
			"where they are all delivered, or give #2 «L» a contract of its own": {
			{Title: "B", Contract: contract("It works."), Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
				{Title: "L", Workspace: true, Steps: []plans.StepInput{{Title: "A"}, review}}, {Title: "M", Workspace: true}}}},
		"step #5 «R» is a review step inside #3 «L», which runs in parallel with other steps of #2 «P», and it judges the contract of #1 «B», " +
			"which holds them all: it would judge while they are still at work, and without their work in its copy. Put it after those steps, " +
			"where they are all delivered, or give #3 «L» a contract of its own": {
			{Title: "B", Contract: contract("It works."), Steps: []plans.StepInput{
				{Title: "P", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
					{Title: "L", Workspace: true, Steps: []plans.StepInput{{Title: "A"}, review}}, {Title: "M", Workspace: true}}}}}},
	} {
		refused(steps, koewire.RPCErrorCodeInvalidParams, "cannot be started: "+what)
	}
	// A branch of a parallel step that has its own contract is reviewed
	// inside it: its review judges only that branch.
	own, _, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str("Own"), Steps: []plans.StepInput{
		{Title: "P", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
			{Title: "L", Workspace: true, Contract: contract("It works."), Steps: []plans.StepInput{{Title: "A"}, review}},
			{Title: "M", Workspace: true}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.runs.Start(own.Plan.ID, f.user); err != nil {
		t.Errorf("a review inside a branch with its own contract is refused: %v", err)
	}
	f.runs.Wait()
	for what, steps := range map[string][]plans.StepInput{
		"step #1 «B» holds 2 contract steps (#2 «C», #3 «D»…): a step has one contract, written by one of them": {
			{Title: "B", Steps: []plans.StepInput{writer, {Title: "D", Kind: koewire.PlanStepKindContract}, {Title: "A"}}}},
		"step #2 «C» is a contract step among steps that run in parallel, which would start without the contract: put them in a serial step, after it": {
			{Title: "B", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{{Title: "C", Kind: koewire.PlanStepKindContract, Workspace: true}, {Title: "A", Workspace: true}}}},
		"step #2 «C» is a contract step, and #1 «B», whose contract it writes, already has it written: remove its criteria, or the contract step": {
			{Title: "B", Contract: contract("It works."), Steps: []plans.StepInput{writer, {Title: "A"}}}},
		"step #1 «B» has a contract with no criteria and no contract step to write them: give its criteria, or put a contract step inside it": {
			{Title: "B", Contract: contract(), Steps: []plans.StepInput{{Title: "A"}}}},
		// The work would be done before its contract was written.
		"step #3 «C» is a contract step after #2 «A», which would be done before the contract is written: " +
			"a contract step goes before the work of #1 «B», whose contract it writes": {
			{Title: "B", Steps: []plans.StepInput{{Title: "A"}, writer}}},
		"step #4 «C» is a contract step after #2 «G», which would be done before the contract is written: " +
			"a contract step goes before the work of #1 «B», whose contract it writes": {
			{Title: "B", Steps: []plans.StepInput{{Title: "G", Steps: []plans.StepInput{{Title: "A"}}}, writer, {Title: "Z"}}}},
	} {
		refused(steps, koewire.RPCErrorCodeInvalidParams, "cannot be started: "+what)
	}
}

// The status of the steps of a paused plan is what the plan records of
// them, as with any plan: pausing starts nothing and ends nothing. The
// agent that was working goes on to its end, so its step is running; once
// that agent closed it the step is still running, since the engine closes
// it when the plan is resumed; the step behind it waits, and starts then.
// A restart of the engine with the plan paused leaves a started step
// running with no agent at all: it is between two of its agents. So the
// status of a step never says by itself that an agent works on it now: with
// the plan paused, whoever shows it reads the plan's status too.
func TestStepStatusesOfAPausedPlan(t *testing.T) {
	f := newStepFixture(t)
	rec := f.launch(t, []plans.StepInput{{Title: "A"}, {Title: "B"}})
	planID := rec.Plan.ID
	if _, err := f.runs.Pause(planID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if got := f.statuses(t, planID); got != "1 running, 2 pending" || !slices.Equal(f.working(), []int64{1}) {
		t.Fatalf("paused with its agent at work: %s, working %v", got, f.working())
	}
	f.do(t, 1, "a.txt")
	if got := f.statuses(t, planID); got != "1 running, 2 pending" || len(f.working()) != 0 {
		t.Fatalf("paused, its agent closed the step: %s, working %v", got, f.working())
	}
	f.restartEngine(t)
	if got := f.statuses(t, planID); got != "1 running, 2 pending" || len(f.working()) != 0 || f.get(t, planID).Plan.Status != koewire.PlanStatusPaused {
		t.Fatalf("paused, after a restart: %s, working %v", got, f.working())
	}
	if _, err := f.runs.ResumePlan(planID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if got := f.statuses(t, planID); got != "1 done, 2 running" || !slices.Equal(f.working(), []int64{2}) {
		t.Fatalf("resumed: %s, working %v", got, f.working())
	}
}

// A plan whose steps were all removed has nothing to run: it is not
// launched, and a client is told why in its language.
func TestAPlanWithoutStepsIsNotLaunched(t *testing.T) {
	f := newStepFixture(t)
	rec := f.stepPlan(t, []plans.StepInput{{Title: "Only", Brief: "Do it.", Deliverable: "It, done."}})
	if _, _, _, err := f.svc.RemoveStep(f.user, rec.Plan.ID, "1"); err != nil {
		t.Fatal(err)
	}
	_, err := f.runs.Start(rec.Plan.ID, f.user)
	wantErr(t, err, koewire.RPCErrorCodeInvalidParams, "plan "+num(rec.Plan.Number)+" has no steps: add them (add_steps) before starting it")
	wantDetail(t, err, texts.CodePlanErrorNoSteps, nil)
	if got := f.get(t, rec.Plan.ID).Plan; got.Status != koewire.PlanStatusDrafting || got.Run != nil {
		t.Errorf("the plan after the refusal: %s, run %v", got.Status, got.Run)
	}
}
