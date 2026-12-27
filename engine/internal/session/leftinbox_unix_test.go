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

func TestChatPreservesTerminalDraft(t *testing.T) {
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
	if err := h.m.SendPrompt(t.Context(), id, session.Prompt{Text: text, MessageID: "M1"}); err != nil {
		t.Fatal(err)
	}
	first := waitFor(t, c, func(e event) bool {
		it := e.item()
		return it != nil && it.Assistant != nil && strings.HasPrefix(it.Assistant.Text, "Received: ")
	})
	if !hasReply(first, "Received: "+text) {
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
	voice := session.Prompt{Text: "dictated", MessageID: "M2", Voice: true, Origin: provenance.Device("d3", "phone")}
	if err := h.m.SendPrompt(t.Context(), id, voice); err != nil {
		t.Fatal(err)
	}
	waitFor(t, c, reply("Received: dictated"))
	typeKeys("\r")
	waitFor(t, c, reply("Received: mi"))
	typeKeys("first\x13second")
	retry := session.Prompt{Text: "retry", MessageID: "M3"}
	if err := h.m.Deliver(t.Context(), id, retry); !errors.Is(err, provider.ErrInputInUse) {
		t.Fatalf("occupied stash: %v", err)
	}
	if got := users(); slices.Contains(got, "user:retry") {
		t.Fatalf("refused message published: %q", got)
	}
	typeKeys("\r")
	waitFor(t, c, reply("Received: second"))
	// Submitting the second draft restored the user's own stash.
	typeKeys("\r")
	waitFor(t, c, reply("Received: first"))
	if err := h.m.Deliver(t.Context(), id, retry); err != nil {
		t.Fatal(err)
	}
	waitFor(t, c, reply("Received: retry"))
}
