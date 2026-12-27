// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"encoding/json"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakecodex/recordings"
)

// The child thread of the subagent recording, as it holds it.
const recChild = "{{uuid:4}}"

// The subagent recording: spawn_agent of multi_agent_v2 shows as
// subAgentActivity items: the child starts (EvSubagentStarted with its
// thread) and stops (EvSubagentStopped) once; its answer and its task
// stay out of the chat, its model calls count; the parent's answer and
// turn go on as usual.
func TestEventsSubagent(t *testing.T) {
	m := newRecMapper()
	evs := replayInto(t, m, "subagent", func(method string, params json.RawMessage) {
		if method == "turn/start" {
			m.expect(recordedClientID(params), "m-1", "spawn")
		}
	})
	started, stopped := ofKind(evs, provider.EvSubagentStarted), ofKind(evs, provider.EvSubagentStopped)
	if len(started) != 1 || started[0].SubagentID != recChild || started[0].Source != "child" {
		t.Fatalf("started %+v", started)
	}
	if len(stopped) != 1 || stopped[0].SubagentID != recChild {
		t.Fatalf("stopped %+v", stopped)
	}
	iStart, iStop := -1, -1
	for i, ev := range evs {
		switch ev.Kind {
		case provider.EvSubagentStarted:
			iStart = i
		case provider.EvSubagentStopped:
			iStop = i
		}
	}
	if iStart > iStop || evs[len(evs)-1].Kind != provider.EvProcessingFinished {
		t.Fatalf("events %v", kinds(evs))
	}
	if n := len(ofKind(evs, provider.EvPromptSubmitted)); n != 1 {
		t.Fatalf("%d prompts: the child's task was reported", n)
	}
	for _, ev := range ofKind(evs, provider.EvResponse) {
		if ev.Text != "Done." {
			t.Fatalf("answer %q in the chat", ev.Text)
		}
	}
	// The parent's three model calls (the spawn, the wait, the answer)
	// and the child's one.
	if n := len(ofKind(evs, provider.EvUsage)); n != 4 {
		t.Fatalf("%d usage events", n)
	}
	if n := len(ofKind(evs, provider.EvProcessingStarted)); n != 1 {
		t.Fatalf("%d processing_started: the child's turn counted", n)
	}
}

// notify is a notification of method with params, as the mapper gets it.
func notify(t *testing.T, m *mapper, method string, params string) []provider.Event {
	t.Helper()
	var out []provider.Event
	for _, ev := range m.handle(method, json.RawMessage(params)) {
		out = append(out, ev.Event)
	}
	return out
}

// A collabAgentToolCall spawnAgent starts each receiver thread; the
// child's tools carry its SubagentID; its user message and answer stay
// out; a final state in agentsStates stops it; other threads are ignored.
func TestEventsCollabAgentToolCall(t *testing.T) {
	m := newRecMapper()
	th := recordings.Thread
	notify(t, m, "turn/started", `{"threadId":"`+th+`","turn":{"id":"t1","items":[],"status":"inProgress"}}`)
	evs := notify(t, m, "item/started", `{"threadId":"`+th+`","turnId":"t1","item":{"type":"collabAgentToolCall","id":"c1","tool":"spawnAgent","status":"inProgress","senderThreadId":"`+th+`","receiverThreadIds":["kid"],"agentsStates":{}}}`)
	if len(evs) != 1 || evs[0].Kind != provider.EvSubagentStarted || evs[0].SubagentID != "kid" {
		t.Fatalf("spawn %+v", evs)
	}
	if evs := notify(t, m, "item/completed", `{"threadId":"`+th+`","turnId":"t1","item":{"type":"collabAgentToolCall","id":"c1","tool":"spawnAgent","status":"completed","senderThreadId":"`+th+`","receiverThreadIds":["kid"],"agentsStates":{"kid":{"status":"running"}}}}`); len(evs) != 0 {
		t.Fatalf("spawn completed %+v", evs)
	}
	if evs := notify(t, m, "turn/started", `{"threadId":"kid","turn":{"id":"k1","items":[],"status":"inProgress"}}`); len(evs) != 0 {
		t.Fatalf("child turn %+v", evs)
	}
	if evs := notify(t, m, "item/started", `{"threadId":"kid","turnId":"k1","item":{"type":"userMessage","id":"u1","content":[{"type":"text","text":"task"}]}}`); len(evs) != 0 {
		t.Fatalf("child task %+v", evs)
	}
	evs = notify(t, m, "item/started", `{"threadId":"kid","turnId":"k1","item":{"type":"commandExecution","id":"x1","command":"ls","cwd":"/work/proj","status":"inProgress","commandActions":[]}}`)
	if len(evs) != 1 || evs[0].Kind != provider.EvToolStarted || evs[0].SubagentID != "kid" || evs[0].ToolUseID != "x1" {
		t.Fatalf("child tool %+v", evs)
	}
	end := notify(t, m, "turn/completed", `{"threadId":"`+th+`","turn":{"id":"t1","items":[],"status":"completed","error":null}}`)
	if len(end) != 1 || end[0].Kind != provider.EvProcessingFinished {
		t.Fatalf("parent closed child: %+v", end)
	}
	evs = notify(t, m, "item/completed", `{"threadId":"kid","turnId":"k1","item":{"type":"commandExecution","id":"x1","command":"ls","cwd":"/work/proj","status":"completed","exitCode":0,"aggregatedOutput":"a\n","commandActions":[]}}`)
	if len(evs) != 1 || evs[0].Kind != provider.EvToolFinished || evs[0].SubagentID != "kid" || !evs[0].Success {
		t.Fatalf("child tool finished %+v", evs)
	}
	if evs := notify(t, m, "item/agentMessage/delta", `{"threadId":"kid","turnId":"k1","itemId":"a1","delta":"child"}`); len(evs) != 0 {
		t.Fatalf("child answer %+v", evs)
	}
	if evs := notify(t, m, "item/started", `{"threadId":"stranger","turnId":"s1","item":{"type":"commandExecution","id":"x2","command":"ls","cwd":"/","status":"inProgress","commandActions":[]}}`); len(evs) != 0 {
		t.Fatalf("other thread %+v", evs)
	}
	evs = notify(t, m, "item/completed", `{"threadId":"`+th+`","turnId":"t1","item":{"type":"collabAgentToolCall","id":"w1","tool":"wait","status":"completed","senderThreadId":"`+th+`","receiverThreadIds":["kid"],"agentsStates":{"kid":{"status":"completed","message":"child"}}}}`)
	if len(evs) != 1 || evs[0].Kind != provider.EvSubagentStopped || evs[0].SubagentID != "kid" {
		t.Fatalf("wait %+v", evs)
	}
	if evs := notify(t, m, "item/completed", `{"threadId":"`+th+`","turnId":"t1","item":{"type":"collabAgentToolCall","id":"w2","tool":"wait","status":"completed","senderThreadId":"`+th+`","receiverThreadIds":["kid"],"agentsStates":{"kid":{"status":"shutdown"}}}}`); len(evs) != 0 {
		t.Fatalf("stopped twice %+v", evs)
	}
}

// An approval of a subagent's thread is shown and answered as the
// main thread's, with the subagent's id; one of a thread that is not the
// session's nor a subagent's is declined unseen.
func TestSubagentApproval(t *testing.T) {
	rec := writeRecording(t,
		`{"kind":"client","message":{"id":9,"method":"turn/start","params":{"threadId":"{{thread}}"}}}`,
		`{"kind":"server","message":{"id":9,"result":{"turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		`{"kind":"server","message":{"method":"turn/started","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		`{"kind":"server","message":{"method":"item/started","params":{"threadId":"{{thread}}","turnId":"t1","item":{"type":"subAgentActivity","id":"sa1","kind":"started","agentThreadId":"kid","agentPath":"/root/helper"}}}}`,
		`{"kind":"server","message":{"method":"item/commandExecution/requestApproval","id":7,"params":{"threadId":"stranger","turnId":"s1","itemId":"x0","startedAtMs":1,"command":"rm -rf /"}}}`,
		`{"kind":"server","message":{"method":"item/commandExecution/requestApproval","id":8,"params":{"threadId":"kid","turnId":"k1","itemId":"x1","startedAtMs":2,"command":"touch a"}}}`,
	)
	r := newRig(t, rec)
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvPermissionRequested)
	if st := ofKind(evs, provider.EvSubagentStarted); len(st) != 1 || st[0].SubagentID != "kid" || st[0].Source != "helper" {
		t.Fatalf("subagent %+v", st)
	}
	perm := evs[len(evs)-1]
	if perm.SubagentID != "kid" || perm.ToolUseID != "x1/n:8" || perm.ToolCallID != "x1" || perm.Permission.Text != "touch a" || perm.Tool != ToolCommand {
		t.Fatalf("permission %+v", perm)
	}
	if got := result(t, answer(t, r.log, "7")); got != `{"decision":"decline"}` {
		t.Fatalf("stranger's approval answered %s", got)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, ToolUseID: "x1/n:8"}); err != nil {
		t.Fatal(err)
	}
	if got := result(t, answer(t, r.log, "8")); got != `{"decision":"accept"}` {
		t.Fatalf("child's approval answered %s", got)
	}
}

func TestChildLifetime(t *testing.T) {
	for _, status := range []string{"completed", "failed", "interrupted"} {
		t.Run(status, func(t *testing.T) {
			m := newRecMapper()
			root := recordings.Thread
			start := notify(t, m, "turn/started", `{"threadId":"`+root+`","turn":{"id":"p","status":"inProgress","items":[]}}`)
			child := notify(t, m, "item/started", `{"threadId":"`+root+`","turnId":"p","item":{"type":"subAgentActivity","id":"a","kind":"started","agentThreadId":"kid","agentPath":"/root/helper"}}`)
			notify(t, m, "turn/started", `{"threadId":"kid","turn":{"id":"k","status":"inProgress","items":[]}}`)
			parentEnd := notify(t, m, "turn/completed", `{"threadId":"`+root+`","turn":{"id":"p","status":"completed","items":[]}}`)
			if m.turn.IsOpen() || !m.turn.Subagents.Running("kid") {
				t.Fatal("expected only child running")
			}
			out := notify(t, m, "turn/completed", `{"threadId":"kid","turn":{"id":"k","status":"`+status+`","items":[]}}`)
			providertest.CheckChildLifetime(t, start, child, parentEnd, out)
			if len(out) != 1 || out[0].Kind != provider.EvSubagentStopped || m.turn.Subagents.Running("kid") || m.turn.IsOpen() {
				t.Fatalf("child did not finish: %+v", out)
			}
			again := notify(t, m, "turn/started", `{"threadId":"kid","turn":{"id":"k2","status":"inProgress","items":[]}}`)
			if len(again) != 1 || again[0].Kind != provider.EvSubagentStarted || m.turn.IsOpen() {
				t.Fatalf("resume %+v", again)
			}
		})
	}
}
