// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"testing"

	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/wire/koewire"
)

// Codex keeps the id the engine sent a prompt with (clientId): after a
// restart the history names the user item by it, the key PromptItem gave
// the mark of a delivery on Koe's behalf; a prompt typed in the agent
// keeps Codex's item id.
func TestHistoryNamesSentPromptByItsKey(t *testing.T) {
	rel := func(p string) string { return p }
	entries := []protocol.ThreadItemEntry{
		entry(t, 1, `{"type":"userMessage","id":"item-1","clientId":"prov-1","content":[{"type":"text","text":"revisa los tests","text_elements":[]}]}`),
		entry(t, 2, `{"type":"userMessage","id":"item-2","content":[{"type":"text","text":"hola","text_elements":[]}]}`),
	}
	items := historyItems(entries, "S", rel, (&agentkit.PromptIDs{}).Get)
	if len(items) != 2 || items[0].ID != "prov-1" || items[0].Kind != koewire.ChatItemKindUser || items[1].ID != "item-2" {
		t.Fatalf("history after a restart %+v", items)
	}
	paired := &agentkit.PromptIDs{}
	paired.Put("prov-1", "m1")
	if got := paired.Key("m1"); got != "prov-1" {
		t.Fatalf("Key(m1) = %q", got)
	}
	if items := historyItems(entries, "S", rel, paired.Get); items[0].ID != "m1" {
		t.Fatalf("history while paired %+v", items)
	}
}
