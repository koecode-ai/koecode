// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// subscriptionWarning is the meter's warning of agent's five-hour window
// at 91 %.
func subscriptionWarning(agent, name string) koewire.SubscriptionWarning {
	pct, mins := int64(91), int64(300)
	label := texts.UsageWindowFiveHour()
	return koewire.SubscriptionWarning{
		AgentID: agent,
		Window:  koewire.UsageWindow{ID: "five_hour", Label: label, DurationMins: &mins, UsedPercent: &pct},
		Message: koewire.Text{Code: texts.CodeSubscriptionUsageWarning, Text: name + " has used 91% of its 5 h limit"},
	}
}

// the meter's warning of an agent reaches each launched plan
// with a job on it as one usage_warning run event carrying the warning (no
// session hears of it: the alerts tell the user); a warning of an agent no
// job runs on reaches nobody, and the plan goes on: no hold, its agents
// keep running.
func TestSubscriptionWarningAlertsPlansOnTheAgent(t *testing.T) {
	f, rec := heldFixture(t)
	planID := rec.Plan.ID

	f.runs.SubscriptionWarned(subscriptionWarning("codex", "Codex"))
	f.runs.Wait()
	alerts := f.alertsOf(kindUsageWarning, planID)
	if len(alerts) != 1 || alerts[0].Warning == nil || alerts[0].Warning.AgentID != "codex" ||
		alerts[0].Warning.Window.ID != "five_hour" || alerts[0].Hold != nil {
		t.Fatalf("usage-warning alerts: %+v", alerts)
	}
	if n := f.count(plans.RunUsageWarning, planID); n != 1 {
		t.Fatalf("%d usage_warning events, want 1", n)
	}
	f.runs.SubscriptionWarned(subscriptionWarning("gemini", "Gemini CLI"))
	f.runs.Wait()
	if n := len(f.alertsOf(kindUsageWarning, planID)); n != 1 {
		t.Errorf("a warning of an agent without jobs alerted: %d alerts", n)
	}
	if n := len(f.running()); n != 2 {
		t.Errorf("%d agents running after the warning, want 2: the plan goes on", n)
	}
	if got := f.get(t, planID).Plan; got.Status != koewire.PlanStatusRunning || len(f.holds(t, planID)) != 0 {
		t.Errorf("plan after a warning: status %s, holds %+v", got.Status, f.holds(t, planID))
	}
}

// Every launched plan with a job on the agent gets its alert, once.
func TestSubscriptionWarningAlertsEveryPlan(t *testing.T) {
	f, _ := newTwoProjectsFixture(t, plans.Settings{}, func(cfg *plans.RunConfig) { cfg.Catalog = testCatalog() })
	one := f.start(t, f.agentsPlanOf(t, projA, "Uno", "").Plan.ID)
	two := f.start(t, f.agentsPlanOf(t, projB, "Dos", "").Plan.ID)
	f.runs.SubscriptionWarned(subscriptionWarning("claude_code", "Claude Code"))
	f.runs.Wait()
	for _, p := range []plans.Record{one, two} {
		if n := len(f.alertsOf(kindUsageWarning, p.Plan.ID)); n != 1 {
			t.Errorf("plan %q: %d usage-warning alerts", p.Plan.Title, n)
		}
	}
}
