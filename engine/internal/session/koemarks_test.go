// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// promptItemStub is a stub agent whose history names a prompt the engine
// sent, once unpaired, "item-<message id>" (provider.PromptItems).
type promptItemStub struct{ *stubSession }

func (promptItemStub) PromptItem(messageID string) string { return "item-" + messageID }

var _ provider.PromptItems = promptItemStub{}

// A message delivered on Koe's behalf gets its mark, with the item key the
// agent gives it, when the agent takes it; another session's message does
// not. After a restart of the engine the history rebuilt from the agent
// names the item by that key, and it is still Koe's peer item (the 🦊),
// without the mark keeping the text. Deleting the session takes its marks
// out of the record.
func TestKoeMarkSurvivesRestart(t *testing.T) {
	var dir string
	f := newAwaitingFixtureConfig(t, false, func(p *stubProvider) {
		p.wrap = func(s *stubSession) provider.Session { return promptItemStub{s} }
	}, func(c *session.Config) { dir = c.StateDir })
	ctx := context.Background()
	koeText := "[KoeCode] revisa los tests antes del merge"
	if notNow, err := f.m.DeliverMessage(ctx, f.id, session.Delivery{Text: koeText, Origin: provenance.Koe("log-1")}); err != nil || notNow != "" {
		t.Fatalf("Koe's delivery = %q, %v", notNow, err)
	}
	f.turn(t)
	if notNow, err := f.m.DeliverMessage(ctx, f.id, session.Delivery{Text: "¿tienes el esquema?", Origin: provenance.Session("s-api", "API")}); err != nil || notNow != "" {
		t.Fatalf("the session's delivery = %q, %v", notNow, err)
	}
	got := f.m.KoeMarks(f.id)
	if len(got) != 1 || got[0].ItemID != "item-"+got[0].MessageID || got[0].DeliveredAt == 0 {
		t.Fatalf("marks %+v", got)
	}
	msgID := got[0].MessageID
	data, err := os.ReadFile(filepath.Join(dir, session.KoeMarksFile))
	if err != nil || !strings.Contains(string(data), msgID) || strings.Contains(string(data), "revisa") {
		t.Fatalf("the record %q, %v", data, err)
	}

	if err := f.m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	f.p.mu.Lock()
	f.p.history = []koewire.ChatItem{
		{ID: "item-" + msgID, SessionID: f.id, Ts: 1, Kind: koewire.ChatItemKindUser, User: &koewire.ChatUser{Text: koeText}},
		{ID: "typed", SessionID: f.id, Ts: 2, Kind: koewire.ChatItemKindUser, User: &koewire.ChatUser{Text: "lo escribí yo"}},
	}
	f.p.mu.Unlock()
	drainOpened(f.p)
	m2 := newStubManager(t, f.p, func(c *session.Config) { c.StateDir = dir })
	page, err := m2.ChatHistory(ctx, f.id, "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	var koe, user int
	for _, it := range page.Items {
		switch {
		case it.Kind == koewire.ChatItemKindPeer && it.Peer != nil && it.Peer.PeerKind == koewire.ChatPeerKindKoe:
			koe++
			if it.ID != "item-"+msgID || it.Peer.Text != koeText || it.User != nil {
				t.Errorf("Koe's item %+v %+v", it, it.Peer)
			}
		case it.Kind == koewire.ChatItemKindUser:
			user++
		}
	}
	if koe != 1 || user != 1 {
		t.Fatalf("after the restart: %d of Koe, %d of the user in %+v", koe, user, page.Items)
	}
	if got := m2.KoeMarks(f.id); len(got) != 1 || got[0].MessageID != msgID {
		t.Fatalf("marks after the restart %+v", got)
	}

	if err := m2.Delete(ctx, f.id); err != nil {
		t.Fatal(err)
	}
	if got := m2.KoeMarks(f.id); len(got) != 0 {
		t.Fatalf("marks after delete %+v", got)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, session.KoeMarksFile)); strings.Contains(string(data), msgID) {
		t.Fatalf("the record keeps the deleted session's mark: %s", data)
	}
}

// A message of Koe that goes into the session's open turn gets its mark
// too, as one delivered as a turn of its own: the history rebuilt from the agent after a restart shows it as Koe's
// peer item.
func TestKoeMarkInTurn(t *testing.T) {
	var dir string
	var stub *inTurnStub
	af := newAwaitingFixtureConfig(t, false, func(p *stubProvider) {
		p.wrap = func(s *stubSession) provider.Session {
			stub = &inTurnStub{stubSession: s, parked: make(chan struct{}, 4), point: make(chan struct{}), taken: make(chan inTurnTaken, 4)}
			return stub
		}
	}, func(c *session.Config) { dir = c.StateDir })
	f := &inTurnFixture{awaitingFixture: af, s: stub}
	ctx := context.Background()
	f.working(t)
	koeText := "para y revisa los tests"
	res := f.deliver(session.Delivery{ID: "msg-koe", Text: koeText, Origin: provenance.Koe("log-1")})
	f.parked(t)
	f.s.point <- struct{}{}
	if r := result(t, res); r.err != nil || r.notNow != "" {
		t.Fatalf("deliver = %q, %v", r.notNow, r.err)
	}
	<-f.s.taken
	f.finish(t)
	if got := f.m.KoeMarks(f.id); len(got) != 1 || got[0].MessageID != "msg-koe" {
		t.Fatalf("marks %+v", got)
	}

	if err := f.m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	f.p.mu.Lock()
	f.p.wrap = nil
	f.p.history = []koewire.ChatItem{
		{ID: "msg-koe", SessionID: f.id, Ts: 1, Kind: koewire.ChatItemKindUser, User: &koewire.ChatUser{Text: koeText}},
	}
	f.p.mu.Unlock()
	drainOpened(f.p)
	m2 := newStubManager(t, f.p, func(c *session.Config) { c.StateDir = dir })
	page, err := m2.ChatHistory(ctx, f.id, "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Kind != koewire.ChatItemKindPeer || page.Items[0].Peer == nil || page.Items[0].Peer.PeerKind != koewire.ChatPeerKindKoe {
		t.Fatalf("after the restart %+v", page.Items)
	}
	if got := m2.KoeMarks(f.id); len(got) != 1 || got[0].MessageID != "msg-koe" {
		t.Fatalf("marks after the restart %+v", got)
	}
}
