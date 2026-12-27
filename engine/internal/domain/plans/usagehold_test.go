// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// usageHoldFixture is heldFixture with the engine's recheck of the usage
// recorded in asked, and Claude Code's step held by its usage limit.
func usageHoldFixture(t *testing.T, recheck bool) (f *buildFixture, rec plans.Record, claude koewire.PlanStep, asked *[]string) {
	t.Helper()
	asked = new([]string)
	f = newBuildFixtureWith(t, plans.Settings{}, func(cfg *plans.RunConfig) {
		cfg.Catalog = testCatalog()
		if recheck {
			cfg.RecheckUsage = func(agent string) bool {
				*asked = append(*asked, agent)
				return agent == "claude_code"
			}
		}
	})
	newRepo(t, f.root)
	rec = f.start(t, f.agentsPlan(t, "Límite", "", "codex").Plan.ID)
	claude = stepOn(t, f, rec, koewire.AgentProviderClaudeCode)
	f.exit(t, f.stepAgentOf(t, claude.ID).ID, agentExit(t, claudeLimit, f.clock(), provider.ExternalUsageLimit))
	f.runs.Wait()
	if h := f.holds(t, rec.Plan.ID); len(h) != 1 || h[0].Cause != koewire.PlanHoldCauseUsageLimit {
		t.Fatalf("holds = %+v, want Claude Code's usage limit", h)
	}
	return f, rec, claude, asked
}

// A plan holds Claude Code until the week of the account resets, days away,
// and the user signs in with another account and resumes it. Resuming a
// running plan held by the limit is not a conflict: it asks the usage again,
// and with margin the agent goes on at once.
func TestResumeChecksTheUsageLimit(t *testing.T) {
	f, rec, claude, asked := usageHoldFixture(t, true)
	planID := rec.Plan.ID
	got, err := f.runs.ResumePlan(planID)
	if err != nil {
		t.Fatalf("resume of the held plan: %v", err)
	}
	if got.Plan.Status != koewire.PlanStatusRunning {
		t.Fatalf("status %s", got.Plan.Status)
	}
	if !slices.Equal(*asked, []string{"claude_code"}) {
		t.Fatalf("asked %v, want [claude_code]", *asked)
	}
	if n := len(f.agentsOfStep(claude.ID)); n != 0 {
		t.Fatal("relaunched before the usage answered")
	}
	f.runs.UsageChecked("claude_code", time.Time{})
	f.runs.Wait()
	if b := f.agentsOfStep(claude.ID); len(b) != 1 || b[0].Kind != koewire.AgentProviderClaudeCode {
		t.Fatalf("Claude Code not relaunched with margin: %+v", b)
	}
	if h := f.holds(t, planID); len(h) != 0 {
		t.Fatalf("the hold stayed in the plan's state: %+v", h)
	}
	f.wantNothingCounted(t, planID, claude.ID, "the limit is not the step's")

	// Held again by the limit, it is a new episode: the user hears of it.
	before := len(f.alertsOf(kindUsageLimit, planID))
	f.exit(t, f.agentsOfStep(claude.ID)[0].ID, agentExit(t, claudeLimit, f.clock(), provider.ExternalUsageLimit))
	f.runs.Wait()
	if n := len(f.alertsOf(kindUsageLimit, planID)); n != before+1 {
		t.Fatalf("alerts %d, want %d", n, before+1)
	}
}

// No margin: the hold stays, moved to the reset the vendor gives.
func TestUsageCheckedWithoutMargin(t *testing.T) {
	f, rec, claude, _ := usageHoldFixture(t, true)
	planID := rec.Plan.ID
	if _, err := f.runs.ResumePlan(planID); err != nil {
		t.Fatal(err)
	}
	reset := f.clock().Add(50 * time.Hour).Truncate(time.Second)
	f.runs.UsageChecked("claude_code", reset)
	f.runs.Wait()
	if n := len(f.agentsOfStep(claude.ID)); n != 0 {
		t.Fatal("relaunched with no margin")
	}
	h := f.holds(t, planID)
	if len(h) != 1 || h[0].ResetsAt == nil || *h[0].ResetsAt != reset.UnixMilli() || h[0].RetryAt == nil || *h[0].RetryAt != reset.Add(time.Minute).UnixMilli() {
		t.Fatalf("holds = %+v, want the vendor's reset", h)
	}
	// An answer for an agent that is not held, or held for another cause,
	// changes nothing.
	f.runs.UsageChecked("codex", time.Time{})
	if n := len(f.agentsOfStep(claude.ID)); n != 0 {
		t.Fatal("another agent's answer released Claude Code")
	}
}

// A paused plan resumed runs again and has the limit checked too.
func TestResumePausedChecksTheUsageLimit(t *testing.T) {
	f, rec, claude, asked := usageHoldFixture(t, true)
	planID := rec.Plan.ID
	if _, err := f.runs.Pause(planID); err != nil {
		t.Fatal(err)
	}
	got, err := f.runs.ResumePlan(planID)
	if err != nil || got.Plan.Status != koewire.PlanStatusRunning {
		t.Fatalf("resume: %v, %s", err, got.Plan.Status)
	}
	if len(*asked) != 1 {
		t.Fatalf("asked %v", *asked)
	}
	f.runs.UsageChecked("claude_code", time.Time{})
	f.runs.Wait()
	if n := len(f.agentsOfStep(claude.ID)); n != 1 {
		t.Fatalf("%d agents on the step, want 1", n)
	}
}

// Without a way to ask the usage, resuming a running plan is still a
// conflict, and the hold waits for its reset.
func TestResumeWithoutRecheck(t *testing.T) {
	f, rec, _, _ := usageHoldFixture(t, false)
	if _, err := f.runs.ResumePlan(rec.Plan.ID); err == nil {
		t.Fatal("a running plan was resumed with nothing to check")
	}
}
