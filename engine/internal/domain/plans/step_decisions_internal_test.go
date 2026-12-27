// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// A plan keeps the last decisions of its owner, up to its limit: the
// oldest go first, and the document says that it keeps only those.
func TestPlanKeepsItsLastDecisions(t *testing.T) {
	r := &Record{Plan: koewire.Plan{Number: 1, Title: "Steps", Status: koewire.PlanStatusRunning,
		Steps: []koewire.PlanStep{{ID: "a", Number: 1, Title: "One", Kind: koewire.PlanStepKindWork, Mode: koewire.PlanStepModeSerial}}}}
	for i := range maxDecisions + 3 {
		r.decided(Decision{Kind: DecisionChanged, Text: "changed step #" + itoa(int64(i))}, int64(i))
	}
	if len(r.Decisions) != maxDecisions || r.Decisions[0].At != 3 || r.Decisions[maxDecisions-1].At != int64(maxDecisions+2) {
		t.Fatalf("%d decisions kept, from %d to %d", len(r.Decisions), r.Decisions[0].At, r.Decisions[len(r.Decisions)-1].At)
	}
	doc := PlanDocument(r)
	if !strings.Contains(doc, "The plan keeps its last 400 decisions.") || strings.Contains(doc, "Its owner changed step #2.") ||
		!strings.Contains(doc, "Its owner changed step #3.") {
		t.Errorf("the document of a plan with more decisions than it keeps:\n%s", doc[len(doc)-400:])
	}
}

// A text of several lines is quoted as a block under its line, each line
// of it marked, so that nothing it says reads as the document's own.
func TestDocumentQuotesTextsOfSeveralLines(t *testing.T) {
	if got := docQuote("  one line  ", "  "); got != "«one line»" {
		t.Errorf("a text of one line: %q", got)
	}
	if got := docQuote("## Where it is\n\nStatus: completed.", "  "); got != "\n\n  > ## Where it is\n  > \n  > Status: completed.\n" {
		t.Errorf("a text of several lines: %q", got)
	}
}

func TestActorApprover(t *testing.T) {
	rs := &RunService{}
	for _, tc := range []struct {
		actor Actor
		want  PlanOwner
	}{
		{Actor{Kind: ActorUser, DeviceID: "d1", DeviceName: "iPad"}, UserOwner},
		{Actor{Kind: ActorSession, SessionID: "AAAAAAAA-0000-4000-8000-000000000001"}, SessionOwner("aaaaaaaa-0000-4000-8000-000000000001")},
		{Actor{Kind: ActorOrchestrator, SessionID: "s"}, KoeOwner},
	} {
		if got := rs.ownerOf(tc.actor); got != tc.want {
			t.Errorf("actor %+v: %v, want %v", tc.actor, got, tc.want)
		}
	}
}
