// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// subagentFixture is a started session whose agent runs subagent sa.
func subagentFixture(t *testing.T) *chatFixture {
	t.Helper()
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	f.emit(provider.Event{Kind: provider.EvSubagentStarted, SubagentID: "sa", Source: "general-purpose"})
	f.settled(t)
	if s, _ := state(f.m, f.id); !slices.Equal(s.ActiveSubagentIDs, []string{"sa"}) {
		t.Fatalf("active subagents %v, want [sa]", s.ActiveSubagentIDs)
	}
	return f
}

// subagentPermission is the permission request of subagent sa.
func subagentPermission() provider.Event {
	return provider.Event{Kind: provider.EvPermissionRequested, Tool: "Bash", ToolUseID: "tu_sub", SubagentID: "sa",
		Permission: texts.PermissionRun("ping")}
}

// A subagent whose SubagentStop never comes does not stay in
// active_subagent_ids. The agent's own end of the subagent (Claude Code's
// task notification, which the provider reports as EvSubagentStopped) takes
// it out, after the main turn ended.
func TestMissingSubagentStopEndsOnTheAgentsTaskEnd(t *testing.T) {
	f := subagentFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	f.settled(t)
	s, _ := state(f.m, f.id)
	if got := session.BusyReason(s); got != "running subagents" {
		t.Fatalf("busy reason %q with the subagent running", got)
	}
	f.emit(provider.Event{Kind: provider.EvSubagentStopped, SubagentID: "sa"})
	f.settled(t)
	s, _ = state(f.m, f.id)
	if len(s.ActiveSubagentIDs) != 0 || session.BusyReason(s) != "" {
		t.Fatalf("after the subagent's end: active %v, busy %q", s.ActiveSubagentIDs, session.BusyReason(s))
	}
}

// Edge case: the agent's session ends (SessionEnd), or its process exits,
// with subagents listed as running: none is left.
func TestSessionEndAndExitClearSubagents(t *testing.T) {
	t.Run("session end", func(t *testing.T) {
		f := subagentFixture(t)
		f.emit(provider.Event{Kind: provider.EvEnded, Reason: "other"})
		waitState(t, f.m, f.id, session.StateEnded)
		if s, _ := state(f.m, f.id); len(s.ActiveSubagentIDs) != 0 {
			t.Fatalf("active subagents %v after the session ended", s.ActiveSubagentIDs)
		}
		card, _ := findItem(f.m.RecentChat(f.id), "sa")
		if card.Subagent == nil || card.Subagent.Running {
			t.Fatalf("stale card %+v", card.Subagent)
		}
	})
	t.Run("agent exit", func(t *testing.T) {
		f := subagentFixture(t)
		f.p.session(f.id).end()
		// The session's own end, not its status: the status shows stopped
		// before the session has finished writing its state, and the test's
		// folder goes when it returns.
		if err := f.m.Wait(testutil.Context(t, 10*time.Second), f.id); err != nil {
			t.Fatal(err)
		}
		if s, _ := state(f.m, f.id); s.Status != koewire.SessionStatusStopped || len(s.ActiveSubagentIDs) != 0 {
			t.Fatalf("status %s, active subagents %v after the agent exited", s.Status, s.ActiveSubagentIDs)
		}
		card, _ := findItem(f.m.RecentChat(f.id), "sa")
		if card.Subagent == nil || card.Subagent.Running {
			t.Fatalf("stale card %+v", card.Subagent)
		}
	})
}

// A background subagent's permission may come after the main Stop. The
// request carries the subagent's id and opens no turn: answered, granted
// or denied, the session is idle again.
func TestSubagentPermissionAfterStopReturnsToReady(t *testing.T) {
	for _, granted := range []bool{true, false} {
		f := subagentFixture(t)
		f.emit(subagentPermission())
		waitState(t, f.m, f.id, session.StateAwaitingPermission)
		s, _ := state(f.m, f.id)
		if s.PendingPermission == nil || s.Activity != koewire.SessionActivityWaitingPermission {
			t.Fatalf("granted=%v: the subagent's permission is not shown: %+v", granted, s.PendingPermission)
		}
		if err := f.m.AnswerPermission(context.Background(), f.id, f.m.RequestID(f.id, ""), provider.PermissionAnswer{Granted: granted}); err != nil {
			t.Fatal(err)
		}
		f.settled(t)
		if st := f.m.StateOf(f.id); st != session.StateReady {
			t.Fatalf("granted=%v: state %s after the answer, want ready", granted, st)
		}
		if s, _ := state(f.m, f.id); s.Activity != koewire.SessionActivityIdle || s.TurnOrigin != nil {
			t.Fatalf("granted=%v: activity %s, origin %v", granted, s.Activity, s.TurnOrigin)
		}
	}
}

// Edge case: the main turn's Stop while a subagent's permission is open
// ends the main turn («Needs you») and keeps the permission shown until it
// is answered.
func TestStopKeepsTheSubagentsPermission(t *testing.T) {
	f := subagentFixture(t)
	if err := f.m.SendPrompt(context.Background(), f.id, session.Prompt{Text: "hola", MessageID: "C1"}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(subagentPermission())
	waitState(t, f.m, f.id, session.StateAwaitingPermission)
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	f.settled(t)
	if st := f.m.StateOf(f.id); st != session.StateAwaitingPermission {
		t.Fatalf("state %s after the main Stop, want awaitingPermission", st)
	}
	s, _ := state(f.m, f.id)
	if s.PendingPermission == nil {
		t.Fatal("the main Stop cleared the subagent's permission")
	}
	if s.AwaitingReplySince == nil {
		t.Fatal("no «Needs you» for the finished main turn")
	}
	if err := f.m.AnswerPermission(context.Background(), f.id, f.m.RequestID(f.id, ""), provider.PermissionAnswer{Granted: true}); err != nil {
		t.Fatal(err)
	}
	waitState(t, f.m, f.id, session.StateReady)
}

// Edge case: a cancel with only a subagent's permission open (the main turn
// ended) denies that permission through the answer path, and writes no
// interrupt that no main turn would ever end.
func TestCancelDeniesALoneSubagentPermission(t *testing.T) {
	f := subagentFixture(t)
	f.emit(subagentPermission())
	waitState(t, f.m, f.id, session.StateAwaitingPermission)
	if err := f.m.Cancel(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	f.settled(t)
	if st := f.m.StateOf(f.id); st != session.StateReady {
		t.Fatalf("state %s after the cancel, want ready", st)
	}
	ps := f.p.session(f.id)
	if n := ps.interrupts(); n != 0 {
		t.Fatalf("%d interrupts written", n)
	}
	ps.mu.Lock()
	answers := slices.Clone(ps.answers)
	ps.mu.Unlock()
	if len(answers) != 1 || answers[0].Granted || answers[0].ToolUseID != "tu_sub" {
		t.Fatalf("answers %+v, want one denial of tu_sub", answers)
	}
	if s, _ := state(f.m, f.id); s.PendingPermission != nil {
		t.Fatal("the permission is still shown")
	}
}

func TestSubagentCardAfterMainTurn(t *testing.T) {
	f := subagentFixture(t)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(backgroundStop(provider.BackgroundTask{ID: "sa", Kind: "subagent", Description: "Review"}))
	for _, call := range []string{"a", "b"} {
		f.emit(provider.Event{Kind: provider.EvToolStarted, SubagentID: "sa", ToolUseID: call, Tool: call})
	}
	f.emit(provider.Event{Kind: provider.EvToolFinished, SubagentID: "sa", ToolUseID: "b", Tool: "b", Success: true})
	f.settled(t)
	items := f.page(t, "", "", 0).Items
	card, _ := findItem(items, "sa")
	sa := card.Subagent
	if sa == nil || !sa.Running || sa.ToolCount != 2 || sa.Description == nil || *sa.Description != "Review" || sa.CurrentTool == nil || *sa.CurrentTool != "a" {
		t.Fatalf("background card %+v", sa)
	}
	for _, id := range []string{"a", "b"} {
		it, _ := findItem(items, id)
		if it.Tool != nil {
			t.Fatalf("call %+v", it)
		}
	}
	f.emit(provider.Event{Kind: provider.EvSubagentStopped, SubagentID: "sa"})
	f.settled(t)
	done, _ := findItem(f.page(t, "", "", 0).Items, "sa")
	if done.Subagent == nil || done.Subagent.Running || done.Subagent.CurrentTool != nil || done.Subagent.ToolCount != 2 || done.Ts != card.Ts {
		t.Fatalf("finished card %+v", done)
	}
}

func TestChildVolume(t *testing.T) {
	f := subagentFixture(t)
	for i := range 510 {
		id := fmt.Sprint("child", i)
		for _, kind := range []provider.EventKind{provider.EvToolStarted, provider.EvToolFinished} {
			f.emit(provider.Event{Kind: kind, ToolUseID: id, Tool: "Read", SubagentID: "sa", Success: true})
		}
	}
	f.settled(t)
	for _, items := range [][]koewire.ChatItem{f.page(t, "", "", 100).Items, f.m.RecentChat(f.id)} {
		card, _ := findItem(items, "sa")
		if card.Subagent == nil || card.Subagent.ToolCount != 510 || !card.Subagent.Running {
			t.Errorf("missing active card, %d items", len(items))
		}
	}
	f.emit(provider.Event{Kind: provider.EvPermissionDenied, ToolUseID: "blocked", Tool: "Write", SubagentID: "sa", Reason: "review"})
	f.emit(provider.Event{Kind: provider.EvSubagentStopped, SubagentID: "sa"})
	f.settled(t)
	items := f.page(t, "", "", 100).Items
	card, _ := findItem(items, "sa")
	blocked, _ := findItem(items, "blocked")
	if card.Subagent == nil || card.Subagent.Running || blocked.Tool == nil || blocked.Tool.DenialReason == nil {
		t.Fatal("missing final card or denial")
	}
}

func TestResumeCard(t *testing.T) {
	f := subagentFixture(t)
	f.emit(provider.Event{Kind: provider.EvToolFinished, ToolUseID: "launch", Success: true, Launch: &provider.BackgroundTask{ID: "sa", Description: "Review"}})
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Read", ToolUseID: "a", SubagentID: "sa"})
	f.emit(provider.Event{Kind: provider.EvSubagentStopped, SubagentID: "sa"})
	f.emit(provider.Event{Kind: provider.EvSubagentStarted, SubagentID: "sa"})
	f.settled(t)
	card, _ := findItem(f.page(t, "", "", 100).Items, "sa")
	if card.Subagent == nil || card.Subagent.ToolCount != 1 || card.Subagent.SubagentType != "general-purpose" || card.Subagent.ToolUseID != "launch" || card.Subagent.Description == nil || *card.Subagent.Description != "Review" || !card.Subagent.Running {
		t.Fatalf("resume %+v", card.Subagent)
	}
}

func TestChildHistory(t *testing.T) {
	f := subagentFixture(t)
	f.p.mu.Lock()
	f.p.history = []koewire.ChatItem{{ID: "old", Kind: koewire.ChatItemKindSubagent, Subagent: &koewire.ChatSubagent{AgentID: "old", Running: true}}}
	f.p.mu.Unlock()
	card, _ := findItem(f.page(t, "", "", 100).Items, "old")
	if card.Subagent == nil || card.Subagent.Running {
		t.Fatalf("unlisted child %+v", card.Subagent)
	}
}
