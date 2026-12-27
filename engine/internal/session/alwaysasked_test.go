// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// TestAlwaysAskedToolsHaveNoAlways: whatever the provider offers, a tool
// the session's role is asked about every time (provider.AlwaysAskedTools,
// named as Claude Code, Codex and ACP name it or as OpenCode does) is shown
// without «always», and an «always» answered anyway reaches the agent as
// once. Any other tool keeps both. Koe's list is Koe's alone: the MCP
// server writes ask Koe every time and not another session.
func TestAlwaysAskedToolsHaveNoAlways(t *testing.T) {
	for _, c := range []struct {
		name         string
		orchestrator bool
		tool         string
		asked        bool
	}{
		{"Koe define_mcp_server", true, "mcp__koecode__define_mcp_server", true},
		{"Koe remove_mcp_server, OpenCode's name", true, "koecode_remove_mcp_server", true},
		{"Koe set_mcp_server_enabled", true, "mcp__koecode__set_mcp_server_enabled", true},
		{"Koe define_global_mcp_server", true, "mcp__koecode__define_global_mcp_server", true},
		{"Koe remove_global_mcp_server, OpenCode's name", true, "koecode_remove_global_mcp_server", true},
		{"Koe Bash", true, "Bash", false},
		{"session delete_session", false, "mcp__koecode__delete_session", true},
		{"session define_mcp_server", false, "mcp__koecode__define_mcp_server", false},
		{"session another server's tool", false, "mcp__other__delete_session", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newAwaitingFixture(t, c.orchestrator)
			f.emit(provider.Event{Kind: provider.EvProcessingStarted})
			f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: c.tool, ToolUseID: "tu_1",
				Permission: texts.PermissionMessage(c.tool), AllowAlways: true})
			testutil.Eventually(t, "the card", 10*time.Second, func() bool {
				s, _ := f.m.Session(f.id)
				return s.PendingPermission != nil
			})
			s, _ := f.m.Session(f.id)
			if s.PendingPermission.AllowAlways == c.asked {
				t.Errorf("allow_always %v, want %v", s.PendingPermission.AllowAlways, !c.asked)
			}
			ctx := testutil.Context(t, 10*time.Second)
			if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, ""), provider.PermissionAnswer{Granted: true, Always: true}); err != nil {
				t.Fatal(err)
			}
			stub := f.p.session(f.id)
			stub.mu.Lock()
			answers := append([]provider.PermissionAnswer(nil), stub.answers...)
			stub.mu.Unlock()
			if len(answers) != 1 || !answers[0].Granted || answers[0].Always == c.asked {
				t.Errorf("the agent got %+v, want granted with always %v", answers, !c.asked)
			}
		})
	}
}
