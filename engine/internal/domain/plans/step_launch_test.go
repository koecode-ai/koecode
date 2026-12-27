// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"context"
	"maps"
	"slices"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// What the steps say they are launched with (PlanStep.launch).

// tellLaunches has the steps of f's plans say what they would be launched
// with, chosen with cat and settings, as the engine makes its service.
func (f *svcFixture) tellLaunches(t *testing.T, cat provider.AgentCatalog, settings plans.AgentSettings) {
	t.Helper()
	svc, err := plans.NewService(plans.ServiceDeps{Store: f.s, Projects: f.projects, Catalog: cat, AgentSettings: settings})
	if err != nil {
		t.Fatal(err)
	}
	f.svc = svc
}

func launchText(agent, model string) string {
	if model == "" {
		return agent
	}
	return agent + " " + model
}

// launches are what the steps sent since the last call say they are
// launched with, the last of each, by the step's number; "" for a step
// sent without it.
func (f *fixture) launches(t *testing.T) map[int64]string {
	t.Helper()
	out := map[int64]string{}
	for _, up := range f.upserts(t) {
		for _, s := range up.Plan.Steps {
			out[s.Number] = ""
			if s.Launch != nil {
				model := ""
				if s.Launch.Model != nil {
					model = *s.Launch.Model
				}
				out[s.Number] = launchText(s.Launch.Agent, model)
			}
		}
	}
	return out
}

// readCatalog is a catalogue that keeps what its last read saw, as the
// engine's: a read of an agent fails the test.
type readCatalog struct {
	fakeCatalog
	t *testing.T
}

func (c readCatalog) Snapshot() []provider.AgentInfo {
	return slices.Collect(maps.Values(c.fakeCatalog))
}

func (c readCatalog) List(context.Context) []provider.AgentInfo {
	c.t.Error("the agents were read to say what a step would be launched with")
	return nil
}

func (c readCatalog) Lookup(context.Context, string) (provider.AgentInfo, bool) {
	c.t.Error("an agent was read to say what a step would be launched with")
	return provider.AgentInfo{}, false
}

// A draft says what each step would be launched with, without reading any
// agent again, and says it again when the default agent of plans, or the
// project's agent or its model, changes it; a change that leaves it as it
// was sends nothing. A step that holds others has no agent to say.
func TestStepsSayWhatTheyWouldBeLaunchedWith(t *testing.T) {
	settings := &fakeAgentSettings{plan: "gemini"}
	f := newBuildFixtureWith(t, plans.Settings{}, func(cfg *plans.RunConfig) {
		cfg.Catalog, cfg.AgentSettings = unattendedCatalog(), settings
	})
	f.tellLaunches(t, readCatalog{unattendedCatalog(), t}, settings)
	claude, opus := "claude_code", "opus"
	rec, err := f.s.Create(projA, func(r *plans.Record) error {
		step := func(n int64, parent *string) koewire.PlanStep {
			return koewire.PlanStep{ID: f.id(), Number: n, Title: "Step", Kind: koewire.PlanStepKindWork, Mode: koewire.PlanStepModeSerial, DependsOn: []string{}, ParentID: parent}
		}
		one, two := step(1, nil), step(2, nil)
		three := step(3, &two.ID)
		three.Agent, three.Model = &claude, &opus
		r.Plan.Title, r.Plan.Steps = "Plan", []koewire.PlanStep{one, two, three}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := func(when string, want map[int64]string) {
		t.Helper()
		if got := f.launches(t); !maps.Equal(got, want) {
			t.Errorf("%s: %v, want %v", when, got, want)
		}
	}
	want("created", map[int64]string{1: "gemini", 2: "", 3: "claude_code opus"})

	f.runs.AgentSettingsChanged()
	want("nothing that changes it", map[int64]string{})
	settings.mu.Lock()
	settings.plan = "codex"
	settings.mu.Unlock()
	f.runs.AgentSettingsChanged()
	want("another default agent of plans", map[int64]string{1: "codex"})

	f.projects.setAgent(projA, "codex", codexModel)
	f.runs.ProjectAgentChanged(projA, "")
	want("the project's agent and model", map[int64]string{1: "codex " + codexModel})
	f.projects.setAgent(projA, "codex", "")
	f.runs.ProjectAgentChanged(projA, "codex")
	want("the project without a model", map[int64]string{1: "codex"})
	// ManualOnly cannot work with nobody in front of it.
	f.projects.setAgent(projA, "manualOnly", "")
	settings.mu.Lock()
	settings.plan = "gemini"
	settings.mu.Unlock()
	f.runs.ProjectAgentChanged(projA, "codex")
	want("a project's agent that cannot run unattended", map[int64]string{1: "gemini"})

	// An agent the user no longer allows in plans: the step waits for it,
	// and says so.
	settings.allow("claude_code", false)
	f.runs.AgentSettingsChanged()
	want("an agent not allowed", map[int64]string{})

	// Nothing more will be launched.
	if _, err := f.s.Update(rec.Plan.ID, func(r *plans.Record) error { r.Plan.Status = koewire.PlanStatusAborted; return nil }); err != nil {
		t.Fatal(err)
	}
	want("aborted", map[int64]string{1: "", 3: ""})
}
