// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// waitHolding waits until session id's holding_peer_message is want.
func waitHolding(t *testing.T, m *session.Manager, id string, want bool) {
	t.Helper()
	testutil.Eventually(t, "holding_peer_message", 5*time.Second, func() bool {
		s, err := state(m, id)
		return err == nil && s.HoldingPeerMessage == want
	})
}

// A message another session holds for the user's approval shows as
// holding_peer_message until the user writes or types, a turn starts, the
// message is delivered or the agent ends.
func TestHoldingPeerMessage(t *testing.T) {
	phone := provenance.Device("iphone-1", "iPhone")
	cases := []struct {
		name string
		end  func(f *awaitingFixture)
	}{
		{"its wait expired", func(f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvPeerMessageHeld})
		}},
		{"the user wrote", func(f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvPromptSubmitted, Text: "hola"})
		}},
		{"a turn the user did not open", func(f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvBackgroundTurnStarted})
		}},
		{"the message was delivered", func(f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvPeerMessage, Text: "listo", PeerKind: koewire.ChatPeerKindSession, Source: "web"})
		}},
		{"the user typed in the terminal", func(f *awaitingFixture) {
			f.m.TerminalInput(f.id, term.SlotAgent, phone, []byte("1"))
		}},
		{"the agent ended", func(f *awaitingFixture) {
			f.emit(provider.Event{Kind: provider.EvEnded})
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newAwaitingFixture(t, false)
			f.emit(provider.Event{Kind: provider.EvPeerMessageHeld, Held: true})
			waitHolding(t, f.m, f.id, true)
			c.end(f)
			waitHolding(t, f.m, f.id, false)
		})
	}

	// The notification of a permission the session shows is not a held
	// message.
	t.Run("a permission is shown", func(t *testing.T) {
		f := newAwaitingFixture(t, false)
		f.emit(provider.Event{Kind: provider.EvProcessingStarted})
		f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Bash", ToolUseID: "tu_1", Permission: texts.PermissionRun("ls")})
		waitState(t, f.m, f.id, session.StateAwaitingPermission)
		f.emit(provider.Event{Kind: provider.EvPeerMessageHeld, Held: true})
		f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Bash", ToolUseID: "tu_1"})
		testutil.Eventually(t, "tool running", 5*time.Second, func() bool {
			s, err := state(f.m, f.id)
			return err == nil && s.CurrentTool != nil
		})
		if s, _ := state(f.m, f.id); s.HoldingPeerMessage {
			t.Fatal("holding_peer_message set while a permission is shown")
		}
	})
}
