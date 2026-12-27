// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The co-authorship setting and the Mac's import on a whole engine: with
// co-authorship off, Claude Code's per-session --settings file carries the
// attribution key and every session's system prompt the «no AI
// attribution» rule (Codex's developer instructions too); the user's
// ~/.claude/settings.json is never written. agents.import_settings applies
// the Mac's values only where none is saved, and the user's MCP servers of
// ~/.claude.json need no migration.

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	cxprovider "koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	cxscript "koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// noAttributionRule is a phrase of agenttext's «no AI attribution» rule.
const noAttributionRule = "Never add `Co-Authored-By`"

// claudeSystemPrompts are the system prompts fakeclaude logged, in launch
// order, once there are n of them.
func claudeSystemPrompts(t *testing.T, r *serveRun, n int) []string {
	t.Helper()
	var out []string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		b, _ := os.ReadFile(r.fake.Log)
		out = out[:0]
		for _, line := range strings.Split(string(b), "\n") {
			if _, b64, ok := strings.Cut(line, " system-prompt-b64 "); ok {
				p, _ := base64.StdEncoding.DecodeString(b64)
				out = append(out, string(p))
			}
		}
		if len(out) >= n {
			return out
		}
	}
	t.Fatalf("fakeclaude logged %d system prompts, want %d", len(out), n)
	return nil
}

// claudeAttribution is the attribution key of a Claude Code session's
// --settings file, nil when it has none.
func claudeAttribution(t *testing.T, r *serveRun, sessionID string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(claudecode.SettingsPath(r.engine.dirs.State, sessionID))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Attribution map[string]any `json:"attribution"`
	}
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	return s.Attribution
}

// Co-authorship is off by default: on a fresh engine, where the user never
// chose, a new Claude Code session's --settings has the attribution key and
// its system prompt the rule, so has Codex's thread/start, and the plan
// agents get it (the function the engine gives plans.RunConfig and the
// sessions). Turned on from a client: neither goes. The user's
// ~/.claude/settings.json is never written.
func TestServeCoAuthorship(t *testing.T) {
	home := t.TempDir()
	testutil.SetHome(t, home)
	opts, cxlog := cxprovider.Options(t, "")
	r := startServeAt(t, t.TempDir(), t.TempDir(), script.Script{}, nil, []provider.Provider{codex.New(opts)}...)
	c := r.dialKoeWire(t)
	proj := clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)

	if st := readSettings(t, c); st.CoAuthorship || st.CoAuthorshipSaved != nil {
		t.Fatalf("a fresh engine's co-authorship %v (saved %v), want off and not saved", st.CoAuthorship, st.CoAuthorshipSaved)
	}
	if !r.engine.agentSettings.DisableCommitAttribution() {
		t.Fatal("a fresh engine does not tell its sessions and plan agents to leave co-authorship out")
	}
	off := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID})
	createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID, Agent: ptrTo("codex")})
	a := claudeAttribution(t, r, off.ID)
	if len(a) != 3 || a["commit"] != "" || a["pr"] != "" || a["sessionUrl"] != false {
		t.Fatalf("co-authorship off by default: attribution %v", a)
	}
	if p := claudeSystemPrompts(t, r, 1); !strings.Contains(p[0], noAttributionRule) {
		t.Fatalf("co-authorship off by default, yet Claude Code's system prompt lacks the rule:\n%s", p[0])
	}

	rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, c.Call(koewire.MethodAgentsUpdateSettings,
		&koewire.AgentsUpdateSettingsParams{CoAuthorship: ptrTo(true)}))
	if r.engine.agentSettings.DisableCommitAttribution() {
		t.Fatal("co-authorship turned on, yet sessions and plan agents are told to leave it out")
	}
	on := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID})
	createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID, Agent: ptrTo("codex")})
	if a := claudeAttribution(t, r, on.ID); a != nil {
		t.Fatalf("co-authorship on, yet the --settings file has attribution %v", a)
	}
	if p := claudeSystemPrompts(t, r, 2); strings.Contains(p[1], noAttributionRule) {
		t.Fatal("co-authorship on, yet Claude Code's system prompt has the rule")
	}
	starts := cxscript.Requests(t, cxlog, "thread/start")
	if len(starts) != 2 {
		t.Fatalf("%d thread/start, want 2", len(starts))
	}
	if !strings.Contains(string(starts[0].Params), noAttributionRule) || strings.Contains(string(starts[1].Params), noAttributionRule) {
		t.Fatalf("Codex's developer instructions: off %s\non %s", starts[0].Params, starts[1].Params)
	}

	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("the engine wrote ~/.claude/settings.json: %v", err)
	}
}

// macImport calls agents.import_settings as the Mac app.
func (r *serveRun) macImport(t *testing.T, p *koewire.AgentsImportSettingsParams) koewire.AgentsImportSettingsResult {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var params map[string]any
	if err := json.Unmarshal(b, &params); err != nil {
		t.Fatal(err)
	}
	return rpctest.Decode[koewire.AgentsImportSettingsResult](t, rpctest.Dispatch(t, r.engine.srv.Registry(),
		rpctest.Principal(rpc.RoleMacApp), &koewire.RPC{ID: "import", Method: koewire.MethodAgentsImportSettings, Params: params}))
}

// The Mac's import: applied where nothing is saved and told to the
// clients; repeated, nothing changes; a value another client saved first
// is kept; a mode Claude Code does not offer is skipped while the rest is
// imported; "default" is saved as such; only the Mac app may import; the
// user's MCP servers of ~/.claude.json are listed and reach Codex without
// any migration step.
func TestServeAgentSettingsImport(t *testing.T) {
	home := t.TempDir()
	testutil.SetHome(t, home)
	// As `claude mcp add-json -s user` leaves it.
	claudeJSON := `{"mcpServers":{"mac-tool":{"type":"stdio","command":"/usr/bin/true","args":["--x"]}}}`
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(claudeJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	opts, cxlog := cxprovider.Options(t, "")
	r := startServeAt(t, t.TempDir(), t.TempDir(), script.Script{}, nil, []provider.Provider{codex.New(opts)}...)
	c := r.dialKoeWire(t)
	bypass, plan, def := koewire.PermissionModeBypassPermissions, koewire.PermissionModePlan, koewire.PermissionModeDefault
	claudeMode := func(s koewire.AgentSettings) koewire.PermissionMode {
		t.Helper()
		if m := settingsConfig(t, s, "claude_code").PermissionMode; m != nil {
			return *m
		}
		return ""
	}
	reset := func() {
		t.Helper()
		rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
			Reset:  []koewire.AgentSettingsField{koewire.AgentSettingsFieldCoAuthorship},
			Agents: []koewire.AgentConfigUpdate{{ID: "claude_code", ResetAll: ptrTo(true)}},
		}))
	}

	// Nothing saved: both applied, the clients told.
	got := r.macImport(t, &koewire.AgentsImportSettingsParams{PermissionMode: &bypass, CoAuthorship: ptrTo(false)})
	if !got.PermissionModeApplied || !got.CoAuthorshipApplied || claudeMode(got.Settings) != bypass || got.Settings.CoAuthorship {
		t.Fatalf("first import: %+v", got)
	}
	testclient.ExpectKoeWire(t, c, func(m *koewire.AgentsSettingsChanged) bool {
		return claudeMode(m.Settings) == bypass && !m.Settings.CoAuthorship
	})
	list, _ := listAgents(t, c)
	if cc := agentOf(t, list, "claude_code"); cc.DefaultPermissionMode == nil || *cc.DefaultPermissionMode != bypass {
		t.Fatalf("claude_code in the catalogue after the import: %+v", cc)
	}

	// Repeated: nothing applied, nothing changed.
	again := r.macImport(t, &koewire.AgentsImportSettingsParams{PermissionMode: &bypass, CoAuthorship: ptrTo(false)})
	if again.PermissionModeApplied || again.CoAuthorshipApplied || !jsonEqualTest(t, again.Settings, got.Settings) {
		t.Fatalf("repeated import: %+v", again)
	}

	// Another client saved Claude Code's mode first: it stays, the
	// co-authorship (not saved) is imported.
	reset()
	rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		Agents: []koewire.AgentConfigUpdate{{ID: "claude_code", PermissionMode: &plan}},
	}))
	got = r.macImport(t, &koewire.AgentsImportSettingsParams{PermissionMode: &bypass, CoAuthorship: ptrTo(false)})
	if got.PermissionModeApplied || !got.CoAuthorshipApplied || claudeMode(got.Settings) != plan || got.Settings.CoAuthorship {
		t.Fatalf("import after another client's change: %+v", got)
	}
	if st := readSettings(t, c); claudeMode(st) != plan || st.CoAuthorship {
		t.Fatalf("settings after the import: %+v", st)
	}

	// A mode Claude Code does not offer is skipped, the rest imported;
	// "default" is saved as such.
	reset()
	unknown := koewire.PermissionMode("dontAsk")
	got = r.macImport(t, &koewire.AgentsImportSettingsParams{PermissionMode: &unknown, CoAuthorship: ptrTo(true)})
	if got.PermissionModeApplied || !got.CoAuthorshipApplied || claudeMode(got.Settings) != "" ||
		!got.Settings.CoAuthorship || got.Settings.CoAuthorshipSaved == nil || !*got.Settings.CoAuthorshipSaved {
		t.Fatalf("import of a mode not offered: %+v", got)
	}
	got = r.macImport(t, &koewire.AgentsImportSettingsParams{PermissionMode: &def})
	if !got.PermissionModeApplied || got.CoAuthorshipApplied || claudeMode(got.Settings) != def {
		t.Fatalf("import of default: %+v", got)
	}

	// The import is the Mac app's alone.
	if res := c.Call(koewire.MethodAgentsImportSettings, &koewire.AgentsImportSettingsParams{PermissionMode: &bypass}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("import from a cli: %+v, want unauthorized", res.Error)
	}

	// The Mac's user MCP servers: listed as they are and reaching Codex,
	// with no migration.
	servers := rpctest.Decode[koewire.McpConfigUserServersResult](t, c.Call(koewire.MethodMcpConfigUserServers, &koewire.McpConfigUserServersParams{})).Servers
	if !slices.ContainsFunc(servers, func(s koewire.McpServer) bool { return s.Name == "mac-tool" }) {
		t.Fatalf("mcp_config.user_servers: %+v", servers)
	}
	proj := clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID, Agent: ptrTo("codex")})
	starts := cxscript.Requests(t, cxlog, "thread/start")
	if len(starts) == 0 || !strings.Contains(string(starts[len(starts)-1].Params), `"mac-tool"`) {
		t.Fatalf("Codex's thread/start lacks the user's server: %v", starts)
	}
	if b, err := os.ReadFile(filepath.Join(home, ".claude.json")); err != nil || string(b) != claudeJSON {
		t.Fatalf("~/.claude.json changed: %v\n%s", err, b)
	}
}
