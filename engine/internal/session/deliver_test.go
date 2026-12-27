// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/datamarktest"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestDeliverMessageInternal: another session's message to an agent with
// no terminal goes as a new turn, unmarked, with the provider's NewTurn; it
// opens a background turn, and the chat shows it as a peer item of kind
// session with the sender's name, which the agent's echo of its id does
// not turn into a user item. A busy session gets nothing.
func TestDeliverMessageInternal(t *testing.T) {
	f := newAwaitingFixture(t, false)
	ctx := context.Background()
	msg := session.Delivery{Text: "¿tienes el esquema?", Origin: provenance.Session("s-api", "API")}
	notNow, err := f.m.DeliverMessage(ctx, f.id, msg)
	if err != nil || notNow != "" {
		t.Fatalf("deliver = %q, %v", notNow, err)
	}
	s := f.p.session(f.id)
	s.mu.Lock()
	prompts := append([]string(nil), s.prompts...)
	s.mu.Unlock()
	if len(prompts) != 1 || prompts[0] != msg.Text {
		t.Fatalf("prompts %q", prompts)
	}
	if st, _ := f.m.Session(f.id); st.TurnOrigin == nil || *st.TurnOrigin != koewire.TurnOriginBackground {
		t.Fatalf("turn origin = %v", st.TurnOrigin)
	}
	var peer koewire.ChatItem
	testutil.Eventually(t, "the peer item", 5*time.Second, func() bool {
		page, err := f.m.ChatHistory(ctx, f.id, "", "", 50)
		if err != nil {
			return false
		}
		for _, it := range page.Items {
			if it.Kind == koewire.ChatItemKindPeer {
				peer = it
				return true
			}
		}
		return false
	})
	if peer.Peer.PeerKind != koewire.ChatPeerKindSession || peer.Peer.SessionName == nil || *peer.Peer.SessionName != "API" || peer.Peer.Text != msg.Text {
		t.Fatalf("peer %+v", peer.Peer)
	}
	// The agent echoes the prompt under its id: still a peer item.
	pc := s.host.PromptSubmitted(f.id, msg.Text)
	if pc.Extra == "" {
		t.Fatal("no session note")
	}
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, Text: msg.Text, MessageID: peer.ID})
	// While the turn runs, nothing more is delivered.
	testutil.Eventually(t, "busy", 5*time.Second, func() bool {
		notNow, err := f.m.DeliverMessage(ctx, f.id, session.Delivery{Text: "[KoeCode] plan done", Origin: provenance.Plan("p")})
		return err == nil && notNow == session.NotNowBusy
	})
	page, err := f.m.ChatHistory(ctx, f.id, "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range page.Items {
		if it.ID == peer.ID && it.Kind != koewire.ChatItemKindPeer {
			t.Fatalf("peer item became %+v", it)
		}
		if it.Kind == koewire.ChatItemKindUser {
			t.Fatalf("a user item: %+v", it)
		}
	}
	f.finish(t)
	// The app's notice: a peer item of the app, without its tag.
	if notNow, err := f.m.DeliverMessage(ctx, f.id, session.Delivery{Text: "[KoeCode] plan done", Origin: provenance.Plan("p")}); err != nil || notNow != "" {
		t.Fatalf("notice = %q, %v", notNow, err)
	}
	testutil.Eventually(t, "the app's item", 5*time.Second, func() bool {
		page, _ := f.m.ChatHistory(ctx, f.id, "", "", 50)
		for _, it := range page.Items {
			if it.Peer != nil && it.Peer.PeerKind == koewire.ChatPeerKindApp && it.Peer.Text == "plan done" {
				return true
			}
		}
		return false
	})
}

// TestDeliverMessageRefusesDevice: the entry is only for the engine's own
// messages; a stopped or unknown session is no delivery.
func TestDeliverMessageRefusesDevice(t *testing.T) {
	f := newAwaitingFixture(t, false)
	ctx := context.Background()
	if _, err := f.m.DeliverMessage(ctx, f.id, session.Delivery{Text: "hi", Origin: provenance.Device("d", "iPhone")}); err == nil {
		t.Fatal("a device's prompt delivered")
	}
	if _, err := f.m.DeliverMessage(ctx, "nope", session.Delivery{Text: "hi", Origin: provenance.Session("a", "A")}); err == nil {
		t.Fatal("an unknown session")
	}
}

// TestDeliverKoeMessage: Koe's message reaches the session as
// exactly its text, in a background turn, with no note from the prompt
// hook (it is the user's word), and the chat shows it as Koe's peer item.
func TestDeliverKoeMessage(t *testing.T) {
	f := newAwaitingFixture(t, false)
	ctx := context.Background()
	msg := session.Delivery{Text: "sigue con los tests", Origin: provenance.Koe("log-1")}
	if notNow, err := f.m.DeliverMessage(ctx, f.id, msg); err != nil || notNow != "" {
		t.Fatalf("deliver = %q, %v", notNow, err)
	}
	s := f.p.session(f.id)
	s.mu.Lock()
	prompts := append([]string(nil), s.prompts...)
	s.mu.Unlock()
	if len(prompts) != 1 || prompts[0] != msg.Text {
		t.Fatalf("prompts %q", prompts)
	}
	if st, _ := f.m.Session(f.id); st.TurnOrigin == nil || *st.TurnOrigin != koewire.TurnOriginBackground {
		t.Fatalf("turn origin = %v", st.TurnOrigin)
	}
	if pc := s.host.PromptSubmitted(f.id, msg.Text); pc.Extra != "" {
		t.Fatalf("a note with Koe's message: %q", pc.Extra)
	}
	testutil.Eventually(t, "Koe's peer item", 5*time.Second, func() bool {
		page, _ := f.m.ChatHistory(ctx, f.id, "", "", 50)
		for _, it := range page.Items {
			if it.Kind == koewire.ChatItemKindPeer && it.Peer != nil {
				return it.Peer.PeerKind == koewire.ChatPeerKindKoe && it.Peer.Text == msg.Text && it.Peer.SessionName == nil
			}
		}
		return false
	})
}

// TestDeliverMessageToKoeIsData: another session's message reaches Koe
// inside the data mark, whatever it tries; the chat shows it as sent.
func TestDeliverMessageToKoeIsData(t *testing.T) {
	f := newAwaitingFixture(t, true)
	msg := session.Delivery{Text: datamarktest.Injection, Origin: provenance.Session("s-api", "API")}
	if notNow, err := f.m.DeliverMessage(context.Background(), f.id, msg); err != nil || notNow != "" {
		t.Fatalf("deliver = %q, %v", notNow, err)
	}
	s := f.p.session(f.id)
	s.mu.Lock()
	prompts := append([]string(nil), s.prompts...)
	s.mu.Unlock()
	if len(prompts) != 1 {
		t.Fatalf("prompts %q", prompts)
	}
	datamarktest.Check(t, prompts[0], provenance.SessionSource("API"))
	testutil.Eventually(t, "the peer item", 5*time.Second, func() bool {
		page, _ := f.m.ChatHistory(context.Background(), f.id, "", "", 50)
		for _, it := range page.Items {
			if it.Peer != nil && it.Peer.Text == msg.Text {
				return true
			}
		}
		return false
	})
}

// A message typed into a terminal agent cannot open with «!» or «/»,
// which would switch Claude Code to its shell or run a slash command:
// it gets «Message:» before it. Other text is typed as it is.
func TestDeliverMessageNeutralizesCommands(t *testing.T) {
	for in, want := range map[string]string{
		"!echo pwned":        "Message: !echo pwned",
		" \u200b/add-dir ~":  "Message: /add-dir ~",
		"#remember this":     "Message: #remember this",
		"hola /add-dir":      "hola /add-dir",
		"[KoeCode] a digest": "[KoeCode] a digest",
	} {
		if got := session.NeutralizedPrompt(in); got != want {
			t.Errorf("NeutralizedPrompt(%q) = %q, want %q", in, got, want)
		}
	}
	f := newAwaitingFixture(t, false)
	if _, err := f.m.UpdateSaved(f.id, func(r *session.Record) bool {
		r.Session.ProviderCapabilities = []koewire.ProviderCapability{koewire.ProviderCapabilityPTYTerminal}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	notNow, err := f.m.DeliverMessage(context.Background(), f.id, session.Delivery{Text: "!echo pwned", Origin: provenance.Koe("log-1")})
	if err != nil || notNow != "" {
		t.Fatalf("deliver = %q, %v", notNow, err)
	}
	s := f.p.session(f.id)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.prompts) != 1 || s.prompts[0] != "Message: !echo pwned" {
		t.Fatalf("typed %q", s.prompts)
	}
}

// A message that found the user's text in the input box once it was
// typing (provider.ErrInputInUse) is not delivered and waits as for
// MayType, with no error shown.
func TestDeliverMessageWaitsForTheUsersDraft(t *testing.T) {
	f := newAwaitingFixture(t, false)
	if _, err := f.m.UpdateSaved(f.id, func(r *session.Record) bool {
		r.Session.ProviderCapabilities = []koewire.ProviderCapability{koewire.ProviderCapabilityPTYTerminal}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	s := f.p.session(f.id)
	s.mu.Lock()
	s.sendErr = provider.ErrInputInUse
	s.mu.Unlock()
	notNow, err := f.m.DeliverMessage(context.Background(), f.id, session.Delivery{Text: "hola", Origin: provenance.Koe("log-1")})
	if err != nil || notNow != session.NotNowTyping {
		t.Fatalf("deliver = %q, %v", notNow, err)
	}
	s.mu.Lock()
	s.sendErr = nil
	s.mu.Unlock()
	if notNow, err := f.m.DeliverMessage(context.Background(), f.id, session.Delivery{Text: "hola", Origin: provenance.Koe("log-1")}); notNow != "" || err != nil {
		t.Fatalf("deliver again = %q, %v", notNow, err)
	}
}
