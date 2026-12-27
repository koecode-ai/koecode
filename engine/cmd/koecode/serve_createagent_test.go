// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	cxprovider "koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	"koecode.ai/engine/internal/wire/koewire"
)

// On the real engine, a Claude Code session (fakeclaude) lists the agents
// and creates a session with Codex (fakecodex) through create_session's
// `agent`: the session runs Codex. An agent the catalogue does not have
// creates nothing, not even the folder.
func TestServeCreateSessionWithAgent(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	codexDir := filepath.Join(t.TempDir(), "con-codex")
	noneDir := filepath.Join(t.TempDir(), "sin-agente")
	opts, _ := cxprovider.Options(t, "")
	r := startServeWith(t, script.Script{Turns: [][]script.Step{{{
		PromptCases: map[string][]script.Step{
			"Crea": {
				{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{
					{Name: "list_agents", Arguments: map[string]any{}},
					{Name: "create_session", Arguments: map[string]any{"path": codexDir, "agent": "codex", "open": false}},
					{Name: "create_session", Arguments: map[string]any{"path": noneDir, "agent": "nadie", "open": false}},
				}}},
				script.Say("Hecho: Crea"),
				script.Stop(),
			},
		},
		Default: []script.Step{script.Say("Hecho: {{prompt}}"), script.Stop()},
	}}}}, []provider.Provider{codex.New(opts)}...)
	root := r.cwd
	proj, err := r.engine.mgr.CreateProject(koewire.Project{Name: "Proyecto", Color: "blue", Icon: "folder", RootDirectory: &root})
	if err != nil {
		t.Fatal(err)
	}
	caller := clientJSON[koewire.Session](t, r, "session", "create", proj.ID, "--name", "caller")
	waitState(t, r, caller.ID, "ready")
	if turn := clientJSON[client.Turn](t, r, "send", caller.ID, "Crea", "--wait"); turn.Outcome != client.OutcomeFinished {
		t.Fatalf("turn %+v", turn)
	}
	run := readMCPCalls(t, out, "Crea", 3)

	var agents []map[string]any
	if err := json.Unmarshal([]byte(run.texts[0]), &agents); err != nil || run.isErr[0] {
		t.Fatalf("list_agents: %v %s", err, run.texts[0])
	}
	byID := map[string]map[string]any{}
	for _, a := range agents {
		byID[a["id"].(string)] = a
	}
	if a := byID["codex"]; a == nil || a["can_start"] != true {
		t.Errorf("list_agents' codex: %v", a)
	}
	if a := byID["claude_code"]; a == nil || a["default_for_sessions"] != true {
		t.Errorf("list_agents' claude_code: %v", a)
	}

	if run.isErr[1] || !strings.Contains(run.texts[1], "\nAgent: codex\n") {
		t.Fatalf("create_session with codex: %q", run.texts[1])
	}
	var made koewire.Session
	for _, s := range r.engine.mgr.Sessions() {
		if s.FullPath == codexDir {
			made = s
		}
	}
	if made.Provider == nil || *made.Provider != koewire.AgentProviderCodex {
		t.Fatalf("the session created with codex runs %v", made.Provider)
	}

	if !run.isErr[2] || !strings.Contains(run.texts[2], `there is no agent "nadie"`) {
		t.Errorf("create_session with an unknown agent: %v %q", run.isErr[2], run.texts[2])
	}
	if _, err := os.Stat(noneDir); !os.IsNotExist(err) {
		t.Errorf("the refused session's folder exists (%v)", err)
	}
	for _, s := range r.engine.mgr.Sessions() {
		if s.FullPath == noneDir {
			t.Errorf("a session was created for the refused agent: %+v", s)
		}
	}
}
