// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// permissionCard is the last chat.upsert of the request card id among
// evs, nil when there is none.
func permissionCard(evs []session.Event, id string) *koewire.ChatPermission {
	var card *koewire.ChatPermission
	for _, ev := range evs {
		if u, ok := ev.Frame.(*koewire.ChatUpsert); ok && u.Item.ID == "perm-"+id && u.Item.Permission != nil {
			card = u.Item.Permission
		}
	}
	return card
}

// A request may close without the engine's answer and without a known outcome
// (Codex's serverRequest/resolved after an answer in Codex's terminal, Claude
// Code's turn end). It shows the card closed, not denied, and ends the turn
// finished; a known denial still ends it denied.
func TestResolvedWithNoKnownOutcomeIsNoDenial(t *testing.T) {
	for _, c := range []struct {
		name       string
		resolution provider.PermissionOutcome
		card       koewire.ChatPermissionOutcome
		turn       koewire.TurnOutcome
	}{
		{"closed", provider.PermissionClosed, koewire.ChatPermissionOutcomeClosed, koewire.TurnOutcomeFinished},
		{"denied", provider.PermissionDenied, koewire.ChatPermissionOutcomeDenied, koewire.TurnOutcomeDenied},
		{"granted", provider.PermissionGranted, koewire.ChatPermissionOutcomeAllowed, koewire.TurnOutcomeFinished},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newGateFixture(t, false, true)
			ctx := context.Background()
			sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
			defer sub.Close()
			if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "curl x", MessageID: "A"}); err != nil {
				t.Fatal(err)
			}
			f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "A", Text: "curl x"})
			f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "commandExecution", ToolUseID: "c1/n:5", ToolCallID: "c1"})
			f.wait(t, session.HoldAwaiting)
			f.emit(provider.Event{Kind: provider.EvPermissionResolved, ToolUseID: "c1/n:5", Resolution: c.resolution})
			f.emit(provider.Event{Kind: provider.EvProcessingFinished})
			bt := nextTurn(t, sub)
			bt.check(t, c.name, []string{"A"}, koewire.TurnOriginUser, c.turn)
			card := permissionCard(bt.before, "c1/n:5")
			if card == nil || card.Outcome == nil || *card.Outcome != c.card {
				t.Fatalf("card %+v, want outcome %s", card, c.card)
			}
			if card.ToolUseID == nil || *card.ToolUseID != "c1" {
				t.Fatalf("card %+v, want the tool call c1", card)
			}
		})
	}
}

// The session's side of a background subagent's request: a request open
// when the main thread's turn ends stays the session's open request, and the
// turn ends finished. The user can still answer it.
func TestBackgroundSubagentsRequestOutlivesTheMainTurn(t *testing.T) {
	f := newGateFixture(t, false, true)
	ctx := context.Background()
	sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
	defer sub.Close()
	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "explore", MessageID: "A"}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "A", Text: "explore"})
	f.emit(provider.Event{Kind: provider.EvSubagentStarted, SubagentID: "sa", Source: "Explore"})
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Bash", ToolUseID: "toolu_sub", ToolCallID: "toolu_sub", SubagentID: "sa"})
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	nextTurn(t, sub).check(t, "main turn", []string{"A"}, koewire.TurnOriginUser, koewire.TurnOutcomeFinished)
	open, ok := f.m.OpenRequests(f.id)
	if !ok || !slices.Equal(open.Permissions, []string{f.m.RequestID(f.id, "toolu_sub")}) {
		t.Fatalf("open requests after the main turn %+v, want toolu_sub", open)
	}
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, "toolu_sub"), provider.PermissionAnswer{Granted: true}); err != nil {
		t.Fatalf("answer to the subagent's request: %v", err)
	}
}

// The session's side of one id per permission request: two requests of
// one tool call have two ids (the providers' request ids), each with its own card that
// names the call. Once the first is answered and the second is open, an
// answer naming the first is refused (another client's late answer), the
// second stays open, and the first card keeps its outcome.
func TestTwoRequestsOfOneToolCall(t *testing.T) {
	f := newGateFixture(t, false, true)
	ctx := context.Background()
	sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
	defer sub.Close()
	if err := f.m.SendPrompt(ctx, f.id, session.Prompt{Text: "edit outside", MessageID: "A"}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvPromptSubmitted, MessageID: "A", Text: "edit outside"})
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "external_directory", ToolUseID: "per_1", ToolCallID: "prt_edit"})
	f.wait(t, session.HoldAwaiting)
	first := f.m.RequestID(f.id, "per_1")
	if err := f.m.AnswerPermission(ctx, f.id, first, provider.PermissionAnswer{Granted: true}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "edit", ToolUseID: "per_2", ToolCallID: "prt_edit"})
	f.wait(t, session.HoldAwaiting)
	if err := f.m.AnswerPermission(ctx, f.id, first, provider.PermissionAnswer{}); !errors.Is(err, session.ErrNoPendingQuery) {
		t.Fatalf("late answer to per_1 with per_2 open: %v, want ErrNoPendingQuery", err)
	}
	open, ok := f.m.OpenRequests(f.id)
	if !ok || !slices.Equal(open.Permissions, []string{f.m.RequestID(f.id, "per_2")}) {
		t.Fatalf("open requests %+v, want per_2", open)
	}
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, "per_2"), provider.PermissionAnswer{}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvProcessingFinished})
	bt := nextTurn(t, sub)
	bt.check(t, "two requests", []string{"A"}, koewire.TurnOriginUser, koewire.TurnOutcomeDenied)
	for id, want := range map[string]koewire.ChatPermissionOutcome{"per_1": koewire.ChatPermissionOutcomeAllowed, "per_2": koewire.ChatPermissionOutcomeDenied} {
		card := permissionCard(bt.before, id)
		if card == nil || card.Outcome == nil || *card.Outcome != want || card.ToolUseID == nil || *card.ToolUseID != "prt_edit" {
			t.Fatalf("card %s %+v, want outcome %s about prt_edit", id, card, want)
		}
	}
}
