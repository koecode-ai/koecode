// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/wire/koewire"
)

const (
	planProjA = "aaaaaaaa-0000-4000-8000-00000000000a"
	planProjB = "bbbbbbbb-0000-4000-8000-00000000000b"
)

type planFixture struct {
	tl    *Tools
	svc   *plans.Service
	store *plans.Store
	root  string
	// std is a standard session of projA; koe the orchestrator.
	std, koe Call
}

func newPlanFixture(t *testing.T) *planFixture {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	pa := planProjA
	ls := &liveSessions{
		projects: []koewire.Project{
			{ID: planProjA, Name: "Alpha", RootDirectory: &root},
			{ID: planProjB, Name: "Beta"},
		},
		sessions: []koewire.Session{
			{ID: "s-1", Name: "web", ProjectID: &pa},
			{ID: "koe", Name: "Koe"},
			{ID: "lone", Name: "lone"},
		},
	}
	store, err := plans.Open(plans.Config{Dir: filepath.Join(t.TempDir(), "plans")})
	if err != nil {
		t.Fatal(err)
	}
	deps := plans.ServiceDeps{Store: store, Projects: ls}
	svc, err := plans.NewService(deps)
	if err != nil {
		t.Fatal(err)
	}
	return &planFixture{
		tl:    New(Deps{Sessions: ls, Plans: svc}),
		svc:   svc,
		store: store,
		root:  root,
		std:   Call{Session: "s-1"},
		koe:   Call{Session: "koe", Role: catalog.RoleOrchestrator},
	}
}

// call runs tool for c and returns its JSON response, or its error text.
func (f *planFixture) call(t *testing.T, c Call, tool string, args Args) (map[string]any, string) {
	t.Helper()
	if args == nil {
		args = Args{}
	}
	res := f.tl.Run(c, tool, args)
	if res == nil || len(res.Content) != 1 || res.Content[0].Text == nil {
		t.Fatalf("%s: %+v", tool, res)
	}
	text := *res.Content[0].Text
	if res.IsError != nil && *res.IsError {
		return nil, text
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s: not JSON: %v\n%s", tool, err, text)
	}
	return out, ""
}

// ok runs tool for the standard session and fails the test on an error.
func (f *planFixture) ok(t *testing.T, tool string, args Args) map[string]any {
	t.Helper()
	out, failure := f.call(t, f.std, tool, args)
	if failure != "" {
		t.Fatalf("%s: %s", tool, failure)
	}
	return out
}

// fails runs tool for c and checks its error text.
func (f *planFixture) fails(t *testing.T, c Call, tool string, args Args, want string) {
	t.Helper()
	out, failure := f.call(t, c, tool, args)
	if failure != want {
		t.Errorf("%s(%v):\n got %q (%v)\nwant %q", tool, args, failure, out, want)
	}
}

func (f *planFixture) createSteps(t *testing.T, args Args) map[string]any {
	t.Helper()
	args["steps"] = jsonArg(t, `[{"title":"Login","brief":"Sign in"},{"title":"Home","brief":"Home page","depends_on":["Login"]}]`)
	return f.ok(t, "create_plan", args)
}
func (f *planFixture) basic(t *testing.T) string {
	t.Helper()
	out := f.createSteps(t, Args{"title": "Web", "goal": "The site"})
	return out["plan"].(map[string]any)["id"].(string)
}

func (f *planFixture) setStatus(t *testing.T, planID string, st koewire.PlanStatus) {
	t.Helper()
	if _, err := f.store.Update(planID, func(r *plans.Record) error { r.Plan.Status = st; return nil }); err != nil {
		t.Fatal(err)
	}
}

// at is the value at a path of keys and indexes in a JSON response.
func at(t *testing.T, v any, path ...any) any {
	t.Helper()
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, ok := v.(map[string]any)
			if !ok {
				t.Fatalf("%v: not an object at %q", path, k)
			}
			v = m[k]
		case int:
			a, ok := v.([]any)
			if !ok || k >= len(a) {
				t.Fatalf("%v: no item %d", path, k)
			}
			v = a[k]
		}
	}
	return v
}

func eq(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %#v, want %#v", what, got, want)
	}
}

func TestPlanToolsListPlans(t *testing.T) {
	f := newPlanFixture(t)
	eq(t, "empty", f.ok(t, "list_plans", nil), map[string]any{"project": "Alpha", "plans": []any{}})
	id := f.basic(t)
	f.createSteps(t, Args{"title": "Docs"})
	out := f.ok(t, "list_plans", nil)
	// Newest first, as planSummary gives them.
	eq(t, "plans", out["plans"], []any{
		map[string]any{"id": at(t, out, "plans", 0, "id"), "number": 2.0, "title": "Docs", "status": "drafting", "steps": 2.0},
		map[string]any{"id": id, "number": 1.0, "title": "Web", "status": "drafting", "steps": 2.0},
	})
	// Another project by name (any case) or UUID.
	eq(t, "Beta", f.ok(t, "list_plans", Args{"project": "beta"}), map[string]any{"project": "Beta", "plans": []any{}})
	eq(t, "Beta by id", f.ok(t, "list_plans", Args{"project": planProjB})["project"], "Beta")
	f.fails(t, f.std, "list_plans", Args{"project": "Gamma"}, "list_plans failed: project 'Gamma' not found (use UUID or exact name)")
	f.fails(t, f.std, "list_plans", Args{"project": "alp"}, "list_plans failed: project 'alp' not found (use UUID or exact name)")
	f.fails(t, Call{Session: "lone"}, "list_plans", nil, "list_plans failed: this session has no project; pass `project` (UUID or exact name)")
	f.fails(t, Call{Session: "gone"}, "list_plans", nil, "list_plans failed: this session has no project; pass `project` (UUID or exact name)")
}

// create_plan makes a plan of steps, and refuses one without them with a
// text that leads to the templates.
func TestPlanToolsCreatePlan(t *testing.T) {
	f := newPlanFixture(t)
	one := jsonArg(t, `[{"title": "Build", "brief": "Build it."}]`)
	out := f.ok(t, "create_plan", Args{"title": "  Migración ", "goal": " Move it ", "agent_timeout_minutes": 90.0, "steps": one})
	plan := out["plan"].(map[string]any)
	id := plan["id"].(string)
	eq(t, "success", out["success"], true)
	eq(t, "summary", []any{plan["number"], plan["title"], plan["status"]}, []any{1.0, "Migración", "drafting"})
	if _, err := os.Stat(f.store.FilePath(id)); err != nil {
		t.Errorf("the plan's file: %v", err)
	}
	rec, err := f.store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if p := rec.Plan; p.Goal != "Move it" || p.AgentTimeoutMinutes == nil || *p.AgentTimeoutMinutes != 90 || !plans.HasSteps(&p) {
		t.Errorf("plan: %+v", p)
	}
	// A second open plan: the note tells to pass `plan`.
	out = f.ok(t, "create_plan", Args{"title": "Docs", "steps": one})
	eq(t, "note", out["note"], "The project has other open plans (1 «Migración»): pass `plan: 2` in every call about this one. It can run alongside them only in separate folders.")

	// A plan is made of steps: none, or an empty list, is refused.
	f.fails(t, f.std, "create_plan", Args{"title": "X"}, "create_plan failed: "+plans.NoStepsText)
	f.fails(t, f.std, "create_plan", Args{"title": "X", "steps": []any{}}, "create_plan failed: "+plans.NoStepsText)
	f.fails(t, f.std, "create_plan", Args{"title": "  ", "steps": one}, "create_plan failed: missing `title`")
	f.fails(t, f.std, "create_plan", Args{"title": "X", "agent_timeout_minutes": "soon", "steps": one},
		"create_plan failed: agent_timeout_minutes must be a whole number of minutes")
	f.fails(t, f.std, "create_plan", Args{"title": "X", "agent_timeout_minutes": 5.0, "steps": one},
		"create_plan failed: agent_timeout_minutes must be between 15 and 720 (0 uses the app setting)")
	f.fails(t, Call{Session: "lone"}, "create_plan", Args{"title": "X", "steps": one},
		"create_plan failed: this session has no project; pass `project` (UUID or exact name)")
	// None of the failures created a plan.
	if n := len(f.svc.List(planProjA)); n != 2 {
		t.Errorf("%d plans, want 2", n)
	}
	// A numeric string is minutes too.
	out = f.ok(t, "create_plan", Args{"title": "Y", "agent_timeout_minutes": " 30 ", "project": "Beta", "steps": one})
	if rec, _ := f.store.Get(out["plan"].(map[string]any)["id"].(string)); rec.Plan.ProjectID != planProjB || *rec.Plan.AgentTimeoutMinutes != 30 {
		t.Errorf("plan of Beta: %+v", rec.Plan)
	}
}

func TestPlanToolsGetPlan(t *testing.T) {
	f := newPlanFixture(t)
	f.fails(t, f.std, "get_plan", nil,
		"get_plan failed: project 'Alpha' has no open plan; pass `plan` (UUID or number, see list_plans) or create one with create_plan")
	id := f.basic(t)
	out := f.ok(t, "get_plan", nil)
	eq(t, "agent_timeout_source", out["agent_timeout_source"], "app setting")
	eq(t, "agent_timeout_minutes", out["agent_timeout_minutes"], 60.0)
	eq(t, "goal", out["goal"], "The site")
	eq(t, "project", out["project"], "Alpha")
	if _, ok := out["overlaps"]; ok {
		t.Errorf("overlaps without another plan: %v", out["overlaps"])
	}

	// By number and by UUID; a plan of another project is not found.
	eq(t, "by number", f.ok(t, "get_plan", Args{"plan": "1"})["id"], id)
	eq(t, "by uuid", f.ok(t, "get_plan", Args{"plan": strings.ToUpper(id)})["id"], id)
	f.fails(t, f.std, "get_plan", Args{"plan": "9"}, "get_plan failed: plan '9' not found in project 'Alpha' (see list_plans)")
	f.fails(t, f.std, "get_plan", Args{"plan": id, "project": "Beta"}, "get_plan failed: plan '"+id+"' not found in project 'Beta' (see list_plans)")

	// Two open plans and no `plan`, the most urgent first.
	f.createSteps(t, Args{"title": "Docs"})
	f.setStatus(t, id, koewire.PlanStatusNeedsAttention)
	f.fails(t, f.std, "get_plan", nil,
		"get_plan failed: project 'Alpha' has 2 open plans: 1 «Web» (needsAttention), 2 «Docs» (drafting); pass `plan` (its number or UUID)")

	// The second plan works in the same folder as the first, which holds it.
	out = f.ok(t, "get_plan", Args{"plan": "2"})
	folder, _ := filepath.EvalSymlinks(f.root)
	eq(t, "overlaps", out["overlaps"], []any{map[string]any{"plan": 1.0, "title": "Web", "status": "needsAttention", "folders": []any{folder}}})

	// Settings of the plan: its own limit, models, the time the machine slept.
	f.ok(t, "update_plan", Args{"plan": "1", "agent_timeout_minutes": 120.0})
	if _, err := f.store.Update(id, func(r *plans.Record) error { ms := int64(150_000); r.Plan.SleepMs = &ms; return nil }); err != nil {
		t.Fatal(err)
	}
	out = f.ok(t, "get_plan", Args{"plan": "1"})
	eq(t, "own limit", []any{out["agent_timeout_minutes"], out["agent_timeout_source"], out["mac_slept_minutes"]},
		[]any{120.0, "plan", 2.0})
}

func TestPlanToolsUpdatePlan(t *testing.T) {
	f := newPlanFixture(t)
	id := f.basic(t)
	out := f.ok(t, "update_plan", Args{"title": "Site", "goal": "New goal"})
	eq(t, "summary", at(t, out, "plan", "title"), "Site")
	eq(t, "success", out["success"], true)
	f.fails(t, f.std, "update_plan", Args{"title": " "}, "update_plan failed: title cannot be empty")
	f.setStatus(t, id, koewire.PlanStatusRunning)
	f.fails(t, f.std, "update_plan", Args{"title": "Other"}, "update_plan failed: plan 1 is running; its structure can only change while drafting")
	f.ok(t, "update_plan", Args{"agent_timeout_minutes": 45.0})
	rec, _ := f.store.Get(id)
	if *rec.Plan.AgentTimeoutMinutes != 45 {
		t.Errorf("running plan: %+v", rec.Plan)
	}
	f.ok(t, "update_plan", Args{"agent_timeout_minutes": nil})
	rec, _ = f.store.Get(id)
	if rec.Plan.AgentTimeoutMinutes != nil {
		t.Errorf("cleared: %+v", rec.Plan.AgentTimeoutMinutes)
	}
}

func TestPlanToolsArchiveAndDelete(t *testing.T) {
	f := newPlanFixture(t)
	id := f.basic(t)
	f.setStatus(t, id, koewire.PlanStatusRunning)
	f.fails(t, f.std, "archive_plan", nil, "archive_plan failed: plan 1 is running; abort it before archiving it")
	f.fails(t, f.koe, "delete_plan", Args{"plan": "1", "project": "Alpha"}, "delete_plan failed: plan 1 is running; abort it before deleting it")
	f.setStatus(t, id, koewire.PlanStatusDrafting)

	// Archived, it leaves the open plans and stays.
	out := f.ok(t, "archive_plan", nil)
	eq(t, "archived", out, map[string]any{"success": true, "plan": map[string]any{
		"id": id, "number": 1.0, "title": "Web", "status": "archived", "steps": 2.0,
	}})
	f.fails(t, f.std, "get_plan", nil,
		"get_plan failed: project 'Alpha' has no open plan; pass `plan` (UUID or number, see list_plans) or create one with create_plan")
	eq(t, "kept", at(t, f.ok(t, "get_plan", Args{"plan": "1"}), "status"), "archived")

	// Only the orchestrator deletes, with an explicit plan.
	f.fails(t, f.std, "delete_plan", Args{"plan": "1"},
		"delete_plan failed: delete_plan is only available to the orchestrator; ask the user to delete it from the Plan tab of the project's main session")
	f.fails(t, f.koe, "delete_plan", Args{"project": "Alpha"}, "delete_plan failed: delete_plan needs an explicit `plan` (UUID or number)")
	f.fails(t, f.koe, "delete_plan", Args{"plan": "1"}, "delete_plan failed: this session has no project; pass `project` (UUID or exact name)")
	f.fails(t, f.koe, "delete_plan", Args{"plan": "7", "project": "Alpha"}, "delete_plan failed: plan '7' not found in project 'Alpha' (see list_plans)")
	docs := f.store.Documents().PlanFolder(id)
	if err := os.MkdirAll(docs, 0o700); err != nil {
		t.Fatal(err)
	}
	out, failure := f.call(t, f.koe, "delete_plan", Args{"plan": id, "project": planProjA})
	if failure != "" {
		t.Fatal(failure)
	}
	eq(t, "deleted", out, map[string]any{"success": true, "deleted": "Plan 1 «Web»"})
	for _, path := range []string{f.store.FilePath(id), docs} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s stays: %v", path, err)
		}
	}
	eq(t, "list", f.ok(t, "list_plans", nil)["plans"], []any{})
}

func TestPlanToolsPinPlanAgents(t *testing.T) {
	f := newPlanFixture(t)
	id := f.basic(t)
	f.createSteps(t, Args{"title": "Other", "project": "Beta"})
	jobs := fakeJobs{"j-1": {ID: "j-1", Role: plans.AgentWorker, PlanID: id}}
	f.tl.deps.Jobs = jobs
	worker := Call{Job: "j-1", Role: catalog.RoleWorker}
	out, failure := f.call(t, worker, "get_plan", Args{"project": "Beta", "plan": "1"})
	if failure != "" || out["id"] != id || out["project"] != "Alpha" {
		t.Errorf("worker's get_plan: %v %s", out, failure)
	}
	out, _ = f.call(t, worker, "list_plans", nil)
	eq(t, "worker's list_plans", out["project"], "Alpha")
	if _, err := f.svc.Delete(plans.Actor{Kind: plans.ActorUser}, id); err != nil {
		t.Fatal(err)
	}
	f.fails(t, worker, "get_plan", nil, "get_plan failed: the plan of this step no longer exists")
	delete(jobs, "j-1")
	f.fails(t, worker, "get_plan", nil, "get_plan failed: the plan of this step no longer exists")
}

// Without the plans' service every plan tool fails, never succeeds.
func TestPlanToolsWithoutService(t *testing.T) {
	tl := New(Deps{Sessions: &liveSessions{}})
	for name := range planTools {
		res := tl.Run(Call{Session: "s-1"}, name, Args{})
		if res.IsError == nil || *res.Content[0].Text != name+" failed: plans are not available" {
			t.Errorf("%s: %+v", name, res)
		}
	}
}

// start_plan: its response on the run service, its refusals with "start_plan
// failed: <text>", and no service.
func TestPlanToolsStartPlan(t *testing.T) {
	f := newPlanFixture(t)
	id := f.basic(t)
	f.fails(t, f.std, "start_plan", nil, "start_plan failed: plans cannot be started: this engine runs no plans")

	runs, err := plans.NewRunService(plans.RunConfig{Service: f.svc, Settings: plans.Settings{WorktreeRoot: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	f.tl.deps.Launcher = runs

	f.fails(t, f.std, "start_plan", nil, "start_plan failed: the folder of project 'Alpha' ("+f.root+") is not in a git repository: a plan made of steps works in one")
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", f.root, "-c", "user.name=T", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	out := f.ok(t, "start_plan", Args{"plan": "1"})
	eq(t, "success", out["success"], true)
	eq(t, "status", out["status"], "running")
	eq(t, "branch", out["branch"], "plan/1-web")
	if wts, _ := out["worktrees"].([]any); len(wts) != 1 || !strings.HasSuffix(wts[0].(string), string(filepath.Separator)+filepath.Base(f.root)) {
		t.Errorf("worktrees: %v", out["worktrees"])
	}
	eq(t, "note", out["note"], "Running unattended in the plan's worktrees; your checkout and branch are untouched. You will get [KoeCode] messages when a step stops and waits for you (answer_step or skip_step), when an agent is held, when a block is delivered to the plan branch and when the plan ends; the rest of its progress is in plan_status.")
	if _, ok := out["warning"]; ok {
		t.Error("a warning without completed plans")
	}
	rec, err := f.store.Get(id)
	if err != nil || rec.Plan.Run == nil || rec.Plan.Run.StartedBy == nil || *rec.Plan.Run.StartedBy != "s-1" {
		t.Fatalf("started by: %+v %v", rec.Plan.Run, err)
	}
	f.fails(t, f.std, "start_plan", Args{"plan": "1"}, "start_plan failed: plan 1 is running; only a plan being defined can be started")
}

func TestPlanToolsLifecycle(t *testing.T) {
	f := newPlanFixture(t)
	id := f.basic(t)
	for _, name := range []string{"pause_plan", "resume_plan", "abort_plan", "integrate_plan"} {
		f.fails(t, f.std, name, nil, name+" failed: plans cannot be started: this engine runs no plans")
	}
	runs, err := plans.NewRunService(plans.RunConfig{Service: f.svc, Settings: plans.Settings{WorktreeRoot: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	f.tl.deps.Launcher = runs

	f.fails(t, f.std, "pause_plan", nil, "pause_plan failed: only a running plan can be paused")
	f.fails(t, f.std, "abort_plan", nil, "abort_plan failed: only a launched plan can be aborted")
	f.fails(t, f.std, "integrate_plan", nil, "integrate_plan failed: only a completed plan can be integrated")
	if _, err := f.store.Update(id, func(r *plans.Record) error {
		r.Plan.Status = koewire.PlanStatusRunning
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.fails(t, f.std, "resume_plan", nil, "resume_plan failed: only a paused plan can be resumed")
	for _, step := range []struct{ tool, status string }{
		{"pause_plan", "paused"}, {"resume_plan", "running"}, {"pause_plan", "paused"}, {"abort_plan", "aborted"},
	} {
		out := f.ok(t, step.tool, Args{"plan": "1"})
		eq(t, step.tool+" success", out["success"], true)
		eq(t, step.tool+" status", out["status"], step.status)
	}
	f.fails(t, f.std, "abort_plan", Args{"plan": "1"}, "abort_plan failed: only a launched plan can be aborted")
}
