// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

const deleteTool = "mcp__koecode__delete_session"

type approval struct {
	ok  bool
	err error
}

// approveCall calls ApproveCall in the background, as mcp.call does.
func (f *awaitingFixture) approveCall(ctx context.Context, tool, target string) chan approval {
	out := make(chan approval, 1)
	go func() {
		ok, err := f.m.ApproveCall(ctx, f.id, tool, map[string]any{"session": target})
		out <- approval{ok, err}
	}()
	return out
}

func wantApproval(t *testing.T, what string, ch chan approval, want bool) {
	t.Helper()
	select {
	case r := <-ch:
		if r.err != nil || r.ok != want {
			t.Fatalf("%s: %+v, want %v", what, r, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: the call still waits", what)
	}
}

// shownCall waits for the engine's card about the call of target.
func (f *awaitingFixture) shownCall(t *testing.T, target string) *koewire.PendingPermission {
	t.Helper()
	var pp *koewire.PendingPermission
	testutil.Eventually(t, "the card of "+target, 10*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		pp = s.PendingPermission
		return pp != nil && pp.Tool == deleteTool && pp.Message.Text == `{"session":"`+target+`"}`
	})
	return pp
}

func (f *awaitingFixture) answer(t *testing.T, pp *koewire.PendingPermission, a provider.PermissionAnswer) {
	t.Helper()
	if err := f.m.AnswerPermission(testutil.Context(t, 10*time.Second), f.id, pp.RequestID, a); err != nil {
		t.Fatal(err)
	}
}

// agentCard shows the agent's own card id about deleting target.
func (f *awaitingFixture) agentCard(t *testing.T, id, target string) *koewire.PendingPermission {
	t.Helper()
	input, _ := json.Marshal(map[string]any{"session": target})
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: deleteTool, ToolUseID: id, Input: input,
		Permission: texts.PermissionMessage(id), AllowAlways: true})
	var pp *koewire.PendingPermission
	testutil.Eventually(t, "the agent's card", 10*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		pp = s.PendingPermission
		return pp != nil && pp.Message.Text == id
	})
	return pp
}

func approveFixture(t *testing.T, koe bool, mode koewire.PermissionMode) *awaitingFixture {
	t.Helper()
	f := newAwaitingFixture(t, koe)
	if _, err := f.m.Store().UpdateSession(f.id, func(r *session.Record) bool {
		r.Session.PermissionMode = &mode
		return true
	}); err != nil {
		t.Fatal(err)
	}
	f.working(t)
	return f
}

func TestAntigravityAutoStillAsks(t *testing.T) {
	e := newLaunchEngine(t, listCatalog{{ID: "antigravity", Kind: koewire.AgentProviderAcp, Available: true}})
	rec, err := e.m.Create(t.Context(), session.CreateRequest{
		Cwd: t.TempDir(), Agent: "antigravity", PermissionMode: provider.PermissionModeAuto,
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &awaitingFixture{m: e.m, p: e.stubs[koewire.AgentProviderAcp], id: rec.ID()}
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	f.working(t)
	call := f.approveCall(t.Context(), "delete_session", "other")
	pp := f.shownCall(t, "other")
	if pp.AllowAlways {
		t.Fatal("delete_session offered permanent consent")
	}
	f.answer(t, pp, provider.PermissionAnswer{})
	wantApproval(t, "refused deletion", call, false)
}

// A call the agent did not ask about waits for the engine's own card, which
// offers no «always» and never reaches the agent: a yes runs it, a refusal
// does not, and a yes is for one call.
func TestApproveCallAsks(t *testing.T) {
	f := approveFixture(t, false, koewire.PermissionModeAutoMode)
	ctx := testutil.Context(t, 30*time.Second)
	for _, yes := range []bool{true, false, true} {
		call := f.approveCall(ctx, "delete_session", "other")
		pp := f.shownCall(t, "other")
		if pp.AllowAlways || len(pp.Options) != 2 {
			t.Fatalf("the card offers %+v", pp.Options)
		}
		select {
		case r := <-call:
			t.Fatalf("the call did not wait: %+v", r)
		default:
		}
		f.answer(t, pp, provider.PermissionAnswer{Granted: yes, Always: yes})
		wantApproval(t, "answered", call, yes)
	}
	stub := f.p.session(f.id)
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.answers) != 0 {
		t.Errorf("the agent got %+v", stub.answers)
	}
}

// Only the tools of the role's list wait, and nothing does in
// bypassPermissions, where the agent's own rules are the only ones.
func TestApproveCallOnlyTheList(t *testing.T) {
	ctx := testutil.Context(t, 30*time.Second)
	for _, c := range []struct {
		name string
		koe  bool
		mode koewire.PermissionMode
		tool string
	}{
		{"session create_session", false, koewire.PermissionModeAutoMode, "create_session"},
		{"session stop_session", false, koewire.PermissionModeDefault, "stop_session"},
		{"Koe delete_session", true, koewire.PermissionModeAutoMode, "delete_session"},
		{"session delete_session, bypass", false, koewire.PermissionModeBypassPermissions, "delete_session"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := approveFixture(t, c.koe, c.mode)
			wantApproval(t, c.tool, f.approveCall(ctx, c.tool, "other"), true)
		})
	}
	f := approveFixture(t, true, koewire.PermissionModeAutoMode)
	call := f.approveCall(ctx, "remove_global_mcp_server", "other")
	testutil.Eventually(t, "Koe's card", 10*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		return s.PendingPermission != nil && s.PendingPermission.Tool == "mcp__koecode__remove_global_mcp_server"
	})
	s, _ := f.m.Session(f.id)
	if s.AttentionRoute == nil || *s.AttentionRoute != koewire.QuestionRouteUser {
		t.Errorf("the card goes to %v, want the user", s.AttentionRoute)
	}
	f.answer(t, s.PendingPermission, provider.PermissionAnswer{})
	wantApproval(t, "refused", call, false)
}

// The user's yes to the agent's own card covers that call and no other: not
// a second one, not one with other arguments, not another session's.
func TestApproveCallTakesTheAgentsCard(t *testing.T) {
	f := approveFixture(t, false, koewire.PermissionModeDefault)
	other := approveFixture(t, false, koewire.PermissionModeDefault)
	ctx := testutil.Context(t, 30*time.Second)
	f.answer(t, f.agentCard(t, "tu_1", "one"), provider.PermissionAnswer{Granted: true})

	foreign := other.approveCall(ctx, "delete_session", "one")
	other.answer(t, other.shownCall(t, "one"), provider.PermissionAnswer{})
	wantApproval(t, "another session", foreign, false)

	changed := f.approveCall(ctx, "delete_session", "two")
	f.answer(t, f.shownCall(t, "two"), provider.PermissionAnswer{})
	wantApproval(t, "other arguments", changed, false)

	wantApproval(t, "the call of the card", f.approveCall(ctx, "delete_session", "one"), true)
	again := f.approveCall(ctx, "delete_session", "one")
	f.answer(t, f.shownCall(t, "one"), provider.PermissionAnswer{})
	wantApproval(t, "the yes used twice", again, false)
}

// Two calls at once with one yes: one runs and the other asks.
func TestApproveCallTwoAtOnce(t *testing.T) {
	f := approveFixture(t, false, koewire.PermissionModeDefault)
	ctx := testutil.Context(t, 30*time.Second)
	f.answer(t, f.agentCard(t, "tu_1", "one"), provider.PermissionAnswer{Granted: true})
	a, b := f.approveCall(ctx, "delete_session", "one"), f.approveCall(ctx, "delete_session", "one")
	pp := f.shownCall(t, "one")
	first, second := a, b
	select {
	case r := <-a:
		a <- r
	case r := <-b:
		b <- r
		first, second = b, a
	case <-time.After(10 * time.Second):
		t.Fatal("no call ran")
	}
	wantApproval(t, "the one the yes covers", first, true)
	f.answer(t, pp, provider.PermissionAnswer{})
	wantApproval(t, "the other", second, false)
}

// What the agent reports is no yes: a card it says was allowed, or a
// refused one, leaves its call waiting for the user.
func TestApproveCallAgentsWordIsNoYes(t *testing.T) {
	for _, outcome := range []provider.PermissionOutcome{provider.PermissionGranted, provider.PermissionDenied, provider.PermissionClosed} {
		f := approveFixture(t, false, koewire.PermissionModeDefault)
		f.agentCard(t, "tu_1", "one")
		f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "tu_1", Resolution: outcome})
		f.noPending(t)
		call := f.approveCall(testutil.Context(t, 30*time.Second), "delete_session", "one")
		f.answer(t, f.shownCall(t, "one"), provider.PermissionAnswer{})
		wantApproval(t, "after the agent's report", call, false)
	}
}

// A yes typed in the agent's terminal covers the card on its screen; other
// keys do not, and «2» only for an agent whose session says it is a yes.
func TestApproveCallTypedInTheTerminal(t *testing.T) {
	for keys, want := range map[string]bool{"1": true, "\r": true, "2": false, "3": false, "\x1b": false, "\x1b[200~1\x1b[201~": false} {
		f := approveFixture(t, false, koewire.PermissionModeDefault)
		f.m.TerminalInput(f.id, term.SlotAgent, provenance.Origin{}, []byte(keys))
		f.agentCard(t, "tu_1", "one")
		f.m.TerminalInput(f.id, term.SlotAgent, provenance.Origin{}, []byte(keys))
		// The agent goes on: its card closes before the call comes.
		f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "tu_1", Resolution: provider.PermissionGranted})
		f.noPending(t)
		call := f.approveCall(testutil.Context(t, 30*time.Second), "delete_session", "one")
		if !want {
			f.answer(t, f.shownCall(t, "one"), provider.PermissionAnswer{})
		}
		wantApproval(t, "typed "+keys, call, want)
	}
}

// A cancelled turn, a dropped call and the end of the session leave the
// call without running, and a yes no call used goes with its turn.
func TestApproveCallEnds(t *testing.T) {
	ctx := testutil.Context(t, 30*time.Second)
	t.Run("cancel", func(t *testing.T) {
		f := approveFixture(t, false, koewire.PermissionModeAutoMode)
		call := f.approveCall(ctx, "delete_session", "one")
		f.shownCall(t, "one")
		if err := f.m.Cancel(ctx, f.id); err != nil {
			t.Fatal(err)
		}
		wantApproval(t, "cancelled", call, false)
		f.noPending(t)
	})
	t.Run("dropped", func(t *testing.T) {
		f := approveFixture(t, false, koewire.PermissionModeAutoMode)
		cctx, drop := context.WithCancel(ctx)
		call := f.approveCall(cctx, "delete_session", "one")
		f.shownCall(t, "one")
		drop()
		wantApproval(t, "dropped", call, false)
		f.noPending(t)
	})
	t.Run("turn over", func(t *testing.T) {
		f := approveFixture(t, false, koewire.PermissionModeDefault)
		f.answer(t, f.agentCard(t, "tu_1", "one"), provider.PermissionAnswer{Granted: true})
		f.emit(provider.Event{Kind: provider.EvProcessingFinished})
		testutil.Eventually(t, "end of turn", 10*time.Second, func() bool {
			s, _ := f.m.Session(f.id)
			return s.Activity == koewire.SessionActivityIdle
		})
		f.working(t)
		call := f.approveCall(ctx, "delete_session", "one")
		f.answer(t, f.shownCall(t, "one"), provider.PermissionAnswer{})
		wantApproval(t, "a yes of another turn", call, false)
	})
}

// yesSession is a session whose agent's terminal allows with «1» and «2».
type yesSession struct{ *stubSession }

func (yesSession) TerminalYesKeys() string { return "12" }

// An agent whose terminal says yes with more numbers than «1» names them.
func TestApproveCallTypedSecondYes(t *testing.T) {
	f := newAwaitingFixtureWith(t, false, func(p *stubProvider) {
		p.wrap = func(s *stubSession) provider.Session { return yesSession{s} }
	})
	f.working(t)
	f.agentCard(t, "tu_1", "one")
	f.m.TerminalInput(f.id, term.SlotAgent, provenance.Origin{}, []byte("2"))
	wantApproval(t, "typed 2", f.approveCall(testutil.Context(t, 30*time.Second), "delete_session", "one"), true)
}
