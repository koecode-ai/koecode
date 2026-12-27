// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestDecide: the engine answers only a KoeCode tool the list allows by
// its name, by the session's mode and the offered options; every other
// request is a card, in every mode.
func TestDecide(t *testing.T) {
	all := []protocol.PermissionOption{
		{OptionID: "a1", Kind: protocol.PermissionOptionKindAllowOnce},
		{OptionID: "a2", Kind: protocol.PermissionOptionKindAllowAlways},
		{OptionID: "r1", Kind: protocol.PermissionOptionKindRejectOnce},
		{OptionID: "r2", Kind: protocol.PermissionOptionKindRejectAlways},
	}
	always := []protocol.PermissionOption{
		{OptionID: "a2", Kind: protocol.PermissionOptionKindAllowAlways},
		{OptionID: "r2", Kind: protocol.PermissionOptionKindRejectAlways},
	}
	ask := decision{verdict: verdictAsk}
	allow := decision{verdict: verdictAllow, option: "a1", approval: provider.ApprovalAuto}
	modes := append(provider.AllPermissionModes(), "")
	for _, mode := range modes {
		for _, kind := range []protocol.ToolKind{protocol.ToolKindRead, protocol.ToolKindEdit, protocol.ToolKindExecute,
			protocol.ToolKindDelete, protocol.ToolKindFetch, protocol.ToolKindThink, ""} {
			c := permissionCase{mode: mode, kind: kind, paths: []string{"/work/proj/a"}, options: all}
			if got := decide(c); got != ask {
				t.Errorf("mode %q, kind %q: %+v, want a card", mode, kind, got)
			}
		}
	}
	for _, c := range []struct {
		name string
		c    permissionCase
		want decision
	}{
		{"read-only tool in default", permissionCase{mode: koewire.PermissionModeDefault, koecodeTool: "mcp__koecode__list_tasks"}, allow},
		{"read-only tool in plan", permissionCase{mode: koewire.PermissionModePlan, kind: protocol.ToolKindOther, koecodeTool: "mcp__koecode__list_tasks"}, allow},
		{"allowed tool in default", permissionCase{mode: koewire.PermissionModeDefault, koecodeTool: "mcp__koecode__create_task"}, allow},
		{"allowed tool in plan asks", permissionCase{mode: koewire.PermissionModePlan, koecodeTool: "mcp__koecode__create_task"}, ask},
		{"another tool asks", permissionCase{mode: koewire.PermissionModeBypassPermissions, koecodeTool: "mcp__koecode__start_process"}, ask},
		{"knowledge asks", permissionCase{mode: koewire.PermissionModeDefault, koecodeTool: "mcp__koecode__knowledge"}, ask},
		{"delete_session asked in default", permissionCase{mode: koewire.PermissionModeDefault, koecodeTool: "mcp__koecode__delete_session"}, ask},
		{"delete_session asked in bypass", permissionCase{mode: koewire.PermissionModeBypassPermissions, koecodeTool: "mcp__koecode__delete_session"}, ask},
		{"post_decision allowed to Koe", permissionCase{mode: koewire.PermissionModeDefault, koecodeTool: "mcp__koecode__post_decision", orchestrator: true}, allow},
		{"delete_session asked to Koe", permissionCase{mode: koewire.PermissionModeAutoMode, koecodeTool: "mcp__koecode__delete_session", orchestrator: true}, ask},
		{"send_message asked to Koe", permissionCase{mode: koewire.PermissionModeAutoMode, koecodeTool: "mcp__koecode__send_message", orchestrator: true}, ask},
		{"KoeCode tool with no allow_once asks", permissionCase{mode: koewire.PermissionModeDefault, koecodeTool: "mcp__koecode__list_tasks", options: always}, ask},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.c.options == nil {
				c.c.options = all
			}
			if got := decide(c.c); got != c.want {
				t.Errorf("decide = %+v, want %+v", got, c.want)
			}
		})
	}
}

// TestKoeCodeTool: a tool counts as KoeCode's only when its title or name is
// mcp__koecode__<tool>.
func TestKoeCodeTool(t *testing.T) {
	for _, c := range []struct {
		names []string
		want  string
	}{
		{[]string{"mcp__koecode__list_tasks"}, "mcp__koecode__list_tasks"},
		{[]string{"List tasks", "mcp__koecode__list_tasks"}, "mcp__koecode__list_tasks"},
		{[]string{"mcp__koecode__"}, ""},
		{[]string{"mcp__other__list_tasks"}, ""},
		{[]string{"Run mcp__koecode__list_tasks now"}, ""},
		{[]string{"mcp__koecode__list_tasks and more"}, ""},
		{[]string{"", ""}, ""},
	} {
		if got := koecodeTool(c.names...); got != c.want {
			t.Errorf("koecodeTool(%q) = %q, want %q", c.names, got, c.want)
		}
	}
}

// Only a call of kind other or none (an MCP tool's) is taken for a
// KoeCode tool: a command run titled like one is asked as any tool.
func TestKoeCodeCallKind(t *testing.T) {
	const name = "mcp__koecode__list_tasks"
	for kind, want := range map[protocol.ToolKind]string{
		"": name, protocol.ToolKindOther: name,
		protocol.ToolKindExecute: "", protocol.ToolKindEdit: "", protocol.ToolKindRead: "",
	} {
		if got := koecodeCall(kind, name, ""); got != want {
			t.Errorf("koecodeCall(%q) = %q, want %q", kind, got, want)
		}
	}
}

// TestLines: fs/read_text_file's line and limit.
func TestLines(t *testing.T) {
	i := func(v int64) *int64 { return &v }
	const text = "one\ntwo\nthree\nfour"
	for _, c := range []struct {
		line, limit *int64
		want        string
	}{
		{nil, nil, text},
		{i(2), nil, "two\nthree\nfour"},
		{i(2), i(2), "two\nthree\n"},
		{nil, i(1), "one\n"},
		{i(4), i(10), "four"},
		{i(9), nil, ""},
		{i(0), i(0), ""},
	} {
		if got := lines(text, c.line, c.limit); got != c.want {
			t.Errorf("lines(%v, %v) = %q, want %q", c.line, c.limit, got, c.want)
		}
	}
}

// TestOutputLimit: a terminal keeps the end of its output, cut at a
// character boundary, and marks it truncated.
func TestOutputLimit(t *testing.T) {
	o := &output{limit: 5}
	_, _ = o.Write([]byte("ab"))
	if got, tr := o.get(); got != "ab" || tr {
		t.Fatalf("%q %v", got, tr)
	}
	_, _ = o.Write([]byte("cñdé")) // abcñdé: 8 bytes
	if got, tr := o.get(); got != "ñdé" || !tr {
		t.Fatalf("%q %v", got, tr)
	}
	o = &output{limit: 4}
	_, _ = o.Write([]byte("abcñdé")) // the cut falls inside ñ
	if got, tr := o.get(); got != "dé" || !tr {
		t.Fatalf("%q %v", got, tr)
	}
}
