// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"testing"

	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/wire/koewire"
)

// OpenCode names a user message by the id the engine gave it when sending
// (control.go puts msgID): after a restart the history's user item has
// that id, the key PromptItem gave the mark of a delivery on Koe's behalf.
func TestHistoryNamesSentPromptByItsKey(t *testing.T) {
	m := apiMessage{ID: "msg_koe", Type: messageUser, Text: "revisa los tests"}
	h := agentkit.NewHistory("S", (&agentkit.PromptIDs{}).Get)
	appendHistory(h, m)
	if items := h.Items(); len(items) != 1 || items[0].ID != "msg_koe" || items[0].Kind != koewire.ChatItemKindUser {
		t.Fatalf("history after a restart %+v", items)
	}
	paired := &agentkit.PromptIDs{}
	paired.Put("msg_koe", "m1")
	h = agentkit.NewHistory("S", paired.Get)
	appendHistory(h, m)
	if items := h.Items(); len(items) != 1 || items[0].ID != "m1" {
		t.Fatalf("history while paired %+v", items)
	}
}
