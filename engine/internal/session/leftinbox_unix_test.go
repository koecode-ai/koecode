// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package session_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// Claude Code may read a message's Enter as part of a paste, so the message
// stays in its input box and is reported as not delivered. That text is the
// engine's, not a draft of the user's. Against fakeclaude, which draws its
// box: the next message empties it and arrives alone, and the first is never
// submitted.
func TestMessageAfterAnUnacknowledgedOneGoesAlone(t *testing.T) {
	timers := &fakeTimers{}
	h := newHarnessOn(t, fakeprovider.New(t, script.Script{EntersPasted: 1}), func(c *session.Config) {
		c.AfterFunc = timers.afterFunc
	})
	c := connect(t, h.m)
	id := open(t, h, c)
	logged := func(what string) bool {
		log, _ := os.ReadFile(h.log)
		return strings.Contains(string(log), what)
	}

	first := plainDelivery("M1")
	first.Text = "[KoeCode] el primero"
	res := make(chan error, 1)
	go func() {
		_, err := h.m.DeliverMessage(context.Background(), id, first)
		res <- err
	}()
	testutil.Eventually(t, "the message left in the box", 10*time.Second, func() bool { return logged("enter taken as pasted") })
	timers.fire(session.DeliverTimeout)
	if err := <-res; !errors.Is(err, session.ErrNotAcknowledged) {
		t.Fatalf("the first message = %v, want not acknowledged", err)
	}

	second := plainDelivery("M2")
	second.Text = "[KoeCode] el segundo"
	if notNow, err := h.m.DeliverMessage(context.Background(), id, second); err != nil || notNow != "" {
		t.Fatalf("the second message = %q, %v; holds %q", notNow, err, h.m.CanTakeInput(id))
	}
	waitFor(t, c, reply("Received: [KoeCode] el segundo"))
	if !logged("input cleared") || logged("prompt 2 ") {
		t.Error("the first message's text was not emptied, or was submitted")
	}
}

func TestChatSubmitsTerminalDraft(t *testing.T) {
	h := newHarnessOn(t, fakeprovider.New(t, script.Script{EchoInput: true}), nil)
	c := connect(t, h.m)
	id := open(t, h, c)
	device := provenance.Device("d2", "iPad")
	terminal, err := h.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	typeKeys := func(keys string) {
		t.Helper()
		h.m.TerminalInput(id, term.SlotAgent, device, []byte(keys))
		if err := terminal.Write([]byte(keys)); err != nil {
			t.Fatal(err)
		}
	}
	typeKeys("mi")
	const text = "Oye, y si se pierde la conexión"
	if err := h.m.SendPrompt(t.Context(), id, session.Prompt{Text: text, MessageID: "M1", Origin: device}); err != nil {
		t.Fatal(err)
	}
	first := waitFor(t, c, func(e event) bool {
		it := e.item()
		return it != nil && it.Assistant != nil && strings.HasPrefix(it.Assistant.Text, "Received: ")
	})
	if !hasReply(first, "Received: mi "+text) {
		t.Fatalf("agent received %q", first[len(first)-1].item().Assistant.Text)
	}
	users := func() []string {
		var rows []string
		for _, line := range history(t, c, id) {
			if strings.HasPrefix(line, "user:") {
				rows = append(rows, line)
			}
		}
		return rows
	}
	if got := users(); !slices.Equal(got, []string{"user:" + text}) {
		t.Fatalf("chat users = %q", got)
	}
	typeKeys("first\x13second")
	voice := session.Prompt{Text: "dictated", MessageID: "M2", Voice: true, Origin: provenance.Device("d3", "phone")}
	if err := h.m.SendPrompt(t.Context(), id, voice); err != nil {
		t.Fatal(err)
	}
	waitFor(t, c, reply("Received: second dictated"))
	if got := users(); !slices.Equal(got, []string{"user:" + text, "user:dictated"}) {
		t.Fatalf("chat users = %q", got)
	}
	if last, ok := h.m.LastPrompt(id); !ok || !last.Voice || last.Origin != voice.Origin {
		t.Fatalf("lost voice origin: %+v", last)
	}
	// Claude restores the user's own stash after submission.
	typeKeys("\r")
	waitFor(t, c, reply("Received: first"))
}

// A slash command sent as chat joins the draft. Only session.clear
// discards it and starts a new conversation.
func TestCommandsWithTerminalDraft(t *testing.T) {
	for _, tc := range []struct {
		name, command, draft string
	}{
		{"chat-compact", "/compact", "draft"},
		{"chat-clear", "/clear", "draft"},
		{"clear-draft", "", "draft"},
		{"clear-empty", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarnessOn(t, fakeprovider.New(t, script.Script{EchoInput: true}), nil)
			c := connect(t, h.m)
			id := open(t, h, c)
			if tc.draft != "" {
				terminal, err := h.m.Terminal(id, term.SlotAgent)
				if err != nil {
					t.Fatal(err)
				}
				keys := []byte(tc.draft)
				h.m.TerminalInput(id, term.SlotAgent, provenance.Device("mac", "Mac"), keys)
				if err := terminal.Write(keys); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := h.m.Store().Session(id)
			if tc.command == "" {
				call(t, c, koewire.MethodSessionClear, &koewire.SessionClearParams{SessionID: id})
			} else {
				send(t, c, id, tc.command, "m1")
			}
			seen := waitFor(t, c, func(e event) bool {
				it := e.item()
				return it != nil && it.Assistant != nil || statusItem(koewire.ChatStatusCodeSessionStarted)(e) && strOf(it.Status.Text) == "clear"
			})
			after, _ := h.m.Store().Session(id)
			cleared := indexOf(seen, statusItem(koewire.ChatStatusCodeContextCleared)) >= 0
			changed := after.AgentSessionID != "" && after.AgentSessionID != before.AgentSessionID
			if cleared != (tc.command == "") || changed != cleared {
				t.Fatalf("context cleared status = %v, new conversation = %v", cleared, changed)
			}
			if tc.command != "" && !hasReply(seen, "Received: draft "+tc.command) {
				t.Fatalf("expected a combined prompt, got %s", types(seen))
			}
		})
	}
}

func TestClearRefusesOccupiedTerminal(t *testing.T) {
	// This text is drawn independently of the editor, so Escape cannot
	// remove it. During a turn the provider must not even try.
	const box = "\r\n──────\r\n❯ draft\r\n──────\r\n"
	for name, running := range map[string]bool{"running": true, "sticky": false} {
		t.Run(name, func(t *testing.T) {
			sc := script.Script{Steps: []script.Step{script.Print(box)}, Turns: [][]script.Step{script.DefaultTurn()}}
			if running {
				sc = script.Script{Turns: [][]script.Step{{script.Print(box), script.Say("working"), {AwaitKey: true}}}}
			}
			h := newHarnessOn(t, fakeprovider.New(t, sc), nil)
			c := connect(t, h.m)
			id := open(t, h, c)
			if running {
				send(t, c, id, "start", "m1")
				waitFor(t, c, reply("working"))
			}
			testutil.Eventually(t, "draft visible", 5*time.Second, func() bool { return h.m.CanTakeInput(id).Has(session.HoldInputBox) })
			err := h.m.Clear(t.Context(), id)
			if err == nil || running && !errors.Is(err, provider.ErrInputInUse) {
				t.Fatalf("running=%v: clear = %v", running, err)
			}
			res := call(t, c, koewire.MethodChatHistory, &koewire.ChatHistoryParams{SessionID: id})
			page, err := koewire.RPCChatHistory.ParseResult(res)
			if err != nil {
				t.Fatal(err)
			}
			for _, it := range page.Items {
				if it.Status != nil && it.Status.Code == koewire.ChatStatusCodeContextCleared {
					t.Fatal("failed clear announced success")
				}
			}
		})
	}
}
