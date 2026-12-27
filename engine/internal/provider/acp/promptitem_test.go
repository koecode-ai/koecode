// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"testing"

	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/wire/koewire"
)

// An ACP replay names a prompt by its key (prompt.go puts it): after a
// restart the history's user item has that key, the one PromptItem gave
// the mark of a delivery on Koe's behalf.
func TestHistoryNamesSentPromptByItsKey(t *testing.T) {
	for _, tc := range []struct {
		name   string
		record *agentkit.PromptIDs
		want   string
	}{
		{"restarted", &agentkit.PromptIDs{}, "key-1"},
		{"paired", func() *agentkit.PromptIDs { p := &agentkit.PromptIDs{}; p.Put("key-1", "m1"); return p }(), "m1"},
	} {
		r := &historyReader{session: "S", h: agentkit.NewHistory("S", tc.record.Get)}
		r.prompt("key-1", "revisa los tests")
		if items := r.h.Items(); len(items) != 1 || items[0].ID != tc.want || items[0].Kind != koewire.ChatItemKindUser {
			t.Fatalf("%s: history %+v, want %s", tc.name, items, tc.want)
		}
	}
}
