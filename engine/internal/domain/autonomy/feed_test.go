// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
)

const (
	feedSession = "6a1f0c3e-2b4d-4c8e-9f10-112233445566"
	feedProject = "7B2E1D4F-3C5E-4D9F-A021-223344556677"
	feedPlan    = "8c3f2e50-4d6f-4ea0-b132-334455667788"
)

func step(id string, outcome LogOutcome, minutes int, session string, action PlanAction, kind LogKind) LogEntry {
	return LogEntry{At: at(time.Duration(minutes) * time.Minute), Kind: kind, Delegation: &LogDelegationStep{
		ID: id, Action: action, SessionID: session, SessionName: "old name", Message: "Sigue con la fase 2",
		Reason: "terminó la fase 1", Outcome: outcome,
	}}
}

func feedLookup() LogLookup {
	return LogLookup{
		SessionName: func(id string) string {
			if id == feedSession {
				return "weather-api"
			}
			return ""
		},
		SessionProject: func(id string) string {
			if id == feedSession {
				return feedProject
			}
			return ""
		},
		ProjectName: func(id string) string {
			if id == feedProject {
				return "Weather"
			}
			return ""
		},
	}
}

// The steps of a delegation are one item with its latest outcome, newest
// first; names come from the lookup, not the log.
func TestFeedDelegationSteps(t *testing.T) {
	first, second := "AAAAAAAA-0000-4000-8000-000000000001", "AAAAAAAA-0000-4000-8000-000000000002"
	entries := []LogEntry{
		step(first, OutcomeQueued, 0, feedSession, "", LogDelegation),
		step(strings.ToLower(first), OutcomeSent, 1, feedSession, "", LogDelegation),
		PauseEntry(at(2*time.Minute), true),
		step(first, OutcomeVerified, 3, feedSession, "", LogDelegation),
		step(second, OutcomeRefused, 4, feedSession, "", LogDelegation),
	}
	items := LogItems(entries, feedLookup())
	ids := []string{}
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	if !slices.Equal(ids, []string{strings.ToLower(second), "entry-2", strings.ToLower(first)}) {
		t.Fatalf("ids %v", ids)
	}
	d := items[2]
	if d.Outcome != OutcomeVerified || !d.At.Equal(t0) || d.SessionName != "weather-api" ||
		d.ProjectID != feedProject || d.ProjectName != "Weather" || d.Text != "Sigue con la fase 2" || d.Reason != "terminó la fase 1" {
		t.Fatalf("delegation item %+v", d)
	}
	if items[1].Kind != LogPause || !items[1].Paused {
		t.Fatalf("pause item %+v", items[1])
	}
	// Without a name from the lookup, the log's latest one stays.
	items = LogItems(entries, LogLookup{})
	if items[2].SessionName != "old name" || items[2].ProjectName != "" {
		t.Fatalf("no lookup %+v", items[2])
	}
}

// What reached a session or ran is marked «Review»; refusals and queues
// are not.
func TestFeedNeedsLook(t *testing.T) {
	entries := []LogEntry{
		step("1", OutcomeVerified, 0, feedSession, "", LogDelegation),
		step("2", OutcomeImitation, 1, feedSession, "", LogDelegation),
		step("3", OutcomeRefused, 2, feedSession, "", LogDelegation),
		step("4", OutcomeQueued, 3, feedSession, "", LogDelegation),
		step("5", OutcomeDone, 4, "", PlanActionIntegrate, LogAction),
		step("6", OutcomeRefused, 5, "", PlanActionIntegrate, LogAction),
	}
	items := LogItems(entries, feedLookup())
	slices.Reverse(items)
	got := []bool{}
	for _, it := range items {
		got = append(got, it.NeedsLook)
	}
	if !slices.Equal(got, []bool{true, true, false, false, true, false}) {
		t.Fatalf("needs look %v", got)
	}
}

// Wakes list each session once; plan actions take the plan's project;
// decisions show their title, status and answer.
func TestFeedWakesActionsDecisions(t *testing.T) {
	ev := func(line string) WakeEvent {
		return WakeEvent{Kind: WakeTurnFinished, Group: "Weather", Key: line, SessionID: feedSession, Line: line, At: t0}
	}
	action := step("A", OutcomeDone, 1, "", PlanActionStart, LogAction)
	action.Delegation.PlanID = feedPlan
	opt := 1
	dec := Decision{ID: "D", Kind: DecisionChoice, Title: "¿MQTT o HTTP?", Cause: DecisionCause{SessionID: feedSession}, Status: StatusAnswered,
		Options: []DecisionOption{{Label: "HTTP"}, {Label: "MQTT"}}, Answer: &DecisionAnswer{OptionIndex: &opt, At: t0, Device: "iPhone"}}
	entries := []LogEntry{
		// An older wake's event of a kind that is gone (the periodic
		// check) still counts.
		{At: t0, Kind: LogWake, Events: []WakeEvent{ev("a"), ev("b"), {Kind: "backstop", Key: "x", At: t0}}},
		action,
		{At: at(2 * time.Minute), Kind: LogDecision, Decision: &dec},
	}
	lookup := feedLookup()
	lookup.PlanProject = func(id string) string {
		if id == feedPlan {
			return feedProject
		}
		return ""
	}
	items := LogItems(entries, lookup)
	wake, act, d := items[2], items[1], items[0]
	if wake.WakeEventCount != 3 || !slices.Equal(wake.WakeSessions, []string{"weather-api"}) {
		t.Fatalf("wake %+v", wake)
	}
	if act.ProjectID != feedProject || act.ProjectName != "Weather" || !act.NeedsLook {
		t.Fatalf("action %+v", act)
	}
	if d.ID != "entry-2" || d.Text != "¿MQTT o HTTP?" || d.DecisionStatus != StatusAnswered || d.Answer != "MQTT" ||
		d.ProjectID != feedProject || d.SessionName != "weather-api" || d.NeedsLook {
		t.Fatalf("decision %+v", d)
	}
	if _, ok := FindLogItem(items, "a"); !ok {
		t.Fatal("item not found by id, case aside")
	}
	if _, ok := FindLogItem(items, "nope"); ok {
		t.Fatal("found an item that is not there")
	}
}

// Pages of LogPageSize go back in time from the oldest item shown.
func TestFeedPaging(t *testing.T) {
	var entries []LogEntry
	for i := range 5 {
		entries = append(entries, step(string(rune('a'+i)), OutcomeSent, i, feedSession, "", LogDelegation))
	}
	items := LogItems(entries, feedLookup())
	first, more := LogPage(items, nil, 2)
	if len(first) != 2 || !first[0].At.Equal(items[0].At) || !first[1].At.Equal(items[1].At) || !more {
		t.Fatalf("first page %v %v", first, more)
	}
	before := items[3].At
	last, more := LogPage(items, &before, 2)
	if len(last) != 1 || !last[0].At.Equal(items[4].At) || more {
		t.Fatalf("last page %v %v", last, more)
	}
	if all, more := LogPage(items, nil, LogPageSize); len(all) != 5 || more {
		t.Fatal("a short log is one page")
	}
}

// «I didn't agree» reaches Koe as a [KoeCode] note with what it did
// and the comment.
func TestFeedDisagreement(t *testing.T) {
	item := LogItems([]LogEntry{step("1", OutcomeSent, 0, feedSession, "", LogDelegation)}, feedLookup())[0]
	text := Disagreement(item, "Espera a que lo revise yo")
	for _, want := range []string{provenance.AppMessagePrefix, "weather-api", "you sent to 'weather-api'", "Sigue con la fase 2", "(your reason: terminó la fase 1)",
		"(2026-11-11T10:00:00Z)", "«Espera a que lo revise yo»", "CLAUDE.md"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, text)
		}
	}
	if !strings.HasPrefix(text, provenance.AppMessagePrefix) {
		t.Fatal("not a [KoeCode] note")
	}
	action := LogItem{Kind: LogAction, Action: PlanActionStart, Text: "3 · Pagos", At: t0}
	if !strings.Contains(Disagreement(action, "x"), "you started plan 3 · Pagos on your own") {
		t.Fatal("action wording")
	}
	action.Action = PlanActionIntegrate
	if !strings.Contains(Disagreement(action, "x"), "you integrated plan 3 · Pagos") {
		t.Fatal("integrate wording")
	}
	for kind, want := range map[LogKind]string{LogDecision: "your inbox item «»", LogWake: "what you did after a wake", LogPause: "the pause"} {
		if !strings.Contains(Disagreement(LogItem{Kind: kind, At: t0}, "x"), want) {
			t.Errorf("%s wording", kind)
		}
	}
}
