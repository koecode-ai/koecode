// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// A subagent another subagent started, stopped by the main agent with
// TaskStop, as Claude Code 2.1.349 does it against the scripted model
// (the hooks and the conversation's transcript lines, in their order):
// the CLI sends no SubagentStop for it, and its <task-notification> goes
// to the subagent that started it, so the conversation's transcript has
// only its queue-operation lines (enqueue, then remove with reason
// delivered_to_agent). The next Stop's background_tasks no longer lists
// it. Once the turns are over, with nothing running, the session must be
// idle with no active subagent, as the apps get it.
func TestNestedSubagentStoppedByTaskStop(t *testing.T) {
	nestedTask(t, "TaskStop")
}

func TestNestedSubagentStoppedInTerminal(t *testing.T) {
	nestedTask(t, "terminal")
}

func TestNestedSubagentRunsUntilCompletion(t *testing.T) {
	nestedTask(t, "completion")
}

func nestedTask(t *testing.T, end string) {
	const outer, inner = "aouter0000000001", "ainner0000000002"
	running := func(ids ...string) []any {
		var out []any
		for _, id := range ids {
			out = append(out, map[string]any{"id": id, "type": "subagent", "status": "running"})
		}
		return out
	}
	notification := func(id, status, summary string) string {
		return "<task-notification>\n<task-id>" + id + "</task-id>\n<status>" + status + "</status>\n<summary>" + summary + "</summary>\n</task-notification>"
	}
	notice := notification(inner, "killed", `Agent "Inner" was stopped`)
	if end == "completion" {
		notice = notification(inner, "completed", `Agent "Inner" finished`)
	}
	finished := notification(outer, "completed", `Agent "Outer" finished`)
	queue := func(op, content, reason string) script.Step {
		l := map[string]any{"type": "queue-operation", "operation": op}
		if content != "" {
			l["content"] = content
		}
		if reason != "" {
			l["reason"] = reason
		}
		return script.Step{Transcript: l}
	}
	launch := []script.Step{
		script.Hook("PreToolUse", "tool_name", "Agent", "tool_use_id", "toolu_1"),
		script.Hook("SubagentStart", "agent_id", outer, "agent_type", "general-purpose"),
		script.Hook("PostToolUse", "tool_name", "Agent", "tool_use_id", "toolu_1",
			"tool_response", map[string]any{"isAsync": true, "status": "async_launched", "agentId": outer}),
		script.Hook("PreToolUse", "agent_id", outer, "agent_type", "general-purpose", "tool_name", "Agent", "tool_use_id", "toolu_2"),
		script.Hook("SubagentStart", "agent_id", inner, "agent_type", "general-purpose"),
		script.Hook("PostToolUse", "agent_id", outer, "agent_type", "general-purpose", "tool_name", "Agent", "tool_use_id", "toolu_2",
			"tool_response", map[string]any{"isAsync": true, "status": "async_launched", "agentId": inner}),
		script.Hook("SubagentStop", "agent_id", outer, "agent_type", "general-purpose", "stop_hook_active", false, "background_tasks", running(outer, inner)),
		script.Say("Done."),
		script.Hook("Stop", "stop_hook_active", false, "background_tasks", running(outer, inner)),
	}
	finish := []script.Step{}
	if end == "TaskStop" {
		finish = append(finish,
			script.Hook("PreToolUse", "tool_name", "TaskStop", "tool_use_id", "toolu_3", "tool_input", map[string]any{"task_id": inner}),
			script.Hook("PostToolUse", "tool_name", "TaskStop", "tool_use_id", "toolu_3", "tool_input", map[string]any{"task_id": inner}),
		)
	}
	finish = append(finish, queue("enqueue", notice, ""), queue("remove", notice, "delivered_to_agent"),
		script.Step{Transcript: map[string]any{"type": "user", "agentId": outer, "isSidechain": true, "message": map[string]any{"role": "user", "content": notice}}})
	if end == "TaskStop" {
		finish = append(finish, script.Say("Done."), script.Hook("Stop", "stop_hook_active", false, "background_tasks", []any{}))
	}
	finish = append(finish,
		// The outer subagent takes its child's notification and ends;
		// its own notification opens a turn of the main agent.
		script.Hook("SubagentStart", "agent_id", outer, "agent_type", "general-purpose"),
		script.Hook("SubagentStop", "agent_id", outer, "agent_type", "general-purpose", "stop_hook_active", false, "background_tasks", running(outer)),
		queue("enqueue", finished, ""),
		queue("dequeue", "", ""),
		script.Step{Transcript: map[string]any{"type": "user", "isSidechain": false, "uuid": "u-outer", "message": map[string]any{"role": "user", "content": finished}}},
		script.Hook("UserPromptSubmit", "prompt", finished),
		script.Say("Scripted summary."),
		script.Hook("Stop", "stop_hook_active", false, "background_tasks", []any{}),
	)
	sc := script.Script{Turns: [][]script.Step{launch, finish}}
	if end != "TaskStop" {
		// Release the scripted background work without submitting another prompt.
		sc.Turns = [][]script.Step{append(launch, script.Step{AwaitKey: true, Default: finish})}
	}
	h := newHarness(t, sc)
	c := connect(t, h.m)
	id := open(t, h, c)

	send(t, c, id, "[spawn-nested]", "M1")
	// The outer subagent's SubagentStop came: the inner one runs on.
	testutil.Eventually(t, "the inner subagent running", 15*time.Second, func() bool {
		s, _ := h.m.Session(id)
		return stateOf(s) == koewire.SessionStateWaitingForBackground && slices.Equal(s.ActiveSubagentIDs, []string{inner})
	})
	if end == "TaskStop" {
		send(t, c, id, "[stop-task "+inner+"]", "M2")
	} else {
		tm, err := h.m.Terminal(id, term.SlotAgent)
		if err != nil {
			t.Fatal(err)
		}
		if err := tm.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, c, reply("Scripted summary."))
	testutil.Eventually(t, "idle with no active subagent", 5*time.Second, func() bool {
		s, _ := h.m.Session(id)
		t.Logf("state %s active_subagent_ids %v", stateOf(s), s.ActiveSubagentIDs)
		return stateOf(s) == koewire.SessionStateIdle && len(s.ActiveSubagentIDs) == 0
	})
}

// Claude can finish a child by task notification alone. Its result has
// no bearing on whether the parent is working or ready for another turn.
func TestClaudeChildLifetime(t *testing.T) {
	for _, status := range []string{"completed", "failed", "killed"} {
		t.Run(status, func(t *testing.T) {
			const child = "a861662a3a9618a3e"
			notice := "<task-notification>\n<task-id>" + child + "</task-id>\n<status>" + status + "</status>\n</task-notification>"
			finish := []script.Step{{Transcript: map[string]any{"type": "user", "uuid": "finished", "message": map[string]any{"role": "user", "content": notice}}}}
			h := newHarness(t, script.Script{Turns: [][]script.Step{{
				script.Hook("PreToolUse", "tool_name", "Agent", "tool_use_id", "launch"),
				script.Hook("SubagentStart", "agent_id", child, "agent_type", "Explore"),
				script.Hook("PostToolUse", "tool_name", "Agent", "tool_use_id", "launch", "tool_response", map[string]any{"agentId": child, "description": "Review", "status": "async_launched"}),
				{AwaitKey: true, Default: []script.Step{
					script.Hook("Stop", "background_tasks", []any{map[string]any{"id": child, "type": "subagent", "status": "running"}}),
					{AwaitKey: true, Default: finish},
				}},
			}}})
			c := connect(t, h.m)
			id := open(t, h, c)
			send(t, c, id, "[spawn]", "M1")
			tm, err := h.m.Terminal(id, term.SlotAgent)
			if err != nil {
				t.Fatal(err)
			}
			testutil.Eventually(t, "linked while working", 10*time.Second, func() bool {
				s, _ := h.m.Session(id)
				card, _ := findItem(h.m.RecentChat(id), child)
				return stateOf(s) == koewire.SessionStateWorking && card.Subagent != nil && card.Subagent.ToolUseID == "launch" && card.Subagent.Description != nil && *card.Subagent.Description == "Review"
			})
			for _, want := range []koewire.SessionState{koewire.SessionStateWaitingForBackground, koewire.SessionStateIdle} {
				if err := tm.Write([]byte("x")); err != nil {
					t.Fatal(err)
				}
				testutil.Eventually(t, string(want), 10*time.Second, func() bool {
					s, _ := h.m.Session(id)
					card, _ := findItem(h.m.RecentChat(id), child)
					return stateOf(s) == want && card.Subagent != nil && card.Subagent.Running == (want == koewire.SessionStateWaitingForBackground)
				})
			}
		})
	}
}
