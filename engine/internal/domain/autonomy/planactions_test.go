// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"strings"
	"testing"
)

// Koe's integrate_plan and start_plan when it acts alone, judged by the
// plan alone, and their log entries.
func TestPlanActionCheck(t *testing.T) {
	h := newDecisionHarness(t)
	const pA, pB = "0c000000-0000-4000-8000-0000000000a1", "0c000000-0000-4000-8000-0000000000a2"
	green := PlanActionFacts{PlanID: pA, ProjectID: idProj, Number: 3, Title: "Login", Steps: StepsFacts{Meets: true}}

	// integrate_plan: a plan meeting every condition.
	if why := h.dec.PlanActionCheck(PlanActionIntegrate, green); why != "" {
		t.Fatalf("integrate a green plan: %q", why)
	}
	// start_plan: only the next of an approved series.
	start := PlanActionFacts{PlanID: pB, ProjectID: idProj, Number: 4, Title: "Home"}
	if why := h.dec.PlanActionCheck(PlanActionStart, start); !strings.Contains(why, "not in a series the user approved") {
		t.Fatalf("start outside a series: %q", why)
	}
	series := openChoice("¿Lanzo la serie?")
	series.Series = []string{pA, pB}
	d, _, err := h.dec.Post(series)
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	if _, err := h.dec.Answer(d.ID, &zero, "", "iPhone"); err != nil {
		t.Fatal(err)
	}
	if why := h.dec.PlanActionCheck(PlanActionStart, start); why != "the previous plan of the approved series is not integrated yet" {
		t.Errorf("start before the previous is merged: %q", why)
	}
	start.IsMerged = func(id string) bool { return id == pA }
	if why := h.dec.PlanActionCheck(PlanActionStart, start); why != "" {
		t.Errorf("start the next of the series: %q", why)
	}

	// Outside the series nothing starts, and an unfinished plan is not
	// integrated.
	outside := PlanActionFacts{PlanID: "0c000000-0000-4000-8000-0000000000a9", ProjectID: idProj, Number: 9, Title: "Other"}
	if why := h.dec.PlanActionCheck(PlanActionStart, outside); !strings.Contains(why, "not in a series the user approved") {
		t.Errorf("start outside a series: %q", why)
	}
	notGreen := green
	notGreen.Steps = StepsFacts{Unmet: "skipped"}
	if why := h.dec.PlanActionCheck(PlanActionIntegrate, notGreen); !strings.Contains(why, "skipped") {
		t.Errorf("integrate with a step skipped: %q", why)
	}
	notDone := green
	notDone.Steps = StepsFacts{Unmet: "unfinished"}
	if why := h.dec.PlanActionCheck(PlanActionIntegrate, notDone); !strings.Contains(why, "unfinished") {
		t.Errorf("integrate an unfinished plan: %q", why)
	}

	// Paused, nothing is allowed.
	if _, err := h.dec.SetPaused(true, ByClient); err != nil {
		t.Fatal(err)
	}
	if why := h.dec.PlanActionCheck(PlanActionStart, start); why != "the user paused Koe" {
		t.Errorf("start while paused: %q", why)
	}
	if why := h.dec.PlanActionCheck(PlanActionIntegrate, green); why != "the user paused Koe" {
		t.Errorf("integrate while paused: %q", why)
	}

	h.dec.LogPlanAction(PlanActionIntegrate, green, "")
	h.dec.LogPlanAction(PlanActionStart, start, "the user paused Koe")
	entries, err := h.log.Entries()
	if err != nil {
		t.Fatal(err)
	}
	var actions []LogEntry
	for _, e := range entries {
		if e.Kind == LogAction {
			actions = append(actions, e)
		}
	}
	if len(actions) != 2 {
		t.Fatalf("actions %+v", actions)
	}
	done, refused := actions[0].Delegation, actions[1].Delegation
	if done.Action != PlanActionIntegrate || done.Outcome != OutcomeDone || done.PlanID != pA || done.Message != "3 · Login" || done.Refusal != "" || done.ID == "" {
		t.Errorf("done %+v", done)
	}
	if refused.Action != PlanActionStart || refused.Outcome != OutcomeRefused || refused.Refusal != "the user paused Koe" || refused.ID == done.ID {
		t.Errorf("refused %+v", refused)
	}
	// The log shows them, the one done marked «Review».
	items := LogItems(entries, h.dec.LogLookup())
	var shown int
	for _, it := range items {
		if it.Kind == LogAction {
			shown++
			if it.Outcome == OutcomeDone && !it.NeedsLook {
				t.Errorf("an action done is not marked for a look: %+v", it)
			}
		}
	}
	if shown != 2 {
		t.Errorf("%d actions in the feed", shown)
	}
}

// integrate_plan of a plan made of steps when Koe acts alone: only one that
// meets the rule the plan reads of itself, and never by accepting changes
func TestIntegrateRefusalOfAPlanMadeOfSteps(t *testing.T) {
	const rule = "only a completed plan made of steps with no step skipped, no review taken with its blocking findings, answered " +
		"with a text by its owner or judged before its contract was changed, and every change " +
		"covered by a review, what parallel steps changed together too, can be integrated on your own"
	const accepting = "accepting changes that no review covers (`accept_unreviewed`) is the user's, never yours on your own"
	meets := StepsFacts{Meets: true}
	for _, c := range []struct {
		name   string
		paused bool
		facts  PlanActionFacts
		want   string
	}{
		{"it meets the rule", false, PlanActionFacts{Steps: meets}, ""},
		{"it meets the rule, and the call accepts what no review covers", false, PlanActionFacts{Steps: meets, AcceptUnreviewed: true}, accepting},
		{"it does not meet it", false, PlanActionFacts{Steps: StepsFacts{Unmet: "steps skipped: #3 «Build»"}}, rule + " (of this one: steps skipped: #3 «Build»)"},
		{"it does not meet it, and the call accepts what no review covers", false,
			PlanActionFacts{Steps: StepsFacts{Unmet: "it is not completed"}, AcceptUnreviewed: true}, rule + " (of this one: it is not completed)"},
		{"nothing read of it", false, PlanActionFacts{Steps: StepsFacts{}}, rule},
		{"it meets the rule", false, PlanActionFacts{Steps: meets}, ""},
		{"paused", true, PlanActionFacts{Steps: meets}, "the user paused Koe"},
	} {
		if got := IntegrateRefusal(c.paused, c.facts); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}
