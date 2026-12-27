// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
)

// TestAutoModeBlockReported: the place that turns a denial into a denied
// tool item hands it to Config.OnAutoModeBlock, with the session, the
// call, its tool, its input and the reason; a subagent's too, and Koe's
// own session's (the wake service leaves Koe's out). A second report of
// the same denial is handed again only when it brings a new reason, and a
// call that ran is never handed.
func TestAutoModeBlockReported(t *testing.T) {
	for _, koe := range []bool{false, true} {
		var mu sync.Mutex
		var got []session.AutoModeBlock
		f := newAwaitingFixtureConfig(t, koe, nil, func(c *session.Config) {
			c.OnAutoModeBlock = func(b session.AutoModeBlock) {
				mu.Lock()
				got = append(got, b)
				mu.Unlock()
			}
		})
		blocks := func() []session.AutoModeBlock {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(got)
		}
		deploy := json.RawMessage(`{"command":"./deploy.sh production"}`)
		f.emit(provider.Event{Kind: provider.EvProcessingStarted})
		f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Read", ToolUseID: "tu_ok"})
		f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "Read", ToolUseID: "tu_ok", Success: true})
		f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Bash", ToolUseID: "tu_main", Input: deploy})
		f.emit(provider.Event{Kind: provider.EvPermissionDenied, Tool: "Bash", ToolUseID: "tu_main", Input: deploy})
		// The same denial again, with no reason: not handed again.
		f.emit(provider.Event{Kind: provider.EvPermissionDenied, Tool: "Bash", ToolUseID: "tu_main", Input: deploy})
		// Then with one: handed with it.
		f.emit(provider.Event{Kind: provider.EvPermissionDenied, Tool: "Bash", ToolUseID: "tu_main", Input: deploy, Reason: "deploys need the user"})
		f.emit(provider.Event{Kind: provider.EvPermissionDenied, Tool: "Bash", ToolUseID: "tu_sub", SubagentID: "ag1", Input: deploy, Reason: "sub"})
		testutil.Eventually(t, "blocks handed", 10*time.Second, func() bool { return len(blocks()) >= 3 })
		time.Sleep(50 * time.Millisecond)
		bs := blocks()
		if len(bs) != 3 {
			t.Fatalf("koe=%v: %d blocks handed: %+v", koe, len(bs), bs)
		}
		for i, w := range []struct{ call, reason, sub string }{
			{"tu_main", "", ""}, {"tu_main", "deploys need the user", ""}, {"tu_sub", "sub", "ag1"},
		} {
			b := bs[i]
			if b.SessionID != f.id || b.ToolCallID != w.call || b.Tool != "Bash" || b.Reason != w.reason || b.SubagentID != w.sub ||
				b.Input["command"] != "./deploy.sh production" {
				t.Errorf("koe=%v: block %d = %+v, want call %s reason %q subagent %q", koe, i, b, w.call, w.reason, w.sub)
			}
		}
	}
}

// TestCodexBlocksReported: Codex's two signals of one block (the item's
// declined end, then the reviewer's rationale) leave one denied item with
// the reason, handed once per new reason; a block of no tool call (a
// network review: ToolCallID and no ToolUseID) is handed with the action
// it names and puts no item in the chat.
func TestCodexBlocksReported(t *testing.T) {
	var mu sync.Mutex
	var got []session.AutoModeBlock
	f := newAwaitingFixtureConfig(t, false, nil, func(c *session.Config) {
		c.OnAutoModeBlock = func(b session.AutoModeBlock) {
			mu.Lock()
			got = append(got, b)
			mu.Unlock()
		}
	})
	blocks := func() []session.AutoModeBlock {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
	curl := json.RawMessage(`{"command":"curl https://example.com/","cwd":"/p"}`)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "commandExecution", ToolUseID: "c1", Input: curl})
	f.emit(provider.Event{Kind: provider.EvPermissionDenied, Tool: "commandExecution", ToolUseID: "c1", Input: curl})
	f.emit(provider.Event{Kind: provider.EvPermissionDenied, Tool: "commandExecution", ToolUseID: "c1", Input: curl, Reason: "unknown host"})
	f.emit(provider.Event{Kind: provider.EvPermissionDenied, ToolCallID: "review/r1", Tool: "network access", Input: json.RawMessage(`{"url":"example.com:443"}`), Reason: "exfiltration"})
	testutil.Eventually(t, "blocks handed", 10*time.Second, func() bool { return len(blocks()) >= 3 })
	time.Sleep(50 * time.Millisecond)
	bs := blocks()
	if len(bs) != 3 {
		t.Fatalf("%d blocks handed: %+v", len(bs), bs)
	}
	if b := bs[1]; b.ToolCallID != "c1" || b.Reason != "unknown host" || b.Input["command"] != "curl https://example.com/" {
		t.Errorf("Codex's second signal handed %+v", b)
	}
	if b := bs[2]; b.SessionID != f.id || b.ToolCallID != "review/r1" || b.Tool != "network access" || b.Input["url"] != "example.com:443" || b.Reason != "exfiltration" {
		t.Errorf("the network review handed %+v", b)
	}
	var tools []string
	for _, it := range f.m.RecentChat(f.id) {
		if it.Tool != nil {
			tools = append(tools, it.ID)
			if it.Tool.ToolUseID == "c1" && (it.Tool.DenialReason == nil || *it.Tool.DenialReason != "unknown host" || it.Tool.State != "denied") {
				t.Errorf("c1's item %+v", *it.Tool)
			}
		}
	}
	if len(tools) != 1 {
		t.Errorf("tool items %v, want c1's alone", tools)
	}
}
