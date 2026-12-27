// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// inTurnStub is a stub session whose agent takes the engine's messages in
// its turn at its safe points (safePoint), as Claude Code does after a
// tool: the message goes when the engine's admit lets it, with the context
// its provenance gives it, and the agent reports it taken
// (EvPromptAbsorbed).
type inTurnStub struct {
	*stubSession
	parked chan struct{}
	point  chan struct{}
	// taken are the texts the agent took, with their provenance's note.
	taken chan inTurnTaken
}

type inTurnTaken struct {
	text, note string
}

func (s *inTurnStub) InTurn() provider.InTurnMode { return provider.InTurnSafePoint }

func (s *inTurnStub) SendInTurn(ctx context.Context, p provider.Prompt, admit func() error) error {
	for {
		s.parked <- struct{}{}
		select {
		case <-s.point:
		case <-ctx.Done():
			return ctx.Err()
		}
		err := admit()
		if err == provider.ErrNotAdmitted {
			continue
		}
		if err != nil {
			return err
		}
		pc := s.host.PromptSent(s.cfg.SessionID, p)
		s.taken <- inTurnTaken{text: p.Text, note: pc.Extra}
		s.emit(provider.Event{Kind: provider.EvPromptAbsorbed, Text: p.Text, MessageID: p.MessageID})
		return nil
	}
}

var _ provider.InTurnSender = (*inTurnStub)(nil)

type inTurnFixture struct {
	*awaitingFixture
	s *inTurnStub
}

func newInTurnFixture(t *testing.T, orchestrator bool) *inTurnFixture {
	t.Helper()
	var stub *inTurnStub
	f := newAwaitingFixtureWith(t, orchestrator, func(p *stubProvider) {
		p.wrap = func(s *stubSession) provider.Session {
			stub = &inTurnStub{stubSession: s, parked: make(chan struct{}, 4), point: make(chan struct{}), taken: make(chan inTurnTaken, 4)}
			return stub
		}
	})
	return &inTurnFixture{awaitingFixture: f, s: stub}
}

// deliver runs DeliverInTurn in the background.
func (f *inTurnFixture) deliver(d session.Delivery) <-chan deliverResult {
	out := make(chan deliverResult, 1)
	go func() {
		notNow, err := f.m.DeliverInTurn(context.Background(), f.id, d)
		out <- deliverResult{notNow, err}
	}()
	return out
}

func (f *inTurnFixture) parked(t *testing.T) {
	t.Helper()
	select {
	case <-f.s.parked:
	case <-time.After(10 * time.Second):
		t.Fatal("the message never waited for a safe point")
	}
}

// Claude Code with a long turn that uses tools: another session's message
// waits for the turn's next safe point and goes into the turn there, with
// its sender's note (not the user's word); it opens no turn, the chat
// shows it as the sender's peer item, and the turn's end lists it among
// the turn's prompts.
func TestDeliverInTurnAtTheSafePoint(t *testing.T) {
	f := newInTurnFixture(t, false)
	ended := make(chan session.TurnEnded, 4)
	t.Cleanup(f.m.WatchTurns(func(te session.TurnEnded) { ended <- te }))
	f.working(t)
	if f.m.InTurnMode(f.id) != provider.InTurnSafePoint {
		t.Fatalf("in-turn mode %v", f.m.InTurnMode(f.id))
	}
	res := f.deliver(session.Delivery{ID: "msg-1", Text: "¿tienes el esquema?", Origin: provenance.Session("s-api", "API")})
	f.parked(t)
	f.s.point <- struct{}{}
	if r := result(t, res); r.err != nil || r.notNow != "" {
		t.Fatalf("deliver = %q, %v", r.notNow, r.err)
	}
	got := <-f.s.taken
	if got.text != "¿tienes el esquema?" || !strings.Contains(got.note, "«API»") || !strings.Contains(got.note, "not from the user") {
		t.Fatalf("taken %+v", got)
	}
	page, err := f.m.ChatHistory(context.Background(), f.id, "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	var peer *koewire.ChatPeer
	for _, it := range page.Items {
		if it.ID == "msg-1" {
			peer = it.Peer
		}
	}
	if peer == nil || peer.PeerKind != koewire.ChatPeerKindSession || peer.SessionName == nil || *peer.SessionName != "API" {
		t.Fatalf("peer %+v", peer)
	}
	f.finish(t)
	select {
	case te := <-ended:
		found := false
		for _, id := range te.MessageIDs {
			found = found || id == "msg-1"
		}
		if !found {
			t.Fatalf("turn ended with %v, want msg-1 among them", te.MessageIDs)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no turn end")
	}
}

// Koe's message goes into the turn as the user's word: its text alone, no
// note.
func TestDeliverInTurnKoeIsTheUsersWord(t *testing.T) {
	f := newInTurnFixture(t, false)
	f.working(t)
	res := f.deliver(session.Delivery{Text: "para y revisa los tests", Origin: provenance.Koe("log-1")})
	f.parked(t)
	f.s.point <- struct{}{}
	if r := result(t, res); r.err != nil || r.notNow != "" {
		t.Fatalf("deliver = %q, %v", r.notNow, r.err)
	}
	if got := <-f.s.taken; got.text != "para y revisa los tests" || got.note != "" {
		t.Fatalf("taken %+v", got)
	}
}

// A session with a permission open takes nothing, not even at a safe
// point of its turn; once it is answered, the next safe point takes it.
func TestDeliverInTurnWaitsForTheUser(t *testing.T) {
	f := newInTurnFixture(t, false)
	f.working(t)
	f.request("tu_1", "Bash", "make test", false)
	f.handled(t)
	res := f.deliver(session.Delivery{Text: "when you can", Origin: provenance.Session("s-api", "API")})
	f.parked(t)
	f.s.point <- struct{}{}
	f.parked(t)
	select {
	case got := <-f.s.taken:
		t.Fatalf("taken while the user is asked: %+v", got)
	default:
	}
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "tu_1", Resolution: provider.PermissionGranted})
	testutil.Eventually(t, "the permission closed", 10*time.Second, func() bool {
		return f.m.CanTakeInput(f.id).AdmitsInTurn()
	})
	f.s.point <- struct{}{}
	if r := result(t, res); r.err != nil || r.notNow != "" {
		t.Fatalf("deliver = %q, %v", r.notNow, r.err)
	}
}

// A turn that ends before any safe point sends nothing: the message is the
// caller's again (busy), and its provenance record is gone.
func TestDeliverInTurnTurnEndsFirst(t *testing.T) {
	f := newInTurnFixture(t, false)
	f.working(t)
	res := f.deliver(session.Delivery{Text: "no tools in this turn", Origin: provenance.Session("s-api", "API")})
	f.parked(t)
	f.finish(t)
	if r := result(t, res); r.err != nil || r.notNow != session.NotNowBusy {
		t.Fatalf("deliver = %q, %v", r.notNow, r.err)
	}
	if n := f.m.ProvenanceHost().Registry.Len(f.id); n != 0 {
		t.Fatalf("%d provenance records left", n)
	}
	// Idle: no turn to go into.
	if r, err := f.m.DeliverInTurn(context.Background(), f.id, session.Delivery{Text: "x", Origin: provenance.Session("s", "S")}); err != nil || r != session.NotNowBusy {
		t.Fatalf("idle deliver = %q, %v", r, err)
	}
}

// A session that stops while the message waits: nothing sent, stopped.
func TestDeliverInTurnSessionStops(t *testing.T) {
	f := newInTurnFixture(t, false)
	f.working(t)
	res := f.deliver(session.Delivery{Text: "too late", Origin: provenance.Session("s-api", "API")})
	f.parked(t)
	if err := f.m.Close(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	if r := result(t, res); r.err != nil || r.notNow != session.NotNowStopped {
		t.Fatalf("deliver = %q, %v", r.notNow, r.err)
	}
}

// Koe's own wakes wait for Koe to be free: Koe never takes a message in
// its turn.
func TestKoeTakesNothingInItsTurn(t *testing.T) {
	f := newInTurnFixture(t, true)
	f.working(t)
	if m := f.m.InTurnMode(f.id); m != 0 {
		t.Fatalf("Koe's in-turn mode %v", m)
	}
}

// The rule of the input gate for a message in the turn: the turn runs,
// and nothing else holds but the user's typing.
func TestAdmitsInTurn(t *testing.T) {
	for _, tc := range []struct {
		h    session.InputHolds
		want bool
	}{
		{0, false},
		{session.HoldTurn, true},
		{session.HoldTurn | session.HoldTyping | session.HoldInputBox, true},
		{session.HoldTurn | session.HoldAwaiting, false},
		{session.HoldAwaiting, false},
		{session.HoldTurn | session.HoldAgentDialog, false},
		{session.HoldTurn | session.HoldPeerMessage, false},
		{session.HoldTurn | session.HoldVoice, false},
		{session.HoldCompacting, false},
		{session.HoldCancelling, false},
	} {
		if got := tc.h.AdmitsInTurn(); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.h, got, tc.want)
		}
	}
}
