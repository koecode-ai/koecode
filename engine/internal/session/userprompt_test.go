// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// A prompt typed in the session's terminal (the Mac's, a phone's) is the
// user's message in the live chat of every client, under the id the
// history gives it: a client watching the chat sees it without reloading,
// and a reload does not show it twice.
func TestChatTypedPromptLiveAndHistory(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{{
		script.Say("Leído: {{prompt}}"),
		script.Stop(),
	}}}
	var prov provider.Provider
	h := newHarnessWith(t, sc, func(c *session.Config) { prov = c.Providers[0] })
	c := connect(t, h.m)
	id := open(t, h, c)
	sub := h.m.Subscribe(session.SubscribeOptions{SessionID: id})
	defer sub.Close()

	agent, err := h.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the CLI's banner", 10*time.Second, func() bool { return bytes.Contains(agent.Scrollback(), []byte("fakeclaude")) })
	mac, _, err := agent.Subscribe(term.SubscribeOptions{ID: "mac", Cols: 120, Rows: 40})
	if err != nil {
		t.Fatal(err)
	}
	defer mac.Close()
	if err := mac.Input([]byte("desde el terminal\r")); err != nil {
		t.Fatal(err)
	}
	var user, answer *koewire.ChatItem
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for user == nil || answer == nil {
		ev, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("live chat: user %v, reply %v: %v", user, answer, err)
		}
		up, ok := ev.Frame.(*koewire.ChatUpsert)
		if !ok {
			continue
		}
		it := up.Item
		switch {
		case it.User != nil && it.User.Text == "desde el terminal":
			if user != nil && user.ID != it.ID {
				t.Fatalf("the prompt came twice: %s and %s", user.ID, it.ID)
			}
			user = &it
		case it.Assistant != nil && it.Assistant.Text == "Leído: desde el terminal":
			if user == nil {
				t.Fatal("the reply came before the prompt")
			}
			answer = &it
		}
	}
	if user.User.Delivery != koewire.ChatUserDeliveryDelivered || user.ID == "" {
		t.Fatalf("live prompt %+v", user)
	}

	rec, _ := h.m.Store().Session(id)
	hr := prov.(provider.HistoryReader)
	testutil.Eventually(t, "the history names the prompt as the live chat did", 10*time.Second, func() bool {
		hist, err := hr.History(context.Background(), provider.SessionConfig{SessionID: id, Cwd: rec.Session.FullPath, AgentSessionID: rec.AgentSessionID})
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range hist {
			if it.User != nil && it.User.Text == "desde el terminal" {
				if it.ID != user.ID {
					t.Logf("history %s, live %s", it.ID, user.ID)
					return false
				}
				return true
			}
		}
		return false
	})
}

// A prompt the user wrote while the agent worked reaches it inside the
// running turn (EvPromptAbsorbed): the chat shows it as the user's, the
// turn goes on, and one sent with an id is that item, now delivered.
func TestChatAbsorbedPrompt(t *testing.T) {
	f := newChatFixture(t, nil)
	ctx := context.Background()
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, Text: "empieza", MessageID: "p1"})
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	testutil.Eventually(t, "the turn's prompt", 5*time.Second, func() bool {
		_, n := findItem(f.page(t, "", "", 100).Items, "p1")
		return n == 1
	})
	before, _ := f.m.Session(f.id)

	// Typed in the terminal: its item comes with the event.
	f.emit(provider.Event{Kind: provider.EvPromptAbsorbed, Text: "no, en android no", MessageID: "line-1"})
	testutil.Eventually(t, "the absorbed prompt is in the chat", 5*time.Second, func() bool {
		it, n := findItem(f.page(t, "", "", 100).Items, "line-1")
		return n == 1 && it.User != nil && it.User.Text == "no, en android no" && it.User.Delivery == koewire.ChatUserDeliveryDelivered
	})

	// Sent by a client while the turn runs: received now, delivered when
	// the turn takes it, once.
	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "solo si salgo y entro", MessageID: "m2", Origin: provenance.Device("mac", "Mac")}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvPromptAbsorbed, Text: "solo si salgo y entro", MessageID: "m2"})
	testutil.Eventually(t, "the client's prompt is delivered", 5*time.Second, func() bool {
		it, n := findItem(f.page(t, "", "", 100).Items, "m2")
		return n == 1 && it.User != nil && it.User.Delivery == koewire.ChatUserDeliveryDelivered
	})
	if s, _ := f.m.Session(f.id); s.Activity != before.Activity {
		t.Fatalf("the turn did not go on: %v, was %v", s.Activity, before.Activity)
	}

	// An engine prompt without an id (no provider names it) is not shown
	// as the user's.
	f.emit(provider.Event{Kind: provider.EvPromptAbsorbed, Text: "sin id"})
	f.emit(provider.Event{Kind: provider.EvPromptAbsorbed, Text: "marca", MessageID: "line-3"})
	testutil.Eventually(t, "the next prompt", 5*time.Second, func() bool {
		_, n := findItem(f.page(t, "", "", 100).Items, "line-3")
		return n == 1
	})
	for _, it := range f.page(t, "", "", 100).Items {
		if it.User != nil && it.User.Text == "sin id" {
			t.Fatalf("a prompt without an id became the user's: %+v", it)
		}
	}
}
