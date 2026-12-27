// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package session_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// The Escape of a cancel only interrupts the main turn: the CLI and the
// provider keep a background subagent's request open, and so must the
// session, or the provider would take it for the request the CLI shows and
// every later main-thread answer would fail. Against fakeclaude: a subagent
// asks while the main turn runs, the user cancels, and the CLI writes the
// interruption. The subagent's card stays open and its Allow reaches the CLI,
// then the next prompt's request is answered by its own id.
func TestCancelKeepsASubagentsRequest(t *testing.T) {
	interrupted := map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "text", "text": "[Request interrupted by user]"},
	}}}
	sc := script.Script{Turns: [][]script.Step{
		{
			script.Hook("SubagentStart", "agent_id", "sub1", "agent_type", "general-purpose"),
			script.Hook("PreToolUse", "agent_id", "sub1", "tool_name", "Bash", "tool_input", map[string]any{"command": "pwd"}, "tool_use_id", "toolu_sub"),
			script.Hook("PermissionRequest", "agent_id", "sub1", "tool_name", "Bash", "tool_input", map[string]any{"command": "pwd"}),
			script.Say("launched"),
			// The main turn runs until the cancel's Escape; the subagent
			// goes on waiting for its answer, then runs its tool and stops.
			{AwaitKey: true, Cases: map[string][]script.Step{"\u001b": {
				{Transcript: interrupted},
				{AwaitKey: true, Cases: map[string][]script.Step{"1": {
					script.Hook("PostToolUse", "agent_id", "sub1", "tool_name", "Bash", "tool_input", map[string]any{"command": "pwd"},
						"tool_use_id", "toolu_sub", "tool_response", map[string]any{"ok": true}),
					script.Hook("SubagentStop", "agent_id", "sub1", "stop_hook_active", false),
				}}},
			}}},
		},
		{
			{Tool: &script.ToolCall{Name: "Bash", ID: "toolu_main", Input: map[string]any{"command": "ls"}, Permission: true}},
			script.Say("listed"),
			script.Stop(),
		},
	}}
	h := newHarness(t, sc)
	c := connect(t, h.m)
	id := open(t, h, c)

	send(t, c, id, "explore", "M1")
	waitFor(t, c, func(e event) bool {
		return waitingPermission("Bash")(e) && strOf(e.s.PendingPermission.ToolUseID) == "toolu_sub"
	})
	waitFor(t, c, reply("launched"))

	if err := h.m.Cancel(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	// The interrupted main turn ends; the subagent's request is still open.
	testutil.Eventually(t, "the main turn ended", 10*time.Second, func() bool {
		s, _ := state(h.m, id)
		return s.TurnOrigin == nil
	})
	sub := h.m.RequestID(id, "toolu_sub")
	if open, _ := h.m.OpenRequests(id); !slices.Equal(open.Permissions, []string{sub}) {
		t.Fatalf("open requests after the cancel %+v, want toolu_sub", open)
	}

	call(t, c, koewire.MethodPermissionAnswer, &koewire.PermissionAnswerParams{SessionID: id, RequestID: sub, Decision: koewire.PermissionAnswerParamsDecisionAllow})
	waitFor(t, c, func(e event) bool {
		it := e.item()
		return it != nil && it.Permission != nil && strOf(it.Permission.ToolUseID) == "toolu_sub" &&
			it.Permission.Outcome != nil && *it.Permission.Outcome == koewire.ChatPermissionOutcomeAllowed
	})
	waitState(t, h.m, id, session.StateReady)

	send(t, c, id, "list", "M2")
	waitFor(t, c, func(e event) bool {
		return waitingPermission("Bash")(e) && strOf(e.s.PendingPermission.ToolUseID) == "toolu_main"
	})
	call(t, c, koewire.MethodPermissionAnswer, &koewire.PermissionAnswerParams{SessionID: id, RequestID: h.m.RequestID(id, "toolu_main"), Decision: koewire.PermissionAnswerParamsDecisionAllow})
	seen := waitFor(t, c, finished)
	if !hasReply(seen, "listed") || indexOf(seen, tool("Bash", koewire.ChatToolStateSucceeded)) < 0 {
		t.Fatalf("the main thread's request was not answered: %s", types(seen))
	}
}
