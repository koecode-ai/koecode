// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package session_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// A slash command sent from a chat opens a turn when the engine types it, but
// Claude Code's local commands (/usage, /context, /model…) fire no hook at
// all: the CLI only writes its record of the command in the transcript once
// it is over (a panel's, such as /usage, when the user closes it). That
// record ends the turn, and a cancel does not wait for an interruption the
// CLI never writes. Against fakeclaude, which plays both kinds as Claude Code
// 2.1.331 does.

// A local command that prints at once ends its turn on the CLI's record,
// delivered, and the session takes the next prompt.
func TestALocalCommandFromTheChatEndsItsTurn(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{{script.Say("hola de vuelta"), script.Stop()}}}
	h := newHarness(t, sc)
	c := connect(t, h.m)
	id := open(t, h, c)

	send(t, c, id, "/context", "M1")
	waitFor(t, c, userDelivery("M1", koewire.ChatUserDeliveryDelivered))
	waitState(t, h.m, id, session.StateReady)

	send(t, c, id, "hola", "M2")
	waitFor(t, c, reply("hola de vuelta"))
	waitState(t, h.m, id, session.StateReady)
}

// A panel's command (/usage) holds its turn while the panel is open, which
// the chat cannot see; the cancel's Escape closes it, and the turn ends on
// the CLI's record instead of waiting in cancelling for good.
func TestCancelClosesALocalCommandsPanel(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{{script.Say("hola de vuelta"), script.Stop()}}}
	h := newHarness(t, sc)
	c := connect(t, h.m)
	id := open(t, h, c)

	send(t, c, id, "/usage", "M1")
	testutil.Eventually(t, "the CLI's /usage panel open", 10*time.Second, func() bool {
		log, _ := os.ReadFile(h.log)
		return strings.Contains(string(log), "panel /usage open")
	})
	if got := h.m.StateOf(id); got != session.StateProcessing {
		t.Fatalf("state with the panel open = %s, want processing (the command runs)", got)
	}

	if err := h.m.Cancel(context.Background(), id); err != nil {
		t.Fatalf("Cancel = %v", err)
	}
	testutil.Eventually(t, "the panel closed by the cancel's Escape", 10*time.Second, func() bool {
		log, _ := os.ReadFile(h.log)
		return strings.Contains(string(log), "panel /usage closed")
	})
	waitState(t, h.m, id, session.StateReady)
	waitFor(t, c, userDelivery("M1", koewire.ChatUserDeliveryDelivered))

	send(t, c, id, "hola", "M2")
	waitFor(t, c, reply("hola de vuelta"))
}

// The panel closed in the agent's terminal ends the turn too.
func TestALocalCommandsPanelClosedInTheTerminalEndsItsTurn(t *testing.T) {
	h := newHarness(t, script.Script{})
	c := connect(t, h.m)
	id := open(t, h, c)

	send(t, c, id, "/usage", "M1")
	testutil.Eventually(t, "the CLI's /usage panel open", 10*time.Second, func() bool {
		log, _ := os.ReadFile(h.log)
		return strings.Contains(string(log), "panel /usage open")
	})
	agent, err := h.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.Write([]byte{0x1b}); err != nil {
		t.Fatalf("typing Escape in the agent's terminal = %v", err)
	}
	waitState(t, h.m, id, session.StateReady)
	waitFor(t, c, userDelivery("M1", koewire.ChatUserDeliveryDelivered))
}
