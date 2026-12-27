// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The tools of the plans made of steps: a plan is created with its tree and
// read as it was written, its steps are added, changed and removed, and it
// is not started yet.

// stepsJSON is a tree as an agent passes it.
const stepsJSON = `[
  {"title": "Analysis", "brief": "Read the code and write the plan.", "planner": true, "template": "software-light"},
  {"title": "Build", "mode": "parallel", "steps": [
    {"title": "Engine", "workspace": true, "paths": ["engine/"], "deliverable": "The method, with its tests.",
     "contract": {"criteria": [{"text": "The method answers.", "check": "go test ./..."}]},
     "steps": [{"title": "Protocol", "brief": "Add the method.", "model": "opus"}, {"title": "Server"}]},
    {"title": "Apps", "workspace": true, "depends_on": ["Protocol"], "brief": "Show it."}
  ]},
  {"title": "Review", "kind": "review", "check_level": "quick", "depends_on": [2]}
]`

func jsonArg(t *testing.T, text string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// asJSON is v as JSON, to compare an answer with what it must be.
func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPlanToolsSteps(t *testing.T) {
	f := newPlanFixture(t)
	out := f.ok(t, "create_plan", Args{"title": "Steps", "goal": "A goal.", "steps": jsonArg(t, stepsJSON)})
	if sum := out["plan"].(map[string]any); sum["steps"] != float64(7) || sum["status"] != "drafting" {
		t.Fatalf("create_plan: %v", out)
	}

	// get_plan: the tree, each step a short line with what it has.
	got := f.ok(t, "get_plan", nil)
	const tree = `[` +
		`{"number":1,"planner":true,"status":"ready","template":"software-light","title":"Analysis"},` +
		`{"mode":"parallel","number":2,"status":"pending","steps":[` +
		`{"has_contract":true,"mode":"serial","number":3,"status":"pending","steps":[` +
		`{"model":"opus","number":4,"status":"pending","title":"Protocol"},` +
		`{"number":5,"status":"pending","title":"Server"}],"title":"Engine","workspace":true},` +
		`{"depends_on":[4],"number":6,"status":"pending","title":"Apps","workspace":true}],"title":"Build"},` +
		`{"check_level":"quick","depends_on":[2],"kind":"review","number":7,"status":"pending","title":"Review"}]`
	if s := asJSON(t, got["steps"]); s != tree {
		t.Errorf("get_plan's steps:\n%s\nwant:\n%s", s, tree)
	}
	if got["goal"] != "A goal." {
		t.Errorf("get_plan: %v", got)
	}

	// get_plan with a step: that step in full, with the steps it holds.
	engine := f.ok(t, "get_plan", Args{"step": "Engine"})
	delete(engine, "id")
	const full = `{"contract":{"criteria":[{"check":"go test ./...","text":"The method answers."}]},"deliverable":"The method, with its tests.",` +
		`"has_contract":true,"mode":"serial","number":3,"parent":2,"paths":["engine"],"plan":1,"status":"pending","steps":[` +
		`{"model":"opus","number":4,"status":"pending","title":"Protocol"},{"number":5,"status":"pending","title":"Server"}],` +
		`"title":"Engine","workspace":true}`
	if s := asJSON(t, engine); s != full {
		t.Errorf("get_plan of a step:\n%s\nwant:\n%s", s, full)
	}
	if p := f.ok(t, "get_plan", Args{"step": "4"}); p["brief"] != "Add the method." || p["parent"] != float64(3) {
		t.Errorf("get_plan of step 4: %v", p)
	}
	f.fails(t, f.std, "get_plan", Args{"step": "Nothing"}, "get_plan failed: step 'Nothing' not found")

	// add_steps: inside a step and before one of its own.
	out = f.ok(t, "add_steps", Args{"parent": "Engine", "before": "Server", "steps": jsonArg(t,
		`[{"title": "Codec", "depends_on": ["Protocol"], "steps": [{"title": "Fuzz"}]}]`)})
	if s := asJSON(t, out["created"]); s != `["#8 «Codec»","#9 «Fuzz»"]` {
		t.Errorf("add_steps created %s", s)
	}
	held := f.ok(t, "get_plan", Args{"step": "3"})["steps"].([]any)
	if len(held) != 3 || held[1].(map[string]any)["title"] != "Codec" {
		t.Errorf("Engine holds %s", asJSON(t, held))
	}

	// update_step: only what is given; a null contract removes it.
	out = f.ok(t, "update_step", Args{"step": "Apps", "title": "Apple apps", "depends_on": []any{"Server", float64(1)},
		"paths": []any{"apple/"}, "checkpoint": true, "contract": jsonArg(t, `{"criteria": []}`)})
	if out["step"] != "#6 «Apple apps»" {
		t.Errorf("update_step: %v", out)
	}
	apps := f.ok(t, "get_plan", Args{"step": "6"})
	if asJSON(t, apps["depends_on"]) != `[5,1]` || asJSON(t, apps["paths"]) != `["apple"]` || apps["checkpoint"] != true ||
		asJSON(t, apps["contract"]) != `{"criteria":[]}` || apps["brief"] != "Show it." {
		t.Errorf("after update_step: %s", asJSON(t, apps))
	}
	f.ok(t, "update_step", Args{"step": "6", "contract": nil, "checkpoint": false})
	if apps = f.ok(t, "get_plan", Args{"step": "6"}); apps["contract"] != nil || apps["has_contract"] != nil || apps["checkpoint"] != nil {
		t.Errorf("after removing the contract: %s", asJSON(t, apps))
	}

	// check_level: a level replaces it, null goes back to the default, and
	// what is not a text is refused.
	f.ok(t, "update_step", Args{"step": "Review", "check_level": "contract"})
	if got := f.ok(t, "get_plan", Args{"step": "7"}); got["check_level"] != "contract" {
		t.Errorf("after update_step with a level: %s", asJSON(t, got))
	}
	f.ok(t, "update_step", Args{"step": "Review", "check_level": nil})
	if got := f.ok(t, "get_plan", Args{"step": "7"}); got["check_level"] != nil {
		t.Errorf("after update_step with a null level: %s", asJSON(t, got))
	}
	f.fails(t, f.std, "update_step", Args{"step": "Review", "check_level": true},
		"update_step failed: `check_level` must be full, quick or contract, or \"\" for the default")
	f.fails(t, f.std, "update_step", Args{"step": "Analysis", "check_level": "quick"},
		"update_step failed: step #1 «Analysis» is a work step and has a `check_level`, which only a review step takes")

	// remove_step: the step with what it holds, and the dependencies on it.
	out = f.ok(t, "remove_step", Args{"step": "Engine"})
	if asJSON(t, out["removed"]) != `["#3 «Engine»","#4 «Protocol»","#8 «Codec»","#9 «Fuzz»","#5 «Server»"]` ||
		asJSON(t, out["dependency_removed_from"]) != `["#6 «Apple apps»"]` || out["plan"].(map[string]any)["steps"] != float64(4) {
		t.Errorf("remove_step: %s", asJSON(t, out))
	}

	// What a tool refuses: a shape that is not a tree, a missing step, and
	// what the plan may not be, with the engine's reason.
	f.fails(t, f.std, "add_steps", Args{"steps": []any{"Engine"}}, "add_steps failed: "+string(stepsShape))
	f.fails(t, f.std, "add_steps", Args{"steps": jsonArg(t, `[{"title": "A", "contract": {"criteria": "all of it"}}]`)}, "add_steps failed: "+string(contractShape))
	f.fails(t, f.std, "add_steps", Args{"steps": jsonArg(t, `[{"title": "A", "steps": {"title": "B"}}]`)}, "add_steps failed: "+string(stepsShape))
	f.fails(t, f.std, "update_step", Args{"title": "x"}, "update_step failed: missing `step`")
	f.fails(t, f.std, "remove_step", Args{"step": "#99"}, "remove_step failed: step '#99' not found")
	f.fails(t, f.std, "add_steps", Args{"parent": "Build", "steps": jsonArg(t, `[{"title": "Docs"}]`)},
		"add_steps failed: step #8 «Docs» runs in parallel with the other steps of #2 «Build» and has no working copy of its own: set `workspace` on every step of a parallel step")
	f.fails(t, f.std, "update_step", Args{"step": "Analysis", "depends_on": []any{"Review"}},
		"update_step failed: dependency cycle: #1 «Analysis» → #7 «Review» → #2 «Build» (a step also waits for the step before it in a serial parent, "+
			"for what its parent waits for, and a parent ends with its children)")

	// What cannot be run as it is (a review with no contract to judge) is
	// not launched.
	runs, err := plans.NewRunService(plans.RunConfig{Service: f.svc, Settings: plans.Settings{WorktreeRoot: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	f.tl.deps.Launcher = runs
	f.fails(t, f.std, "start_plan", nil,
		fmt.Sprintf("start_plan failed: plan %d cannot be started: step #7 «Review» is a review step and no step that holds it has a contract, "+
			"which is what a review judges against: put it inside the step whose work it reviews, and give that step its contract or a contract step", 1))
	if list := f.ok(t, "list_plans", nil)["plans"].([]any); len(list) != 1 || list[0].(map[string]any)["status"] != "drafting" {
		t.Errorf("list_plans after the refusal: %v", list)
	}
	// The rest of a plan's life is any plan's.
	if out := f.ok(t, "archive_plan", nil); out["plan"].(map[string]any)["status"] != "archived" {
		t.Errorf("archive_plan of a plan of steps: %v", out)
	}
}

// A tree that could never start is refused at creation, with the steps of
// the cycle and why they wait for each other, and no plan is left behind.
func TestPlanToolsStepCycleSaysWhy(t *testing.T) {
	f := newPlanFixture(t)
	_, failure := f.call(t, f.std, "create_plan", Args{"title": "Steps", "steps": jsonArg(t, `[{"title": "A", "depends_on": ["B"]}, {"title": "B"}]`)})
	const want = "create_plan failed: dependency cycle: #1 «A» → #2 «B» (a step also waits for the step before it in a serial parent"
	if !strings.HasPrefix(failure, want) {
		t.Errorf("create_plan: %q", failure)
	}
	if list := f.ok(t, "list_plans", nil)["plans"].([]any); len(list) != 0 {
		t.Errorf("a refused plan was created: %v", list)
	}
}

// Whoever plans writes steps, and answers or skips a stopped one: the
// user's sessions and Koe. A plan agent has none of those tools, and the
// agent of a step has its one report, the plan it is a step of and, when
// it does work, add_steps, which adds where it is: it changes, removes,
// answers and skips nothing, so it cannot touch a step that started, a
// contract, nor the review of its block.
func TestStepToolsAreThePlannersOnly(t *testing.T) {
	for _, name := range []string{"add_steps", "update_step", "remove_step", "answer_step", "skip_step"} {
		for role, want := range map[catalog.Role]bool{
			catalog.RoleStandard: true, catalog.RoleOrchestrator: true,

			catalog.RoleWorker: name == "add_steps", catalog.RoleReviewer: false,
		} {
			if _, ok := catalog.LookupForRole(role, name); ok != want {
				t.Errorf("%s and %s: %v, want %v", role, name, ok, want)
			}
		}
	}
	for role, want := range map[catalog.Role]bool{
		catalog.RoleWorker: true, catalog.RoleReviewer: true, catalog.RoleStandard: false, catalog.RoleOrchestrator: false,
	} {
		if _, ok := catalog.LookupForRole(role, "finish_step"); ok != want {
			t.Errorf("%s and finish_step: %v, want %v", role, ok, want)
		}
	}
	if _, ok := catalog.LookupForRole(catalog.RoleWorker, "get_plan"); !ok {
		t.Error("the agent of a step cannot read its plan")
	}
	if _, ok := catalog.LookupForRole(catalog.RoleReviewer, "get_plan"); ok {
		t.Error("a reviewer can read the plan, with what the agents it judges said")
	}
}

// fakeSteps records what the step tools ask of the run service.
type fakeSteps struct {
	reports []plans.StepReport
	jobs    []plans.AgentJob
	fail    error
	grown   []plans.AgentJob
	asked   []string
	rec     plans.Record
}

func (s *fakeSteps) FinishStep(job plans.AgentJob, rep plans.StepReport) error {
	if s.fail != nil {
		return s.fail
	}
	s.reports, s.jobs = append(s.reports, rep), append(s.jobs, job)
	return nil
}

func (s *fakeSteps) AnswerStep(planID, ref, answer string) (plans.Record, *koewire.PlanStep, error) {
	s.asked = append(s.asked, "answer "+ref+" "+answer)
	return s.rec, &s.rec.Plan.Steps[0], s.fail
}

func (s *fakeSteps) AnotherRound(planID, ref string) (plans.Record, *koewire.PlanStep, error) {
	s.asked = append(s.asked, "another round "+ref)
	return s.rec, &s.rec.Plan.Steps[0], s.fail
}

func (s *fakeSteps) GrowSteps(job plans.AgentJob, parent, before string, in []plans.StepInput) (plans.Record, []string, error) {
	s.grown = append(s.grown, job)
	s.asked = append(s.asked, fmt.Sprintf("grow %q %q %d", parent, before, len(in)))
	return s.rec, nil, s.fail
}

func (s *fakeSteps) SkipStep(planID, ref string) (plans.Record, *koewire.PlanStep, error) {
	s.asked = append(s.asked, "skip "+ref)
	return s.rec, &s.rec.Plan.Steps[0], s.fail
}

// finish_step is the one report of the agent of a step: a report the run
// service refuses is not it, so the agent calls again. answer_step and
// skip_step pass the owner's decision on.
func TestStepRunTools(t *testing.T) {
	f := newPlanFixture(t)
	f.ok(t, "create_plan", Args{"title": "Steps", "steps": jsonArg(t, `[{"title": "Only"}]`)})
	rec, err := f.svc.ResolvePlan(planProjA, "")
	if err != nil {
		t.Fatal(err)
	}
	f.fails(t, f.std, "answer_step", Args{"step": "1"}, "answer_step failed: plans cannot be started: this engine runs no plans")
	jobs := plans.NewJobTable()
	steps := &fakeSteps{rec: rec}
	f.tl.deps.Jobs, f.tl.deps.Steps = jobs, steps
	if err := jobs.Add(plans.AgentJob{ID: "w-1", Role: plans.AgentWorker, PlanID: rec.Plan.ID, WorkStepID: rec.Plan.Steps[0].ID}); err != nil {
		t.Fatal(err)
	}
	w := Call{Job: "w-1", Role: catalog.RoleWorker}
	whole := Args{"outcome": "done", "done": "d", "deviations": "none", "doubts": "none", "next": "n"}

	f.fails(t, f.std, "finish_step", whole, "finish_step failed: finish_step is only for the agent of a running step")
	f.fails(t, w, "finish_step", Args{"outcome": "finished"}, "finish_step failed: `outcome` must be done, split, question or cannot")
	steps.fail = rpc.New(koewire.RPCErrorCodeInvalidParams, "the step is not closed: its handoff lacks `next`")
	f.fails(t, w, "finish_step", Args{"outcome": "done", "done": "d"}, "finish_step failed: the step is not closed: its handoff lacks `next`")
	steps.fail = nil
	out, failure := f.call(t, w, "finish_step", whole)
	if failure != "" {
		t.Fatal(failure)
	}
	eq(t, "note", out["note"], "Closed: your handoff goes to the steps after yours. Your work is done; end now.")
	if len(steps.reports) != 1 || steps.reports[0].Handoff != (koewire.PlanHandoff{Done: "d", Deviations: "none", Doubts: "none", Next: "n"}) ||
		steps.jobs[0].WorkStepID != rec.Plan.Steps[0].ID {
		t.Errorf("the report given to the run service: %+v %+v", steps.reports, steps.jobs)
	}
	f.fails(t, w, "finish_step", whole, "finish_step failed: only the agent of a running step can close it, once")
	// The agent of a step reads its own plan.
	if got, failure := f.call(t, w, "get_plan", Args{"step": "1"}); failure != "" || got["title"] != "Only" {
		t.Errorf("get_plan of a step's agent: %v %s", got, failure)
	}

	// The agent of a contract step gives its contract with its report; a
	// `contract` of another shape is refused before the report counts.
	if err := jobs.Add(plans.AgentJob{ID: "w-2", Role: plans.AgentWorker, PlanID: rec.Plan.ID, WorkStepID: rec.Plan.Steps[0].ID}); err != nil {
		t.Fatal(err)
	}
	c := Call{Job: "w-2", Role: catalog.RoleWorker}
	written := Args{"outcome": "done", "done": "d", "deviations": "none", "doubts": "none", "next": "n"}
	written["contract"] = "all of it"
	f.fails(t, c, "finish_step", written, "finish_step failed: "+string(contractShape))
	written["contract"] = jsonArg(t, `{"criteria": [{"text": "It builds.", "check": "go build ./..."}]}`)
	if _, failure := f.call(t, c, "finish_step", written); failure != "" {
		t.Fatal(failure)
	}
	if got := steps.reports[len(steps.reports)-1].Contract; len(steps.reports) != 2 || got == nil || len(got.Criteria) != 1 ||
		got.Criteria[0] != (koewire.PlanCriterion{Text: "It builds.", Check: "go build ./..."}) || steps.reports[0].Contract != nil {
		t.Errorf("the contract given to the run service: %+v", steps.reports)
	}

	// The reviewer of a review step gives its verdict in place of a
	// handoff; a `verdict` of another shape is refused before the report
	// counts, and what a verdict lacks is the run service's to say.
	if err := jobs.Add(plans.AgentJob{ID: "r-1", Role: plans.AgentReviewer, PlanID: rec.Plan.ID, WorkStepID: rec.Plan.Steps[0].ID}); err != nil {
		t.Fatal(err)
	}
	r := Call{Job: "r-1", Role: catalog.RoleReviewer}
	f.fails(t, r, "finish_step", Args{"outcome": "done", "verdict": "all good"}, "finish_step failed: "+string(verdictShape))
	f.fails(t, r, "finish_step", Args{"outcome": "done", "verdict": jsonArg(t, `{"criteria": ["1"]}`)}, "finish_step failed: "+string(verdictShape))
	out, failure = f.call(t, r, "finish_step", Args{"outcome": "done", "verdict": jsonArg(t, `{"criteria": [
		{"criterion": 1, "met": true, "evidence": "go build ./... said nothing"}, {"criterion": 2, "met": false, "evidence": "TestThing fails"},
		{"evidence": "not judged"}],
		"findings": [{"kind": "blocking", "text": "TestThing fails."}, {"kind": "note", "text": "Long name."}, {"text": "No kind."}]}`)})
	if failure != "" {
		t.Fatal(failure)
	}
	eq(t, "note", out["note"], "Closed: your verdict goes to the plan's owner, and its blocking findings to the agent that corrects them. Your work is done; end now.")
	yes, no := true, false
	want := plans.StepVerdict{
		Criteria: []plans.CriterionVerdict{{Criterion: 1, Met: &yes, Evidence: "go build ./... said nothing"},
			{Criterion: 2, Met: &no, Evidence: "TestThing fails"}, {Evidence: "not judged"}},
		Findings: []koewire.PlanFinding{{Kind: koewire.PlanFindingKindBlocking, Text: "TestThing fails."}, {Kind: koewire.PlanFindingKindNote, Text: "Long name."}, {Text: "No kind."}},
	}
	if got := steps.reports[len(steps.reports)-1]; len(steps.reports) != 3 || got.Verdict == nil || !reflect.DeepEqual(*got.Verdict, want) ||
		got.Handoff != (koewire.PlanHandoff{}) || steps.jobs[2].Role != plans.AgentReviewer {
		t.Errorf("the verdict given to the run service: %+v", got.Verdict)
	}

	f.fails(t, f.std, "answer_step", nil, "answer_step failed: missing `step`")
	out = f.ok(t, "answer_step", Args{"step": "1", "answer": "Postgres."})
	eq(t, "step", out["step"], "#1 «Only»")
	out = f.ok(t, "skip_step", Args{"step": "Only"})
	eq(t, "status", out["status"], "drafting")
	// Another round of corrections is asked without an answer.
	f.fails(t, f.std, "answer_step", Args{"step": "1", "answer": "x", "another_round": true},
		"answer_step failed: `another_round` goes without `answer`: the correction is of what the review found")
	f.ok(t, "answer_step", Args{"step": "1", "another_round": true})
	if got := strings.Join(steps.asked, "; "); got != "answer 1 Postgres.; skip Only; another round 1" {
		t.Errorf("asked of the run service: %s", got)
	}

	// add_steps from the agent of a step adds where that agent is: who
	// adds is its live job, by ancestry, whatever the call says of the
	// plan; from a reviewer it is not a tool, and from whoever plans it
	// is the plan's own edit, which the run service is not asked.
	if err := jobs.Add(plans.AgentJob{ID: "w-3", Role: plans.AgentWorker, PlanID: rec.Plan.ID, WorkStepID: rec.Plan.Steps[0].ID}); err != nil {
		t.Fatal(err)
	}
	// It is answered with every step its step has added so far, so a
	// call that was sent twice is read there: the same step, twice.
	own := rec.Plan.Steps[0]
	steps.rec.Plan.Steps = []koewire.PlanStep{own,
		{ID: "a", Number: 2, Title: "Part", ParentID: &own.ID, AddedBy: &own.ID}, {ID: "b", Number: 3, Title: "Part", ParentID: &own.ID, AddedBy: &own.ID},
		{ID: "c", Number: 4, Title: "Another's", AddedBy: new("a")}}
	one := jsonArg(t, `[{"title": "Part"}]`)
	out, failure = f.call(t, Call{Job: "w-3", Role: catalog.RoleWorker}, "add_steps", Args{"plan": "99", "parent": "1", "before": "", "steps": one})
	if failure != "" {
		t.Fatal(failure)
	}
	if got := steps.asked[len(steps.asked)-1]; got != `grow "1" "" 1` || len(steps.grown) != 1 || steps.grown[0].ID != "w-3" ||
		steps.grown[0].WorkStepID != rec.Plan.Steps[0].ID || fmt.Sprint(out["max_added_steps"]) != "30" || fmt.Sprint(out["added_steps"]) != "3" ||
		fmt.Sprint(out["added_by_your_step"]) != "[#2 «Part» #3 «Part»]" {
		t.Errorf("add_steps of a step's agent: %s, %+v, %v", got, steps.grown, out)
	}
	if _, ok := catalog.LookupForRole(catalog.RoleReviewer, "add_steps"); ok {
		t.Error("a reviewer has add_steps")
	}
	out = f.ok(t, "add_steps", Args{"steps": one})
	if _, told := out["added_by_your_step"]; told || len(steps.grown) != 1 {
		t.Errorf("add_steps of whoever plans went to the run service: %+v, %v", steps.grown, out)
	}
}

// get_plan shows what a review left: its verdict whole with `step`, what
// it found in its line of the tree (whether it passed, the criteria met
// and its findings by kind, with where to read them), the review a step
// the engine added follows, and the plan marked unreviewed, with the step
// it is for, when a step changed files that no review covers.
func TestGetPlanShowsTheReview(t *testing.T) {
	f := newPlanFixture(t)
	f.ok(t, "create_plan", Args{"title": "Steps", "steps": jsonArg(t, `[{"title": "Block",
		"contract": {"criteria": [{"text": "It builds.", "check": "go build ./..."}, {"text": "Its tests pass.", "check": "go test ./..."}]},
		"steps": [{"title": "Build"}, {"title": "Review", "kind": "review"}]}]`)})
	rec, err := f.svc.ResolvePlan(planProjA, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := f.ok(t, "get_plan", nil); got["unreviewed"] != nil {
		t.Errorf("a plan that changed nothing: unreviewed %v", got["unreviewed"])
	}
	// The build changed files and its review has a blocking finding, whose
	// correction and the review of it are in the plan, still to do, as the
	// engine adds them.
	at, begun, ended := int64(1), "1111111", "2222222"
	if _, err := f.store.Update(rec.Plan.ID, func(r *plans.Record) error {
		build, review := &r.Plan.Steps[1], &r.Plan.Steps[2]
		build.StartedAt, build.FinishedAt, build.StartCommit, build.EndCommit = &at, &at, &begun, &ended
		review.StartedAt, review.FinishedAt = &at, &at
		review.Verdict = &koewire.PlanStepVerdict{
			Criteria: []koewire.PlanCriterionVerdict{{Met: true, Evidence: "go build ./... said nothing"}, {Met: false, Evidence: "TestThing fails"}},
			Findings: []koewire.PlanFinding{{Kind: koewire.PlanFindingKindBlocking, Text: "TestThing fails."}, {Kind: koewire.PlanFindingKindNote, Text: "Long name."}},
		}
		parent := r.Plan.Steps[0].ID
		r.Plan.Steps = append(r.Plan.Steps, koewire.PlanStep{ID: "00000000-0000-4000-8000-000000000004", Number: 4, Title: "Correct what review #3 found",
			Kind: koewire.PlanStepKindWork, Mode: koewire.PlanStepModeSerial, ParentID: &parent, DependsOn: []string{}, Auto: true, ReviewID: &review.ID},
			koewire.PlanStep{ID: "00000000-0000-4000-8000-000000000005", Number: 5, Title: "Review the correction of what #3 found",
				Kind: koewire.PlanStepKindReview, Mode: koewire.PlanStepModeSerial, ParentID: &parent, DependsOn: []string{}, Auto: true, ReviewID: &review.ID})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	const counts = "1 of 2 criteria met; findings: 1 blocking, 1 note, 0 preexisting (get_plan with `step` 3 gives the verdict in full)"
	const verdict = `{"criteria":[{"criterion":1,"evidence":"go build ./... said nothing","met":true},{"criterion":2,"evidence":"TestThing fails","met":false}],` +
		`"findings":[{"kind":"blocking","text":"TestThing fails."},{"kind":"note","text":"Long name."}]}`
	const correction = `{"auto":true,"follows_review":3,"number":4,"status":"ready","title":"Correct what review #3 found"}`
	// shows is what get_plan gives of the review, with the step and in the
	// plan's tree, whose steps after it are those of rest.
	shows := func(found, rest string) map[string]any {
		t.Helper()
		review := f.ok(t, "get_plan", Args{"step": "Review"})
		if s := asJSON(t, review["verdict"]); s != verdict || review["handoff"] != nil || review["review"] != found {
			t.Errorf("get_plan of a review step: review %q, want %q; verdict:\n%s\nwant:\n%s", review["review"], found, s, verdict)
		}
		got := f.ok(t, "get_plan", nil)
		tree := `[{"has_contract":true,"mode":"serial","number":1,"status":"running","steps":[` +
			`{"number":2,"status":"done","title":"Build"},{"kind":"review","number":3,"review":"` + found + `","status":"done","title":"Review"},` +
			rest + `],"title":"Block","took":"1 round of corrections"}]`
		if s := asJSON(t, got["steps"]); s != tree {
			t.Errorf("get_plan's steps:\n%s\nwant:\n%s", s, tree)
		}
		return got
	}
	// A review that failed and is being corrected says so and no more, and
	// the review of its correction is the one that will cover the build.
	got := shows("not passed: "+counts,
		correction+`,{"auto":true,"follows_review":3,"kind":"review","number":5,"status":"pending","title":"Review the correction of what #3 found"}`)
	if got["unreviewed"] != nil {
		t.Errorf("a plan whose correction has its review still to run: unreviewed %v", got["unreviewed"])
	}
	// With the review of the correction taken away, the review counts as
	// taken with its blocking findings and no other follows it: get_plan
	// says which step's changes no review covers, as plan_status does.
	if _, err := f.store.Update(rec.Plan.ID, func(r *plans.Record) error {
		r.Plan.Steps = r.Plan.Steps[:4]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got = shows("not passed, and its correction has no review of its own, so it counts as taken with its blocking findings: "+counts, correction)
	const unreviewed = "Unreviewed: no review covers what #2 «Build» changed in its repository."
	if got["unreviewed"] != unreviewed {
		t.Errorf("a plan whose changes no review covers: unreviewed %v", got["unreviewed"])
	}
	if status := f.text(t, f.std, "plan_status", Args{"plan": 1}); !strings.Contains(status, unreviewed) {
		t.Errorf("plan_status of a plan whose changes no review covers:\n%s", status)
	}
}

// get_plan tells a stopped step to the plan's owner, who reads it through
// the tools: what the stop tells its owner, with the tools that answer it,
// and not the text a person reads in a client, which names none. In the
// tree and with `step` alike.
func TestGetPlanTellsAStopToItsOwner(t *testing.T) {
	f := newPlanFixture(t)
	f.ok(t, "create_plan", Args{"title": "Steps", "steps": jsonArg(t, `[{"title": "Plan", "planner": true}]`)})
	rec, err := f.svc.ResolvePlan(planProjA, "")
	if err != nil {
		t.Fatal(err)
	}
	const told = "its agent asked to add 4 steps and the plan's limit of steps added while it runs is 12. " +
		"Raise the limit (update_plan with `max_added_steps`) or remove steps that have not started (remove_step)"
	person := texts.PlanStopGrowth(4, 10, 12)
	at := int64(1)
	if _, err := f.store.Update(rec.Plan.ID, func(r *plans.Record) error {
		s := &r.Plan.Steps[0]
		s.StartedAt = &at
		s.Stop = &koewire.PlanStop{Reason: koewire.PlanStopReasonGrowth, Text: person, At: 2}
		r.StepsPrivate = map[string]plans.StepPrivate{s.ID: {Told: told}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := `{"reason":"growth","text":` + asJSON(t, told) + `}`
	tree, _ := f.ok(t, "get_plan", nil)["steps"].([]any)
	if len(tree) != 1 {
		t.Fatalf("get_plan's steps: %v", tree)
	}
	if line, _ := tree[0].(map[string]any); asJSON(t, line["stop"]) != want {
		t.Errorf("the stop in get_plan's steps:\n%s\nwant:\n%s", asJSON(t, line["stop"]), want)
	}
	if got := asJSON(t, f.ok(t, "get_plan", Args{"step": "1"})["stop"]); got != want {
		t.Errorf("the stop in get_plan of the step:\n%s\nwant:\n%s", got, want)
	}
	if strings.Contains(told, person.Text) || strings.Contains(person.Text, "max_added_steps") {
		t.Fatalf("the two wordings of this test say the same: %s", person.Text)
	}
}

// get_plan says what each step took and what the plan's agents spent so
// far, in the words plan_status and the plan's document use: the agents
// launched, their time and their tokens as they told them, and that they
// told none when they did not. A step no agent was launched for says
// nothing, and so does a plan none ran in. What is derived when the plan is
// sent is not kept: a save that carries it leaves it out.
func TestGetPlanShowsWhatAStepTook(t *testing.T) {
	f := newPlanFixture(t)
	f.ok(t, "create_plan", Args{"title": "Steps", "steps": jsonArg(t, `[{"title": "One"}, {"title": "Two"}, {"title": "Three"}]`)})
	rec, err := f.svc.ResolvePlan(planProjA, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := f.ok(t, "get_plan", nil); got["spent"] != nil || asJSON(t, got["steps"]) !=
		`[{"number":1,"status":"ready","title":"One"},{"number":2,"status":"pending","title":"Two"},{"number":3,"status":"pending","title":"Three"}]` {
		t.Errorf("get_plan of a plan no agent ran in: %s", asJSON(t, got))
	}
	at, agent := int64(1), "claude_code"
	if _, err := f.store.Update(rec.Plan.ID, func(r *plans.Record) error {
		one, two := &r.Plan.Steps[0], &r.Plan.Steps[1]
		one.StartedAt, one.FinishedAt = &at, &at
		one.Usage = &koewire.AgentUsage{WallClockMs: 125_000, Turns: 9, InputTokens: 31_200, OutputTokens: 450, Models: []string{"opus"}}
		one.Metrics = &koewire.PlanStepMetrics{Agents: 2, Agent: &agent, Round: new(int64(7)), Rounds: new(int64(3)),
			Tokens: &koewire.PlanTokens{Agents: 2, Input: new(int64(1_200)), Output: new(int64(450)), CacheRead: new(int64(30_000)), CacheWrite: new(int64(0))}}
		two.StartedAt = &at
		two.Usage = &koewire.AgentUsage{WallClockMs: 4_000, Turns: 1}
		two.Metrics = &koewire.PlanStepMetrics{Agents: 1, Agent: &agent}
		r.Plan.Spend = &koewire.PlanSpend{Agents: 99}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	saved, err := f.store.Get(rec.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if m := saved.Plan.Steps[0].Metrics; saved.Plan.Spend != nil || m == nil || m.Round != nil || m.Rounds != nil || m.Agents != 2 || m.Tokens == nil {
		t.Errorf("a save kept what is derived when sent: spend %s, metrics %s", asJSON(t, saved.Plan.Spend), asJSON(t, m))
	}
	got := f.ok(t, "get_plan", nil)
	const one = "2 agents (claude_code; model opus), 2m 5s of agent time, 9 turns; tokens: 1,200 input, 450 output, 30,000 read from cache, 0 written to cache"
	const two = "1 agent (claude_code), 4s of agent time, 1 turn; tokens: not told by its agent"
	want := `[{"number":1,"status":"done","title":"One","took":"` + one + `"},{"number":2,"status":"running","title":"Two","took":"` + two + `"},` +
		`{"number":3,"status":"pending","title":"Three"}]`
	if s := asJSON(t, got["steps"]); s != want {
		t.Errorf("get_plan's steps:\n%s\nwant:\n%s", s, want)
	}
	if got["spent"] != "3 agents (model opus), 2m 9s of agent time, 10 turns; tokens (told by 2 of 3 agents): 1,200 input, 450 output, 30,000 read from cache, 0 written to cache" {
		t.Errorf("get_plan's spent: %v", got["spent"])
	}
	if got["spent_by_template"] != nil {
		t.Errorf("get_plan splits by template what was spent in a plan whose steps have none: %v", got["spent_by_template"])
	}
	if step := f.ok(t, "get_plan", Args{"step": "One"}); step["took"] != one {
		t.Errorf("get_plan of a step: took %v", step["took"])
	}
}

// get_plan splits what the plan's agents spent by the `template` of its
// steps, in the words of the plan's sum: one entry per template, and one
// without `template` for the steps that have none.
func TestGetPlanSplitsWhatWasSpentByTemplate(t *testing.T) {
	f := newPlanFixture(t)
	f.ok(t, "create_plan", Args{"title": "Steps", "steps": jsonArg(t,
		`[{"title": "One", "template": "software-light"}, {"title": "Two", "template": "research"}, {"title": "Three"}, {"title": "Four", "template": "software-light"}]`)})
	rec, err := f.svc.ResolvePlan(planProjA, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := f.ok(t, "get_plan", nil); got["spent_by_template"] != nil {
		t.Errorf("get_plan of a plan no agent ran in: %v", got["spent_by_template"])
	}
	at, agent := int64(1), "claude_code"
	if _, err := f.store.Update(rec.Plan.ID, func(r *plans.Record) error {
		for i, took := range []struct {
			agents int64
			usage  koewire.AgentUsage
			tokens *koewire.PlanTokens
		}{
			{2, koewire.AgentUsage{WallClockMs: 125_000, Turns: 9, Models: []string{"opus"}}, &koewire.PlanTokens{Agents: 2, Input: new(int64(1_200)),
				Output: new(int64(450)), CacheRead: new(int64(30_000)), CacheWrite: new(int64(0))}},
			{1, koewire.AgentUsage{WallClockMs: 4_000, Turns: 1}, nil},
			{1, koewire.AgentUsage{WallClockMs: 1_000, Turns: 2}, nil},
			{1, koewire.AgentUsage{WallClockMs: 60_000, Turns: 4, Models: []string{"sonnet"}}, &koewire.PlanTokens{Agents: 1, Input: new(int64(800)),
				Output: new(int64(50)), CacheRead: new(int64(0)), CacheWrite: new(int64(0))}},
		} {
			s := &r.Plan.Steps[i]
			s.StartedAt, s.FinishedAt = &at, &at
			s.Usage, s.Metrics = &took.usage, &koewire.PlanStepMetrics{Agents: took.agents, Agent: &agent, Tokens: took.tokens}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got := f.ok(t, "get_plan", nil)
	want := `[{"spent":"3 agents (models opus, sonnet), 3m 5s of agent time, 13 turns; tokens: 2,000 input, 500 output, 30,000 read from cache, 0 written to cache","template":"software-light"},` +
		`{"spent":"1 agent, 4s of agent time, 1 turn; tokens: not told by its agent","template":"research"},` +
		`{"spent":"1 agent, 1s of agent time, 2 turns; tokens: not told by its agent"}]`
	if s := asJSON(t, got["spent_by_template"]); s != want {
		t.Errorf("get_plan's spent_by_template:\n%s\nwant:\n%s", s, want)
	}
	if got["spent"] != "5 agents (models opus, sonnet), 3m 10s of agent time, 16 turns; tokens (told by 3 of 5 agents): 2,000 input, 500 output, 30,000 read from cache, 0 written to cache" {
		t.Errorf("get_plan's spent: %v", got["spent"])
	}
}
