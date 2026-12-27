// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// A session left «working» for good (engine.log, 21 Nov 2026), hook by
// hook: a plan's notice opens a background turn; two tools; an automatic
// PreCompact whose summary is written in the background, so no
// PostCompact comes while the turn goes on; a tool; the final reply and
// the Stop; and the summarizer's SubagentStop after it. The turn ends with its Stop, and the subagent's end leaves
// the session idle.
func TestTurnEndsAfterLostCompaction(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{{
		{Tool: &script.ToolCall{Name: "mcp__koecode__answer_step", ID: "toolu_01S8EBFJei84DpAXYfudUq35"}},
		{Tool: &script.ToolCall{Name: "mcp__koecode__answer_step", ID: "toolu_01Eur6gSxFYUJjWybN1k4HNf"}},
		script.Hook("PreCompact", "trigger", "auto"),
		{Tool: &script.ToolCall{Name: "ToolSearch", ID: "toolu_01SNfvJy4uQwhiEFASF1HRGz"}},
		script.Say("Ya están aprobados."),
		script.Stop(),
		script.Sleep(300),
		script.Hook("SubagentStop", "agent_id", "a8a8416702390aa23"),
	}}}
	h := newHarness(t, sc)
	ctx := context.Background()
	client := connect(t, h.m)
	rec, err := h.m.Create(ctx, session.CreateRequest{Cwd: h.cwd, Name: "Ulu"})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	waitFor(t, client, ready(id))
	notice := session.Delivery{Text: "[KoeCode] Plan «Ulu»: step stopped", Origin: provenance.Plan("p")}
	if notNow, err := h.m.DeliverMessage(ctx, id, notice); err != nil || notNow != "" {
		t.Fatalf("delivery: %q %v", notNow, err)
	}
	seen := waitFor(t, client, finished)
	if indexOf(seen, func(e event) bool { return e.s != nil && e.s.Activity == koewire.SessionActivityCompacting }) < 0 {
		t.Fatalf("the turn never compacted: %s", types(seen))
	}
	if indexOf(seen, func(e event) bool {
		return e.s != nil && e.s.TurnOrigin != nil && *e.s.TurnOrigin == koewire.TurnOriginBackground
	}) < 0 {
		t.Fatalf("not a background turn: %s", types(seen))
	}
	time.Sleep(600 * time.Millisecond)
	s, err := state(h.m, id)
	if err != nil {
		t.Fatal(err)
	}
	if s.Activity != koewire.SessionActivityIdle {
		t.Fatalf("after the subagent's end the session is %s", s.Activity)
	}
}

// A tool that asks for permission while a summary is written in the
// background (PreCompact with no PostCompact yet) puts the session in
// waiting_permission, and the answer lets the turn end with its Stop.
func TestPermissionDuringCompaction(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{{
		script.Hook("PreCompact", "trigger", "auto"),
		{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "ls"}, Permission: true}},
		script.Say("Hecho."),
		script.Stop(),
	}}}
	h := newHarness(t, sc)
	client := connect(t, h.m)
	rec, err := h.m.Create(context.Background(), session.CreateRequest{Cwd: h.cwd, Name: "permiso"})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	waitFor(t, client, ready(id))
	call(t, client, koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M1", Text: "hola"})
	waitFor(t, client, waitingPermission("Bash"))
	call(t, client, koewire.MethodPermissionAnswer, &koewire.PermissionAnswerParams{SessionID: id, RequestID: h.m.RequestID(id, ""), Decision: koewire.PermissionAnswerParamsDecisionAllow})
	waitFor(t, client, finished)
}
