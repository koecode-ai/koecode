// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// A prompt the engine sent on Koe's behalf: once its transcript line is
// read, PromptItem's key is the line's uuid; after a restart (a record
// that no longer pairs it), the rebuilt history names its user item by
// that same uuid, which the mark of the delivery keeps.
func TestPromptItemNamesTheHistoryAfterRestart(t *testing.T) {
	var p promptIDs
	if got := p.key("m1"); got != "" {
		t.Fatalf("an empty record knows %q", got)
	}
	p.submitted("S", "revisa los tests", "m1")
	p.written("S", "revisa los tests", "uuid-koe")
	if got := p.key("m1"); got != "uuid-koe" {
		t.Fatalf("key(m1) = %q, want uuid-koe", got)
	}
	if got := p.key("other"); got != "" {
		t.Fatalf("key(other) = %q", got)
	}

	path := filepath.Join(t.TempDir(), "t.jsonl")
	line := jl(t, userLine("revisa los tests", "uuid", "uuid-koe")) + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	var restarted promptIDs
	items := LoadHistory(path, "S", "", 50, TailWindowBytes, restarted.get)
	if len(items) != 1 || items[0].Kind != koewire.ChatItemKindUser || items[0].ID != "uuid-koe" {
		t.Fatalf("history after a restart %+v", items)
	}
	// While still paired, the live chat's id: the mark's message id.
	items = LoadHistory(path, "S", "", 50, TailWindowBytes, p.get)
	if len(items) != 1 || items[0].ID != "m1" {
		t.Fatalf("history while paired %+v", items)
	}
}
