// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
)

// CheckChildLifetime applies the provider's actual boundaries to the same
// state and background flag projectLive uses for working, waiting and idle.
func CheckChildLifetime(t testing.TB, start, child, parentEnd, childEnd []provider.Event) {
	t.Helper()
	state, ctx := session.StateReady, session.Context{AgentSessionID: "root"}
	step := func(events []provider.Event, kind provider.EventKind, input session.Input, want session.State, background bool) {
		t.Helper()
		if len(events) == 0 || events[len(events)-1].Kind != kind {
			t.Fatalf("expected %v in %s", kind, kindNames(events))
		}
		result, ok := session.Transition(state, input, ctx)
		if !ok || result.State != want || result.Context.Background() != background {
			t.Fatalf("%v: state %v, background %v", kind, result.State, result.Context.Background())
		}
		state, ctx = result.State, result.Context
	}
	step(start, provider.EvProcessingStarted, session.ProcessingStarted(), session.StateProcessing, false)
	if len(child) == 0 || len(childEnd) == 0 {
		t.Fatal("missing child boundary")
	}
	step(child, provider.EvSubagentStarted, session.SubagentStarted(child[len(child)-1].SubagentID), session.StateProcessing, true)
	if len(parentEnd) > 0 && parentEnd[0].BackgroundKnown {
		var ids []string
		for _, b := range parentEnd[0].Background {
			ids = append(ids, b.ID)
		}
		result, ok := session.Transition(state, session.BackgroundListed(ids), ctx)
		if !ok {
			t.Fatal("background list rejected")
		}
		state, ctx = result.State, result.Context
	}
	step(parentEnd, provider.EvProcessingFinished, session.ProcessingFinished(), session.StateReady, true)
	step(childEnd, provider.EvSubagentStopped, session.SubagentStopped(childEnd[len(childEnd)-1].SubagentID), session.StateReady, false)
}
