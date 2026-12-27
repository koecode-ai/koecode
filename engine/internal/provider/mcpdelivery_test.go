// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"koecode.ai/engine/internal/wire/koewire/texts"
)

// One status line per skipped server, named for the agent, for the
// conversation; and the session's file, private, with its servers.
func TestMCPDelivery(t *testing.T) {
	var got []Event
	ReportSkippedMCPServers("Codex", []SessionMCPServer{{Name: "feed", Transport: MCPSSE}, {Name: "bad name", Transport: MCPStdio}}, "conv-1",
		func(ev Event) { got = append(got, ev) })
	if len(got) != 2 {
		t.Fatalf("%d lines", len(got))
	}
	want := texts.McpServerSkipped("Codex", "feed", MCPSSE)
	if ev := got[0]; ev.Kind != EvNotification || ev.Source != StatusLineSource || ev.Error.Code != want.Code || ev.Message != want.Text ||
		ev.AgentSessionID != "conv-1" || ev.Time.IsZero() {
		t.Errorf("line %+v", ev)
	}

	path := filepath.Join(t.TempDir(), "s", "mcp.json")
	if err := WriteMCPConfigFile(path, map[string]any{"crm": map[string]any{"url": "https://x/?a=1&b=2"}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"mcpServers":{"crm":{"url":"https://x/?a=1&b=2"}}}`+"\n" {
		t.Errorf("file %s", b)
	}
	if fi, _ := os.Stat(path); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
}
