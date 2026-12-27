// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentsettings

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// events keeps what the handlers publish.
type events struct {
	mu       sync.Mutex
	settings []koewire.AgentSettings
	catalog  int
}

func (e *events) of() Events {
	return Events{
		Publish: func(m koewire.Message) {
			e.mu.Lock()
			defer e.mu.Unlock()
			if c, ok := m.(*koewire.AgentsSettingsChanged); ok {
				e.settings = append(e.settings, c.Settings)
			}
		},
		CatalogChanged: func() {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.catalog++
		},
	}
}

func (e *events) counts() (int, int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.settings), e.catalog
}

func registered(t *testing.T) (*rpc.Registry, *events) {
	t.Helper()
	s, _ := open(t, t.TempDir(), catalog())
	reg := rpc.NewRegistry(nil)
	ev := &events{}
	Register(reg, s, ev.of())
	return reg, ev
}

// params is v as an rpc's params.
func params(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func call(t *testing.T, reg *rpc.Registry, role rpc.Role, method string, v any) *koewire.RPCResult {
	t.Helper()
	p := rpctest.Principal(role)
	return rpctest.Dispatch(t, reg, p, &koewire.RPC{ID: "1", Method: method, Params: params(t, v)})
}

func configOf(t *testing.T, s koewire.AgentSettings, id string) koewire.AgentConfig {
	t.Helper()
	i := slices.IndexFunc(s.Agents, func(a koewire.AgentConfig) bool { return a.ID == id })
	if i < 0 {
		t.Fatalf("no entry for %s", id)
	}
	return s.Agents[i]
}

// agents.settings: one entry per agent, the defaults with nothing saved.
func TestRPCSettingsDefaults(t *testing.T) {
	reg, _ := registered(t)
	got := rpctest.Decode[koewire.AgentsSettingsResult](t, call(t, reg, rpc.RoleDevice, koewire.MethodAgentsSettings, struct{}{})).Settings
	if got.StartOnUse == nil || !*got.StartOnUse || got.SessionAgent != ClaudeCode || got.PlanAgent != ClaudeCode || got.CoAuthorship ||
		got.SessionAgentSaved != nil || got.PlanAgentSaved != nil || got.CoAuthorshipSaved != nil {
		t.Fatalf("common defaults: %+v", got)
	}
	var ids []string
	for _, a := range got.Agents {
		ids = append(ids, a.ID)
	}
	if !slices.Equal(ids, []string{ClaudeCode, codex, OpenCode, gemini, manualOnly}) {
		t.Fatalf("entries %v", ids)
	}
	cx := configOf(t, got, codex)
	if cx.PermissionMode != nil || cx.EffectivePermissionMode == nil || *cx.EffectivePermissionMode != koewire.PermissionModeAutoMode ||
		cx.Model != nil || cx.EffectiveModel != nil || !cx.NewSession || !cx.Plans {
		t.Errorf("codex: %+v", cx)
	}
}

// agents.update_settings: a change returns the whole settings and is
// published, with agents.changed when a default mode or model changed; a
// reset sets the value back; an invalid change is invalid_params with its
// text and changes nothing.
func TestRPCUpdateSettings(t *testing.T) {
	reg, ev := registered(t)
	update := func(p koewire.AgentsUpdateSettingsParams) *koewire.RPCResult {
		return call(t, reg, rpc.RoleCLI, koewire.MethodAgentsUpdateSettings, p)
	}
	plan, opus := koewire.PermissionModePlan, "opus"
	res := rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, update(koewire.AgentsUpdateSettingsParams{
		StartOnUse:   new(false),
		CoAuthorship: new(false),
		Agents:       []koewire.AgentConfigUpdate{{ID: ClaudeCode, PermissionMode: &plan, Model: &opus}, {ID: manualOnly, NewSession: new(false)}},
	}))
	cc := configOf(t, res.Settings, ClaudeCode)
	if res.Settings.StartOnUse == nil || *res.Settings.StartOnUse || !res.Changed || res.Settings.CoAuthorship || res.Settings.CoAuthorshipSaved == nil ||
		*cc.PermissionMode != plan || *cc.EffectivePermissionMode != plan || *cc.Model != opus || *cc.EffectiveModel != opus ||
		configOf(t, res.Settings, manualOnly).NewSession {
		t.Fatalf("after the update: %+v", res)
	}
	if n, c := ev.counts(); n != 1 || c != 1 {
		t.Fatalf("published %d settings_changed and %d agents.changed, want 1 and 1", n, c)
	}

	// The same again changes nothing and publishes nothing.
	again := rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, update(koewire.AgentsUpdateSettingsParams{CoAuthorship: new(false)}))
	if again.Changed {
		t.Error("the same value again changed something")
	}
	if n, c := ev.counts(); n != 1 || c != 1 {
		t.Fatalf("an update without change published: %d, %d", n, c)
	}

	// A switch only: agents.settings_changed without agents.changed.
	rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, update(koewire.AgentsUpdateSettingsParams{
		Agents: []koewire.AgentConfigUpdate{{ID: codex, Plans: new(false)}},
	}))
	if n, c := ev.counts(); n != 2 || c != 1 {
		t.Fatalf("a switch published %d settings_changed and %d agents.changed, want 2 and 1", n, c)
	}

	// Resets: one field, every value of an agent, a common value.
	res = rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, update(koewire.AgentsUpdateSettingsParams{
		Reset: []koewire.AgentSettingsField{koewire.AgentSettingsFieldCoAuthorship},
		Agents: []koewire.AgentConfigUpdate{
			{ID: ClaudeCode, Reset: []koewire.AgentSettingsField{koewire.AgentSettingsFieldPermissionMode}},
			{ID: manualOnly, ResetAll: new(true)},
		},
	}))
	cc = configOf(t, res.Settings, ClaudeCode)
	if res.Settings.CoAuthorship || res.Settings.CoAuthorshipSaved != nil || cc.PermissionMode != nil ||
		*cc.EffectivePermissionMode != koewire.PermissionModeDefault || cc.Model == nil || !configOf(t, res.Settings, manualOnly).NewSession {
		t.Fatalf("after the resets: %+v", res.Settings)
	}
	before := res.Settings

	acceptEdits, sonnet5 := koewire.PermissionModeAcceptEdits, "sonnet-5"
	refused := []struct {
		what   string
		p      koewire.AgentsUpdateSettingsParams
		detail string
	}{
		{"mode not offered", koewire.AgentsUpdateSettingsParams{CoAuthorship: new(false),
			Agents: []koewire.AgentConfigUpdate{{ID: codex, PermissionMode: &acceptEdits}}}, texts.CodeAgentSettingsModeNotOffered},
		{"model not offered", koewire.AgentsUpdateSettingsParams{Agents: []koewire.AgentConfigUpdate{{ID: ClaudeCode, Model: &sonnet5}}}, texts.CodeAgentSettingsModelNotOffered},
		{"no models", koewire.AgentsUpdateSettingsParams{Agents: []koewire.AgentConfigUpdate{{ID: codex, Model: &opus}}}, texts.CodeAgentSettingsNoModels},
		{"plans not unattended", koewire.AgentsUpdateSettingsParams{Agents: []koewire.AgentConfigUpdate{{ID: manualOnly, Plans: new(true)}}}, texts.CodeAgentSettingsNotUnattended},
		{"default agent hidden", koewire.AgentsUpdateSettingsParams{SessionAgent: new(codex),
			Agents: []koewire.AgentConfigUpdate{{ID: codex, NewSession: new(false)}}}, texts.CodeAgentSettingsDefaultHidden},
		{"unknown agent", koewire.AgentsUpdateSettingsParams{Agents: []koewire.AgentConfigUpdate{{ID: "nadie", NewSession: new(false)}}}, texts.CodeAgentUnknown},
		{"unknown default agent", koewire.AgentsUpdateSettingsParams{PlanAgent: new("nadie")}, texts.CodeAgentUnknown},
	}
	for _, x := range refused {
		res := update(x.p)
		if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams || res.Error.Detail == nil || res.Error.Detail.Code != x.detail || res.Error.Detail.Text == "" {
			t.Errorf("%s: %+v, want invalid_params with %s", x.what, res.Error, x.detail)
		}
	}
	got := rpctest.Decode[koewire.AgentsSettingsResult](t, call(t, reg, rpc.RoleCLI, koewire.MethodAgentsSettings, struct{}{})).Settings
	if a, b := params(t, got), params(t, before); !jsonEqual(t, a, b) {
		t.Fatalf("refused changes changed the settings:\n%v\nwant\n%v", a, b)
	}
	if n, _ := ev.counts(); n != 3 {
		t.Fatalf("refused changes published: %d settings_changed, want 3", n)
	}
}

func jsonEqual(t *testing.T, a, b any) bool {
	t.Helper()
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// agents.import_settings is the Mac app's alone: another role gets
// unauthorized and nothing changes; the Mac app's applies where nothing is
// saved, says what it applied, and a second one applies nothing.
func TestRPCImportSettings(t *testing.T) {
	reg, ev := registered(t)
	bypass := koewire.PermissionModeBypassPermissions
	in := koewire.AgentsImportSettingsParams{PermissionMode: &bypass, CoAuthorship: new(false)}
	for _, role := range []rpc.Role{rpc.RoleDevice, rpc.RoleCLI, rpc.RoleDesktopApp} {
		if res := call(t, reg, role, koewire.MethodAgentsImportSettings, in); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
			t.Fatalf("import from %s: %+v, want unauthorized", role, res.Error)
		}
	}
	if n, _ := ev.counts(); n != 0 {
		t.Fatal("a refused import published")
	}
	res := rpctest.Decode[koewire.AgentsImportSettingsResult](t, call(t, reg, rpc.RoleMacApp, koewire.MethodAgentsImportSettings, in))
	if !res.PermissionModeApplied || !res.CoAuthorshipApplied || res.Settings.CoAuthorship ||
		*configOf(t, res.Settings, ClaudeCode).PermissionMode != bypass {
		t.Fatalf("import: %+v", res)
	}
	if n, c := ev.counts(); n != 1 || c != 1 {
		t.Fatalf("import published %d settings_changed and %d agents.changed, want 1 and 1", n, c)
	}
	res = rpctest.Decode[koewire.AgentsImportSettingsResult](t, call(t, reg, rpc.RoleMacApp, koewire.MethodAgentsImportSettings, in))
	if res.PermissionModeApplied || res.CoAuthorshipApplied {
		t.Fatalf("second import applied: %+v", res)
	}
	if n, _ := ev.counts(); n != 1 {
		t.Fatal("a second import published")
	}
}

// Without a store, the methods are unavailable.
func TestRPCWithoutStore(t *testing.T) {
	reg := rpc.NewRegistry(nil)
	Register(reg, nil, Events{})
	if res := call(t, reg, rpc.RoleCLI, koewire.MethodAgentsSettings, struct{}{}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnavailable {
		t.Fatalf("no store: %+v", res.Error)
	}
}
