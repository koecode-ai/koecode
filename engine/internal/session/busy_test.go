// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The updater's busy rule: a session keeps the engine busy
// only while its agent is in a turn (working, compacting inside a turn or
// not, cancelling) or a permission or question of it is open (inside a
// turn, or a background subagent's after the turn ended). A session at its
// folder-trust prompt or another dialog of its agent, holding a peer
// message, waiting for the user to read its reply, starting or stopped waits
// for the user and does not. Counted as busy, a session left at the
// folder-trust prompt would hold every update forever.
func TestBusyRule(t *testing.T) {
	type want int
	const (
		idle want = iota
		turn
		request
	)
	request1 := func(f *awaitingFixture, subagent string) {
		f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Bash", ToolUseID: "tu_1", Permission: texts.PermissionRun("ls"), SubagentID: subagent})
	}
	cases := []struct {
		name  string
		setup func(t *testing.T, f *awaitingFixture)
		want  want
	}{
		// Busy.
		{"working on a turn", func(t *testing.T, f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvProcessingStarted})
			waitState(t, f.m, f.id, session.StateProcessing)
		}, turn},
		{"compacting inside a turn", func(t *testing.T, f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvProcessingStarted})
			f.emit(provider.Event{Kind: provider.EvCompactingStarted})
			waitState(t, f.m, f.id, session.StateCompacting)
		}, turn},
		{"compacting outside a turn", func(t *testing.T, f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvCompactingStarted})
			waitState(t, f.m, f.id, session.StateCompacting)
		}, turn},
		{"cancelling", func(t *testing.T, f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvProcessingStarted})
			waitState(t, f.m, f.id, session.StateProcessing)
			if err := f.m.Cancel(context.Background(), f.id); err != nil {
				t.Fatal(err)
			}
			waitState(t, f.m, f.id, session.StateCancelling)
		}, turn},
		{"a permission inside a turn", func(t *testing.T, f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvProcessingStarted})
			request1(f, "")
			waitState(t, f.m, f.id, session.StateAwaitingPermission)
		}, request},
		{"a question inside a turn", func(t *testing.T, f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvProcessingStarted})
			f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: provider.QuestionTool, ToolUseID: "tu_q", Permission: texts.PermissionRun("¿sí?")})
			waitState(t, f.m, f.id, session.StateAwaitingPermission)
		}, request},
		{"a background subagent's permission after the turn", func(t *testing.T, f *awaitingFixture) {
			f.turn(t)
			request1(f, "sub-1")
			waitState(t, f.m, f.id, session.StateAwaitingPermission)
		}, request},
		// Not busy.
		{"idle", func(*testing.T, *awaitingFixture) {}, idle},
		{"at the folder-trust prompt", func(t *testing.T, f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvDialog, Dialog: provider.DialogFolderTrust})
			waitActivity(t, f, koewire.SessionActivityWaitingFolderTrust)
		}, idle},
		{"at another dialog of its agent", func(t *testing.T, f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvDialog, Dialog: provider.DialogOther})
			waitActivity(t, f, koewire.SessionActivityWaitingDialog)
		}, idle},
		{"holding a peer message", func(t *testing.T, f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvPeerMessageHeld, Held: true})
			waitHolding(t, f.m, f.id, true)
		}, idle},
		{"waiting for the user to read its reply", func(t *testing.T, f *awaitingFixture) {
			f.turn(t)
			testutil.Eventually(t, "awaiting_reply_since", 5*time.Second, func() bool {
				s, _ := state(f.m, f.id)
				return s.AwaitingReplySince != nil
			})
		}, idle},
		{"stopped", func(t *testing.T, f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvProcessingStarted})
			waitState(t, f.m, f.id, session.StateProcessing)
			if err := f.m.Close(context.Background(), f.id); err != nil {
				t.Fatal(err)
			}
			testutil.Eventually(t, "stopped", 5*time.Second, func() bool { return !running(f.m, f.id) })
		}, idle},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newAwaitingFixture(t, false)
			c.setup(t, f)
			got := f.m.Busy()
			var exp session.Busy
			switch c.want {
			case turn:
				exp.Turns = []string{f.id}
			case request:
				exp.Requests = []string{f.id}
			}
			if !slices.Equal(got.Turns, exp.Turns) || !slices.Equal(got.Requests, exp.Requests) {
				t.Fatalf("Busy = %+v, want %+v", got, exp)
			}
			if got.Idle() != (c.want == idle) {
				t.Fatalf("Idle = %v", got.Idle())
			}
		})
	}

	t.Run("starting", func(t *testing.T) {
		p := newStubProvider()
		m := newStubManager(t, p, nil)
		rec, err := m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Resume(context.Background(), rec.ID()); err != nil {
			t.Fatal(err)
		}
		if st := m.StateOf(rec.ID()); st != session.StateStarting {
			t.Fatalf("state %s, want starting", st)
		}
		if b := m.Busy(); !b.Idle() {
			t.Fatalf("starting: Busy = %+v", b)
		}
	})
}

// The busy change signal (WatchBusy) is raised when a session's part of
// the busy rule changes, and only then: not for a dialog, nor for events
// within a turn that leave it busy.
func TestWatchBusy(t *testing.T) {
	f := newAwaitingFixture(t, false)
	var raised atomic.Int32
	cancel := f.m.WatchBusy(func() { raised.Add(1) })
	defer cancel()
	expect := func(n int32, what string) {
		t.Helper()
		testutil.Eventually(t, what, 5*time.Second, func() bool { return raised.Load() == n })
	}

	f.emit(provider.Event{Kind: provider.EvDialog, Dialog: provider.DialogFolderTrust})
	waitActivity(t, f, koewire.SessionActivityWaitingFolderTrust)
	f.emit(provider.Event{Kind: provider.EvDialog, Dialog: provider.DialogNone})
	expect(0, "no signal for a dialog")

	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	expect(1, "the turn began")
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Read", ToolUseID: "t1"})
	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "Read", ToolUseID: "t1", Success: true})
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Bash", ToolUseID: "tu_1", Permission: texts.PermissionRun("ls")})
	expect(2, "the permission opened (the turn waits for it)")
	if b := f.m.Busy(); len(b.Turns) != 0 || !slices.Equal(b.Requests, []string{f.id}) {
		t.Fatalf("Busy = %+v", b)
	}
	if err := f.m.AnswerPermission(context.Background(), f.id, f.m.RequestID(f.id, "tu_1"), provider.PermissionAnswer{Granted: true}); err != nil {
		t.Fatal(err)
	}
	expect(3, "the permission closed (the turn goes on)")
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	expect(4, "the turn ended")
	if b := f.m.Busy(); !b.Idle() {
		t.Fatalf("Busy = %+v", b)
	}
}

// waitActivity waits until the session shows activity a.
func waitActivity(t *testing.T, f *awaitingFixture, a koewire.SessionActivity) {
	t.Helper()
	testutil.Eventually(t, "activity "+string(a), 5*time.Second, func() bool { return f.activity() == a })
}
