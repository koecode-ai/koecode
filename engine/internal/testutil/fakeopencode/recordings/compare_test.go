// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"testing"

	"koecode.ai/engine/internal/testutil/recfile"
)

// Every recording compares with itself; requests and events compare each
// in their order, and the accepted events are left out; a change of what
// OpenCode says differs.
func TestCompare(t *testing.T) {
	for _, name := range Names() {
		raw, err := files.ReadFile(name + Ext)
		if err != nil {
			t.Fatal(err)
		}
		var same, differ []recfile.Change
		if name == "text" {
			same = []recfile.Change{
				{Name: "an event before a request", Edit: recfile.SwapLines(`"type":"project.updated"`, `"path":"/api/session/{{session}}/form"`)},
				{Name: "no provider.updated", Edit: recfile.DropLine(`"type":"provider.updated"`)},
			}
			differ = []recfile.Change{
				{Name: "another answer", Edit: recfile.Replace(`Hello from`, `Goodbye from`)},
				{Name: "the events' order", Edit: recfile.SwapLines(`"type":"session.created"`, `"type":"session.renamed"`)},
			}
		}
		t.Run(name, func(t *testing.T) { recfile.CheckCompare(t, Canonical, raw, same, differ) })
	}
}
