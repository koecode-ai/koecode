// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestStoreKoeAgent: Koe's agent is saved in delegation.json next to Koe's
// mode, and outlives a restart; saving it on a new install keeps Koe in
// Assistant (a file without Koe's mode would read as the previous engine's
// Manager).
func TestStoreKoeAgent(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir)
	if s.KoeAgent() != "" {
		t.Fatalf("a new store has Koe's agent %q", s.KoeAgent())
	}
	if err := s.SetKoeAgent("codex"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, PolicyFile))
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]json.RawMessage
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if string(file["koe_agent"]) != `"codex"` {
		t.Fatalf("delegation.json = %s", raw)
	}

	again := openStore(t, dir)
	if again.KoeAgent() != "codex" || again.Paused() {
		t.Fatalf("after a restart: agent %q, paused %v", again.KoeAgent(), again.Paused())
	}
	// Pausing keeps the agent, and the agent the pause.
	if _, err := again.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	if err := again.SetKoeAgent("claude_code"); err != nil {
		t.Fatal(err)
	}
	last := openStore(t, dir)
	if last.KoeAgent() != "claude_code" || !last.Paused() {
		t.Fatalf("agent %q, paused %v", last.KoeAgent(), last.Paused())
	}
}
