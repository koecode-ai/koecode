// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// A KoeWire client creates Koe with koe.ensure on the real engine, with
// fakeclaude as its agent. Koe lives in ~/KoeCode/Koe (created, with its
// memory), outside projects, with role orchestrator; its command carries the
// app's orchestrator prompt and KOECODE_SESSION_ROLE=orchestrator in the
// koecode MCP server's env, and its settings allow the orchestrator's tools.
// A second koe.ensure returns the same session. Koe's `koecode mcp` lists
// and may call the orchestrator's tools; a standard session's neither lists
// them nor may call them, because the engine decides the role by ancestry.
func TestServeKoe(t *testing.T) {
	// The role comes from Koe's --mcp-config, never from the engine's env.
	t.Setenv(catalog.RoleEnv, "")
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	r := startServe(t, script.Script{Turns: [][]script.Step{{
		{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{{Name: "delete_plan", Arguments: map[string]any{"plan": "1"}}}}},
		script.Say("Hecho: {{prompt}}"),
		script.Stop(),
	}}})
	// Koe's default folder is under the engine's home: a scratch one, set
	// once the test binaries are built (go's caches live under HOME too).
	home := t.TempDir()
	testutil.SetHome(t, home)

	with := r.dialKoeWire(t)

	// Created, in its folder, outside projects.
	got := rpctest.Decode[koewire.KoeEnsureResult](t, with.Call(koewire.MethodKoeEnsure, &koewire.KoeEnsureParams{}))
	koe := got.Session
	dir := filepath.Join(home, "KoeCode", "Koe")
	if !got.Created || koe.Name != "Koe" || !koe.IsOrchestrator || koe.Role == nil || *koe.Role != koewire.SessionRoleOrchestrator ||
		koe.FullPath != dir || koe.ProjectID != nil {
		t.Fatalf("koe.ensure: %+v", got)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md")); err != nil || string(b) != session.KoeMemoryTemplate {
		t.Fatalf("Koe's memory: %q %v", b, err)
	}
	waitState(t, r, koe.ID, "ready")
	// Never two.
	again := rpctest.Decode[koewire.KoeEnsureResult](t, with.Call(koewire.MethodKoeEnsure, &koewire.KoeEnsureParams{Path: ptrTo("/elsewhere")}))
	if again.Created || again.Session.ID != koe.ID {
		t.Fatalf("second koe.ensure: %+v", again)
	}
	n := 0
	for _, s := range r.engine.mgr.Sessions() {
		if s.IsOrchestrator {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d orchestrators", n)
	}

	// Its command: the orchestrator's block, and the role in the MCP env.
	log, err := os.ReadFile(r.fake.Log)
	if err != nil {
		t.Fatal(err)
	}
	prompt, mcpConfig := "", ""
	for _, line := range strings.Split(string(log), "\n") {
		if _, b64, ok := strings.Cut(line, " system-prompt-b64 "); ok && prompt == "" {
			b, _ := base64.StdEncoding.DecodeString(b64)
			prompt = string(b)
		}
		if _, cfg, ok := strings.Cut(line, " mcp-config "); ok && mcpConfig == "" {
			mcpConfig = cfg
		}
	}
	block := func(folder string) string {
		return "\n\n" + session.KoePrompt(session.KoePromptFor{Agent: koewire.AgentProviderClaudeCode, Memory: filepath.Join(folder, session.KoeMemoryFile)}) + "\n\n"
	}
	if !strings.Contains(prompt, block(dir)) && !strings.Contains(prompt, block(session.RealPath(dir))) || strings.Contains(prompt, "## Project:") {

		t.Errorf("Koe's system prompt lacks the orchestrator block or has a project's:\n%s", prompt)
	}
	var mcp struct {
		MCPServers map[string]struct {
			Env map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(mcpConfig), &mcp); err != nil || mcp.MCPServers["koecode"].Env[catalog.RoleEnv] != "orchestrator" {
		t.Errorf("Koe's --mcp-config %s: %v", mcpConfig, err)
	}
	settings, err := os.ReadFile(claudecode.SettingsPath(r.engine.dirs.State, koe.ID))
	if err != nil || !strings.Contains(string(settings), "mcp__koecode__get_sessions_overview") {
		t.Errorf("Koe's settings: %v\n%s", err, settings)
	}

	// Koe's tools, by ancestry.
	send := func(s koewire.Session, prompt string) mcpRun {
		t.Helper()
		turn := clientJSON[client.Turn](t, r, "send", s.ID, prompt, "--wait")
		if turn.Outcome != client.OutcomeFinished || turn.Response != "Hecho: "+prompt {
			t.Fatalf("turn %+v", turn)
		}
		return readMCPCalls(t, out, prompt, 1)
	}
	run := send(koe, "Organiza")
	if !slices.Contains(run.tools, "delete_plan") {
		t.Errorf("Koe's tools/list: %v", run.tools)
	}
	if len(run.texts) != 1 || run.texts[0] == catalog.NotAvailable("delete_plan") {
		t.Errorf("Koe's delete_plan: %q", run.texts)
	}

	root := r.cwd
	proj, err := r.engine.mgr.CreateProject(koewire.Project{Name: "Proyecto", Color: "blue", Icon: "folder", RootDirectory: &root})
	if err != nil {
		t.Fatal(err)
	}
	web := clientJSON[koewire.Session](t, r, "session", "create", proj.ID, "--name", "web")
	if web.IsOrchestrator || web.Role != nil {
		t.Fatalf("a standard session: %+v", web)
	}
	waitState(t, r, web.ID, "ready")
	run = send(web, "Borra")
	if slices.Contains(run.tools, "delete_plan") {
		t.Errorf("standard tools/list: %v", run.tools)
	}
	if len(run.isErr) != 1 || !run.isErr[0] || run.texts[0] != catalog.NotAvailable("delete_plan") {
		t.Errorf("standard delete_plan: %v %q", run.isErr, run.texts)
	}
	// A standard session that lists with the orchestrator's variable still
	// may not call (the engine decides).
	t.Setenv(catalog.RoleEnv, string(catalog.RoleOrchestrator))
	other := clientJSON[koewire.Session](t, r, "session", "create", proj.ID, "--name", "otra")
	waitState(t, r, other.ID, "ready")
	run = send(other, "Borra otra vez")
	if len(run.isErr) != 1 || !run.isErr[0] || run.texts[0] != catalog.NotAvailable("delete_plan") {
		t.Errorf("standard delete_plan with the orchestrator's variable: %v %q", run.isErr, run.texts)
	}
}
