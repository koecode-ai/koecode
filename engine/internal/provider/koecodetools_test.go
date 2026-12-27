// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"slices"
	"testing"
)

// koecodeTools are the engine's names of the KoeCode tools named.
func koecodeTools(names ...string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = KoeCodeToolPrefix + n
	}
	return out
}

// sameTools reports whether a and b hold the same tools, in any order.
func sameTools(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// The KoeCode tools whose effect reaches beyond Koe's conversation.
var effectNames = []string{
	"send_message", "create_session", "stop_session", "clear_session", "delete_session",
	"delete_project", "answer_step", "answer_question", "pass_question", "record_user_answer", "withdraw_decision",
	"start_plan", "integrate_plan", "supervise_session", "release_session",
	// Koe's tools that write a project's MCP servers and the global ones.
	"define_mcp_server", "remove_mcp_server", "set_mcp_server_enabled", "define_global_mcp_server", "remove_global_mcp_server",
}

// The list every session that is not Koe ran without asking before Koe's
// list lost the tools with effect, as it was.
var sessionNoAskBefore = koecodeTools(
	"open_webview", "list_tasks", "create_task", "update_task", "delete_task",
	"list_sessions", "open_session", "create_session", "stop_session", "clear_session",
	"send_message", "list_recipients",
	// withdraw_message came later: it only takes back the caller's own
	// message still waiting, as freely as send_message sends it.
	"withdraw_message",
	// end_voice_mode came later: it turns voice mode off on the device that
	// last spoke to the session, and asking first would need that voice.
	"end_voice_mode",
	"get_sessions_overview", "get_session_history", "list_projects", "list_plans", "get_plan",
	// plan_status reads, like get_plan, and plan_templates, which reads the
	// templates of plans.
	"plan_status", "plan_templates",
	"list_processes", "get_process_output", "webview_console_logs", "webview_screenshot",
	"get_editor_state", "list_decisions",
	// app_guide only reads, so no agent or mode asks for it.
	"app_guide",
	// list_agents, the agent catalogue, only reads too.
	"list_agents",
	// list_mcp_servers and list_global_mcp_servers read a project's MCP
	// servers and the global ones, values masked; only Koe sees them.
	"list_mcp_servers", "list_global_mcp_servers",
)

// The guide never asks, for Koe or any other session: it is one of
// KoeCodeReadOnlyTools, by its catalogue entry.
func TestAppGuideNeverAsks(t *testing.T) {
	tool := KoeCodeToolPrefix + "app_guide"
	if !slices.Contains(KoeCodeReadOnlyTools, tool) {
		t.Errorf("KoeCodeReadOnlyTools lacks %s: %v", tool, KoeCodeReadOnlyTools)
	}
	for _, orchestrator := range []bool{true, false} {
		if !KoeCodeToolAllowed(tool, orchestrator) {
			t.Errorf("KoeCodeToolAllowed(%s, %v) = false", tool, orchestrator)
		}
	}
}

func TestKoeCodeEffectTools(t *testing.T) {
	if !sameTools(KoeCodeEffectTools, koecodeTools(effectNames...)) {
		t.Errorf("KoeCodeEffectTools = %v", KoeCodeEffectTools)
	}
}

// Koe runs none of the tools with effect without asking, in any agent;
// the rest of the orchestrator's and every session's tools stay allowed.
func TestKoeNoAskToolsLeaveOutTheEffectTools(t *testing.T) {
	koe := KoeCodeNoAskTools(true)
	for _, tool := range KoeCodeEffectTools {
		if slices.Contains(koe, tool) {
			t.Errorf("Koe runs %s without asking", tool)
		}
		if KoeCodeToolAllowed(tool, true) {
			t.Errorf("KoeCodeToolAllowed(%s, orchestrator) = true", tool)
		}
	}
	for _, list := range [][]string{KoeCodeAllowedTools, KoeCodeReadOnlyTools, OrchestratorAllowedTools} {
		for _, tool := range list {
			want := !slices.Contains(KoeCodeEffectTools, tool)
			if got := slices.Contains(koe, tool); got != want {
				t.Errorf("%s in Koe's list: %v, want %v", tool, got, want)
			}
			if got := KoeCodeToolAllowed(tool, true); got != want {
				t.Errorf("KoeCodeToolAllowed(%s, orchestrator) = %v, want %v", tool, got, want)
			}
		}
	}
	if len(koe) != len(slices.Compact(slices.Sorted(slices.Values(koe)))) {
		t.Errorf("Koe's list repeats a tool: %v", koe)
	}
	// The caller's copy: changing it changes nothing.
	koe[0] = "x"
	if KoeCodeNoAskTools(true)[0] == "x" {
		t.Error("KoeCodeNoAskTools returns the shared list")
	}
}

// A session that is not Koe gets the standard list and runs without asking
// only what is in it.
func TestSessionNoAskToolsUnchanged(t *testing.T) {
	if got := KoeCodeNoAskTools(false); !sameTools(got, sessionNoAskBefore) {
		t.Errorf("KoeCodeNoAskTools(false) = %v, want %v", got, sessionNoAskBefore)
	}
	all := slices.Concat(sessionNoAskBefore, OrchestratorAllowedTools, KoeCodeEffectTools, koecodeTools("delete_project", "start_process", "knowledge"))
	for _, tool := range all {
		want := slices.Contains(sessionNoAskBefore, tool)
		if got := KoeCodeToolAllowed(tool, false); got != want {
			t.Errorf("KoeCodeToolAllowed(%s, false) = %v, want %v", tool, got, want)
		}
	}
}
