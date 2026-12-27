// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The agent and the model of a project in its plans.

const codexModel = "gpt-5.1-codex"

// projectAgentCase is a project's agent, what the work chooses and the
// agent and model that must do it. Gemini is the default agent of plans,
// OpenCode is not allowed in plans and ManualOnly cannot run unattended.
type projectAgentCase struct {
	name                     string
	project, projectModel    string
	chosenAgent, chosenModel string
	agent, model             string
}

var projectAgentCases = []projectAgentCase{
	{"project without an agent", "", "", "", "", "gemini", ""},
	{"the project's", "codex", codexModel, "", "", "codex", codexModel},
	{"the project's, without a model", "codex", "", "", "", "codex", ""},
	{"another agent chosen", "codex", codexModel, "claude_code", "", "claude_code", ""},
	{"the project's agent chosen", "codex", codexModel, "codex", "", "codex", codexModel},
	{"model no longer offered", "codex", "", "", "opus", "codex", ""},
	{"a model chosen", "claude_code", "opus", "", "haiku", "claude_code", "haiku"},
	{"not allowed in plans", "opencode", "some-model", "", "", "gemini", ""},
	{"cannot run unattended", "manualOnly", "some-model", "", "", "gemini", ""},
	{"not in the catalogue", "gone", "some-model", "", "", "gemini", ""},
}

func projectAgentFixture(t *testing.T, c projectAgentCase) *buildFixture {
	t.Helper()
	settings := &fakeAgentSettings{plan: "gemini"}
	settings.allow("opencode", false)
	cat := unattendedCatalog()
	cat["opencode"] = provider.AgentInfo{ID: "opencode", Kind: koewire.AgentProviderOpencode, Name: "OpenCode", Available: true, Unattended: true, ModelChoice: true}
	f := newBuildFixtureWith(t, plans.Settings{}, func(cfg *plans.RunConfig) {
		cfg.Catalog, cfg.AgentSettings = cat, settings
	})
	f.tellLaunches(t, cat, settings)
	newRepo(t, f.root, "app")
	f.projects.setAgent(projA, c.project, c.projectModel)
	return f
}

// wantRuns checks the one agent that works in the plan, and that the plan
// waits for none.
func (c projectAgentCase) wantRuns(t *testing.T, f *buildFixture, planID string) {
	t.Helper()
	run := f.running()
	if len(run) != 1 {
		t.Fatalf("%d agents working, want one on %s", len(run), c.agent)
	}
	if got := jobAgentID(run[0]); got != c.agent || run[0].Model != c.model {
		t.Errorf("works %s with the model %q, want %s with %q", got, run[0].Model, c.agent, c.model)
	}
	if n := f.count(plans.RunHeld, planID); n != 0 || len(f.holds(t, planID)) != 0 {
		t.Errorf("the plan waits: told %d times, holds %+v", n, f.holds(t, planID))
	}
}

func jobAgentID(j provider.PrintJob) string {
	if j.Agent != "" {
		return j.Agent
	}
	return string(j.Kind)
}

// A step runs its own agent, else the project's when plans may run it, else
// the default agent of plans; the project's model goes with the project's
// agent alone, and a model of the step wins.
func TestStepRunsTheProjectsAgent(t *testing.T) {
	for _, c := range projectAgentCases {
		t.Run(c.name, func(t *testing.T) {
			f := projectAgentFixture(t, c)
			rec, _, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str("Steps"),
				Steps: []plans.StepInput{{Title: "One", Brief: "Do it."}}})
			if err != nil {
				t.Fatal(err)
			}
			// As the plan keeps them: what may be chosen is checked below.
			if _, err := f.s.Update(rec.Plan.ID, func(r *plans.Record) error {
				r.Plan.Steps[0].Agent, r.Plan.Steps[0].Model = koewire.OptString(c.chosenAgent), koewire.OptString(c.chosenModel)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			// What it says before it starts is what it is launched with, and
			// what it keeps.
			f.runs.AgentSettingsChanged()
			want := launchText(c.agent, c.model)
			if got := f.launches(t); got[1] != want {
				t.Errorf("says %q before it starts, want %q", got[1], want)
			}
			f.start(t, rec.Plan.ID)
			c.wantRuns(t, f, rec.Plan.ID)
			if got := f.launches(t); got[1] != want {
				t.Errorf("says %q once launched, want %q", got[1], want)
			}
		})
	}
}

// A model alone is checked against the agent that will do the step, the
// project's when it has one, and not the default agent of plans.
func TestStepModelOfTheProjectsAgent(t *testing.T) {
	f := newService(t)
	f.projects.setAgent(projA, "codex", "")
	svc, err := plans.NewService(plans.ServiceDeps{Store: f.s, Projects: f.projects, Catalog: unattendedCatalog(), AgentSettings: &fakeAgentSettings{}})
	if err != nil {
		t.Fatal(err)
	}
	create := func(model string) (plans.Record, error) {
		rec, _, err := svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str("Steps"), Steps: []plans.StepInput{{Title: "A", Model: model}}})
		return rec, err
	}
	rec, err := create(codexModel)
	if err != nil {
		t.Fatalf("a model of the project's agent: %v", err)
	}
	if _, err := create("opus"); rpcCode(err) != koewire.RPCErrorCodeInvalidParams || detailCode(err) != "plan_model_not_offered" {
		t.Errorf("a model of the default agent of plans: %v", err)
	}
	if _, _, err := svc.UpdateStep(f.user, rec.Plan.ID, "1", plans.StepChanges{Model: str("opus")}); rpcCode(err) != koewire.RPCErrorCodeInvalidParams {
		t.Errorf("update_step with a model of the default agent of plans: %v", err)
	}
	f.projects.setAgent(projA, "", "")
	if _, err := create("opus"); err != nil {
		t.Errorf("without a project's agent, a model of the default one: %v", err)
	}
}

// A model goes with its agent: update_step that names another agent and no
// model drops the model of the agent the step had, so the new one runs its
// own default and never a model that is not its own, also when it would
// take any name; one that names the same agent keeps it, and one that
// names a model with the agent gets that model.
func TestStepGivenAnotherAgentLosesTheModelOfTheOldOne(t *testing.T) {
	f := newService(t)
	svc, err := plans.NewService(plans.ServiceDeps{Store: f.s, Projects: f.projects, Catalog: unattendedCatalog(), AgentSettings: &fakeAgentSettings{}})
	if err != nil {
		t.Fatal(err)
	}
	rec, _, err := svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str("Steps"), Steps: []plans.StepInput{{Title: "A", Agent: "codex", Model: codexModel}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name        string
		change      plans.StepChanges
		agent, want string
	}{
		{"the same agent", plans.StepChanges{Agent: str("codex")}, "codex", codexModel},
		{"another agent", plans.StepChanges{Agent: str("gemini")}, "gemini", ""},
		{"another agent and its model", plans.StepChanges{Agent: str("codex"), Model: str(codexModel)}, "codex", codexModel},
		{"the default agent", plans.StepChanges{Agent: str("")}, "", ""},
	} {
		got, _, err := svc.UpdateStep(f.user, rec.Plan.ID, "1", c.change)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if s := got.Plan.Steps[0]; text(s.Agent) != c.agent || text(s.Model) != c.want {
			t.Errorf("%s: the step runs %q %q, want %q %q", c.name, text(s.Agent), text(s.Model), c.agent, c.want)
		}
	}
}

// Another agent of the project is of the agents launched from then on: the
// one at work goes on with its own.
func TestProjectAgentChangedWhileAPlanRuns(t *testing.T) {
	f := projectAgentFixture(t, projectAgentCase{project: "codex", projectModel: codexModel})
	rec, _, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{Title: str("Two"),
		Steps: []plans.StepInput{{Title: "One", Brief: "First."}, {Title: "Two", Brief: "Second."}}})
	if err != nil {
		t.Fatal(err)
	}
	f.start(t, rec.Plan.ID)
	first := f.running()[0]
	f.projects.setAgent(projA, "claude_code", "opus")
	f.runs.ProjectAgentChanged(projA, "codex")
	f.runs.Wait()
	if run := f.running(); len(run) != 1 || run[0].ID != first.ID || jobAgentID(run[0]) != "codex" || run[0].Model != codexModel {
		t.Fatalf("the agent at work changed: %+v", run)
	}
	f.do(t, 1, "one.txt")
	if run := f.running(); len(run) != 1 || jobAgentID(run[0]) != "claude_code" || run[0].Model != "opus" {
		t.Fatalf("the next one: %+v, want Claude Code with opus", run)
	}
}

// A plan that waits for the project's agent, at its usage limit, goes on
// with the new one as soon as the project changes, with no time passed.
func TestProjectAgentChangedWakesThePlan(t *testing.T) {
	f := projectAgentFixture(t, projectAgentCase{project: "codex"})
	rec := f.launchableSteps(t, "Waits", "app")
	planID := rec.Plan.ID
	f.start(t, planID)
	f.exit(t, f.running()[0].ID, agentExit(t, codexLimit, f.clock(), provider.ExternalUsageLimit))
	f.runs.Wait()
	if holds := f.holds(t, planID); len(f.running()) != 0 || len(holds) != 1 || holds[0].Agent != "codex" {
		t.Fatalf("running %+v, holds %+v; want the plan waiting for Codex", f.running(), holds)
	}
	f.projects.setAgent(projA, "claude_code", "")
	f.runs.ProjectAgentChanged(projA, "codex")
	f.runs.Wait()
	if run := f.running(); len(run) != 1 || jobAgentID(run[0]) != "claude_code" {
		t.Fatalf("running %+v, want its step on Claude Code", run)
	}
	if holds := f.holds(t, planID); len(holds) != 0 {
		t.Errorf("the hold stayed: %+v", holds)
	}
}
