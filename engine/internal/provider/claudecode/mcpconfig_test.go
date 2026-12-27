// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// testServer is the koecode server as the engine passes it.
func testServer(sock string) *provider.MCPServer {
	return &provider.MCPServer{Command: "/opt/koe code/koecode", Args: []string{"mcp"}, Env: map[string]string{"KOECODE_SOCKET": sock}}
}

func TestMCPConfigJSON(t *testing.T) {
	got, err := tuihooks.MCPConfigJSON(testServer("/state/engine.sock"))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"mcpServers":{"koecode":{"args":["mcp"],"command":"/opt/koe code/koecode","env":{"KOECODE_SOCKET":"/state/engine.sock"}}}}`
	if got != want {
		t.Fatalf("json =\n%s\nwant\n%s", got, want)
	}
	if got, _ := tuihooks.MCPConfigJSON(nil); got != "" {
		t.Fatalf("no server: %q", got)
	}
	got, _ = tuihooks.MCPConfigJSON(&provider.MCPServer{Command: "/k&<>"})
	if got != `{"mcpServers":{"koecode":{"args":[],"command":"/k&<>","env":{}}}}` {
		t.Fatalf("bare server: %s", got)
	}
}

// TestOpenRegistersKoeCodeMCP: the CLI gets --mcp-config with the
// koecode server (the engine's binary with mcp, the socket in its
// environment, no session id), no --strict-mcp-config, the KoeCode tools
// allowed in --settings, the engine's prompt blocks after the system prompt,
// and nothing is written in the project.
func TestOpenRegistersKoeCodeMCP(t *testing.T) {
	p := New(Options{Home: t.TempDir(), Shell: "/bin/sh", Executable: runnableCLI(t)})
	defer p.Close()
	cwd, state := t.TempDir(), t.TempDir()
	const sessionID = "8d0c7a52-0f7e-4c39-9f0e-2a7d39b1c0de"
	s, err := p.Open(context.Background(), provider.SessionConfig{
		SessionID: sessionID, Cwd: cwd, StateDir: state,
		KoeCodeMCP:   testServer("/state/engine.sock"),
		PromptBlocks: []string{"## Project: Shop", "", "## Knowledge base"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	argv := launchArgv(t, s.Launch())
	want, _ := tuihooks.MCPConfigJSON(testServer("/state/engine.sock"))
	mcp, _ := argValue(argv, "--mcp-config")
	if mcp != want {
		t.Errorf("argv lacks the koecode server: %q", argv)
	}
	if slices.Contains(argv, "--strict-mcp-config") {
		t.Errorf("--strict-mcp-config in argv: %q", argv)
	}
	if strings.Contains(strings.ToLower(mcp), strings.ToLower(sessionID)) || strings.Contains(mcp, "SESSION") {
		t.Errorf("the MCP config names the session: %s", mcp)
	}
	if prompt, _ := argValue(argv, "--append-system-prompt"); !strings.HasSuffix(prompt, "add one.\n\n## Project: Shop\n\n## Knowledge base") &&
		!strings.HasSuffix(prompt, "LAN IP or .local name yourself — they may be unreachable from where the device is connected.\n\n## Project: Shop\n\n## Knowledge base") {
		t.Errorf("prompt blocks not after the system prompt: %q", prompt)
	}

	data, err := os.ReadFile(SettingsPath(state, sessionID))
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Permissions struct {
			Allow []string `json:"allow"`
			Ask   []string `json:"ask"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	appList := []string{
		"mcp__koecode__open_webview",
		"mcp__koecode__list_tasks", "mcp__koecode__create_task", "mcp__koecode__update_task", "mcp__koecode__delete_task",
		"mcp__koecode__list_sessions", "mcp__koecode__open_session", "mcp__koecode__create_session",
		"mcp__koecode__stop_session", "mcp__koecode__clear_session",
		// The engine's messages between sessions.
		"mcp__koecode__send_message", "mcp__koecode__list_recipients", "mcp__koecode__withdraw_message",
		// Voice mode closed on the device that spoke: asking would need the
		// voice it closes.
		"mcp__koecode__end_voice_mode",
		// The read-only tools after KoeCodeAllowedTools.
		"mcp__koecode__get_sessions_overview", "mcp__koecode__get_session_history",
		"mcp__koecode__list_projects", "mcp__koecode__list_plans", "mcp__koecode__get_plan",
		"mcp__koecode__plan_status", "mcp__koecode__plan_templates",
		"mcp__koecode__list_processes", "mcp__koecode__get_process_output",
		"mcp__koecode__webview_console_logs", "mcp__koecode__webview_screenshot",
		"mcp__koecode__get_editor_state", "mcp__koecode__list_decisions",
		// The guide and the agent catalogue, which only read.
		"mcp__koecode__app_guide", "mcp__koecode__list_agents",
		// A project's MCP servers and the global ones, values masked: they
		// only read, and only Koe sees them.
		"mcp__koecode__list_mcp_servers", "mcp__koecode__list_global_mcp_servers",
	}
	// The same tools, in the catalogue's order.
	if !reflect.DeepEqual(slices.Sorted(slices.Values(settings.Permissions.Allow)), slices.Sorted(slices.Values(appList))) {
		t.Errorf("permissions.allow = %q", settings.Permissions.Allow)
	}
	if !reflect.DeepEqual(settings.Permissions.Ask, []string{"mcp__koecode__delete_session"}) {
		t.Errorf("permissions.ask = %q", settings.Permissions.Ask)
	}
	entries, err := os.ReadDir(cwd)
	if err != nil || len(entries) != 0 {
		t.Errorf("the project got files: %v %v", entries, err)
	}

	// Without a server, no --mcp-config.
	s2, err := p.Open(context.Background(), provider.SessionConfig{SessionID: "S2", Cwd: cwd, StateDir: state}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if argv := launchArgv(t, s2.Launch()); slices.Contains(argv, "--mcp-config") {
		t.Errorf("no server, argv: %q", argv)
	}
}

// TestMCPConfigRoundTrip: the inline JSON reaches the CLI as one argument,
// byte for byte, through the shells.
func TestMCPConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "fake-claude")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nfor a in \"$@\"; do printf '%s\\0' \"$a\"; done\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfgJSON, _ := tuihooks.MCPConfigJSON(testServer("/tmp/it's here/engine.sock"))
	for _, sh := range []string{"/bin/sh", "/bin/bash", "/bin/zsh"} {
		if _, err := os.Stat(sh); err != nil {
			continue
		}
		args := BuildCommand(CommandConfig{Executable: exe, MCPConfig: cfgJSON}).Args
		out, err := exec.Command(sh, "-c", args[len(args)-1]).Output()
		if err != nil {
			t.Fatalf("%s: %v", sh, err)
		}
		got := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
		if want := []string{"--mcp-config", cfgJSON}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: args = %q", sh, got)
		}
	}
}
