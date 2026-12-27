// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// blockFixture is a running, idle session of a stub agent on a manager
// over dir, with a fixed clock.
type blockFixture struct {
	p   *stubProvider
	m   *session.Manager
	id  string
	dir string
	now time.Time
}

func newBlockFixture(t *testing.T) *blockFixture {
	t.Helper()
	f := &blockFixture{p: newStubProvider(), dir: t.TempDir(), now: time.Unix(1_800_000_000, 0)}
	f.m = f.open(t)
	rec, err := f.m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	f.id = rec.ID()
	f.start(t)
	return f
}

// open is a manager over the fixture's state directory.
func (f *blockFixture) open(t *testing.T) *session.Manager {
	t.Helper()
	return newStubManager(t, f.p, func(c *session.Config) {
		c.StateDir = f.dir
		c.Now = func() time.Time { return f.now }
	})
}

// start resumes the session and waits until it is running.
func (f *blockFixture) start(t *testing.T) {
	t.Helper()
	if err := f.m.Resume(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	f.p.session(f.id).emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	testutil.Eventually(t, "session running", 10*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		return s.Status == koewire.SessionStatusRunning
	})
}

// stop closes the session as the user does.
func (f *blockFixture) stop(t *testing.T) {
	t.Helper()
	if err := f.m.Close(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
}

func (f *blockFixture) emit(ev provider.Event) { f.p.session(f.id).emit(ev) }

func (f *blockFixture) set(t *testing.T, b session.Block) {
	t.Helper()
	if err := f.m.SetBlock(f.id, b); err != nil {
		t.Fatal(err)
	}
}

// saved is the block the registry keeps for the session.
func (f *blockFixture) saved() *session.Block {
	r, _ := f.m.Store().Session(f.id)
	return r.Block
}

// blockedFor reports whether the session is blocked for reason ("" = with
// no reason).
func blockedFor(s koewire.Session, reason koewire.SessionBlockReason) bool {
	w := s.WaitingFor
	if s.State == nil || *s.State != koewire.SessionStateWaitingForUser || w == nil || w.Kind != koewire.SessionWaitKindBlocked {
		return false
	}
	if reason == "" {
		return w.Reason == nil
	}
	return w.Reason != nil && *w.Reason == reason
}

func stateOf(s koewire.Session) koewire.SessionState {
	if s.State == nil {
		return ""
	}
	return *s.State
}

// TestSavedBlockProjected: the saved block shows in waiting_for with its
// reason, since, retry_at and the engine's signal, waiting_since is its
// since, and a new block replaces the one before.
func TestSavedBlockProjected(t *testing.T) {
	f := newBlockFixture(t)
	since := f.now.Add(-time.Minute).UnixMilli()
	retry := f.now.Add(time.Hour).UnixMilli()
	f.set(t, session.Block{Reason: koewire.SessionBlockReasonUsageLimit, Since: since, RetryAt: retry})
	s, _ := f.m.Session(f.id)
	if !blockedFor(s, koewire.SessionBlockReasonUsageLimit) {
		t.Fatalf("state %q waiting_for %+v, want blocked usage_limit", stateOf(s), s.WaitingFor)
	}
	w := s.WaitingFor
	if w.Since == nil || *w.Since != since || w.RetryAt == nil || *w.RetryAt != retry || w.Signal != koewire.WaitSignal(provider.SignalEngine) {
		t.Errorf("waiting_for %+v, want since %d retry_at %d signal engine", w, since, retry)
	}
	if s.WaitingSince == nil || *s.WaitingSince != since {
		t.Errorf("waiting_since %v, want the block's since %d", s.WaitingSince, since)
	}
	if a := session.AttentionOf(s); a.Kind != session.AttentionBlocked || a.Since.UnixMilli() != since {
		t.Errorf("attention %+v, want blocked since %d", a, since)
	}
	// A new block replaces it, since now when it does not say.
	f.set(t, session.Block{Reason: koewire.SessionBlockReasonAgentExited, Ended: true})
	s, _ = f.m.Session(f.id)
	if !blockedFor(s, koewire.SessionBlockReasonAgentExited) || s.WaitingFor.RetryAt != nil {
		t.Fatalf("waiting_for %+v, want agent_exited alone", s.WaitingFor)
	}
	if s.WaitingSince == nil || *s.WaitingSince != f.now.UnixMilli() {
		t.Errorf("waiting_since %v, want now %d", s.WaitingSince, f.now.UnixMilli())
	}
	// A block with no reason (a failure with no structured cause).
	f.set(t, session.Block{})
	if s, _ = f.m.Session(f.id); !blockedFor(s, "") {
		t.Errorf("waiting_for %+v, want blocked with no reason", s.WaitingFor)
	}
}

// TestSavedBlockSurvivesRestart: a block the engine keeps is in
// sessions.json; a manager reopened over it shows the stopped session
// blocked, with the same since and waiting_since.
func TestSavedBlockSurvivesRestart(t *testing.T) {
	for _, b := range []session.Block{
		{Reason: koewire.SessionBlockReasonNetwork},
		{Reason: koewire.SessionBlockReasonCredentials},
		{Reason: koewire.SessionBlockReasonMessageNotDelivered},
		{Reason: koewire.SessionBlockReasonAutoModeDenied},
		{},
		{Reason: koewire.SessionBlockReasonAgentExited, Ended: true},
	} {
		f := newBlockFixture(t)
		since := f.now.Add(-time.Minute).UnixMilli()
		b.Since = since
		f.set(t, b)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := f.m.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		cancel()
		f.now = f.now.Add(time.Hour)
		m2 := f.open(t)
		s, ok := m2.Session(f.id)
		if !ok {
			t.Fatal("session lost")
		}
		if s.Status != koewire.SessionStatusStopped || !blockedFor(s, b.Reason) {
			t.Fatalf("%q: after the restart status %s state %q waiting_for %+v", b.Reason, s.Status, stateOf(s), s.WaitingFor)
		}
		if s.WaitingSince == nil || *s.WaitingSince != since || *s.WaitingFor.Since != since {
			t.Errorf("%q: waiting_since %v, want %d", b.Reason, s.WaitingSince, since)
		}
	}
}

// TestTurnBlockLeavesWithPrompt: a block of a turn leaves when the agent
// takes a new prompt (its report, or its own start of a turn, also a
// background one), in the same patch that shows the turn working.
func TestTurnBlockLeavesWithPrompt(t *testing.T) {
	for name, ev := range map[string]provider.Event{
		"prompt submitted":   {Kind: provider.EvPromptSubmitted, Text: "sigue"},
		"processing started": {Kind: provider.EvProcessingStarted},
		"background start":   {Kind: provider.EvBackgroundTurnStarted},
	} {
		for _, reason := range []koewire.SessionBlockReason{
			koewire.SessionBlockReasonUsageLimit, koewire.SessionBlockReasonMessageNotDelivered, koewire.SessionBlockReasonAutoModeDenied, "",
		} {
			f := newBlockFixture(t)
			f.set(t, session.Block{Reason: reason})
			sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
			var mu sync.Mutex
			leftWorking := false
			go busEvents(f.m, sub, func(e event) {
				if e.prev != nil && e.s != nil && blockedFor(*e.prev, reason) && stateOf(*e.s) == koewire.SessionStateWorking {
					mu.Lock()
					leftWorking = true
					mu.Unlock()
				}
			})
			if ev.Kind == provider.EvPromptSubmitted {
				// The engine types a prompt: its typing alone is no prompt
				// the agent took, and the block stays.
				if err := f.m.SendPrompt(context.Background(), f.id, session.Prompt{Text: "sigue", MessageID: "C1"}); err != nil {
					t.Fatal(err)
				}
				if f.saved() == nil {
					t.Fatalf("%q: the engine's typing cleared the block", reason)
				}
				ev.MessageID = "C1"
			}
			f.emit(ev)
			testutil.Eventually(t, name+" clears the block", 10*time.Second, func() bool { return f.saved() == nil })
			testutil.Eventually(t, name+": one patch from blocked to working", 10*time.Second, func() bool {
				mu.Lock()
				defer mu.Unlock()
				return leftWorking
			})
			sub.Close()
		}
	}
}

// TestBlocksNotLeaving: the agent's end does not leave with a prompt, a
// block of a turn does not leave when the session starts again.
func TestBlocksNotLeaving(t *testing.T) {
	f := newBlockFixture(t)
	f.set(t, session.Block{Reason: koewire.SessionBlockReasonAgentExited, Ended: true})
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, Text: "sigue"})
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	testutil.Eventually(t, "turn open", 10*time.Second, func() bool {
		st := f.m.StateOf(f.id)
		return st == session.StateProcessing
	})
	if b := f.saved(); b == nil || b.Reason != koewire.SessionBlockReasonAgentExited {
		t.Fatalf("saved %+v, want agent_exited kept", b)
	}

	g := newBlockFixture(t)
	g.stop(t)
	g.set(t, session.Block{Reason: koewire.SessionBlockReasonService})
	g.start(t)
	s, _ := g.m.Session(g.id)
	if !blockedFor(s, koewire.SessionBlockReasonService) || g.saved() == nil {
		t.Fatalf("after the start waiting_for %+v, want service kept", s.WaitingFor)
	}
	if !session.Idle(s) {
		t.Error("a running session blocked by a failed turn should take a prompt")
	}
}

// TestUserStopClearsBlock: the user's stop of a running session takes its
// block away; it stops without one.
func TestUserStopClearsBlock(t *testing.T) {
	f := newBlockFixture(t)
	f.set(t, session.Block{Reason: koewire.SessionBlockReasonUsageLimit})
	f.stop(t)
	s, _ := f.m.Session(f.id)
	if f.saved() != nil || stateOf(s) != koewire.SessionStateStopped || s.WaitingFor != nil {
		t.Fatalf("after the stop saved %+v state %q waiting_for %+v", f.saved(), stateOf(s), s.WaitingFor)
	}
}

// TestEndedBlockLeaves: the agent's end leaves when the session starts
// again (Resume), when a client closes it stopped (which answers well), and
// with the session when it is deleted.
func TestEndedBlockLeaves(t *testing.T) {
	ctx := context.Background()
	ended := session.Block{Reason: koewire.SessionBlockReasonAgentExited, Ended: true}

	f := newBlockFixture(t)
	f.stop(t)
	f.set(t, ended)
	if s, _ := f.m.Session(f.id); s.Status != koewire.SessionStatusStopped || !blockedFor(s, koewire.SessionBlockReasonAgentExited) {
		t.Fatalf("stopped session: state %q waiting_for %+v", stateOf(s), s.WaitingFor)
	}
	f.start(t)
	if s, _ := f.m.Session(f.id); f.saved() != nil || stateOf(s) == koewire.SessionStateWaitingForUser {
		t.Fatalf("after the start saved %+v waiting_for %+v", f.saved(), s.WaitingFor)
	}

	g := newBlockFixture(t)
	g.stop(t)
	g.set(t, ended)
	if err := g.m.Close(ctx, g.id); err != nil {
		t.Fatalf("close of a stopped, blocked session: %v", err)
	}
	if s, _ := g.m.Session(g.id); g.saved() != nil || stateOf(s) != koewire.SessionStateStopped {
		t.Fatalf("after the close saved %+v state %q", g.saved(), stateOf(s))
	}
	if err := g.m.Close(ctx, g.id); !errors.Is(err, session.ErrNotRunning) {
		t.Fatalf("second close: %v, want ErrNotRunning", err)
	}

	h := newBlockFixture(t)
	h.stop(t)
	h.set(t, ended)
	h.m.SetPlanNeeds(h.id, []string{"plan-1"}, 0)
	if err := h.m.Delete(ctx, h.id); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.m.Session(h.id); ok {
		t.Fatal("deleted session still listed")
	}
}

// TestPlanNeeds: SetPlanNeeds blocks a session with plan_needs_attention
// and its plan_ids (by session.patch), running or stopped; plan_ids ride
// on a wait that outranks it; none leaves it as it was. It is not saved.
func TestPlanNeeds(t *testing.T) {
	f := newBlockFixture(t)
	sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
	defer sub.Close()
	f.m.SetPlanNeeds(f.id, []string{"plan-1", "plan-2"}, 1_800_000_000_000)
	s, _ := f.m.Session(f.id)
	if !blockedFor(s, koewire.SessionBlockReasonPlanNeedsAttention) || !slices.Equal(s.WaitingFor.PlanIDs, []string{"plan-1", "plan-2"}) ||
		s.WaitingFor.Signal != koewire.WaitSignal(provider.SignalEngine) {
		t.Fatalf("waiting_for %+v, want plan_needs_attention with both plans", s.WaitingFor)
	}
	// Dated when the oldest need began, so a restart keeps the date.
	if s.WaitingFor.Since == nil || *s.WaitingFor.Since != 1_800_000_000_000 || s.WaitingSince == nil || *s.WaitingSince != 1_800_000_000_000 {
		t.Fatalf("since %v waiting_since %v, want the needs' since", s.WaitingFor.Since, s.WaitingSince)
	}
	if !session.Idle(s) {
		t.Error("a running session whose plan needs something should take a prompt")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		e, err := sub.Next(ctx)
		if err != nil {
			t.Fatal("no session.patch with the plans")
		}
		if p, ok := e.Frame.(*koewire.SessionPatch); ok && p.Changes.WaitingFor != nil && len(p.Changes.WaitingFor.PlanIDs) == 2 {
			break
		}
	}
	// A block the engine keeps outranks it; the plans ride on it.
	f.set(t, session.Block{Reason: koewire.SessionBlockReasonCredentials})
	if s, _ = f.m.Session(f.id); !blockedFor(s, koewire.SessionBlockReasonCredentials) || len(s.WaitingFor.PlanIDs) != 2 {
		t.Fatalf("waiting_for %+v, want credentials with the plans", s.WaitingFor)
	}
	f.stop(t)
	if s, _ = f.m.Session(f.id); s.Status != koewire.SessionStatusStopped || !blockedFor(s, koewire.SessionBlockReasonPlanNeedsAttention) {
		t.Fatalf("stopped: state %q waiting_for %+v, want plan_needs_attention", stateOf(s), s.WaitingFor)
	}
	f.m.SetPlanNeeds(f.id, nil, 0)
	if s, _ = f.m.Session(f.id); stateOf(s) != koewire.SessionStateStopped || s.WaitingFor != nil {
		t.Fatalf("no needs: state %q waiting_for %+v", stateOf(s), s.WaitingFor)
	}
	// In memory only: a reopened manager knows of none.
	f.m.SetPlanNeeds(f.id, []string{"plan-3"}, 0)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	if err := f.m.Shutdown(ctx2); err != nil {
		t.Fatal(err)
	}
	if s, _ = f.open(t).Session(f.id); stateOf(s) != koewire.SessionStateStopped {
		t.Fatalf("after the restart state %q waiting_for %+v", stateOf(s), s.WaitingFor)
	}
}
