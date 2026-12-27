// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil/hooktest"
)

// TestDenialWithoutOrder: a classifier denial in a turn that no order of
// the user opened or went into is answered with nothing (no retry), the
// same call made again gets no "ask", and the denial reaches the session
// with its reason verbatim, also a subagent's.
func TestDenialWithoutOrder(t *testing.T) {
	s := hooktest.StartServer(t)
	var rec hooktest.Recorder
	host := &hooktest.Host{}
	route, err := s.Register(claudeRoute(tuihooks.HookRouteConfig{SessionID: "S1", AgentSessionID: "A1", Host: host, Sink: rec.Sink}))
	if err != nil {
		t.Fatal(err)
	}
	const reason = "[Destructive or Unwanted Actions]"
	input := map[string]any{"command": "./deploy.sh production", "description": "Deploy"}
	denied := hooktest.Hook("PermissionDenied", "A1", "tool_name", "Bash", "tool_use_id", "tu1", "reason", reason)
	denied["tool_input"] = input
	if code, body := hooktest.Post(t, route.URL(), denied); code != 200 || len(body) != 0 {
		t.Fatalf("PermissionDenied answer = %d %q, want an empty one (no retry)", code, body)
	}
	pre := hooktest.Hook("PreToolUse", "A1", "tool_name", "Bash", "tool_use_id", "tu2")
	pre["tool_input"] = input
	if code, body := hooktest.Post(t, route.URL(), pre); code != 200 || len(body) != 0 {
		t.Fatalf("PreToolUse of the same call = %d %q, want an empty one (no ask)", code, body)
	}
	sub := hooktest.Hook("PermissionDenied", "A1", "tool_name", "Bash", "tool_use_id", "tu3", "reason", reason, "agent_id", "ag1")
	sub["tool_input"] = input
	if _, body := hooktest.Post(t, route.URL(), sub); len(body) != 0 {
		t.Fatalf("subagent PermissionDenied answer = %q", body)
	}

	var evs []provider.Event
	for _, ev := range rec.Events() {
		if ev.HookEventName == "PermissionDenied" {
			evs = append(evs, newTranslator("").Translate(ev)...)
		}
	}
	if len(evs) != 2 {
		t.Fatalf("denial events %+v", evs)
	}
	for i, want := range []struct{ id, agent string }{{"tu1", ""}, {"tu3", "ag1"}} {
		e := evs[i]
		if e.Kind != provider.EvPermissionDenied || e.ToolUseID != want.id || e.SubagentID != want.agent || e.Reason != reason || e.Tool != "Bash" {
			t.Errorf("event %d = %+v", i, e)
		}
	}
}
