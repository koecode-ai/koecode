// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// heldPuller stands in for the delivery queue (the messages service,
// which imports this package): on each change of the input gate, a session
// that can take input gets its next held item (NextHeld, DeliverHeld), one
// at a time.
type heldPuller struct {
	m    *session.Manager
	mu   sync.Mutex
	busy map[string]bool
	// done hears each held item's delivery settled.
	done chan session.HeldKind
}

func pullHeld(t *testing.T, m *session.Manager) *heldPuller {
	t.Helper()
	p := &heldPuller{m: m, busy: map[string]bool{}, done: make(chan session.HeldKind, 16)}
	t.Cleanup(m.WatchInput(func(id string) { go p.try(id) }))
	return p
}

// settled waits until the delivery of a held item of kind settled.
func (p *heldPuller) settled(t *testing.T, kind session.HeldKind) {
	t.Helper()
	for {
		select {
		case k := <-p.done:
			if k == kind {
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("the %s was not settled", kind)
		}
	}
}

func (p *heldPuller) try(id string) {
	p.mu.Lock()
	kind, ok := p.m.NextHeld(id)
	if p.busy[id] || !ok || !p.m.CanTakeInput(id).OK() {
		p.mu.Unlock()
		return
	}
	p.busy[id] = true
	p.mu.Unlock()
	_, _ = p.m.DeliverHeld(context.Background(), id, kind, "")
	select {
	case p.done <- kind:
	default:
	}
	p.mu.Lock()
	p.busy[id] = false
	p.mu.Unlock()
	p.try(id)
}

// waitGate waits, on the gate's change signal alone, until done accepts
// what holds session id.
func waitGate(t *testing.T, m *session.Manager, id, what string, done func(session.InputHolds) bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if got, err := m.WaitInput(ctx, id, done); err != nil {
		t.Fatalf("%s: the gate holds %q", what, got)
	}
}

func canTake(h session.InputHolds) bool { return h.OK() }

func inTurn(h session.InputHolds) bool { return h.Has(session.HoldTurn) }

// chatItems is session id's chat now.
func chatItems(t *testing.T, m *session.Manager, id string) []koewire.ChatItem {
	t.Helper()
	page, err := m.ChatHistory(context.Background(), id, "", "", 200)
	if err != nil {
		t.Fatal(err)
	}
	return page.Items
}

// A change of mode asked with continue while the session cannot
// take input right after it (a voice exchange begins; the switch goes
// through the agent's API, so it does not mind it): the continuation is
// held in the record, saved with the mode, and the session's queue delivers
// it when the gate opens.
func TestModeContinuationWaitsForTheGate(t *testing.T) {
	ctx := context.Background()
	p := newStubProvider()
	p.kind = koewire.AgentProviderCodex
	p.modes = []koewire.PermissionMode{koewire.PermissionModeDefault, koewire.PermissionModePlan}
	voice := &voiceFlag{}
	m := newStubManager(t, p, nil)
	m.SetVoiceActive(voice.active)
	puller := pullHeld(t, m)
	rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), PermissionMode: koewire.PermissionModePlan, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	if err := m.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
	p.session(id).emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitGate(t, m, id, "started", canTake)

	voice.set(true)
	m.VoiceChanged(id)
	if changed, err := m.SetPermissionMode(ctx, id, koewire.PermissionModeDefault, true); !changed || err != nil {
		t.Fatalf("switch: %v, %v", changed, err)
	}
	saved, _ := m.Store().Session(id)
	if saved.PermissionMode != koewire.PermissionModeDefault || !saved.PendingContinuation {
		t.Fatalf("record after the switch: mode %q, continuation %v", saved.PermissionMode, saved.PendingContinuation)
	}
	if got := stubPrompts(p.session(id)); len(got) != 0 {
		t.Fatalf("typed during the voice exchange: %q", got)
	}

	voice.set(false)
	m.VoiceChanged(id)
	waitGate(t, m, id, "the continuation's turn", inTurn)
	puller.settled(t, session.HeldContinuation)
	if got := stubPrompts(p.session(id)); !slices.Equal(got, []string{session.ContinuePrompt}) {
		t.Fatalf("prompts %q, want the continuation", got)
	}
	if after, _ := m.Store().Session(id); after.PendingContinuation || after.HeldInFlight != nil {
		t.Fatalf("record once delivered: continuation %v, in flight %+v", after.PendingContinuation, after.HeldInFlight)
	}
	if !slices.ContainsFunc(chatItems(t, m, id), func(it koewire.ChatItem) bool {
		return it.Peer != nil && it.Peer.PeerKind == koewire.ChatPeerKindApp && strings.HasPrefix(it.Peer.Text, "The user approved your plan.")
	}) {
		t.Fatal("no app peer item for the continuation")
	}
}

// clearHandoff is clear_session's handoff as the session's record keeps
// it (the tools add their prefix).
const clearHandoff = "[KoeCode] We are continuing the previous session's work in a clean context. Handoff:\n\ngo on with X"

// The agent asks for a clear mid-turn, with a handoff. It is
// queued, not run; when the turn ends the clear runs through the manager
// (context_cleared, the usage reset, no user item for /clear, the ending
// turn's origin kept), and the engine stops before the handoff went. After
// the restart the handoff is the fresh conversation's first message, as the
// app's peer item; neither the clear nor the handoff happens twice.
func TestClearMidTurnAcrossRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	open := func(p *stubProvider) *session.Manager {
		m, err := session.NewManager(session.Config{StateDir: dir, Providers: []provider.Provider{p}, Grace: time.Second})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = m.Shutdown(ctx)
		})
		return m
	}
	p1 := newStubProvider()
	m1 := open(p1)
	rec, err := m1.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	if err := m1.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
	stub1 := p1.session(id)
	stub1.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent-1"})
	waitGate(t, m1, id, "started", canTake)
	stub1.emit(provider.Event{Kind: provider.EvUsage, Usage: &provider.TokenUsage{Input: 10, Output: 4, Model: "m"}})
	testutil.Eventually(t, "the usage", 5*time.Second, func() bool {
		s, _ := m1.Session(id)
		return s.Usage != nil
	})

	// The user's turn, in which the agent asks for the clear.
	turns := watchTurns(t, m1, id)
	stub1.emit(provider.Event{Kind: provider.EvPromptSubmitted, Text: "tidy up, then clear"})
	stub1.emit(provider.Event{Kind: provider.EvProcessingStarted})
	waitGate(t, m1, id, "the user's turn", inTurn)
	if cleared, err := m1.RequestClear(ctx, id, clearHandoff); cleared || err != nil {
		t.Fatalf("mid-turn clear: %v, %v; want queued", cleared, err)
	}
	if kind, ok := m1.NextHeld(id); !ok || kind != session.HeldClear {
		t.Fatalf("held %q %v, want the clear", kind, ok)
	}
	if got := stubPrompts(stub1); len(got) != 0 {
		t.Fatalf("typed mid-turn: %q", got)
	}
	stub1.emit(provider.Event{Kind: provider.EvProcessingFinished})
	if e := turns.next(t); e.Origin != koewire.TurnOriginUser || e.Outcome != session.OutcomeFinished {
		t.Fatalf("the ending turn: %+v", e)
	}
	waitGate(t, m1, id, "the turn ended", canTake)

	// The queue's pull, by hand: the clear, then the engine stops.
	if why, err := m1.DeliverHeld(ctx, id, session.HeldClear, ""); why != "" || err != nil {
		t.Fatalf("clear: %q, %v", why, err)
	}
	if got := stubPrompts(stub1); !slices.Equal(got, []string{provider.ClearCommand}) {
		t.Fatalf("agent got %q, want the clear command alone", got)
	}
	if s, _ := m1.Session(id); s.Usage != nil {
		t.Fatalf("usage after the clear: %+v", s.Usage)
	}
	items := chatItems(t, m1, id)
	if !slices.ContainsFunc(items, func(it koewire.ChatItem) bool {
		return it.Kind == koewire.ChatItemKindStatus && it.Status != nil && it.Status.Code == koewire.ChatStatusCodeContextCleared
	}) {
		t.Fatal("no context_cleared item")
	}
	for _, it := range items {
		if it.User != nil && strings.Contains(it.User.Text, provider.ClearCommand) {
			t.Fatalf("/clear as a user item: %+v", it)
		}
	}
	turns.none(t)
	if kind, ok := m1.NextHeld(id); !ok || kind != session.HeldClearHandoff {
		t.Fatalf("held after the clear %q %v, want its handoff", kind, ok)
	}
	if err := m1.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}

	// Another engine over the same state: the handoff goes first, once.
	p2 := newStubProvider()
	m2 := open(p2)
	puller := pullHeld(t, m2)
	if err := m2.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
	stub2 := p2.session(id)
	stub2.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent-2"})
	waitGate(t, m2, id, "the handoff's turn", inTurn)
	puller.settled(t, session.HeldClearHandoff)
	if got := stubPrompts(stub2); !slices.Equal(got, []string{clearHandoff}) {
		t.Fatalf("after the restart the agent got %q, want the handoff alone", got)
	}
	if !slices.ContainsFunc(chatItems(t, m2, id), func(it koewire.ChatItem) bool {
		return it.Peer != nil && it.Peer.PeerKind == koewire.ChatPeerKindApp &&
			strings.HasPrefix(it.Peer.Text, "We are continuing the previous session's work in a clean context. Handoff:")
	}) {
		t.Fatal("no app peer item for the handoff")
	}
	stub2.emit(provider.Event{Kind: provider.EvProcessingFinished})
	waitGate(t, m2, id, "the handoff's turn ended", canTake)
	if _, ok := m2.NextHeld(id); ok {
		t.Fatal("something still held once the handoff went")
	}
	if after, _ := m2.Store().Session(id); after.PendingClear != nil || after.HeldInFlight != nil {
		t.Fatalf("record: %+v %+v", after.PendingClear, after.HeldInFlight)
	}
	if got := stubPrompts(stub2); len(got) != 1 {
		t.Fatalf("typed again: %q", got)
	}
}

// At idle the clear runs at once and the call says so; without a
// handoff nothing stays held.
func TestClearAtIdleRunsNow(t *testing.T) {
	ctx := context.Background()
	f := newGateFixture(t, false, true)
	if cleared, err := f.m.RequestClear(ctx, f.id, ""); !cleared || err != nil {
		t.Fatalf("idle clear: %v, %v", cleared, err)
	}
	if got := stubPrompts(f.p.session(f.id)); !slices.Equal(got, []string{provider.ClearCommand}) {
		t.Fatalf("agent got %q", got)
	}
	if _, ok := f.m.NextHeld(f.id); ok {
		t.Fatal("held after an idle clear without handoff")
	}
}

// A clear asked while the handoff of the previous one has not gone yet
// keeps that handoff before its own: the conversation it was written for
// never got it. Neither is lost.
func TestNewClearKeepsTheUndeliveredHandoff(t *testing.T) {
	ctx := context.Background()
	p := newStubProvider()
	m := newStubManager(t, p, nil)
	rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	if _, err := m.UpdateSaved(id, func(r *session.Record) bool {
		r.PendingClear = &session.PendingClear{Handoff: "first handoff", Cleared: true}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	// Not running: the clear waits in the record.
	if cleared, err := m.RequestClear(ctx, id, "second handoff"); cleared || err != nil {
		t.Fatalf("request: %v, %v", cleared, err)
	}
	r, _ := m.Store().Session(id)
	if r.PendingClear == nil || r.PendingClear.Cleared || r.PendingClear.Handoff != "first handoff\n\nsecond handoff" {
		t.Fatalf("pending clear %+v", r.PendingClear)
	}
	if kind, _ := m.NextHeld(id); kind != session.HeldClear {
		t.Fatalf("next held %q", kind)
	}
}

// A held item in flight when the engine stopped may have reached the
// agent: the next start drops it with a notice, and it is never typed
// again.
func TestHeldInFlightAtStartIsNotRetyped(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	p := newStubProvider()
	m1, err := session.NewManager(session.Config{StateDir: dir, Providers: []provider.Provider{p}})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := m1.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	if _, err := m1.UpdateSaved(id, func(r *session.Record) bool {
		r.PendingContinuation = true
		r.HeldInFlight = &session.HeldInFlight{Kind: session.HeldContinuation, MessageID: "M1"}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	_ = m1.Shutdown(ctx)
	m2, err := session.NewManager(session.Config{StateDir: dir, Providers: []provider.Provider{p}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m2.Shutdown(ctx) }()
	if r, _ := m2.Store().Session(id); r.PendingContinuation || r.HeldInFlight != nil {
		t.Fatalf("record at start: continuation %v, in flight %+v", r.PendingContinuation, r.HeldInFlight)
	}
	if _, ok := m2.NextHeld(id); ok {
		t.Fatal("the item in flight is still held")
	}
}
