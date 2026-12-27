// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// The interrupted end of a cancelled turn, over KoeWire with the fake Codex and
// OpenCode replaying their real servers' recordings.

import (
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeopencode/fakeprovider"
	ocscript "koecode.ai/engine/internal/testutil/fakeopencode/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The idle patch precedes the effects of the turn, including «Needs you».
// Read through session.turn_ended, published after those effects, before
// checking both the saved session and what the client saw.
func (f *dispatchFixture) cancelAndCheck(t *testing.T, c *koewireWatch, id string) {
	t.Helper()
	c.mustCall(t, koewire.MethodSessionCancel, &koewire.SessionCancelParams{SessionID: id})
	c.until(t, "the interrupted turn", func() bool {
		for _, frame := range c.seen {
			if end, ok := frame.Msg.(*koewire.SessionTurnEnded); ok && end.SessionID == id {
				if end.Outcome != koewire.TurnOutcomeInterrupted || !slices.Contains(end.MessageIDs, "K1") {
					t.Fatalf("cancelled turn: %+v", end)
				}
				return true
			}
		}
		return false
	})
	// Both agents keep the prompt in history even on interruption.
	c.userItem(t, id, "K1", koewire.ChatUserDeliveryDelivered)
	c.item(t, id, "the cancelled line", func(it koewire.ChatItem) bool {
		return it.Kind == koewire.ChatItemKindStatus && it.Status != nil && it.Status.Code == koewire.ChatStatusCodeCancelled
	})
	c.idle(t, id)
	if rec, _ := f.m.Store().Session(id); rec.Session.AwaitingReplySince != nil {
		t.Fatal("«Needs you» after an interrupted turn")
	}
	if s := c.session(id); s.AwaitingReplySince != nil {
		t.Fatal("«Needs you» shown after an interrupted turn")
	}
}

// Over KoeWire: a Codex turn interrupted by a cancel (turn/completed
// interrupted, in the recording steer_interrupt of the real server) takes the
// session from cancelling to idle, not waiting for the user.
func TestCodexInterruptedTurnGetsNoNeedsYou(t *testing.T) {
	f, log := newCodexFixture(t, "steer_interrupt")
	c := newKoeWireWatch(t, testclient.ConnectKoeWire(t, f.dialLocal(t), true))
	id := f.createProviderSession(t, c, koewire.AgentProviderCodex, "gpt-6-luna")
	c.send(t, id, "K1", "Count slowly.")
	testutil.Eventually(t, "the turn started", 10*time.Second, func() bool {
		return len(cxRequests(t, log, "turn/start")) > 0
	})
	c.sessionIs(t, id, "the session working", func(s koewire.Session) bool { return s.Activity == koewire.SessionActivityWorking })
	// The recording steers the turn before its interrupt. The provider
	// steers only a turn it knows (turn/started), which «working» does not
	// say: the session works from the prompt on, and a prompt sent before
	// turn/started waits for the turn's end instead. K1 is delivered on its
	// user message, which comes after turn/started.
	c.item(t, id, "K1 delivered", func(it koewire.ChatItem) bool {
		return it.ID == "K1" && it.User != nil && it.User.Delivery == koewire.ChatUserDeliveryDelivered
	})
	c.send(t, id, "K2", "Also say KOE.")
	testutil.Eventually(t, "the prompt steered into the turn", 10*time.Second, func() bool {
		return len(cxRequests(t, log, "turn/steer")) > 0
	})
	f.cancelAndCheck(t, c, id)
}

// OpenCode's interrupt (session.execution.interrupted, in the recording
// abort of the real server) is the interrupted end: idle, no «Needs you».
func TestOpenCodeAbortThenIdle(t *testing.T) {
	f := newOpenCodeFixture(t, "abort", nil, ocscript.EnvEchoPrompts+"=1")
	c := newKoeWireWatch(t, testclient.ConnectKoeWire(t, f.dialLocal(t), true))
	id := f.createProviderSession(t, c, koewire.AgentProviderOpencode, fakeprovider.Model)
	c.send(t, id, "K1", "[slow] Write a long story.")
	c.sessionIs(t, id, "the session working", func(s koewire.Session) bool { return s.Activity == koewire.SessionActivityWorking })
	f.cancelAndCheck(t, c, id)

	// Unrecorded prompts in echo mode report delivery and success.
	c.send(t, id, "K2", "pong")
	c.userItem(t, id, "K2", koewire.ChatUserDeliveryDelivered)
	c.sessionIs(t, id, "the next turn finished", func(s koewire.Session) bool { return s.AwaitingReplySince != nil })
	c.idle(t, id)
}
