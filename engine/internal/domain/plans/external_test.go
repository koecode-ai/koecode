// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Failures that are not the agents' (a usage limit, the credentials, the
// service overloaded, a launch that fails) never cost a step anything: a
// weekly limit once blocked three plans in seconds, every agent failing
// at once and the next one launched straight away.

const weeklyLimit = "agent exited with status 1: You've hit your weekly limit · resets 5pm (Europe/Madrid)"

func (f *buildFixture) count(kind plans.RunEventKind, planID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, e := range f.events {
		if e.Kind == kind && (planID == "" || e.PlanID == planID) {
			n++
		}
	}
	return n
}

func (f *buildFixture) pumpAfter(t *testing.T, planID string, d time.Duration) {
	t.Helper()
	f.advance(d)
	f.runs.Pump(planID)
	f.runs.Wait()
}

func TestExternalFailureHoldsWithoutCounting(t *testing.T) {
	f := newBuildFixture(t, plans.Settings{})
	newRepo(t, f.root)
	rec := f.start(t, f.agentsPlan(t, "Límite", "", "").Plan.ID)
	work := workSteps(rec)
	planID := rec.Plan.ID

	// Both steps' agents hit the weekly limit, which resets in two hours.
	reset := f.clock().Add(2 * time.Hour)
	for _, s := range work {
		f.exit(t, f.stepAgentOf(t, s.ID).ID, provider.PrintExit{Failure: weeklyLimit, External: true, RetryAt: reset})
	}
	for _, s := range work {
		f.wantNothingCounted(t, planID, s.ID, "the limit")
		if n := len(f.agentsOfStep(s.ID)); n != 0 {
			t.Fatalf("#%d relaunched straight away, before the reset", s.Number)
		}
	}
	if n := f.count(plans.RunHeld, planID); n != 1 {
		t.Fatalf("held notices: %d, want one for the plan", n)
	}
	if n := f.count(plans.RunStepRelaunched, "") + f.count(plans.RunBlocked, ""); n != 0 {
		t.Fatalf("failures reported: %v", f.eventKinds())
	}
	if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusRunning {
		t.Fatalf("plan %s while it waits", st)
	}

	// Still before the reset: nothing starts.
	f.pumpAfter(t, planID, time.Hour)
	if len(f.running()) != 0 {
		t.Fatal("an agent started before the reset")
	}
	// After it, both carry on, with nothing counted.
	f.pumpAfter(t, planID, time.Hour+2*time.Minute)
	for _, s := range work {
		if a := f.stepAgentOf(t, s.ID); a.Role != "worker" {
			t.Fatalf("#%d after the reset: %s", s.Number, a.Role)
		}
		f.wantNothingCounted(t, planID, s.ID, "after the reset")
	}

	// Failures without a reset time back off; however many in a row,
	// nothing is counted and nothing more is told in this episode.
	first := work[0].ID
	for i := range 3 {
		f.exit(t, f.stepAgentOf(t, first).ID, provider.PrintExit{Failure: "agent exited with status 1: API Error: overloaded", External: true})
		if n := len(f.agentsOfStep(first)); n != 0 {
			t.Fatalf("relaunched without waiting (%d)", i)
		}
		f.pumpAfter(t, planID, 31*time.Minute)
	}
	f.wantNothingCounted(t, planID, first, "external failures")
	if n := f.count(plans.RunHeld, planID); n != 1 {
		t.Fatalf("held notices: %d, want still one", n)
	}

	// An agent that did work ends the episode: the next external failure
	// is told again.
	f.exit(t, f.stepAgentOf(t, first).ID, provider.PrintExit{Failure: "stalled: no answer from the model for 10 min", Usage: koewire.AgentUsage{Turns: 30, InputTokens: 9000}})
	f.exit(t, f.stepAgentOf(t, first).ID, provider.PrintExit{Failure: weeklyLimit, External: true})
	if n := f.count(plans.RunHeld, planID); n != 2 {
		t.Fatalf("held notices: %d, want a second episode", n)
	}
}

// An agent whose binary is not there is not installed: the plan waits for
// it, naming it and what is missing (plan_agent_waiting), and nothing is
// counted, however long it waits; once it is there the step carries on.
func TestMissingBinaryWaitsForTheAgent(t *testing.T) {
	for name, failure := range map[string]error{"not installed": fmt.Errorf("%w: exec: claude: not found", provider.ErrAgentNotInstalled), "unknown": provider.ErrAgentUnknown} {
		t.Run(name, func(t *testing.T) {
			f := newBuildFixture(t, plans.Settings{})
			f.runner.fail = failure
			newRepo(t, f.root, "app")
			rec := f.start(t, f.launchableSteps(t, "Sin CLI", "app").Plan.ID)
			step := workSteps(rec)[0]
			for range 8 {
				f.pumpAfter(t, rec.Plan.ID, 31*time.Minute)
			}
			f.wantNothingCounted(t, rec.Plan.ID, step.ID, name)
			holds := f.holds(t, rec.Plan.ID)
			if len(holds) != 1 || holds[0].Cause != koewire.PlanHoldCauseUnavailable {
				t.Fatalf("holds %+v", holds)
			}
			if r, ok := texttest.Text(holds[0].Text, "reason"); !ok || r.Code != "plan_agent_waiting" {
				t.Fatalf("hold's reason %+v", holds[0].Text)
			}
			if n := f.count(plans.RunHeld, rec.Plan.ID); n != 1 {
				t.Fatalf("held notices: %d", n)
			}
			// An agent that never launched has no end to wait for at shutdown.
			if !f.runs.WaitAgentEnds(context.Background()) {
				t.Fatal("WaitAgentEnds waits for agents that never launched")
			}
			f.runner.mu.Lock()
			f.runner.fail = nil
			f.runner.mu.Unlock()
			f.pumpAfter(t, rec.Plan.ID, 31*time.Minute)
			if a := f.stepAgentOf(t, step.ID); a.Role != "worker" {
				t.Fatalf("not launched once the CLI is back: %s", a.Role)
			}
		})
	}
}

// tries is how many times the runner was asked to launch an agent.
func (f *buildFixture) tries() int {
	f.runner.mu.Lock()
	defer f.runner.mu.Unlock()
	return f.runner.tries
}

// wantStepWaitsForTheUser checks that the step waits for the user with the
// agent's error (words), stopped without being cut off and with no hold,
// and that nothing is launched for it again until the user, having fixed
// the agent, answers it.
func (f *buildFixture) wantStepWaitsForTheUser(t *testing.T, planID, stepID, words string) {
	t.Helper()
	tries := f.tries()
	s := f.stepByID(t, planID, stepID)
	if s.Stop == nil || s.Stop.Text.Code != texts.CodePlanStopAgentCannotRun || !strings.Contains(s.Stop.Text.Text, words) {
		t.Fatalf("stop %+v, want %s with %q", s.Stop, texts.CodePlanStopAgentCannotRun, words)
	}
	if s.Relaunched != nil && *s.Relaunched {
		t.Errorf("stopped as if its agent had been cut off")
	}
	if n := f.count(plans.RunBlocked, planID); n != 1 {
		t.Fatalf("stop notices: %d (%v)", n, f.eventKinds())
	}
	if n := f.count(plans.RunHeld, planID); n != 0 || len(f.holds(t, planID)) != 0 {
		t.Fatalf("the agent was held: %d notices, %+v", n, f.holds(t, planID))
	}
	f.pumpAfter(t, planID, time.Hour)
	if n := len(f.agentsOfStep(stepID)); n != 0 || f.tries() != tries {
		t.Fatalf("launched again: %d running, %d launches after %d", n, f.tries(), tries)
	}
	// The user fixes the agent and answers: the step is launched again.
	f.runner.mu.Lock()
	f.runner.fail, f.runner.none = nil, nil
	f.runner.mu.Unlock()
	f.answer(t, planID, stepID, "")
	if a := f.stepAgentOf(t, stepID); a.Role != "worker" {
		t.Fatalf("not launched once answered: %s", a.Role)
	}
}

// An agent that cannot run (its CLI rejects the engine's arguments, its
// binary refuses to execute, its provider runs no plan agents) is launched
// once: the step waits for the user with the agent's own error, nothing is
// counted and nothing relaunches it.
func TestAgentThatCannotRunWaitsForTheUser(t *testing.T) {
	const rejected = "error: unknown option '--strict-mcp-config'"
	cannotRun := &provider.CannotRunError{Agent: "Claude Code", Text: rejected}
	notExecutable := &provider.CannotRunError{Agent: "Claude Code", Text: "/opt/claude: permission denied"}

	t.Run("agent rejects its arguments", func(t *testing.T) {
		f := newBuildFixture(t, plans.Settings{})
		newRepo(t, f.root, "app")
		rec := f.start(t, f.launchableSteps(t, "Opción", "app").Plan.ID)
		step := workSteps(rec)[0]
		f.exit(t, f.stepAgentOf(t, step.ID).ID, provider.PrintExit{Failure: "agent exited with status 1: " + rejected, CannotRun: cannotRun})
		if f.tries() != 1 {
			t.Fatalf("%d launches", f.tries())
		}
		f.wantStepWaitsForTheUser(t, rec.Plan.ID, step.ID, rejected)
	})

	t.Run("agent cannot be executed", func(t *testing.T) {
		f := newBuildFixture(t, plans.Settings{})
		f.runner.fail = notExecutable
		newRepo(t, f.root, "app")
		rec := f.launchableSteps(t, "Binario", "app")
		f.start(t, rec.Plan.ID)
		if f.tries() != 1 {
			t.Fatalf("%d launches", f.tries())
		}
		f.wantStepWaitsForTheUser(t, rec.Plan.ID, workSteps(rec)[0].ID, "permission denied")
	})

	t.Run("provider without plan agents", func(t *testing.T) {
		f := newBuildFixture(t, plans.Settings{})
		f.runner.none = provider.NoPrintRunnerError("Codex")
		newRepo(t, f.root, "app")
		rec := f.launchableSteps(t, "Sin agente", "app")
		f.start(t, rec.Plan.ID)
		s := f.stepByID(t, rec.Plan.ID, workSteps(rec)[0].ID)
		if s.Stop == nil || s.Stop.Text.Code != texts.CodePlanStopAgentCannotRun || strings.Contains(s.Stop.Text.Text, "repeated") {
			t.Fatalf("stop %+v", s.Stop)
		}
	})
}

// A service failure with no reset time holds the agent with the backoff
// for as long as it lasts: however many times in a row, and however long,
// nothing is counted and the step is never stopped for it. The engine used
// to block a task after six such failures or six hours, taking them for a
// broken launch the provider could not tell apart; it now tells it apart.
func TestServiceFailuresNeverBlock(t *testing.T) {
	const overloaded = "agent exited with status 1: API Error: overloaded"
	f := newBuildFixture(t, plans.Settings{})
	newRepo(t, f.root, "a")
	rec := f.start(t, f.launchableSteps(t, "Externo", "a").Plan.ID)
	step, planID := workSteps(rec)[0], rec.Plan.ID
	for i := range 12 {
		f.exit(t, f.stepAgentOf(t, step.ID).ID, provider.PrintExit{Failure: overloaded, External: true, Cause: provider.ExternalService})
		f.wantNothingCounted(t, planID, step.ID, fmt.Sprintf("after %d service failures", i+1))
		f.pumpAfter(t, planID, 31*time.Minute)
	}
	if a := f.stepAgentOf(t, step.ID); a.Role != "worker" {
		t.Fatalf("after six hours of outage: %s", a.Role)
	}
	if n := f.count(plans.RunBlocked, planID); n != 0 {
		t.Fatalf("stop notices: %d", n)
	}
}
