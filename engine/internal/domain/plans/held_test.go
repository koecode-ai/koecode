// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The hold is the agent's: a usage limit or the credentials of one agent
// hold only its launches, in every plan, and never cost a step anything:
// it is neither cut off nor stopped.

// The agents' own usage-limit and sign-in texts, as their CLIs end with
// them.
const (
	claudeLimit  = "Claude AI usage limit reached · resets 5pm (Europe/Madrid)"
	codexLimit   = "You've hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro), or try again in 2 hours."
	codexNoReset = "You've hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro)."
	opencodeAuth = "ProviderAuthError: 401 Unauthorized: token has expired, sign in again"
)

// agentResets are the resets the fake agents give with those failures, in
// their structured fields (Claude Code's rate_limit_event, Codex's
// account rate limits), as a wait from now; a failure not here gives none.
var agentResets = map[string]time.Duration{
	claudeLimit: 7 * time.Hour,
	codexLimit:  2 * time.Hour,
}

// agentExit is how a fake agent's runner ends on text: an external failure
// of cause, as its provider classified it, with the reset it gives.
func agentExit(t *testing.T, text string, now time.Time, cause provider.ExternalCause) provider.PrintExit {
	t.Helper()
	var retryAt time.Time
	if d, ok := agentResets[text]; ok {
		retryAt = now.Add(d)
	}
	return provider.PrintExit{Failure: text, External: true, Cause: cause, RetryAt: retryAt}
}

// heldFixture is a plan of two parallel steps, one on Claude Code (the
// default agent of plans) and one on Codex, both of whose agents run.
func heldFixture(t *testing.T) (*buildFixture, plans.Record) {
	t.Helper()
	f := newBuildFixtureWith(t, plans.Settings{}, func(cfg *plans.RunConfig) { cfg.Catalog = testCatalog() })
	newRepo(t, f.root)
	rec := f.start(t, f.agentsPlan(t, "Límite", "", "codex").Plan.ID)
	if n := len(f.running()); n != 2 {
		t.Fatalf("%d agents running, want 2", n)
	}
	return f, rec
}

// holds are the plan's agent holds. Every hold read in the tests has a
// retry time, except the not-allowed hold, which has none.
func (f *buildFixture) holds(t *testing.T, planID string) []koewire.PlanAgentHold {
	t.Helper()
	run := f.get(t, planID).Plan.Run
	if run == nil {
		return nil
	}
	for _, h := range run.Holds {
		if notAllowed := h.Text.Code == texts.CodePlanHoldNotAllowed; notAllowed != (h.RetryAt == nil) {
			t.Errorf("hold %s %q: retry_at %v", h.Agent, h.Text.Code, h.RetryAt)
		}
	}
	return run.Holds
}

func (f *buildFixture) alertsOf(kind alertKind, planID string) []toldAlert {
	var out []toldAlert
	for _, a := range f.toldAlerts() {
		if a.Kind == kind && a.PlanID == planID {
			out = append(out, a)
		}
	}
	return out
}

// Claude Code's limit with a reset time holds
// Claude Code only; Codex's step goes on; at the reset the plan carries on
// by itself and the hold leaves its state.
func TestUsageLimitHoldsOnlyItsAgent(t *testing.T) {
	f, rec := heldFixture(t)
	planID := rec.Plan.ID
	claude, codex := stepOn(t, f, rec, koewire.AgentProviderClaudeCode), stepOn(t, f, rec, koewire.AgentProviderCodex)

	exit := agentExit(t, claudeLimit, f.clock(), provider.ExternalUsageLimit)
	if exit.RetryAt.IsZero() {
		t.Fatal("no reset time in Claude's text")
	}
	f.exit(t, f.stepAgentOf(t, claude.ID).ID, exit)
	f.runs.Wait()

	f.wantNothingCounted(t, planID, claude.ID, "the limit")
	if n := len(f.agentsOfStep(claude.ID)); n != 0 {
		t.Fatal("Claude Code relaunched before its reset")
	}
	holds := f.holds(t, planID)
	if len(holds) != 1 || holds[0].Agent != "claude_code" || holds[0].Cause != koewire.PlanHoldCauseUsageLimit ||
		holds[0].ResetsAt == nil || *holds[0].ResetsAt != exit.RetryAt.UnixMilli() ||
		holds[0].RetryAt == nil || *holds[0].RetryAt != exit.RetryAt.Add(time.Minute).UnixMilli() || holds[0].Text.Code != "plan_hold_usage_limit" {
		t.Fatalf("plan's holds: %+v", holds)
	}
	if !strings.Contains(holds[0].Text.Text, "Claude Code reached its usage limit") {
		t.Errorf("hold's text: %q", holds[0].Text.Text)
	}
	alerts := f.alertsOf(kindUsageLimit, planID)
	if len(alerts) != 1 || alerts[0].Hold == nil || alerts[0].Hold.Agent != "claude_code" {
		t.Fatalf("usage-limit alerts: %+v", alerts)
	}
	if n := f.count(plans.RunHeld, planID); n != 1 {
		t.Fatalf("%d held events, want 1", n)
	}
	// The hold's start is saved with the plan: the engine's alert of it
	// carries it in its id.
	began := f.get(t, planID).HoldsSince["claude_code"]
	if began != f.clock().UnixMilli() {
		t.Fatalf("hold began %d, want %d", began, f.clock().UnixMilli())
	}

	// Codex's agent works on, is cut off, and its step's next agent
	// starts at once.
	f.exit(t, f.stepAgentOf(t, codex.ID).ID, provider.PrintExit{Failure: "stalled", Usage: koewire.AgentUsage{Turns: 20, InputTokens: 900}})
	f.runs.Wait()
	if b := f.agentsOfStep(codex.ID); len(b) != 1 || b[0].Kind != koewire.AgentProviderCodex {
		t.Fatalf("Codex's step did not go on while Claude Code is held: %+v", b)
	}

	// Another Claude failure in the same episode tells nobody again.
	f.pumpAfter(t, planID, time.Minute)
	if n := len(f.alertsOf(kindUsageLimit, planID)); n != 1 {
		t.Fatalf("%d alerts in one episode", n)
	}
	if got := f.get(t, planID).HoldsSince["claude_code"]; got != began {
		t.Fatalf("the same hold began again: %d, was %d", got, began)
	}

	// Past the reset (within its minute of margin), it carries on alone.
	f.pumpAfter(t, planID, exit.RetryAt.Sub(f.clock())+2*time.Minute)
	if b := f.agentsOfStep(claude.ID); len(b) != 1 || b[0].Kind != koewire.AgentProviderClaudeCode {
		t.Fatalf("Claude Code not relaunched after its reset: %+v", b)
	}
	if h := f.holds(t, planID); len(h) != 0 {
		t.Fatalf("the hold stayed in the plan's state: %+v", h)
	}
	if s := f.get(t, planID).HoldsSince; len(s) != 0 {
		t.Fatalf("an ended hold's start stayed: %v", s)
	}
	f.wantNothingCounted(t, planID, claude.ID, "after the reset")

	// The limit again later is a new hold, with its own start.
	f.exit(t, f.agentsOfStep(claude.ID)[0].ID, agentExit(t, claudeLimit, f.clock(), provider.ExternalUsageLimit))
	f.runs.Wait()
	if again := f.get(t, planID).HoldsSince["claude_code"]; again == 0 || again == began {
		t.Fatalf("a new hold began %d, the first %d", again, began)
	}
}

// Codex's limit without a reset time waits with the backoff,
// its text says the time is not known, and the step is never stopped
// however long it lasts.
func TestUsageLimitWithoutResetTime(t *testing.T) {
	f, rec := heldFixture(t)
	planID := rec.Plan.ID
	codex := stepOn(t, f, rec, koewire.AgentProviderCodex)
	for i := range 8 {
		b := f.stepAgentOf(t, codex.ID)
		if b.Kind != koewire.AgentProviderCodex {
			t.Fatalf("round %d: %s", i, b.Kind)
		}
		f.exit(t, b.ID, agentExit(t, codexNoReset, f.clock(), provider.ExternalUsageLimit))
		f.runs.Wait()
		holds := f.holds(t, planID)
		if len(holds) != 1 || holds[0].Agent != "codex" || holds[0].ResetsAt != nil || holds[0].Text.Code != "plan_hold_usage_limit_unknown" {
			t.Fatalf("round %d holds: %+v", i, holds)
		}
		if i == 0 && (holds[0].RetryAt == nil || *holds[0].RetryAt != f.clock().Add(time.Minute).UnixMilli()) {
			t.Fatalf("first backoff until %v, want a minute", holds[0].RetryAt)
		}
		if len(f.agentsOfStep(codex.ID)) != 0 {
			t.Fatalf("round %d: relaunched without waiting", i)
		}
		f.pumpAfter(t, planID, 31*time.Minute)
	}
	f.wantNothingCounted(t, planID, codex.ID, "a usage limit")
	if n := len(f.alertsOf(kindUsageLimit, planID)); n != 1 {
		t.Fatalf("%d alerts, want one for the episode", n)
	}

	// Codex's limit with a reset time two hours away (its own wording).
	b := f.stepAgentOf(t, codex.ID)
	exit := agentExit(t, codexLimit, f.clock(), provider.ExternalUsageLimit)
	if d := exit.RetryAt.Sub(f.clock()); d != 2*time.Hour {
		t.Fatalf("Codex's reset in %s", d)
	}
	f.exit(t, b.ID, exit)
	f.runs.Wait()
	if h := f.holds(t, planID); len(h) != 1 || h[0].ResetsAt == nil || h[0].Text.Code != "plan_hold_usage_limit" {
		t.Fatalf("holds with Codex's reset time: %+v", h)
	}
}

// An agent signed out is told as credentials, with what to do, not
// as a usage limit.
func TestCredentialsHoldIsNotALimit(t *testing.T) {
	f, rec := heldFixture(t)
	planID := rec.Plan.ID
	codex := stepOn(t, f, rec, koewire.AgentProviderCodex)
	f.exit(t, f.stepAgentOf(t, codex.ID).ID, agentExit(t, opencodeAuth, f.clock(), provider.ExternalCredentials))
	f.runs.Wait()
	holds := f.holds(t, planID)
	if len(holds) != 1 || holds[0].Cause != koewire.PlanHoldCauseCredentials || holds[0].Text.Code != "plan_hold_credentials" ||
		!strings.Contains(holds[0].Text.Text, "sign in") {
		t.Fatalf("holds: %+v", holds)
	}
	if n := len(f.alertsOf(kindUsageLimit, planID)); n != 0 {
		t.Fatalf("credentials told as a usage limit")
	}
	if a := f.alertsOf(kindAgentCredentials, planID); len(a) != 1 || a[0].Hold == nil || a[0].Hold.Agent != "codex" {
		t.Fatalf("credentials alerts: %+v", a)
	}
	// An overloaded service holds too, but alerts nobody.
	f2, rec2 := heldFixture(t)
	claude := stepOn(t, f2, rec2, koewire.AgentProviderClaudeCode)
	f2.exit(t, f2.stepAgentOf(t, claude.ID).ID, agentExit(t, "API Error: 529 overloaded", f2.clock(), provider.HTTPStatusCause(529)))
	f2.runs.Wait()
	if h := f2.holds(t, rec2.Plan.ID); len(h) != 1 || h[0].Cause != koewire.PlanHoldCauseService || h[0].Text.Code != "plan_hold_other" {
		t.Fatalf("service holds: %+v", h)
	}
	if n := len(f2.toldAlerts()); n != 0 {
		t.Fatalf("a service hold alerted the clients: %+v", f2.toldAlerts())
	}
	if n := f2.count(plans.RunHeld, rec2.Plan.ID); n != 1 {
		t.Fatalf("%d held events, want 1", n)
	}
}

// With two plans, the limit of the agent in one plan holds the other
// plan's jobs on it too, which shows it and is told once; both go on at
// the reset.
func TestUsageLimitHoldsEveryPlanOnTheAgent(t *testing.T) {
	f, _ := newTwoProjectsFixture(t, plans.Settings{}, func(cfg *plans.RunConfig) { cfg.Catalog = testCatalog() })
	one := f.start(t, f.agentsPlanOf(t, projA, "Uno", "").Plan.ID)
	two := f.start(t, f.agentsPlanOf(t, projB, "Dos", "").Plan.ID)
	s1, s2 := workSteps(one)[0], workSteps(two)[0]

	exit := agentExit(t, claudeLimit, f.clock(), provider.ExternalUsageLimit)
	f.exit(t, f.stepAgentOf(t, s1.ID).ID, exit)
	f.runs.Wait()
	// The other plan's agent ends (it worked) while Claude Code is held:
	// its step's next agent waits too.
	f.exit(t, f.stepAgentOf(t, s2.ID).ID, provider.PrintExit{Failure: "stalled", Usage: koewire.AgentUsage{Turns: 20, InputTokens: 900}})
	f.runs.Wait()
	f.runs.Pump(two.Plan.ID)
	f.runs.Wait()
	for _, p := range []plans.Record{one, two} {
		if h := f.holds(t, p.Plan.ID); len(h) != 1 || h[0].Agent != "claude_code" {
			t.Fatalf("plan %q holds: %+v", p.Plan.Title, h)
		}
		if n := len(f.alertsOf(kindUsageLimit, p.Plan.ID)); n != 1 {
			t.Fatalf("plan %q: %d alerts", p.Plan.Title, n)
		}
	}
	if len(f.running()) != 0 {
		t.Fatalf("agents on a held agent: %d", len(f.running()))
	}
	f.advance(exit.RetryAt.Sub(f.clock()) + 2*time.Minute)
	for _, p := range []plans.Record{one, two} {
		f.runs.Pump(p.Plan.ID)
	}
	f.runs.Wait()
	for _, s := range []koewire.PlanStep{s1, s2} {
		if len(f.agentsOfStep(s.ID)) != 1 {
			t.Fatalf("step %q not relaunched after the reset", s.Title)
		}
	}
	for _, p := range []plans.Record{one, two} {
		if h := f.holds(t, p.Plan.ID); len(h) != 0 {
			t.Fatalf("plan %q kept its hold: %+v", p.Plan.Title, h)
		}
		if st := f.get(t, p.Plan.ID).Plan.Status; st != koewire.PlanStatusRunning {
			t.Fatalf("plan %q %s", p.Plan.Title, st)
		}
	}
}

// networkExit is an agent that got no answer from its service.
func networkExit() provider.PrintExit {
	return provider.PrintExit{Failure: "API Error: Unable to connect to API (ENOTFOUND)", External: true, Cause: provider.ExternalNetwork}
}

// An agent that got no answer from its service is held with the backoff,
// its longest wait. When the machine had no network, its return wakes it
// earlier: it is launched again at once. It never waits for the network
// alone: with none, the backoff's end launches it again (an agent whose
// model runs on the local network needs no internet).
func TestNetworkHoldWaitsForTheNetwork(t *testing.T) {
	held := func(t *testing.T, state platform.NetState) (*buildFixture, *platform.FakeNetwork, string, koewire.PlanStep) {
		t.Helper()
		net := platform.NewFakeNetwork(state)
		f := newBuildFixtureWith(t, plans.Settings{}, func(cfg *plans.RunConfig) { cfg.Network = net })
		t.Cleanup(f.runs.Stop)
		newRepo(t, f.root)
		rec := f.start(t, f.agentsPlan(t, "Red", "", "").Plan.ID)
		planID, step := rec.Plan.ID, workSteps(rec)[0]
		f.exit(t, f.stepAgentOf(t, step.ID).ID, networkExit())
		f.runs.Wait()
		holds := f.holds(t, planID)
		if len(holds) != 1 || holds[0].Agent != "claude_code" || holds[0].Cause != koewire.PlanHoldCauseNetwork ||
			*holds[0].RetryAt != f.clock().Add(time.Minute).UnixMilli() {
			t.Fatalf("holds: %+v", holds)
		}
		f.pumpAfter(t, planID, 30*time.Second)
		if n := len(f.agentsOfStep(step.ID)); n != 0 {
			t.Fatal("relaunched before the backoff")
		}
		return f, net, planID, step
	}
	t.Run("the network comes back", func(t *testing.T) {
		f, net, planID, step := held(t, platform.NetOffline)
		// The network back before the backoff's end: the agent goes on at
		// once, with no time passing.
		net.Set(platform.NetOnline)
		deadline := time.Now().Add(10 * time.Second)
		for len(f.agentsOfStep(step.ID)) == 0 {
			if time.Now().After(deadline) {
				t.Fatal("not relaunched when the network came back")
			}
			time.Sleep(10 * time.Millisecond)
		}
		f.runs.Wait()
		if h := f.holds(t, planID); len(h) != 0 {
			t.Fatalf("the hold stayed: %+v", h)
		}
		f.wantNothingCounted(t, planID, step.ID, "the network back")
	})
	t.Run("no network, the backoff ends", func(t *testing.T) {
		f, _, planID, step := held(t, platform.NetOffline)
		f.pumpAfter(t, planID, time.Minute)
		if n := len(f.agentsOfStep(step.ID)); n != 1 {
			t.Fatal("not relaunched at the backoff's end with no network")
		}
		f.wantNothingCounted(t, planID, step.ID, "no network")
	})
	t.Run("online", func(t *testing.T) {
		f, _, planID, step := held(t, platform.NetOnline)
		f.pumpAfter(t, planID, time.Minute)
		if n := len(f.agentsOfStep(step.ID)); n != 1 {
			t.Fatal("not relaunched after the backoff")
		}
	})
}

// The network's return ends only the holds of the network's alone: an
// agent that also hit its usage limit, before or after its failure for
// want of the network, waits for that limit's time, while another agent
// held only for the network goes on at once.
func TestNetworkBackLeavesOtherHolds(t *testing.T) {
	for _, c := range []struct {
		name  string
		first bool // the usage limit comes first
	}{{"the usage limit first", true}, {"the network first", false}} {
		t.Run(c.name, func(t *testing.T) {
			net := platform.NewFakeNetwork(platform.NetOffline)
			f := newBuildFixtureWith(t, plans.Settings{}, func(cfg *plans.RunConfig) {
				cfg.Catalog = testCatalog()
				cfg.Network = net
			})
			t.Cleanup(f.runs.Stop)
			newRepo(t, f.root)
			rec := f.start(t, f.agentsPlan(t, "Red", "", "", "codex").Plan.ID)
			planID, work := rec.Plan.ID, workSteps(rec)
			if n := len(f.running()); n != 3 {
				t.Fatalf("%d agents running, want 3", n)
			}
			limit := agentExit(t, codexNoReset, f.clock(), provider.ExternalUsageLimit)
			exits := []provider.PrintExit{limit, networkExit()}
			if !c.first {
				exits[0], exits[1] = exits[1], exits[0]
			}
			// Both of Claude Code's agents fail, then Codex's, for want of
			// the network.
			for i, exit := range exits {
				f.exit(t, f.stepAgentOf(t, work[i].ID).ID, exit)
				f.runs.Wait()
			}
			f.exit(t, f.stepAgentOf(t, work[2].ID).ID, networkExit())
			f.runs.Wait()
			if h := f.holds(t, planID); len(h) != 2 {
				t.Fatalf("holds: %+v", h)
			}

			net.Set(platform.NetOnline)
			deadline := time.Now().Add(10 * time.Second)
			for len(f.agentsOfStep(work[2].ID)) == 0 {
				if time.Now().After(deadline) {
					t.Fatal("Codex not relaunched when the network came back")
				}
				time.Sleep(10 * time.Millisecond)
			}
			f.runs.Wait()
			for _, s := range work[:2] {
				if n := len(f.agentsOfStep(s.ID)); n != 0 {
					t.Fatalf("Claude Code relaunched before its usage limit's time: step %s", s.ID)
				}
			}
			if h := f.holds(t, planID); len(h) != 1 || h[0].Agent != "claude_code" {
				t.Fatalf("holds after the network came back: %+v", h)
			}
		})
	}
}

func TestReadyStepWaitsForHeldAgent(t *testing.T) {
	f, _ := newTwoProjectsFixture(t, plans.Settings{}, func(cfg *plans.RunConfig) { cfg.Catalog = testCatalog() })
	first := f.start(t, f.agentsPlanOf(t, projA, "First", "").Plan.ID)
	f.exit(t, f.stepAgentOf(t, workSteps(first)[0].ID).ID, agentExit(t, claudeLimit, f.clock(), provider.ExternalUsageLimit))
	f.runs.Wait()
	second := f.start(t, f.agentsPlanOf(t, projB, "Second", "").Plan.ID)
	r := f.get(t, second.Plan.ID)
	wantReadyReason(t, &r, koewire.PlanReadyReasonQuota)
}
