// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"testing"

	"koecode.ai/engine/internal/testutil/recfile"
)

// Every recording compares with itself; the work an agent does in
// parallel compares as a set, and Copilot's rubber-duck as accepted; a
// change of what the agent says, or of its parallel work, differs.
func TestCompare(t *testing.T) {
	for _, name := range Names() {
		raw, err := files.ReadFile(name + Ext)
		if err != nil {
			t.Fatal(err)
		}
		var same, differ []recfile.Change
		switch name {
		case "copilot_text":
			same = []recfile.Change{{Name: "rubber-duck", Edit: recfile.Replace(`"availableCommands":[{"name":"add-dir"`, `"availableCommands":[{"name":"rubber-duck","description":"Ask a rubber duck"},{"name":"add-dir"`)}}
		case "grok_text":
			same = []recfile.Change{{Name: "MCP before the prompt", Edit: recfile.SwapLines(`"method":"session/prompt"`, `"_x.ai/mcp/init_progress"`)}}
			differ = []recfile.Change{
				{Name: "no MCP status", Edit: recfile.DropLine(`"_x.ai/mcp/server_status"`)},
				{Name: "the prompt after the answer", Edit: recfile.SwapLines(`"method":"session/prompt"`, `"sessionUpdate":"agent_message_chunk"`)},
			}
		case "gemini_text":
			differ = []recfile.Change{{Name: "another answer", Edit: recfile.Replace(`"text":"Hello from `, `"text":"Goodbye from `)}}
		}
		t.Run(name, func(t *testing.T) { recfile.CheckCompare(t, Canonical, raw, same, differ) })
	}
}
