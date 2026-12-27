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
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// TestApprovalMark: the requests the engine answered on its own (the
// provider reports them only as the mark of the tool call) give no
// permission item, and their tool items carry the mark, set on the start
// and kept when the end comes without it. A request the person answers on
// a card is the permission item every client knows, with its outcome, and
// its tool call has no mark.
func TestApprovalMark(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	// Answered by the engine: by the mode or list, and by an earlier
	// «always»; the second one is marked on its end only.
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Bash", ToolUseID: "tu_auto", Approval: provider.ApprovalAuto})
	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "Bash", ToolUseID: "tu_auto", Success: true})
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "mcp__koecode__start_process", ToolUseID: "tu_always"})
	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "mcp__koecode__start_process", ToolUseID: "tu_always", Success: true, Approval: provider.ApprovalAlways})
	// A tool call that needed no permission.
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Read", ToolUseID: "tu_read"})
	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "Read", ToolUseID: "tu_read", Success: true})
	// Asked on a card.
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Bash", ToolUseID: "tu_asked", Permission: texts.PermissionRun("git push"), AllowAlways: true})
	testutil.Eventually(t, "the card", 10*time.Second, func() bool {
		s, _ := f.m.Session(f.id)
		return s.PendingPermission != nil
	})
	ctx := testutil.Context(t, 10*time.Second)
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, ""), provider.PermissionAnswer{Granted: true}); err != nil {
		t.Fatal(err)
	}
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Bash", ToolUseID: "tu_asked"})
	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "Bash", ToolUseID: "tu_asked", Success: true})

	var page session.ChatPage
	testutil.Eventually(t, "the asked call finished", 10*time.Second, func() bool {
		var err error
		page, err = f.m.ChatHistory(context.Background(), f.id, "", "", 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range page.Items {
			if it.Tool != nil && it.Tool.ToolUseID == "tu_asked" && it.Tool.State == koewire.ChatToolStateSucceeded {
				return true
			}
		}
		return false
	})
	perms := map[string]string{}
	marks := map[string]string{}
	for _, it := range page.Items {
		if p := it.Permission; p != nil {
			o := ""
			if p.Outcome != nil {
				o = string(*p.Outcome)
			}
			perms[it.ID] = o
		}
		if tl := it.Tool; tl != nil {
			m := ""
			if tl.Approval != nil {
				m = string(*tl.Approval)
			}
			marks[tl.ToolUseID] = m
		}
	}
	if len(perms) != 1 || perms["perm-tu_asked"] != string(koewire.ChatPermissionOutcomeAllowed) {
		t.Errorf("permission items %v, want only the asked one, allowed", perms)
	}
	want := map[string]string{"tu_auto": "auto", "tu_always": "always", "tu_read": "", "tu_asked": ""}
	for id, m := range want {
		if got, ok := marks[id]; !ok || got != m {
			t.Errorf("tool %s: mark %q (found %v), want %q", id, got, ok, m)
		}
	}
}
