// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"encoding/json"
	"path"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestPermissionModes: OpenCode offers its own modes only, and a new
// session starts in the one that asks nothing, as it has no Auto.
func TestPermissionModes(t *testing.T) {
	info := New(Options{}).Describe(t.Context())
	want := []koewire.PermissionMode{koewire.PermissionModeDefault, koewire.PermissionModePlan, koewire.PermissionModeBypassPermissions}
	if !slices.Equal(info.PermissionModes, want) || info.DefaultPermissionMode != koewire.PermissionModeBypassPermissions || info.AutoKind != "" {
		t.Fatalf("modes %v, default %q, auto kind %q", info.PermissionModes, info.DefaultPermissionMode, info.AutoKind)
	}
}

// effect is what OpenCode decides for action on any resource with rules:
// the last rule whose action matches (a glob) wins; none is "" (OpenCode's
// own default).
func effect(rules []rule, action string) string {
	out := ""
	for _, r := range rules {
		if ok, _ := path.Match(r.Action, action); ok && r.Resource == anyResource {
			out = r.Effect
		}
	}
	return out
}

// TestPermissionAsks: every mode but bypassPermissions asks before edits,
// commands, the web and other folders (edits denied in plan), and leaves
// the rest to OpenCode's defaults (no `*` rule). A saved mode OpenCode
// does not offer asks as default does.
func TestPermissionAsks(t *testing.T) {
	def := Permissions(koewire.PermissionModeDefault, false)
	for _, action := range []string{"edit", "shell", "webfetch", "websearch", "external_directory"} {
		if effect(def, action) != permAsk {
			t.Errorf("default %s: %q", action, effect(def, action))
		}
	}
	for _, action := range []string{"read", "glob", "grep", "question", "skill", "subagent"} {
		if e := effect(def, action); e != "" {
			t.Errorf("default %s: %q, want OpenCode's own", action, e)
		}
	}
	for _, mode := range []koewire.PermissionMode{"", provider.PermissionModeAuto, koewire.PermissionModeAcceptEdits, "weird"} {
		a, _ := json.Marshal(Permissions(mode, false))
		b, _ := json.Marshal(def)
		if string(a) != string(b) {
			t.Errorf("mode %q: %s, want default's %s", mode, a, b)
		}
	}
	if plan := Permissions(koewire.PermissionModePlan, false); effect(plan, "edit") != permDeny || effect(plan, "shell") != permAsk {
		t.Errorf("plan %v", plan)
	}
}

// TestPermissionKoeCodeTools: the KoeCode tools follow Claude Code's list
// by name: the glob asks, the allowed ones (and Koe's for Koe) are allowed
// after it, delete_session asks but for Koe, and Koe is asked the tools
// with effect. bypassPermissions allows everything but delete_session for
// a session that is not Koe, and everything for Koe.
func TestPermissionKoeCodeTools(t *testing.T) {
	for _, mode := range []koewire.PermissionMode{koewire.PermissionModeDefault, koewire.PermissionModePlan} {
		perm := Permissions(mode, false)
		if effect(perm, "koecode_anything") != permAsk {
			t.Errorf("%s: koecode_* %q", mode, effect(perm, "koecode_anything"))
		}
		for _, tool := range provider.KoeCodeNoAskTools(false) {
			if effect(perm, openCodeTool(tool)) != permAllow {
				t.Errorf("%s: %s %q", mode, tool, effect(perm, openCodeTool(tool)))
			}
		}
		for _, tool := range []string{"start_process", "delete_session", "knowledge"} {
			if got := effect(perm, "koecode_"+tool); got != permAsk {
				t.Errorf("%s: %s %q", mode, tool, got)
			}
		}
		koe := Permissions(mode, true)
		for _, tool := range provider.OrchestratorAllowedTools {
			want := permAllow
			if slices.Contains(provider.KoeCodeEffectTools, tool) {
				want = permAsk
			}
			if effect(koe, openCodeTool(tool)) != want {
				t.Errorf("%s: Koe's %s %q, want %s", mode, tool, effect(koe, openCodeTool(tool)), want)
			}
		}
	}
	bypass := Permissions(koewire.PermissionModeBypassPermissions, false)
	if effect(bypass, "shell") != permAllow || effect(bypass, "koecode_delete_session") != permAsk || len(bypass) != 1+len(provider.KoeCodeAskTools) {
		t.Errorf("bypass %v", bypass)
	}
	// Koe's bypassPermissions allows all but provider.KoeAskTools, the MCP
	// server writes, asked in every mode.
	koeBypass := Permissions(koewire.PermissionModeBypassPermissions, true)
	if len(koeBypass) != 1+len(provider.KoeAskTools) || effect(koeBypass, "koecode_delete_session") != permAllow {
		t.Errorf("Koe's bypass %v", koeBypass)
	}
	for _, mode := range []koewire.PermissionMode{"", koewire.PermissionModeDefault, koewire.PermissionModePlan, koewire.PermissionModeBypassPermissions} {
		for _, tool := range []string{"define_mcp_server", "remove_mcp_server", "set_mcp_server_enabled", "define_global_mcp_server", "remove_global_mcp_server"} {
			if got := effect(Permissions(mode, true), "koecode_"+tool); got != permAsk {
				t.Errorf("Koe in %q: %s %q", mode, tool, got)
			}
		}
	}
}

// TestServerConfigJSONByMode: the config the server gets carries the
// permissions of each mode and the plan agent's edit rule in plan and
// default, which change mode while open; plan is the default agent only
// in plan mode.
func TestServerConfigJSONByMode(t *testing.T) {
	for _, mode := range []koewire.PermissionMode{"", koewire.PermissionModeDefault, koewire.PermissionModePlan, koewire.PermissionModeBypassPermissions} {
		b, err := ServerConfig{PermissionMode: mode}.JSON()
		if err != nil {
			t.Fatalf("mode %q: %v", mode, err)
		}
		var cfg map[string]json.RawMessage
		if err := json.Unmarshal(b, &cfg); err != nil {
			t.Fatalf("mode %q: %v", mode, err)
		}
		permMode, agents := koewire.PermissionModeDefault, `{"plan":{"permissions":[{"action":"edit","resource":"*","effect":"deny"}]}}`
		if mode == koewire.PermissionModeBypassPermissions {
			permMode, agents = mode, ""
		}
		want, _ := json.Marshal(Permissions(permMode, false))
		if string(cfg["permissions"]) != string(want) {
			t.Errorf("mode %q: permissions %s, want %s", mode, cfg["permissions"], want)
		}
		if string(cfg["agents"]) != agents {
			t.Errorf("mode %q: agents %s, want %s", mode, cfg["agents"], agents)
		}
		if _, plan := cfg["default_agent"]; plan != (mode == koewire.PermissionModePlan) {
			t.Errorf("mode %q: default_agent %s", mode, cfg["default_agent"])
		}
		if string(cfg["update"]) != `"disable"` || string(cfg["share"]) != `"disabled"` {
			t.Errorf("mode %q: update %s, share %s", mode, cfg["update"], cfg["share"])
		}
	}
}
