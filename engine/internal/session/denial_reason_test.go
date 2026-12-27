// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestDenialReason: a denial of the agent's auto mode keeps its reason,
// verbatim, on the tool item: in the item the clients get live, in
// RecentChat and in its KoeWire form. A subagent's denial too, and Koe's own
// session's. A denial with no reason has no field. Another report of a
// denial already shown (an agent may report one block by two signals)
// stays one denial, and a reason it brings is kept.
func TestDenialReason(t *testing.T) {
	const reason = "[Destructive or Unwanted Actions]"
	for _, koe := range []bool{false, true} {
		f := newAwaitingFixture(t, koe)
		sub := f.m.Subscribe(session.SubscribeOptions{SessionID: f.id})
		live := map[string]koewire.ChatItem{}
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				ev, err := sub.Next(context.Background())
				if err != nil {
					return
				}
				if up, ok := ev.Frame.(*koewire.ChatUpsert); ok && up.Item.Tool != nil {
					live[up.Item.Tool.ToolUseID] = up.Item
				}
			}
		}()

		f.emit(provider.Event{Kind: provider.EvProcessingStarted})
		deploy := json.RawMessage(`{"command":"./deploy.sh production","description":"Deploy"}`)
		f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Bash", ToolUseID: "tu_main", Input: deploy})
		f.emit(provider.Event{Kind: provider.EvPermissionDenied, Tool: "Bash", ToolUseID: "tu_main", Input: deploy, Reason: reason})
		// A subagent's call, denied before it started.
		f.emit(provider.Event{Kind: provider.EvPermissionDenied, Tool: "Bash", ToolUseID: "tu_sub", SubagentID: "ag1", Input: deploy, Reason: reason})
		// No reason given; then a second report of it that brings one.
		f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Bash", ToolUseID: "tu_none", Input: deploy})
		f.emit(provider.Event{Kind: provider.EvPermissionDenied, Tool: "Bash", ToolUseID: "tu_none", Input: deploy})
		f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Bash", ToolUseID: "tu_late", Input: deploy})
		f.emit(provider.Event{Kind: provider.EvPermissionDenied, Tool: "Bash", ToolUseID: "tu_late", Input: deploy})
		f.emit(provider.Event{Kind: provider.EvPermissionDenied, Tool: "Bash", ToolUseID: "tu_late", Input: deploy, Reason: "later reason"})
		// A call that ran: no reason field.
		f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Read", ToolUseID: "tu_ok"})
		f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "Read", ToolUseID: "tu_ok", Success: true})

		want := map[string]struct {
			state  koewire.ChatToolState
			reason string
		}{
			"tu_main": {koewire.ChatToolStateDenied, reason},
			"tu_sub":  {koewire.ChatToolStateDenied, reason},
			"tu_none": {koewire.ChatToolStateDenied, ""},
			"tu_late": {koewire.ChatToolStateDenied, "later reason"},
			"tu_ok":   {koewire.ChatToolStateSucceeded, ""},
		}
		check := func(items map[string]koewire.ChatItem) bool {
			for id, w := range want {
				it, ok := items[id]
				if !ok || it.Tool.State != w.state || reasonOf(it.Tool) != w.reason {
					return false
				}
				if w.reason == "" && it.Tool.DenialReason != nil {
					return false
				}
			}
			return true
		}
		recent := func() map[string]koewire.ChatItem {
			out := map[string]koewire.ChatItem{}
			for _, it := range f.m.RecentChat(f.id) {
				if it.Tool != nil {
					out[it.Tool.ToolUseID] = it
				}
			}
			return out
		}
		testutil.Eventually(t, "the reasons in RecentChat", 10*time.Second, func() bool { return check(recent()) })
		sub.Close()
		<-done
		if !check(live) {
			t.Errorf("koe=%v: live items %+v", koe, toolsOf(live))
		}

		// The KoeWire form: the reason is the additive denial_reason, absent
		// when there is none.
		items := recent()
		for _, id := range []string{"tu_main", "tu_none"} {
			b, err := koewire.EncodeJSON(koewire.NewFrame(&koewire.ChatUpsert{Item: items[id]}))
			if err != nil {
				t.Fatal(err)
			}
			var frame struct {
				Item struct {
					Tool map[string]any `json:"tool"`
				} `json:"item"`
			}
			if err := json.Unmarshal(b, &frame); err != nil {
				t.Fatal(err)
			}
			got, has := frame.Item.Tool["denial_reason"]
			if id == "tu_main" && got != reason {
				t.Errorf("koe=%v: KoeWire %s denial_reason = %v in %s", koe, id, got, b)
			}
			if id == "tu_none" && has {
				t.Errorf("koe=%v: KoeWire %s has denial_reason %v", koe, id, got)
			}
		}
	}
}

func toolsOf(items map[string]koewire.ChatItem) map[string]koewire.ChatTool {
	out := map[string]koewire.ChatTool{}
	for id, it := range items {
		out[id] = *it.Tool
	}
	return out
}

func reasonOf(t *koewire.ChatTool) string {
	if t.DenialReason == nil {
		return ""
	}
	return *t.DenialReason
}
