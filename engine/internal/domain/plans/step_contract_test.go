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
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The contract of a step: a contract step writes it, the plan's owner
// approves it or sends it back, and once frozen nothing changes it.

// contractPlan is a block that starts with its contract step, and a step
// after the block: 1 Block, 2 Contract, 3 Build, 4 Polish, 5 After.
func contractPlan() []plans.StepInput {
	return []plans.StepInput{
		{Title: "Block", Brief: "Build the thing.", Deliverable: "The thing, tested.", Steps: []plans.StepInput{
			{Title: "Contract", Kind: koewire.PlanStepKindContract},
			{Title: "Build", Brief: "Build it."},
			{Title: "Polish"},
		}},
		{Title: "After"},
	}
}

// writes is the whole of the agent of the contract step with that number:
// it closes its step with the contract of criteria and ends.
func (f *stepFixture) writes(t *testing.T, number int64, criteria ...string) {
	t.Helper()
	j := f.agent(t, number)
	rep := handoff("the contract writer")
	rep.Contract = contract(criteria...)
	if err := f.finish(t, number, rep); err != nil {
		t.Fatalf("finish_step of the contract step #%d: %v", number, err)
	}
	f.exit(t, j.ID, provider.PrintExit{})
}

// criteria are the texts of the contract of the plan's step with that
// number, and whether it is frozen.
func (f *stepFixture) criteria(t *testing.T, planID string, number int64) (texts []string, frozen bool) {
	t.Helper()
	rec := f.get(t, planID)
	s := f.step(t, planID, number)
	if s.Contract != nil {
		for _, c := range s.Contract.Criteria {
			texts = append(texts, c.Text)
		}
	}
	return texts, rec.ContractFrozen(s.ID)
}

// restartEngine stops the engine and starts it again from what is on disk:
// the store is opened anew on its folder, with a new service over it, and
// the run service starts again (restart).
func (f *stepFixture) restartEngine(t *testing.T) {
	t.Helper()
	f.stopEngine(t)
	f.reopen(t)
	svc, err := plans.NewService(plans.ServiceDeps{Store: f.s, Projects: fakeProjects{projA: {ID: projA, Name: "Alpha", RootDirectory: &f.root}}})
	if err != nil {
		t.Fatal(err)
	}
	f.svc = svc
	f.restart(t)
}

// A plan with a block that starts with a contract step runs: its agent
// writes the contract, the plan stops for its owner's approval, the owner
// hears of it and plan_status shows it; approved, the contract is frozen
// and the steps of the block are given it, and the step after the block is
// not.
func TestContractStepWrittenApprovedAndFrozen(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, contractPlan()).Plan.ID
	if got := f.working(); !slices.Equal(got, []int64{2}) {
		t.Fatalf("at the start: %v (%s)", got, f.statuses(t, planID))
	}
	writer := f.agent(t, 2)
	for _, want := range []string{"Your step writes the CONTRACT of #1 «Block»", "What #1 «Block» is asked:\nBuild the thing.",
		"What it leaves done: The thing, tested.", "Its other steps: #3 «Build», #4 «Polish»", "`contract`: {criteria: [{text, check}]}"} {
		if !strings.Contains(writer.Prompt, want) {
			t.Errorf("the brief of the contract's agent lacks %q:\n%s", want, writer.Prompt)
		}
	}
	// It adds no steps to the plan, so it is not told how nor allowed to:
	// it has the tools and the rules of an agent that does work without
	// add_steps and the rule of a step that splits.
	if slices.Contains(writer.AllowedTools, "mcp__koecode__add_steps") || !slices.Contains(writer.AllowedTools, "mcp__koecode__get_plan") {
		t.Errorf("the tools of the contract's agent: %v", writer.AllowedTools)
	}
	// Nor does it list add_steps: its `koecode mcp` is given the listing of
	// a worker without it, and its job is a worker's all the same.
	if writer.MCP.Env["KOECODE_SESSION_ROLE"] != "contract_writer" || writer.Role != string(plans.AgentWorker) {
		t.Errorf("the listing of the contract's agent: %v, of a %s", writer.MCP.Env, writer.Role)
	}
	has(t, "the rules of the contract's agent", writer.SystemPrompt, "7. Close your step with `finish_step`")
	lacks(t, "the rules of the contract's agent", writer.SystemPrompt, "add_steps", "split")
	refused(t, "add_steps from the agent of a contract step", f.adds(t, 2, "", "", plans.StepInput{Title: "More"}), "yours is a contract step, which adds none")
	// A contract step is not closed without its contract, nor with one
	// that is not well formed.
	err := f.finish(t, 2, handoff("writer"))
	if err == nil || !strings.Contains(err.Error(), "yours is a contract step and `contract` is missing") {
		t.Errorf("a contract step closed without a contract: %v", err)
	}
	bad := handoff("writer")
	bad.Contract = &koewire.PlanContract{Criteria: []koewire.PlanCriterion{{Text: "It builds."}}}
	if err := f.finish(t, 2, bad); err == nil || !strings.Contains(err.Error(), "step #1 «Block» has criterion 1 without its `text` or its `check`") {
		t.Errorf("a contract with a criterion that is not checked: %v", err)
	}
	if texts, _ := f.criteria(t, planID, 1); len(texts) != 0 || f.step(t, planID, 2).Handoff != nil {
		t.Fatalf("a refused report wrote the contract: %v", texts)
	}

	f.writes(t, 2, "It builds.", "Its tests pass.")
	s := f.step(t, planID, 2)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonApproval || s.FinishedAt != nil {
		t.Fatalf("the contract step once written: %s", mustJSON(t, s))
	}
	for _, want := range []string{"it wrote the contract of #1 «Block», which waits for your approval: 2 criteria",
		"Answer it without a text to approve it", "Answer it with a text to send it back", "Criteria: 1) It builds.; 2) Its tests pass."} {
		if told := f.told(t, planID, s); !strings.Contains(told, want) {
			t.Errorf("the stop lacks %q: %s", want, told)
		}
	}
	// A client is sent whose contract it is and how many criteria it has;
	// the criteria themselves are the step's (PlanStep.contract).
	stopIs(t, s, texts.CodePlanStopContractWritten, map[string]any{"number": 1, "title": "Block", "criteria": 2})
	if texts, frozen := f.criteria(t, planID, 1); !slices.Equal(texts, []string{"It builds.", "Its tests pass."}) || frozen {
		t.Errorf("the contract before its approval: %v, frozen %v", texts, frozen)
	}
	got := f.get(t, planID)
	if len(f.running()) != 0 || got.Plan.Status != koewire.PlanStatusNeedsAttention {
		t.Fatalf("waiting for the approval: working %v, %s", f.working(), got.Plan.Status)
	}
	if st := f.statuses(t, planID); st != "1 stopped, 2 stopped, 3 pending, 4 pending, 5 pending" {
		t.Errorf("statuses: %s", st)
	}
	// A contract that waits for its approval is not frozen, and its step
	// started: update_step does not change it, with `unfreeze` or without,
	// and says the way that does, which is the answer to its contract step.
	for what, c := range map[string]plans.StepChanges{
		"update_step with `unfreeze` on a contract that waits": {Contract: contract("Another."), Unfreeze: true},
		"update_step on a contract that waits":                 {Contract: contract("Another.")},
		"update_step that removes a contract that waits":       {NoContract: true},
	} {
		refused(t, what, second(f.svc.UpdateStep(plans.Actor{}, planID, "1", c)),
			"has a contract that is not frozen yet", "#2 «Contract» wrote it and waits for your approval",
			"answer #2 with a text that says what to change", "an answer without a text approves it as it is")
	}
	// Its owner hears of it by the path of any stop.
	notices := f.sent()
	if len(notices) == 0 || notices[0].session != "s" || !strings.Contains(notices[0].digest.Text, "STOPPED (a contract to approve)") ||
		!strings.Contains(notices[0].digest.Text, "1) It builds.") || !strings.Contains(notices[0].digest.Text, "answer_step") {
		t.Errorf("the owner's notice: %+v", notices)
	}
	if needs := f.runs.Needs(&got); len(needs.Needs) != 1 || needs.Needs[0].Kind != plans.NeedStepStopped || needs.Needs[0].WorkStepID != s.ID {
		t.Errorf("needs: %+v", needs.Needs)
	}
	report := plans.StatusReport(&got, plans.StatusInput{})
	for _, want := range []string{"Steps (4, those an agent does): 1 stopped, 3 pending.", "#2 «Contract» (a contract to approve): ", "it wrote the contract of #1 «Block»"} {
		if !strings.Contains(report, want) {
			t.Errorf("plan_status lacks %q:\n%s", want, report)
		}
	}

	// Approved: frozen, and the block is built against it.
	f.answer(t, planID, "2", "")
	if s := f.step(t, planID, 2); s.FinishedAt == nil || s.Stop != nil {
		t.Fatalf("the approved contract step: %s", mustJSON(t, s))
	}
	if texts, frozen := f.criteria(t, planID, 1); !slices.Equal(texts, []string{"It builds.", "Its tests pass."}) || !frozen {
		t.Fatalf("the approved contract: %v, frozen %v", texts, frozen)
	}
	const given = "The contract of #1 «Block», approved and frozen"
	const listed = "1. It builds.\n   Checked by: go test ./...\n2. Its tests pass.\n   Checked by: go test ./..."
	build := f.agent(t, 3)
	if !strings.Contains(build.Prompt, given) || !strings.Contains(build.Prompt, listed) || !strings.Contains(build.Prompt, "outcome `cannot`") {
		t.Errorf("the step after the contract is not given it:\n%s", build.Prompt)
	}
	if strings.Contains(build.Prompt, "writes the CONTRACT") {
		t.Errorf("a step that builds is told to write the contract:\n%s", build.Prompt)
	}
	f.do(t, 3, "build.txt")
	if polish := f.agent(t, 4); !strings.Contains(polish.Prompt, given) || !strings.Contains(polish.Prompt, listed) {
		t.Errorf("the last step of the block is not given the contract:\n%s", polish.Prompt)
	}
	f.do(t, 4, "polish.txt")
	if after := f.agent(t, 5); strings.Contains(after.Prompt, given) {
		t.Errorf("a step outside the block is given its contract:\n%s", after.Prompt)
	}
	f.do(t, 5, "after.txt")
	if got := f.get(t, planID); got.Plan.Status != koewire.PlanStatusCompleted {
		t.Fatalf("at the end: %s (%s)", got.Plan.Status, f.statuses(t, planID))
	}
	if texts, frozen := f.criteria(t, planID, 1); !slices.Equal(texts, []string{"It builds.", "Its tests pass."}) || !frozen {
		t.Errorf("the contract of the finished block: %v, frozen %v", texts, frozen)
	}
}

// A contract sent back with a reason is written again by a fresh agent,
// which is given the reason and the contract as it was; nothing is built
// meanwhile, and what is frozen is the contract that was approved.
func TestContractSentBackIsWrittenAgain(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, contractPlan()).Plan.ID
	first := f.agent(t, 2)
	f.writes(t, 2, "It builds.", "It is nice.")
	f.answer(t, planID, "2", "«It is nice» cannot be checked: name the test that proves it.")
	if got := f.working(); !slices.Equal(got, []int64{2}) {
		t.Fatalf("after sending the contract back: %v (%s)", got, f.statuses(t, planID))
	}
	second := f.agent(t, 2)
	if second.ID == first.ID {
		t.Fatal("the contract sent back went to no fresh agent")
	}
	for _, want := range []string{"The plan's owner answered (follow it):\n«It is nice» cannot be checked: name the test that proves it.",
		"The contract as it was sent back, to write again:\n1. It builds.", "2. It is nice."} {
		if !strings.Contains(second.Prompt, want) {
			t.Errorf("the brief of the agent that writes it again lacks %q:\n%s", want, second.Prompt)
		}
	}
	// It added no steps and adds none: its brief says nothing of them.
	lacks(t, "the brief of the agent that writes it again", second.Prompt, "add_steps")
	if _, frozen := f.criteria(t, planID, 1); frozen {
		t.Error("a contract sent back is frozen")
	}
	f.writes(t, 2, "It builds.", "TestNice passes.")
	if s := f.step(t, planID, 2); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonApproval || !strings.Contains(f.told(t, planID, s), "2) TestNice passes.") {
		t.Fatalf("the contract written again: %s", mustJSON(t, s))
	}
	if len(f.running()) != 0 {
		t.Fatalf("something is built before the approval: %v", f.working())
	}
	f.answer(t, planID, "2", "")
	if texts, frozen := f.criteria(t, planID, 1); !slices.Equal(texts, []string{"It builds.", "TestNice passes."}) || !frozen {
		t.Fatalf("the contract approved the second time: %v, frozen %v", texts, frozen)
	}
	if build := f.agent(t, 3); !strings.Contains(build.Prompt, "2. TestNice passes.") || strings.Contains(build.Prompt, "It is nice.") {
		t.Errorf("the block is not given the approved contract:\n%s", build.Prompt)
	}
}

// A contract is approved or sent back, with no third way: its step is not
// skipped alone, since the steps after it are not built without it. The
// step that holds it is skipped whole.
func TestContractStepIsNotSkippedAlone(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, contractPlan()).Plan.ID
	f.writes(t, 2, "It builds.")
	_, _, err := f.runs.SkipStep(planID, "2")
	wantErr(t, err, koewire.RPCErrorCodeConflict,
		"step #2 «Contract» writes the contract of #1 «Block», whose steps are not built without it: answer it, or skip #1 «Block» whole")
	if s := f.step(t, planID, 2); s.SkippedAt != nil || s.Stop == nil || len(f.running()) != 0 {
		t.Fatalf("after the refused skip: %s, working %v", mustJSON(t, s), f.working())
	}
	if _, _, err := f.runs.SkipStep(planID, "Block"); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	if st := f.statuses(t, planID); st != "1 skipped, 2 skipped, 3 skipped, 4 skipped, 5 running" {
		t.Errorf("after skipping the block: %s", st)
	}
	if _, frozen := f.criteria(t, planID, 1); frozen {
		t.Error("the contract of a skipped block is frozen")
	}
}

// Nothing changes a frozen contract: not the editing tools, not the
// finish_step of another step, not a save of any other kind, and not a
// restart of the engine.
func TestFrozenContractIsNotChanged(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, contractPlan()).Plan.ID
	// The writer's own second finish_step, with another contract: its one
	// report is given, and the contract stays as it gave it.
	writer := f.agent(t, 2)
	rep := handoff("the contract writer")
	rep.Contract = contract("It builds.", "Its tests pass.")
	if err := f.finish(t, 2, rep); err != nil {
		t.Fatal(err)
	}
	rep.Contract = contract("Anything goes.")
	wantErr(t, f.finish(t, 2, rep), koewire.RPCErrorCodeNotFound, "the step, its plan or its working copy no longer exists")
	if got, frozen := f.criteria(t, planID, 1); !slices.Equal(got, []string{"It builds.", "Its tests pass."}) || frozen {
		t.Fatalf("after the writer's second finish_step: %v, frozen %v", got, frozen)
	}
	f.exit(t, writer.ID, provider.PrintExit{})
	f.answer(t, planID, "2", "")
	block := f.step(t, planID, 1)
	approved := mustJSON(t, block.Contract)
	unchanged := func(after string) {
		t.Helper()
		rec := f.get(t, planID)
		if now := mustJSON(t, f.step(t, planID, 1).Contract); now != approved || !rec.ContractFrozen(block.ID) {
			t.Fatalf("%s, the frozen contract is %s (frozen %v), was %s", after, now, rec.ContractFrozen(block.ID), approved)
		}
	}

	// The editing tools. They change nothing of a plan that runs, which is
	// the reason asserted here; of one that is stopped they change a frozen
	// contract only when told to on purpose
	// (TestOwnerChangesAFrozenContractAndApprovesItAgain), and what refuses
	// any other change of it is the store's rule below.
	const launchedErr = "plan 1 is running: its steps change while it is stopped. Pause it (pause_plan), or wait for it to stop for you, and try again"
	_, _, err := f.svc.UpdateStep(f.user, planID, "1", plans.StepChanges{Contract: contract("Anything goes.")})
	wantErr(t, err, koewire.RPCErrorCodeConflict, launchedErr)
	unchanged("after update_step with another contract")
	_, _, err = f.svc.UpdateStep(f.user, planID, "1", plans.StepChanges{NoContract: true})
	wantErr(t, err, koewire.RPCErrorCodeConflict, launchedErr)
	unchanged("after update_step without a contract")
	_, _, _, err = f.svc.RemoveStep(f.user, planID, "1")
	wantErr(t, err, koewire.RPCErrorCodeConflict, launchedErr)
	unchanged("after remove_step")
	_, _, err = f.svc.AddSteps(f.user, planID, "1", "", []plans.StepInput{{Title: "Again", Kind: koewire.PlanStepKindContract}})
	wantErr(t, err, koewire.RPCErrorCodeConflict, launchedErr)
	unchanged("after add_steps")

	// The finish_step of another step: an agent that is not a contract
	// step's gives no contract, and its report is not taken.
	rep = handoff("build")
	rep.Contract = contract("Anything goes.")
	err = f.finish(t, 3, rep)
	if err == nil || !strings.Contains(err.Error(), "only the agent of a contract step gives a `contract`") {
		t.Errorf("finish_step of another step with a contract: %v", err)
	}
	if s := f.step(t, planID, 3); s.Handoff != nil {
		t.Errorf("the refused report closed the step: %s", mustJSON(t, s))
	}
	unchanged("after the finish_step of another step")

	// Any other save, whatever it changes: the store itself refuses it.
	const frozenErr = "the contract of step #1 «Block» is frozen: it was approved, the plan runs against it and nothing changes it"
	for what, change := range map[string]func(r *plans.Record){
		"another contract": func(r *plans.Record) { r.Step(block.ID).Contract = contract("Anything goes.") },
		"one more criterion": func(r *plans.Record) {
			r.Step(block.ID).Contract = contract("It builds.", "Its tests pass.", "And more.")
		},
		"no contract":         func(r *plans.Record) { r.Step(block.ID).Contract = nil },
		"no fingerprint":      func(r *plans.Record) { delete(r.StepsPrivate, block.ID) },
		"another fingerprint": func(r *plans.Record) { r.StepsPrivate[block.ID] = plans.StepPrivate{Frozen: "0000"} },
		"both at once": func(r *plans.Record) {
			r.Step(block.ID).Contract = nil
			delete(r.StepsPrivate, block.ID)
		},
	} {
		_, err := f.s.Update(planID, func(r *plans.Record) error { change(r); return nil })
		if err == nil {
			t.Fatalf("a save with %s was taken", what)
		}
		wantErr(t, err, koewire.RPCErrorCodeConflict, frozenErr)
		unchanged("after a save with " + what)
	}

	// A restart of the engine, from what is on disk.
	f.restartEngine(t)
	unchanged("after a restart")
	if again := f.agent(t, 3); !strings.Contains(again.Prompt, "The contract of #1 «Block», approved and frozen") || !strings.Contains(again.Prompt, "2. Its tests pass.") {
		t.Errorf("the agent launched after the restart is not given the contract:\n%s", again.Prompt)
	}
	_, err = f.s.Update(planID, func(r *plans.Record) error { r.Step(block.ID).Contract = contract("Anything goes."); return nil })
	wantErr(t, err, koewire.RPCErrorCodeConflict, frozenErr)
	// The block goes on to its end with the contract it was approved with.
	f.do(t, 3, "build.txt")
	f.do(t, 4, "polish.txt")
	f.do(t, 5, "after.txt")
	if got := f.get(t, planID); got.Plan.Status != koewire.PlanStatusCompleted {
		t.Fatalf("at the end: %s (%s)", got.Plan.Status, f.statuses(t, planID))
	}
	unchanged("at the end of the plan")
}

// A contract that waits for its approval survives a restart of the engine:
// it is still asked for, with the contract as it was written, nothing runs
// meanwhile, and it is approved after the restart as before it.
func TestContractApprovalSurvivesRestart(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, contractPlan()).Plan.ID
	f.writes(t, 2, "It builds.", "Its tests pass.")
	asked, told := f.step(t, planID, 2).Stop, f.told(t, planID, f.step(t, planID, 2))
	f.restartEngine(t)
	s := f.step(t, planID, 2)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonApproval || s.Stop.Text.Text != asked.Text.Text || s.Stop.At != asked.At {
		t.Fatalf("the contract step after the restart: %s", mustJSON(t, s))
	}
	// And what its owner is told of it is kept with it.
	if got := f.told(t, planID, s); got != told || !strings.Contains(got, "Answer it without a text to approve it") {
		t.Fatalf("after the restart its owner is told: %s", got)
	}
	got := f.get(t, planID)
	if len(f.runner.launched) != 0 || got.Plan.Status != koewire.PlanStatusNeedsAttention {
		t.Fatalf("after the restart: %d agents launched, %s", len(f.runner.launched), got.Plan.Status)
	}
	if texts, frozen := f.criteria(t, planID, 1); !slices.Equal(texts, []string{"It builds.", "Its tests pass."}) || frozen {
		t.Errorf("the contract that waits, after the restart: %v, frozen %v", texts, frozen)
	}
	if needs := f.runs.Needs(&got); len(needs.Needs) != 1 || needs.Needs[0].Kind != plans.NeedStepStopped || needs.Needs[0].WorkStepID != s.ID {
		t.Errorf("needs after the restart: %+v", needs.Needs)
	}
	if report := plans.StatusReport(&got, plans.StatusInput{}); !strings.Contains(report, "#2 «Contract» (a contract to approve)") {
		t.Errorf("plan_status after the restart:\n%s", report)
	}
	f.answer(t, planID, "2", "")
	if texts, frozen := f.criteria(t, planID, 1); !slices.Equal(texts, []string{"It builds.", "Its tests pass."}) || !frozen {
		t.Fatalf("approved after the restart: %v, frozen %v", texts, frozen)
	}
	if build := f.agent(t, 3); !strings.Contains(build.Prompt, "The contract of #1 «Block», approved and frozen") || len(f.runner.launched) != 1 {
		t.Errorf("after the approval: %d agents launched:\n%s", len(f.runner.launched), build.Prompt)
	}
	// And once approved: another restart keeps it frozen and launches
	// nothing twice.
	f.restartEngine(t)
	if _, frozen := f.criteria(t, planID, 1); !frozen || !slices.Equal(f.working(), []int64{3}) || len(f.runner.launched) != 1 {
		t.Errorf("after the second restart: frozen %v, working %v, %d agents launched", frozen, f.working(), len(f.runner.launched))
	}
	if s := f.step(t, planID, 2); s.FinishedAt == nil || s.Stop != nil {
		t.Errorf("the approved contract step after the restart: %s", mustJSON(t, s))
	}
}

// A contract whoever plans gives written is frozen from the launch, with
// no contract step and no approval: the plan was launched with it. A
// contract step that is not a checkpoint freezes its contract when it is
// done, with no approval either.
func TestContractGivenOrNotACheckpoint(t *testing.T) {
	f := newStepFixture(t)
	rec := f.stepPlan(t, []plans.StepInput{
		{Title: "Block", Contract: contract("It builds."), Steps: []plans.StepInput{{Title: "Build"}}},
		{Title: "Alone", Contract: contract("It is documented.")},
	})
	planID := rec.Plan.ID
	if rec.ContractFrozen(rec.Plan.Steps[0].ID) {
		t.Fatal("a contract is frozen in a plan being defined")
	}
	// Being defined, it is still its planner's to change.
	if _, _, err := f.svc.UpdateStep(f.user, planID, "Alone", plans.StepChanges{Contract: contract("It is documented in the guide.")}); err != nil {
		t.Fatalf("a contract of a plan being defined: %v", err)
	}
	f.start(t, planID)
	for number, want := range map[int64]string{1: "It builds.", 3: "It is documented in the guide."} {
		if texts, frozen := f.criteria(t, planID, number); !slices.Equal(texts, []string{want}) || !frozen {
			t.Errorf("the contract of #%d at the launch: %v, frozen %v", number, texts, frozen)
		}
	}
	// 1 Block, 2 Build, 3 Alone.
	if build := f.agent(t, 2); !strings.Contains(build.Prompt, "The contract of #1 «Block», approved and frozen") || !strings.Contains(build.Prompt, "1. It builds.") {
		t.Errorf("the step of a block with a contract given:\n%s", build.Prompt)
	}
	_, err := f.s.Update(planID, func(r *plans.Record) error {
		r.Step(rec.Plan.Steps[0].ID).Contract = contract("Anything goes.")
		return nil
	})
	wantErr(t, err, koewire.RPCErrorCodeConflict, "the contract of step #1 «Block» is frozen: it was approved, the plan runs against it and nothing changes it")
	f.do(t, 2, "build.txt")
	if alone := f.agent(t, 3); !strings.Contains(alone.Prompt, "The contract of #3 «Alone», approved and frozen") || strings.Contains(alone.Prompt, "#1 «Block», approved") {
		t.Errorf("a step with a contract of its own:\n%s", alone.Prompt)
	}

	g := newStepFixture(t)
	planID = g.launch(t, []plans.StepInput{{Title: "Block", Steps: []plans.StepInput{
		{Title: "Contract", Kind: koewire.PlanStepKindContract, Checkpoint: new(false)}, {Title: "Build"},
	}}}).Plan.ID
	g.writes(t, 2, "It builds.")
	if s := g.step(t, planID, 2); s.FinishedAt == nil || s.Stop != nil {
		t.Fatalf("a contract step that is not a checkpoint: %s", mustJSON(t, s))
	}
	if texts, frozen := g.criteria(t, planID, 1); !slices.Equal(texts, []string{"It builds."}) || !frozen || !slices.Equal(g.working(), []int64{3}) {
		t.Errorf("its contract: %v, frozen %v, working %v", texts, frozen, g.working())
	}
}

// A plan that waits for the approval of a contract, which is the usual stop
// of a plan with one, is changed as any stopped plan is: its owner adds,
// changes and removes steps that have not started. The contract that waits
// is not its owner's to rewrite, and a contract step for a contract already
// written is still one too many. Approved, the plan runs as it was left.
func TestPlanIsChangedWhileAContractWaitsForApproval(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, contractPlan()).Plan.ID
	f.writes(t, 2, "It builds.", "Its tests pass.")
	if s := f.step(t, planID, 2); s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonApproval {
		t.Fatalf("the contract step once written: %s", mustJSON(t, s))
	}
	if _, _, err := f.svc.AddSteps(f.user, planID, "", "", []plans.StepInput{{Title: "Extra"}}); err != nil {
		t.Fatalf("adding a step with a contract waiting: %v", err)
	}
	if _, _, err := f.svc.AddSteps(f.user, planID, "Block", "", []plans.StepInput{{Title: "More"}}); err != nil {
		t.Fatalf("adding a step to the block whose contract waits: %v", err)
	}
	if _, _, err := f.svc.UpdateStep(f.user, planID, "After", plans.StepChanges{Brief: ptrTo("The new brief.")}); err != nil {
		t.Fatalf("changing a step with a contract waiting: %v", err)
	}
	if _, _, _, err := f.svc.RemoveStep(f.user, planID, "Polish"); err != nil {
		t.Fatalf("removing a step with a contract waiting: %v", err)
	}
	const changed = "1 Block, 2 Contract, 3 Build, 7 More, 5 After, 6 Extra"
	if got := f.titles(t, planID); got != changed {
		t.Fatalf("the plan its owner left: %s", got)
	}
	// What is still refused says what is true.
	_, _, err := f.svc.AddSteps(f.user, planID, "Block", "", []plans.StepInput{{Title: "Again", Kind: koewire.PlanStepKindContract}})
	refused(t, "a second contract step", err, "cannot run with that change", "#1 «Block» holds 2 contract steps")
	_, _, err = f.svc.AddSteps(f.user, planID, "", "", []plans.StepInput{{Title: "Other", Contract: contract("It works."),
		Steps: []plans.StepInput{{Title: "Its contract", Kind: koewire.PlanStepKindContract}, {Title: "Its work"}}}})
	refused(t, "a contract step for a contract given written", err, "«Its contract» is a contract step", "«Other», whose contract it writes, already has it written")
	_, _, err = f.svc.UpdateStep(f.user, planID, "Block", plans.StepChanges{Contract: contract("Something else.")})
	refused(t, "rewriting the contract that waits", err, "step #1 «Block» has a contract that is not frozen yet",
		"answer #2 with a text that says what to change")
	if got := f.titles(t, planID); got != changed {
		t.Fatalf("the refusals changed the plan: %s", got)
	}
	if texts, frozen := f.criteria(t, planID, 1); frozen || !slices.Equal(texts, []string{"It builds.", "Its tests pass."}) {
		t.Fatalf("the contract that waits: %v, frozen %v", texts, frozen)
	}
	if s := f.step(t, planID, 2); s.Stop == nil || len(f.running()) != 0 {
		t.Fatalf("a change answered the stop: %s, working %v", mustJSON(t, s), f.working())
	}

	f.answer(t, planID, "2", "")
	if _, frozen := f.criteria(t, planID, 1); !frozen {
		t.Fatal("the approved contract is not frozen")
	}
	f.runsInOrder(t, planID, 3, 7)
	has(t, "the brief of the step its owner changed", f.agent(t, 5).Prompt, "The new brief.")
	f.runsInOrder(t, planID, 5, 6)
	f.completed(t, planID)
}

// A contract that waits in one branch does not keep the planner of another
// from adding its steps, nor does one that was sent back and is being
// written again.
func TestPlannerAddsWhileAContractOfAnotherBranchWaits(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Fan", Mode: koewire.PlanStepModeParallel, Steps: []plans.StepInput{
		{Title: "A", Workspace: true, Contract: &koewire.PlanContract{Criteria: []koewire.PlanCriterion{}}, Steps: []plans.StepInput{
			{Title: "Contract", Kind: koewire.PlanStepKindContract}, {Title: "Build"}}},
		{Title: "B", Workspace: true, Steps: []plans.StepInput{{Title: "Plan", Planner: true}, {Title: "Work"}}},
	}}}).Plan.ID
	f.writes(t, 3, "It builds.", "Its tests pass.")
	if got := f.statuses(t, planID); got != "1 stopped, 2 stopped, 3 stopped, 4 pending, 5 running, 6 running, 7 pending" {
		t.Fatalf("with the contract waiting: %s", got)
	}
	if err := f.adds(t, 6, "", "", plans.StepInput{Title: "More"}); err != nil {
		t.Fatalf("a planner adding with a contract of another branch waiting: %v", err)
	}
	// Sent back: a fresh agent writes it again, with the draft still in.
	f.answer(t, planID, "3", "Say how it is tested.")
	if got := f.working(); !slices.Equal(got, []int64{3, 6}) {
		t.Fatalf("with the contract sent back: working %v (%s)", got, f.statuses(t, planID))
	}
	if err := f.adds(t, 6, "", "", plans.StepInput{Title: "And more"}); err != nil {
		t.Fatalf("a planner adding with a contract of another branch being written again: %v", err)
	}
	if got := f.titles(t, planID); got != "1 Fan, 2 A, 3 Contract, 4 Build, 5 B, 6 Plan, 8 More, 9 And more, 7 Work" {
		t.Fatalf("the plan the planner left: %s", got)
	}
}

// The refusal to change a contract its contract step has in hand says what
// is true of that step and what an answer to it does. While its agent is
// still writing it, with the plan paused, there is no stop to answer; and
// stopped with a question, an answer without a text approves nothing: the
// step is launched again. Neither may be told that «an answer without a text
// approves it as it is», which holds only when it waits for its approval.
func TestRefusalOfAContractInHandSaysWhereItsContractStepIs(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "Block", Contract: &koewire.PlanContract{Criteria: []koewire.PlanCriterion{}}, Steps: []plans.StepInput{
		{Title: "Write", Kind: koewire.PlanStepKindContract}, {Title: "Build"}}}}).Plan.ID
	changes := map[string]plans.StepChanges{
		"update_step":                 {Contract: contract("Another.")},
		"update_step with `unfreeze`": {Contract: contract("Another."), Unfreeze: true},
	}
	if _, err := f.runs.Pause(planID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	for what, c := range changes {
		err := second(f.svc.UpdateStep(f.user, planID, "Block", c))
		refused(t, what+" while the contract step is at work", err, "has a contract that is not frozen yet",
			"its contract step #2 «Write» is writing it, and has no stop to answer yet",
			"once it has written it, it stops for your approval, and you answer #2 then with a text that says what to change",
			"or without a text to approve it as it is")
		lacks(t, "the refusal while the contract step is at work", err.Error(), "an answer without a text approves it as it is")
	}
	if _, err := f.runs.ResumePlan(planID); err != nil {
		t.Fatal(err)
	}
	f.runs.Wait()
	f.asks(t, 2)
	for what, c := range changes {
		err := second(f.svc.UpdateStep(f.user, planID, "Block", c))
		refused(t, what+" with the contract step stopped with a question", err, "has a contract that is not frozen yet",
			"its contract step #2 «Write» is stopped (its agent asks) and has not had it approved",
			"answer #2 with a text that says what to change")
		// A question takes no answer without a text.
		lacks(t, "the refusal with the contract step stopped with a question", err.Error(), "approves it as it is", "without a text")
	}
	// Answered, a fresh agent writes it again; when it cannot, an answer
	// without a text approves nothing and tries the step again.
	f.answer(t, planID, "2", "SQLite.")
	cannot := f.agent(t, 2)
	if err := f.finish(t, 2, plans.StepReport{Outcome: plans.StepCannot, Reason: "No database is installed."}); err != nil {
		t.Fatal(err)
	}
	f.exit(t, cannot.ID, provider.PrintExit{})
	for what, c := range changes {
		err := second(f.svc.UpdateStep(f.user, planID, "Block", c))
		refused(t, what+" with the contract step that cannot", err, "its contract step #2 «Write» is stopped",
			"an answer without a text approves nothing here: what stopped that step is tried again")
	}
	f.answer(t, planID, "2", "")
	if _, frozen := f.criteria(t, planID, 1); frozen || !slices.Equal(f.working(), []int64{2}) {
		t.Fatalf("an answer without a text to a contract step that could not: frozen %v, working %v", frozen, f.working())
	}
}

// A contract step is not put after the work of the step whose contract it
// writes, by whoever adds it: that work would be done before the contract
// was written, under none, and then judged against one written after it.
// A plan's owner that adds one last to a step with work still to do is
// refused, and so is a planner that adds its work before its contract
// step; put before the work it is taken, and the work is done under the
// contract it wrote, once approved. A step that started before it, the
// planner that adds it, is not that work.
func TestContractStepGoesBeforeTheWorkOfItsStep(t *testing.T) {
	f := newStepFixture(t)
	yes := true
	writer := plans.StepInput{Title: "C", Kind: koewire.PlanStepKindContract}
	// 1 Holder, 2 Plan, 3 Tail, 4 After.
	planID := f.launch(t, []plans.StepInput{
		{Title: "Holder", Steps: []plans.StepInput{{Title: "Plan", Planner: true, Checkpoint: &yes}, {Title: "Tail"}}},
		{Title: "After"},
	}).Plan.ID
	const after = "cannot run with that change: step #6 «C» is a contract step after #5 «W», which would be done before the contract is written: " +
		"a contract step goes before the work of #1 «Holder», whose contract it writes"
	refused(t, "a planner adding its work before its contract step", f.adds(t, 2, "", "", plans.StepInput{Title: "W"}, writer), after)
	if got := f.titles(t, planID); got != "1 Holder, 2 Plan, 3 Tail, 4 After" {
		t.Fatalf("after the refusal: %s", got)
	}
	f.closes(t, 2)
	refused(t, "its owner adding a contract step after the work", second(f.svc.AddSteps(f.user, planID, "Holder", "", []plans.StepInput{writer})),
		"cannot run with that change: step #5 «C» is a contract step after #3 «Tail», which would be done before the contract is written")
	// Before the work, and after the planner, which started before it.
	if _, _, err := f.svc.AddSteps(f.user, planID, "Holder", "Tail", []plans.StepInput{writer}); err != nil {
		t.Fatalf("a contract step before the work of its step: %v", err)
	}
	f.answer(t, planID, "2", "")
	f.writes(t, 5, "It builds.")
	f.answer(t, planID, "5", "")
	has(t, "the brief of the work", f.agent(t, 3).Prompt, "It builds.")
}
