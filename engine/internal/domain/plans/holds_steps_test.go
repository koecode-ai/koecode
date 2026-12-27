// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The plans of steps of the tests of the holds of agents and of what their
// failures cost: a step per agent, and what a step's agent did or did not
// spend.

// agentsPlan is a plan of steps of projA titled title that can be
// launched, with a step of work per agent of agents (its catalogue id, ""
// for the default agent of plans): for one agent, a step that works in the
// plan's worktree; for several, a parallel step holding one step per
// agent, each in a working copy of its own. workSteps are those steps.
func (f *runFixture) agentsPlan(t *testing.T, title string, agents ...string) plans.Record {
	t.Helper()
	return f.agentsPlanOf(t, projA, title, agents...)
}

// agentsPlanOf is agentsPlan in the project projectID.
func (f *runFixture) agentsPlanOf(t *testing.T, projectID, title string, agents ...string) plans.Record {
	t.Helper()
	work := func(i int) plans.StepInput {
		return plans.StepInput{Title: "Step " + string(rune('a'+i)), Brief: "Do part " + string(rune('a'+i)) + "."}
	}
	var steps []plans.StepInput
	switch len(agents) {
	case 0:
		t.Fatal("a plan of steps needs a step")
	case 1:
		steps = []plans.StepInput{work(0)}
	default:
		parallel := plans.StepInput{Title: "Agents", Mode: koewire.PlanStepModeParallel}
		for i := range agents {
			s := work(i)
			s.Workspace = true
			parallel.Steps = append(parallel.Steps, s)
		}
		steps = []plans.StepInput{parallel}
	}
	rec, _, err := f.svc.CreatePlan(f.user, projectID, plans.PlanFields{Title: str(title), Goal: str("Do the parts."), Steps: steps})
	if err != nil {
		t.Fatal(err)
	}
	// The agents are written in the store, as the service of these
	// fixtures has no catalogue to check them against.
	rec, err = f.s.Update(rec.Plan.ID, func(r *plans.Record) error {
		for i, s := range workSteps(*r) {
			if agents[i] != "" {
				r.Step(s.ID).Agent = &agents[i]
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// newTwoProjectsFixture is newBuildFixtureWith whose projB has a folder of
// its own too, rootB, a repository (twoProjects): the plans of steps of a
// project all work in its folder, so a plan of each project is how two
// plans run at once.
func newTwoProjectsFixture(t *testing.T, settings plans.Settings, more func(*plans.RunConfig)) (f *buildFixture, rootB string) {
	t.Helper()
	rootA := t.TempDir()
	var svc *plans.Service
	f = newBuildFixtureWith(t, settings, func(cfg *plans.RunConfig) {
		svc, rootB = twoProjects(t, cfg.Service.Store(), rootA)
		cfg.Service = svc
		if more != nil {
			more(cfg)
		}
	})
	f.svc, f.root = svc, rootA
	newRepo(t, rootA)
	return f, rootB
}

// twoProjects is a service over store whose projects are projA, at rootA,
// and projB, at a repository of its own whose root it returns. A plan
// launched is given the folder plan-<number>-<id8>, and the ids of the
// fixtures' store share their first 8 characters: a plan being defined in
// projB numbers projB's next plans from 2, so the first plan of each
// project does not share one.
func twoProjects(t *testing.T, store *plans.Store, rootA string) (*plans.Service, string) {
	t.Helper()
	rootB := t.TempDir()
	newRepo(t, rootB)
	svc, err := plans.NewService(plans.ServiceDeps{Store: store, Projects: fakeProjects{
		projA: {ID: projA, Name: "Alpha", RootDirectory: &rootA},
		projB: {ID: projB, Name: "Beta", RootDirectory: &rootB},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.CreatePlan(plans.Actor{Kind: plans.ActorSession, SessionID: "s"}, projB, plans.PlanFields{Title: str("Draft"), Steps: []plans.StepInput{{Title: "Draft"}}}); err != nil {
		t.Fatal(err)
	}
	return svc, rootB
}

// agentsOfStep are the running agents of the step.
func (f *buildFixture) agentsOfStep(stepID string) []provider.PrintJob {
	var out []provider.PrintJob
	for _, j := range f.running() {
		if job, ok := f.jobs.Job(j.ID); ok && job.WorkStepID == stepID {
			out = append(out, j)
		}
	}
	return out
}

// stepAgentOf is the running agent of the step; it fails the test when
// none.
func (f *buildFixture) stepAgentOf(t *testing.T, stepID string) provider.PrintJob {
	t.Helper()
	if a := f.agentsOfStep(stepID); len(a) == 1 {
		return a[0]
	}
	t.Fatalf("no agent of step %s is running; working: %v", stepID, f.working())
	return provider.PrintJob{}
}

// stepOn is the step of work of rec whose agent runs on kind.
func stepOn(t *testing.T, f *buildFixture, rec plans.Record, kind koewire.AgentProvider) koewire.PlanStep {
	t.Helper()
	for _, s := range workSteps(rec) {
		if a := f.agentsOfStep(s.ID); len(a) == 1 && a[0].Kind == kind {
			return s
		}
	}
	t.Fatalf("no step on %s", kind)
	return koewire.PlanStep{}
}

// stepByID is the step with that id as the plan is now.
func (f *svcFixture) stepByID(t *testing.T, planID, stepID string) koewire.PlanStep {
	t.Helper()
	rec := f.get(t, planID)
	s := rec.Step(stepID)
	if s == nil {
		t.Fatalf("no step %s", stepID)
	}
	return *s
}

// wantNothingCounted checks the step was neither stopped nor cut off: what
// happened to its agent cost it nothing.
func (f *svcFixture) wantNothingCounted(t *testing.T, planID, stepID, when string) {
	t.Helper()
	s := f.stepByID(t, planID, stepID)
	if s.Stop != nil || s.Relaunched != nil && *s.Relaunched {
		t.Fatalf("%s: it cost step #%d: stop %+v, relaunched %v", when, s.Number, s.Stop, s.Relaunched)
	}
}
