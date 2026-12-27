// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

func askingFixture(t *testing.T) *chatFixture {
	t.Helper()
	f := newChatFixture(t, nil)
	f.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, f.m, f.id, session.StateReady)
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "M0", Text: "borra build"})
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, ToolUseID: "T1", Tool: "Bash"})
	waitState(t, f.m, f.id, session.StateAwaitingPermission)
	return f
}

// A message its provider holds while a permission is open, withdrawn by the
// user's cancel, shows discarded: the user asked for it, so the session is
// not blocked as with one that could not be typed.
func TestHeldPromptWithdrawnByACancel(t *testing.T) {
	f := askingFixture(t)
	if err := f.m.SendPrompt(context.Background(), f.id, session.Prompt{Text: "uno", MessageID: "C1"}); err != nil {
		t.Fatal(err)
	}
	if st := f.m.StateOf(f.id); st != session.StateAwaitingPermission {
		t.Fatalf("state %s with the permission open", st)
	}
	f.emit(provider.Event{Kind: provider.EvPromptFailed, Text: "uno", MessageID: "C1", Message: "cancel", TurnOpened: true, Stopped: true})
	testutil.Eventually(t, "the message shown discarded", 5*time.Second, func() bool {
		for _, it := range f.page(t, "", "", 0).Items {
			if it.ID == "C1" && it.User != nil && it.User.Delivery == koewire.ChatUserDeliveryDiscarded {
				return true
			}
		}
		return false
	})
	if s, _ := f.m.Session(f.id); blockedFor(s, koewire.SessionBlockReasonMessageNotDelivered) {
		t.Fatalf("blocked: %+v", s.WaitingFor)
	}
	if st := f.m.StateOf(f.id); st != session.StateAwaitingPermission {
		t.Fatalf("state %s: the withdrawn message closed the permission or the turn", st)
	}
	if n := f.m.Provenance().Len(f.id); n != 0 {
		t.Fatalf("%d prompts still recorded", n)
	}
}

// A message sent with a permission open is still known as the user's when
// the agent takes it, however long the answer took.
func TestHeldPromptIsKnownHoweverLate(t *testing.T) {
	f := askingFixture(t)
	if err := f.m.SendPrompt(context.Background(), f.id, session.Prompt{Text: "uno", MessageID: "C1"}); err != nil {
		t.Fatal(err)
	}
	f.m.Provenance().SetClock(func() time.Time { return time.Now().Add(48 * time.Hour) })
	if e, ok := f.m.Provenance().Consume(f.id, "uno"); !ok || e.MessageID != "C1" {
		t.Fatalf("record %+v, %v", e, ok)
	}
}

// The /clear of session.clear held for a permission that then could not be
// typed: the turn's end leaves the session idle, not waiting for a new
// conversation.
func TestHeldClearNotTyped(t *testing.T) {
	f := askingFixture(t)
	if err := f.m.Clear(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvPromptFailed, Text: provider.ClearCommand, Message: "the terminal went away"})
	f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "T1", Resolution: provider.PermissionGranted})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	waitState(t, f.m, f.id, session.StateReady)
}
