// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"encoding/json"
	"testing"
)

// The agents name the koecode server's tools in their own ways (the
// recordings of fakeacp); a card that names another tool, or gives no
// arguments, is not about the call.
func TestAlwaysAskedCall(t *testing.T) {
	const deleteTool = "mcp__koecode__delete_session"
	for _, c := range []struct {
		name, input string
		ok          bool
	}{
		{deleteTool, `{"session":"a"}`, true},
		{"koecode_delete_session", `{"session":"a"}`, true},
		{"koecode__delete_session", `{"variant":"UseTool","tool_name":"koecode__delete_session","tool_input":{"session":"a"}}`, true},
		{"koecode-delete_session", `{"session":"a"}`, true},
		{"delete_session (koecode MCP Server)", `{"session":"a"}`, true},
		{"delete_session (koecode MCP Server)", ``, false},
		{deleteTool, `null`, false},
		{"delete_session", `{"session":"a"}`, false},
		{"mcp__other__delete_session", `{"session":"a"}`, false},
		{"Read koecode-delete_session", `{"session":"a"}`, false},
		{"mcp__koecode__stop_session", `{"session":"a"}`, false},
	} {
		tool, args, ok := alwaysAskedCall(c.name, json.RawMessage(c.input), false)
		if ok != c.ok || ok && (tool != deleteTool || !sameArguments(args, map[string]any{"session": "a"})) {
			t.Errorf("%s %s: %q %v %v", c.name, c.input, tool, args, ok)
		}
	}
	if sameArguments(map[string]any{"a": "1"}, map[string]any{"a": 1}) || !sameArguments(map[string]any{"a": int64(1)}, map[string]any{"a": 1.0}) {
		t.Error("arguments are not compared as JSON values")
	}
}
