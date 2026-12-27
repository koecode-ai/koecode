// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// An agent that does not start says why in the chat,
// as a ChatError whose message is the provider's Text (code, arguments
// and the English text), with no separate code field.
func TestStartErrorIsAChatError(t *testing.T) {
	p := newStubProvider()
	why := texts.AgentStartTimeout("Codex", 30*time.Second, "context deadline exceeded")
	p.openErr = &provider.StartError{Message: why, Output: "codex: still loading"}
	m := newStubManager(t, p, nil)
	ctx := context.Background()
	rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Resume(ctx, rec.ID()); err == nil {
		t.Fatal("Resume did not fail")
	}
	// Reading the history opens the provider again (history only): its
	// opens are not waited for.
	p.openErr = nil
	go func() {
		for range p.opened {
		}
	}()
	var got *koewire.ChatError
	testutil.Eventually(t, "the error item", 10*time.Second, func() bool {
		page, err := m.ChatHistory(ctx, rec.ID(), "", "", 100)
		if err != nil {
			return false
		}
		for _, it := range page.Items {
			if it.Kind == koewire.ChatItemKindError && it.Error != nil {
				got = it.Error
				return true
			}
		}
		return false
	})
	if !reflect.DeepEqual(got.Message, why) {
		t.Fatalf("error %+v, want %+v", got.Message, why)
	}
	if ms, _ := texttest.Int(got.Message, "timeout"); got.Message.Code != "agent_start_timeout" || ms != 30000 ||
		got.Message.Text != "The Codex server did not answer within 30s: context deadline exceeded" {
		t.Fatalf("error %+v", got.Message)
	}
}

// A message the user did not write reaches the chat
// with who sent it (peer_kind), plus the session's name when another
// session sent it; the engine writes no name of its own.
func TestPeerMessageKinds(t *testing.T) {
	f := newChatFixture(t, nil)
	t0 := time.Now()
	f.emit(provider.Event{Kind: provider.EvPeerMessage, ID: "from-web", Text: "hola", PeerKind: koewire.ChatPeerKindSession, Source: "Web", Time: t0})
	f.emit(provider.Event{Kind: provider.EvPeerMessage, ID: "from-koe", Text: "do it", PeerKind: koewire.ChatPeerKindKoe, Time: t0.Add(time.Second)})
	f.emit(provider.Event{Kind: provider.EvPeerMessage, ID: "from-app", Text: "plan done", PeerKind: koewire.ChatPeerKindApp, Time: t0.Add(2 * time.Second)})
	f.emit(provider.Event{Kind: provider.EvPeerMessage, ID: "from-task", Text: "build done", PeerKind: koewire.ChatPeerKindBackgroundTask, Time: t0.Add(3 * time.Second)})
	want := map[string]struct {
		kind koewire.ChatPeerKind
		name string
	}{
		"from-web":  {koewire.ChatPeerKindSession, "Web"},
		"from-koe":  {koewire.ChatPeerKindKoe, ""},
		"from-app":  {koewire.ChatPeerKindApp, ""},
		"from-task": {koewire.ChatPeerKindBackgroundTask, ""},
	}
	var items []koewire.ChatItem
	testutil.Eventually(t, "the four peer messages", 10*time.Second, func() bool {
		items = f.page(t, "", "", 100).Items
		n := 0
		for _, it := range items {
			if _, ok := want[it.ID]; ok {
				n++
			}
		}
		return n == len(want)
	})
	for _, it := range items {
		w, ok := want[it.ID]
		if !ok {
			continue
		}
		if it.Peer == nil || it.Peer.PeerKind != w.kind {
			t.Errorf("%s: peer %+v, want kind %s", it.ID, it.Peer, w.kind)
			continue
		}
		name := ""
		if it.Peer.SessionName != nil {
			name = *it.Peer.SessionName
		}
		if name != w.name {
			t.Errorf("%s: session name %q, want %q", it.ID, name, w.name)
		}
	}
}
