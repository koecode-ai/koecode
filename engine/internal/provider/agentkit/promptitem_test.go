// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The protocol agents (Codex, OpenCode, ACP) name a prompt the engine
// sent by the provider's id of it: PromptItem gives that id for the
// client's message id, and a history read after a restart (a record that
// no longer pairs it) names the user item by it.
func TestPromptItemNamesTheHistoryAfterRestart(t *testing.T) {
	prompts := &PromptIDs{}
	s := NewServerSession(provider.SessionConfig{SessionID: "S"}, nil, prompts)
	if got := s.PromptItem("m1"); got != "" {
		t.Fatalf("an empty record knows %q", got)
	}
	prompts.Put("prov-1", "m1")
	prompts.Put("prov-2", "")
	if got := s.PromptItem("m1"); got != "prov-1" {
		t.Fatalf("PromptItem(m1) = %q, want prov-1", got)
	}
	if got := s.PromptItem(""); got != "" {
		t.Fatalf("PromptItem(\"\") = %q", got)
	}

	read := func(promptID func(string) (string, bool)) []koewire.ChatItem {
		h := NewHistory("S", promptID)
		h.User("prov-1", "prov-1", 1, "revisa los tests")
		return h.Items()
	}
	if items := read((&PromptIDs{}).Get); len(items) != 1 || items[0].ID != "prov-1" || items[0].Kind != koewire.ChatItemKindUser {
		t.Fatalf("history after a restart %+v", items)
	}
	if items := read(prompts.Get); len(items) != 1 || items[0].ID != "m1" {
		t.Fatalf("history while paired %+v", items)
	}
}
