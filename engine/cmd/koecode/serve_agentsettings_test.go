// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The agent settings over KoeWire (agents.settings, agents.update_settings,
// agents.settings_changed, agents.import_settings) on a whole engine.

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"koecode.ai/engine/internal/domain/agentsettings"
	"koecode.ai/engine/internal/provider"
	fakeacp "koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

func readSettings(t *testing.T, c *testclient.KoeWire) koewire.AgentSettings {
	t.Helper()
	return rpctest.Decode[koewire.AgentsSettingsResult](t, c.Call(koewire.MethodAgentsSettings, &koewire.AgentsSettingsParams{})).Settings
}

func settingsConfig(t *testing.T, s koewire.AgentSettings, id string) koewire.AgentConfig {
	t.Helper()
	i := slices.IndexFunc(s.Agents, func(a koewire.AgentConfig) bool { return a.ID == id })
	if i < 0 {
		t.Fatalf("no settings for %s", id)
	}
	return s.Agents[i]
}

// The defaults with one entry per catalogue agent; a change
// reaches both clients as agents.settings_changed, and agents.changed with
// the effective mode when a default mode changed; an invalid change is
// invalid_params and changes nothing; the import is the Mac app's alone;
// the settings outlive a restart; removing an agent drops its settings.
func TestServeAgentSettings(t *testing.T) {
	path := newAgentPath(t)
	data, cwd := t.TempDir(), t.TempDir()
	r := startServeAt(t, data, cwd, script.Script{}, path.hooks)
	c1 := r.dialKoeWire(t)
	c2 := r.dialKoeWire(t)

	// Nothing saved: the defaults, one entry per agent in the catalogue's
	// order.
	list, _ := listAgents(t, c1)
	st := readSettings(t, c1)
	var ids []string
	for _, a := range st.Agents {
		ids = append(ids, a.ID)
	}
	if !slices.Equal(ids, agentIDs(list)) {
		t.Fatalf("settings of %v, catalogue %v", ids, agentIDs(list))
	}
	if st.CoAuthorship || st.SessionAgentSaved != nil || st.PlanAgentSaved != nil || st.CoAuthorshipSaved != nil {
		t.Fatalf("common defaults %+v", st)
	}
	for _, a := range st.Agents {
		if a.PermissionMode != nil || a.Model != nil || !a.NewSession || a.NewSessionSaved != nil || a.PlansSaved != nil {
			t.Errorf("%s has a saved value: %+v", a.ID, a)
		}
		cat := agentOf(t, list, a.ID)
		if (cat.DefaultPermissionMode == nil) != (a.EffectivePermissionMode == nil) ||
			(cat.DefaultPermissionMode != nil && *cat.DefaultPermissionMode != *a.EffectivePermissionMode) {
			t.Errorf("%s: catalogue mode %v, settings %v", a.ID, cat.DefaultPermissionMode, a.EffectivePermissionMode)
		}
	}
	// With nothing saved, new sessions take the agent's Auto, else
	// bypassPermissions (OpenCode has no Auto), else default.
	for id, want := range map[string]koewire.PermissionMode{
		"claude_code": koewire.PermissionModeAutoMode,
		"codex":       koewire.PermissionModeAutoMode,
		"opencode":    koewire.PermissionModeBypassPermissions,
		"gemini":      koewire.PermissionModeBypassPermissions,
		"grok":        koewire.PermissionModeDefault,
	} {
		i := slices.IndexFunc(st.Agents, func(a koewire.AgentConfig) bool { return a.ID == id })
		if i < 0 {
			if id == "claude_code" {
				t.Errorf("no settings for %s", id)
			}
			continue // not in this engine's catalogue
		}
		if a := st.Agents[i]; a.EffectivePermissionMode == nil || *a.EffectivePermissionMode != want {
			t.Errorf("%s: effective mode %v, want %s", id, a.EffectivePermissionMode, want)
		}
	}

	// Claude Code's default mode to plan: both clients are told, and the
	// catalogue shows it.
	plan := koewire.PermissionModePlan
	res, before1 := c1.CallKeep(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		CoAuthorship: ptrTo(true),
		Agents:       []koewire.AgentConfigUpdate{{ID: "claude_code", PermissionMode: &plan}, {ID: "grok", NewSession: ptrTo(false)}},
	})
	upd := rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, res)
	if cc := settingsConfig(t, upd.Settings, "claude_code"); !upd.Changed || cc.PermissionMode == nil || *cc.PermissionMode != plan || !upd.Settings.CoAuthorship {
		t.Fatalf("update: %+v", upd)
	}
	for i, c := range []*testclient.KoeWire{c1, c2} {
		var before []koewire.Frame
		if i == 0 {
			before = before1
		}
		testclient.ExpectKoeWireAfter(t, c, before, func(m *koewire.AgentsSettingsChanged) bool {
			cc := settingsConfig(t, m.Settings, "claude_code")
			return cc.PermissionMode != nil && *cc.PermissionMode == plan && m.Settings.CoAuthorship
		})
		changedWith(t, c, before, "claude_code", func(a koewire.CatalogAgent) bool {
			return a.DefaultPermissionMode != nil && *a.DefaultPermissionMode == plan
		})
	}
	list, _ = listAgents(t, c2)
	if cc := agentOf(t, list, "claude_code"); cc.DefaultPermissionMode == nil || *cc.DefaultPermissionMode != plan {
		t.Fatalf("claude_code in the catalogue: %+v", cc)
	}

	// Invalid: invalid_params with its text, nothing changed.
	wantRPCError(t, "model of an agent without models", c1.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		CoAuthorship: ptrTo(false),
		Agents:       []koewire.AgentConfigUpdate{{ID: "gemini", Model: ptrTo("gemini-3")}},
	}), koewire.RPCErrorCodeInvalidParams, texts.CodeAgentSettingsNoModels)
	if st := readSettings(t, c2); !st.CoAuthorship || *settingsConfig(t, st, "claude_code").PermissionMode != plan {
		t.Fatalf("a refused change changed the settings: %+v", st)
	}

	// The import is the Mac app's alone.
	bypass := koewire.PermissionModeBypassPermissions
	if res := c1.Call(koewire.MethodAgentsImportSettings, &koewire.AgentsImportSettingsParams{PermissionMode: &bypass}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("import from a cli: %+v, want unauthorized", res.Error)
	}

	// Kept in the state, private, and read back after a restart.
	file := filepath.Join(data, AgentsDir, agentsettings.FileName)
	private.Check(t, file)
	saved := readSettings(t, c1)
	c1.Close()
	c2.Close()
	r.stopServe(t)
	r = startServeAt(t, data, cwd, script.Script{}, path.hooks)
	c1 = r.dialKoeWire(t)
	if got := readSettings(t, c1); !jsonEqualTest(t, got, saved) {
		t.Fatalf("after a restart:\n%+v\nwant\n%+v", got, saved)
	}
	list, _ = listAgents(t, c1)
	if cc := agentOf(t, list, "claude_code"); cc.DefaultPermissionMode == nil || *cc.DefaultPermissionMode != plan {
		t.Fatalf("claude_code in the catalogue after a restart: %+v", cc)
	}

	// An agent of the user's with settings, removed: its settings go, and
	// the clients are told.
	path.install(t, "miagente", fakeacp.Script{})
	added := rpctest.Decode[koewire.AgentsAddResult](t, c1.Call(koewire.MethodAgentsAdd, &koewire.AgentsAddParams{Name: "Mi agente", Command: "miagente"})).Agent
	rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, c1.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		Agents: []koewire.AgentConfigUpdate{{ID: added.ID, NewSession: ptrTo(false)}},
	}))
	res, before := c1.CallKeep(koewire.MethodAgentsRemove, &koewire.AgentsRemoveParams{ID: added.ID})
	rpctest.Decode[koewire.AgentsRemoveResult](t, res)
	testclient.ExpectKoeWireAfter(t, c1, before, func(m *koewire.AgentsSettingsChanged) bool {
		return !slices.ContainsFunc(m.Settings.Agents, func(a koewire.AgentConfig) bool { return a.ID == added.ID })
	})
	if st := readSettings(t, c1); slices.ContainsFunc(st.Agents, func(a koewire.AgentConfig) bool { return a.ID == added.ID }) {
		t.Fatalf("the removed agent still has settings: %+v", st)
	}
	if r.engine.agentSettings.For(provider.AgentInfo{ID: added.ID}).NewSessionSaved {
		t.Fatal("the removed agent's settings are still saved")
	}
}

// jsonEqualTest tells whether a and b encode the same.
func jsonEqualTest(t *testing.T, a, b any) bool {
	t.Helper()
	x, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return string(x) == string(y)
}
