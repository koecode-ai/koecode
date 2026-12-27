// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"testing"

	"koecode.ai/engine/internal/testutil/recfile"
)

// Every recording compares with itself; its streams compare each in its
// order; a change of what the CLI says, or of a stream's order, differs.
func TestCompare(t *testing.T) {
	for _, name := range Names() {
		raw, err := files.ReadFile(name + Ext)
		if err != nil {
			t.Fatal(err)
		}
		var same, differ []recfile.Change
		if name == "text" {
			same = []recfile.Change{{Name: "streams interleaved", Edit: recfile.SwapLines(`"report":"state=working`, `"hook":"UserPromptSubmit"`)}}
			differ = []recfile.Change{
				{Name: "another answer", Edit: recfile.Replace(`This answer streams in pieces.`, `This answer comes whole.`)},
				{Name: "a stream's order", Edit: recfile.SwapLines(`"hook":"SessionStart"`, `"hook":"UserPromptSubmit"`)},
			}
		}
		t.Run(name, func(t *testing.T) { recfile.CheckCompare(t, Canonical, raw, same, differ) })
	}
}
