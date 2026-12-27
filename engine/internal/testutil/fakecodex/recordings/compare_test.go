// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"testing"

	"koecode.ai/engine/internal/testutil/recfile"
)

// Every recording compares with itself; threads compare each in its
// order, and the accepted notifications are left out; a change of what
// Codex says, or of a thread's order, differs.
func TestCompare(t *testing.T) {
	for _, name := range Names() {
		raw, err := files.ReadFile(name + Ext)
		if err != nil {
			t.Fatal(err)
		}
		var same, differ []recfile.Change
		switch name {
		case "subagent":
			same = []recfile.Change{{Name: "threads interleaved", Edit: recfile.SwapLines(`"method":"warning","params":{"threadId":"{{uuid:4}}"`, `"method":"item/completed","params":{"item":{"type":"subAgentActivity","model":"scripted","reasoningEffort":null,"id":"call_1_0","kind":"started"`)}}
			differ = []recfile.Change{{Name: "a thread's order", Edit: recfile.SwapLines(`"method":"turn/started","params":{"threadId":"{{uuid:4}}"`, `"method":"turn/completed","params":{"threadId":"{{uuid:4}}"`)}}
		case "text":
			same = []recfile.Change{{Name: "no MCP startup status", Edit: recfile.DropLine(`"mcpServer/startupStatus/updated"`)}}
			differ = []recfile.Change{{Name: "another answer", Edit: recfile.Replace(`Hello from`, `Goodbye from`)}}
		case "command_edit":
			same = []recfile.Change{{Name: "no turn diff", Edit: recfile.DropLine(`"turn/diff/updated"`)}}
		}
		t.Run(name, func(t *testing.T) { recfile.CheckCompare(t, Canonical, raw, same, differ) })
	}
}
