// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"fmt"
	"testing"

	"koecode.ai/engine/internal/provider/agentkit"
)

// TestPromptIDsPairAndBound: a submitted prompt and its transcript line
// pair by text in either order, and the record keeps only the last
// agentkit.PromptRecordMax pairs.
func TestPromptIDsPairAndBound(t *testing.T) {
	var p promptIDs
	p.submitted("S", "hola", "m1")
	p.written("S", " hola ", "u1")
	p.written("S", "adiós", "u2")
	p.submitted("S", "adiós", "m2")
	if got := p.get("u1"); got != "m1" {
		t.Fatalf("u1 → %q, want m1", got)
	}
	if got := p.get("u2"); got != "m2" {
		t.Fatalf("u2 → %q, want m2", got)
	}
	for i := range agentkit.PromptRecordMax {
		p.absorbed("S", "x", fmt.Sprintf("line-%d", i), fmt.Sprintf("msg-%d", i))
	}
	if got := p.get("u1"); got != "" {
		t.Fatalf("the oldest pair is still kept: %q", got)
	}
	last := agentkit.PromptRecordMax - 1
	if got := p.get(fmt.Sprintf("line-%d", last)); got != fmt.Sprintf("msg-%d", last) {
		t.Fatalf("the newest pair: %q", got)
	}
	var none *promptIDs
	if none.get("u1") != "" {
		t.Fatal("a nil record knows a prompt")
	}
}
