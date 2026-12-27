// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package session_test

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// A background subagent's stop closes its request: left open, the session
// would wait on it for good and the next main-thread request could not be
// answered. Against fakeclaude: a subagent asks, the main turn ends, then the
// subagent's SubagentStop comes. Its card closes (closed), the session is
// idle again, and the next prompt's request is answered by its own id.
func TestSubagentStopClosesItsRequest(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "subagent")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	sc := script.Script{Turns: [][]script.Step{
		{
			script.Hook("SubagentStart", "agent_id", "sub1", "agent_type", "general-purpose"),
			script.Hook("PreToolUse", "agent_id", "sub1", "tool_name", "Bash", "tool_input", map[string]any{"command": "pwd"}, "tool_use_id", "toolu_sub"),
			script.Hook("PermissionRequest", "agent_id", "sub1", "tool_name", "Bash", "tool_input", map[string]any{"command": "pwd"}),
			script.Say("launched"),
			script.Stop(),
			// The subagent waits on its request until the test lets it stop.
			{AwaitPipe: pipe},
			script.Hook("SubagentStop", "agent_id", "sub1", "stop_hook_active", false),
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
	if open, _ := h.m.OpenRequests(id); !slices.Equal(open.Permissions, []string{h.m.RequestID(id, "toolu_sub")}) {
		t.Fatalf("open requests after the main turn %+v, want toolu_sub", open)
	}

	if err := os.WriteFile(pipe, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, c, func(e event) bool {
		it := e.item()
		return it != nil && it.Permission != nil && strOf(it.Permission.ToolUseID) == "toolu_sub" &&
			it.Permission.Outcome != nil && *it.Permission.Outcome == koewire.ChatPermissionOutcomeClosed
	})
	waitState(t, h.m, id, session.StateReady)
	if open, _ := h.m.OpenRequests(id); len(open.Permissions) != 0 {
		t.Fatalf("open requests after SubagentStop %+v, want none", open)
	}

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
