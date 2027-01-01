// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package session_test

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// A cancel that stops a prompt still being typed, sent while the agent
// worked, also interrupts the turn the agent runs. Against fakeclaude: a turn
// runs, a second prompt is held between its typed pieces, and the user
// cancels. The prompt is erased and shows discarded, the running turn gets
// the Escape, and it ends only on the agent's interruption.
func TestCancelWhileAPromptIsTypedInterruptsTheRunningTurn(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{{
		script.Say("working"),
		// The first key of the second prompt: it is being typed.
		{AwaitKey: true},
		// The turn runs until an Escape interrupts it.
		script.Sleep(60_000),
		script.Stop(),
	}}}
	fake := fakeprovider.New(t, sc)
	// The second prompt waits between its pieces until the cancel.
	fake.SetTyping(func(ty *claudecode.Typing) { ty.Interval = time.Hour })
	var logs syncBuffer
	h := newHarnessOn(t, fake, func(c *session.Config) {
		c.Log = slog.New(slog.NewTextHandler(&logs, nil))
	})
	c := connect(t, h.m)
	id := open(t, h, c)

	send(t, c, id, "trabajo largo", "M1")
	waitFor(t, c, reply("working"))

	long := strings.Repeat("una línea larga ", 25) // three pieces
	sent := make(chan error, 1)
	go func() {
		sent <- h.m.SendPrompt(context.Background(), id, session.Prompt{Text: long, MessageID: "M2"})
	}()
	testutil.Eventually(t, "the second prompt being typed", 10*time.Second, func() bool {
		log, _ := os.ReadFile(h.log)
		return strings.Contains(string(log), `key "u"`)
	})

	if err := h.m.Cancel(context.Background(), id); err != nil {
		t.Fatalf("Cancel = %v", err)
	}
	if err := <-sent; err != nil {
		t.Fatalf("the send of a prompt stopped by a cancel = %v, want ok", err)
	}
	testutil.Eventually(t, "the running turn interrupted by the Escape", 10*time.Second, func() bool {
		log, _ := os.ReadFile(h.log)
		return strings.Contains(string(log), "turn interrupted")
	})
	waitState(t, h.m, id, session.StateReady)
	out := logs.String()
	// The agent can report the Escape before Cancel records UserCancelled.
	if !strings.Contains(out, "from=processing to=ready input=turnInterrupted") &&
		!strings.Contains(out, "from=cancelling to=ready input=turnInterrupted") {
		t.Fatalf("the turn did not end on the agent's interruption:\n%s", out)
	}
	if strings.Contains(out, `input="promptNotSent(no turn)"`) {
		t.Fatalf("the running turn was ended as one the agent did not run:\n%s", out)
	}
	var discarded, cancelled bool
	waitFor(t, c, func(e event) bool {
		discarded = discarded || userDelivery("M2", koewire.ChatUserDeliveryDiscarded)(e)
		cancelled = cancelled || statusItem(koewire.ChatStatusCodeCancelled)(e)
		return discarded && cancelled
	})
}
