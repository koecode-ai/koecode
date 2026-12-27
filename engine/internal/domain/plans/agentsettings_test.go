// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// fakeAgentSettings are the user's agent settings as the plans read them:
// the default agent of plans and the agents not allowed in plans.
type fakeAgentSettings struct {
	mu         sync.Mutex
	plan       string
	off        map[string]bool
	remembered string
}

func (s *fakeAgentSettings) RememberPlan(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.remembered = id
}

func (s *fakeAgentSettings) PlanAgentAmong([]provider.AgentInfo) string {
	return s.PlanAgent(context.Background())
}

func (s *fakeAgentSettings) PlanAgent(context.Context) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.plan
}

func (s *fakeAgentSettings) PlansAllowed(info provider.AgentInfo) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return info.Unattended && !s.off[info.ID]
}

func (s *fakeAgentSettings) allow(id string, allowed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.off == nil {
		s.off = map[string]bool{}
	}
	s.off[id] = !allowed
}

// unattendedCatalog is testCatalog with every agent able to run plans, plus
// ManualOnly, which cannot.
func unattendedCatalog() fakeCatalog {
	c := testCatalog()
	for id, info := range c {
		info.Unattended = true
		c[id] = info
	}
	c["manualOnly"] = provider.AgentInfo{ID: "manualOnly", Kind: koewire.AgentProviderAcp, Name: "ManualOnly", Available: true}
	return c
}

// A plan whose steps choose no agent runs on the default agent of plans of
// the settings, read at each launch.
func TestStepRunsTheDefaultPlanAgent(t *testing.T) {
	cat := provider.LastRead(readCatalog{unattendedCatalog(), t})
	settings := &fakeAgentSettings{plan: "codex"}
	f := newBuildFixtureWith(t, plans.Settings{}, func(cfg *plans.RunConfig) {
		cfg.Catalog, cfg.AgentSettings = cat, settings
	})
	f.tellLaunches(t, cat, settings)
	newRepo(t, f.root, "app")
	rec := f.launchableSteps(t, "Default", "app")
	if settings.remembered != "codex" {
		t.Fatalf("plan creation remembered %q, want codex", settings.remembered)
	}
	f.start(t, rec.Plan.ID)
	run := f.running()
	if len(run) != 1 || run[0].Kind != koewire.AgentProviderCodex {
		t.Fatalf("the step's agent: %+v, want one on Codex", run)
	}
	// Codex is a native agent: its kind, with no agent of its own.
	if run[0].Agent != "" {
		t.Errorf("Codex runs as its own kind, got agent %q", run[0].Agent)
	}
}

// An agent no longer allowed in plans: its running job finishes, no new job
// of it is launched and the wait costs its step nothing, the plan waits
// with a notice naming it; allowed again, the plan goes on by itself.
func TestAgentNotAllowedInPlansHoldsThePlan(t *testing.T) {
	settings := &fakeAgentSettings{}
	f := newBuildFixtureWith(t, plans.Settings{}, func(cfg *plans.RunConfig) {
		cfg.Catalog, cfg.AgentSettings = unattendedCatalog(), settings
	})
	newRepo(t, f.root)
	rec := f.agentsPlan(t, "Quota", "codex")
	planID := rec.Plan.ID
	f.start(t, planID)
	stepID := workSteps(rec)[0].ID
	run := f.running()
	if len(run) != 1 || run[0].Kind != koewire.AgentProviderCodex {
		t.Fatalf("the step's agent: %+v", run)
	}

	// Codex is no longer allowed: its agent goes on.
	settings.allow("codex", false)
	f.runs.AgentSettingsChanged()
	f.runs.Wait()
	if r := f.running(); len(r) != 1 || r[0].ID != run[0].ID {
		t.Fatalf("the running agent was stopped: %+v", r)
	}
	// It ends without closing its step: the step's next agent is not
	// launched.
	f.exit(t, run[0].ID, provider.PrintExit{Failure: "stalled", Usage: koewire.AgentUsage{Turns: 20, InputTokens: 900}})
	f.runs.Wait()
	if r := f.running(); len(r) != 0 {
		t.Fatalf("a job launched on an agent not allowed in plans: %+v", r)
	}
	cutOff := f.stepByID(t, planID, stepID)
	if cutOff.Stop != nil {
		t.Fatalf("the wait stopped the step: %+v", cutOff.Stop)
	}
	holds := f.holds(t, planID)
	if len(holds) != 1 || holds[0].Agent != "codex" || holds[0].Cause != koewire.PlanHoldCauseUnavailable ||
		holds[0].Text.Code != "plan_hold_not_allowed" || !strings.Contains(holds[0].Text.Text, "Codex") {
		t.Fatalf("holds: %+v", holds)
	}
	if n := f.count(plans.RunHeld, planID); n != 1 {
		t.Fatalf("told %d times", n)
	}

	// Time passing does not launch it, nor spend anything.
	f.pumpAfter(t, planID, 31*time.Minute)
	f.pumpAfter(t, planID, 31*time.Minute)
	if r := f.running(); len(r) != 0 {
		t.Fatalf("relaunched while not allowed: %+v", r)
	}
	if s := f.stepByID(t, planID, stepID); s.Stop != nil || mustJSON(t, s.Relaunched) != mustJSON(t, cutOff.Relaunched) {
		t.Fatalf("waiting cost the step: stop %+v, relaunched %v", s.Stop, s.Relaunched)
	}
	if n := f.count(plans.RunHeld, planID); n != 1 {
		t.Fatalf("told %d times while waiting", n)
	}

	// Allowed again: the plan goes on by itself, on Codex.
	settings.allow("codex", true)
	f.runs.AgentSettingsChanged()
	f.runs.Wait()
	if r := f.running(); len(r) != 1 || r[0].Kind != koewire.AgentProviderCodex {
		t.Fatalf("not relaunched once allowed: %+v", r)
	}
	if h := f.holds(t, planID); len(h) != 0 {
		t.Fatalf("the hold stayed: %+v", h)
	}
	if s := f.stepByID(t, planID, stepID); s.Stop != nil {
		t.Fatalf("the step stopped: %+v", s.Stop)
	}
}

// A plan with a step on an agent not allowed in plans when it starts waits
// for it from the start; the agent of another step goes on.
func TestPlanStartsOnAnAgentNotAllowed(t *testing.T) {
	settings := &fakeAgentSettings{}
	settings.allow("gemini", false)
	f := newBuildFixtureWith(t, plans.Settings{}, func(cfg *plans.RunConfig) {
		cfg.Catalog, cfg.AgentSettings = unattendedCatalog(), settings
	})
	newRepo(t, f.root)
	rec := f.agentsPlan(t, "Two", "gemini", "")
	planID := rec.Plan.ID
	f.start(t, planID)
	run := f.running()
	if len(run) != 1 || run[0].Kind != koewire.AgentProviderClaudeCode {
		t.Fatalf("running: %+v, want only the agent of the step on Claude Code", run)
	}
	holds := f.holds(t, planID)
	if len(holds) != 1 || holds[0].Agent != "gemini" || holds[0].Text.Code != "plan_hold_not_allowed" ||
		!strings.Contains(holds[0].Text.Text, "Gemini CLI") {
		t.Fatalf("holds: %+v", holds)
	}
	settings.allow("gemini", true)
	f.runs.AgentSettingsChanged()
	f.runs.Wait()
	if r := f.running(); len(r) != 2 {
		t.Fatalf("Gemini's step not launched once allowed: %+v", r)
	}
}
