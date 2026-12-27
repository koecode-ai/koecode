// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/wire/koewire"
)

// hhmm is a time of day as the engine's texts write it (clock).
var hhmm = regexp.MustCompile(`\b\d\d:\d\d\b`)

// heldEvents are the RunHeld events of the plan the fixture heard.
func (f *buildFixture) heldEvents(planID string) []plans.RunEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []plans.RunEvent
	for _, ev := range f.events {
		if ev.Kind == plans.RunHeld && ev.PlanID == planID {
			out = append(out, ev)
		}
	}
	return out
}

// holdJSON is the hold as a client reads it on the wire.
func holdJSON(t *testing.T, h koewire.PlanAgentHold) (string, map[string]any) {
	t.Helper()
	b, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return string(b), m
}

// An agent the user does not allow in plans is held with no time: no timer
// re-holds it, time passing launches nothing and changes nothing, the hold
// carries no retry_at, and the engine's texts about it name no time. It
// ends in the call that allows the agent again.
func TestNotAllowedHoldHasNoTime(t *testing.T) {
	settings := &fakeAgentSettings{}
	settings.allow("codex", false)
	f := newBuildFixtureWith(t, plans.Settings{}, func(cfg *plans.RunConfig) {
		cfg.Catalog, cfg.AgentSettings = unattendedCatalog(), settings
	})
	newRepo(t, f.root)
	rec := f.agentsPlan(t, "Quota", "codex")
	planID := rec.Plan.ID
	f.start(t, planID)
	f.runs.Wait()
	if r := f.running(); len(r) != 0 {
		t.Fatalf("a job launched on an agent not allowed in plans: %+v", r)
	}

	// The hold as the plan's state shows it: unavailable, not allowed, and
	// no retry_at on the wire.
	holds := f.holds(t, planID)
	if len(holds) != 1 || holds[0].Agent != "codex" || holds[0].Cause != koewire.PlanHoldCauseUnavailable ||
		holds[0].Text.Code != "plan_hold_not_allowed" {
		t.Fatalf("holds: %+v", holds)
	}
	before, wire := holdJSON(t, holds[0])
	if _, ok := wire["retry_at"]; ok {
		t.Fatalf("the not-allowed hold carries a retry time: %s", before)
	}

	// The event that tells of it has no time, nor does its hold.
	evs := f.heldEvents(planID)
	if len(evs) != 1 {
		t.Fatalf("told %d times", len(evs))
	}
	ev := evs[0]
	if !ev.Until.IsZero() || ev.Hold == nil {
		t.Fatalf("held event until %v, hold %+v", ev.Until, ev.Hold)
	}
	if s, m := holdJSON(t, *ev.Hold); m["retry_at"] != nil {
		t.Fatalf("the event's hold carries a retry time: %s", s)
	}

	// Past 30 minutes, and past an hour: nothing fires, nothing is held
	// again, nothing is launched, the plan is not told again.
	for range 2 {
		f.pumpAfter(t, planID, 31*time.Minute)
		if r := f.running(); len(r) != 0 {
			t.Fatalf("launched while not allowed: %+v", r)
		}
		holds = f.holds(t, planID)
		if len(holds) != 1 {
			t.Fatalf("holds after waiting: %+v", holds)
		}
		if now, _ := holdJSON(t, holds[0]); now != before {
			t.Fatalf("the hold changed while waiting:\n%s\nwas\n%s", now, before)
		}
		if n := len(f.heldEvents(planID)); n != 1 {
			t.Fatalf("told %d times while waiting", n)
		}
	}

	// The engine's texts name no time: Koe's wake and the status.
	cur := f.get(t, planID)
	line := plans.RunEventLine(&cur, ev)
	if !strings.Contains(line, "until the user allows it in plans") || strings.Contains(line, " before ") {
		t.Errorf("Koe's wake: %s", line)
	}
	report := plans.StatusReport(&cur, plans.StatusInput{Project: "Alpha", Owner: "Koe", Events: f.runs.RecentEvents(planID)})
	var holdLine string
	for l := range strings.Lines(report) {
		if strings.HasPrefix(l, "- codex held") {
			holdLine = l
		}
	}
	if !strings.Contains(holdLine, "until the user allows it in plans") || hhmm.MatchString(holdLine) {
		t.Errorf("status report:\n%s", report)
	}

	// Allowed again: the plan goes on in that call, with no time passing.
	settings.allow("codex", true)
	f.runs.AgentSettingsChanged()
	f.runs.Wait()
	if r := f.running(); len(r) != 1 || r[0].Kind != koewire.AgentProviderCodex {
		t.Fatalf("not launched once allowed: %+v", r)
	}
	if h := f.holds(t, planID); len(h) != 0 {
		t.Fatalf("the hold stayed: %+v", h)
	}
}
