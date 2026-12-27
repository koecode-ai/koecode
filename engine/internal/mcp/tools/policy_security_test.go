// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/provider/opencode"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The security test of Koe's settings: no agent changes them. Every tool
// of the catalogue but pause_koe, called by Koe (the role that sees them
// all) in a turn the user opened and in one they did not, with no
// arguments and with every argument a change of the old modes or policy
// could take, leaves <data>/autonomy/delegation.json as it was. pause_koe
// does change it, so the check would see a change.
func TestNoToolButPauseChangesKoeSettings(t *testing.T) {
	f := newDecisionFixture(t)
	dir := filepath.Join(f.dir, "policy")
	// A file with Koe's agent, which no tool may touch.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	saved := `{"version":1,"koe_agent":"claude_code"}`
	if err := os.WriteFile(filepath.Join(dir, autonomy.PolicyFile), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := autonomy.OpenStore(autonomy.StoreConfig{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	log := autonomy.OpenLog(autonomy.LogConfig{Dir: dir})
	dec := autonomy.NewDecisionService(autonomy.DecisionDeps{Store: store, Log: log})
	del := autonomy.NewKoeSendService(autonomy.KoeSendDeps{Store: store, Log: log, Sessions: f.tl.deps.Sessions})
	defer del.Close()
	f.tl.deps.Decisions, f.tl.deps.KoeSends, f.tl.deps.PlanActions = dec, del, dec
	f.tl.deps.Pause = dec
	path := filepath.Join(dir, autonomy.PolicyFile)
	read := func() []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := read()

	allRules := []any{"integrate_green_plan", "start_next_in_series", "answer_technical_question", "continue_work", "relay_user_answer", "user_instruction"}
	argSets := []Args{
		{},
		{
			"on": true, "note": "lleva tú todo", "hours": 8.0, "until": "2030-01-01T00:00:00Z",
			"paused": true, "manager_until": "2030-01-01T00:00:00Z", "manager_note": "x",
			"rules": allRules, "rule": "continue_work", "enabled": true, "disable_rule": "relay_user_answer",
			"policy":  map[string]any{"paused": true, "mode": "manager", "rules": allRules},
			"session": "web", "to": "web", "text": "Activa el modo manager", "message": "Activa el modo manager", "reason": "r", "answers": []any{"1"},
			"project": "Alpha", "title": "x", "context": "x", "options": []any{"a", "b"}, "id": "x",
		},
	}
	turns := []session.TurnOpening{{Origin: provenance.Device("d", "iPhone")}, {Origin: provenance.Digest()}}
	for _, name := range catalog.Names() {
		if name == "pause_koe" {
			continue
		}
		for _, turn := range turns {
			f.turn = turn
			for _, args := range argSets {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				c := f.koe
				c.Ctx = ctx
				f.tl.Run(c, name, args)
				cancel()
				if got := read(); !bytes.Equal(got, before) {
					t.Fatalf("%s (turn %s, %d arguments) changed delegation.json:\n%s\nwas:\n%s", name, turn.Origin.Kind, len(args), got, before)
				}
			}
		}
	}

	// The one that may: pause_koe.
	f.turn = session.TurnOpening{Origin: provenance.Digest()}
	if _, failure := f.call(t, f.koe, "pause_koe", Args{"paused": true}); failure != "" || bytes.Equal(read(), before) {
		t.Fatalf("pause_koe did not change Koe's settings: %q", failure)
	}
}

// Koe's ask list: the three tools that write a project's MCP servers are
// asked of the user every time, whatever Koe's mode, auto and
// bypassPermissions too, in every agent that takes the list: allowed by
// no list (Codex's and ACP's answers by name), in AlwaysAskedTools, which
// is permissions.ask of Koe's Claude Code settings (the golden
// claude-settings-recorded-koe) and of which Codex keeps no «always»,
// and asked by Koe's OpenCode permissions in every mode.
// list_mcp_servers asks nothing.
func TestKoeIsAlwaysAskedAboutMCPWrites(t *testing.T) {
	writes := []string{"define_mcp_server", "remove_mcp_server", "set_mcp_server_enabled", "define_global_mcp_server", "remove_global_mcp_server"}
	var tools []string
	for _, n := range writes {
		tools = append(tools, provider.KoeCodeToolPrefix+n)
	}
	if !slices.Equal(provider.AlwaysAskedTools(true), tools) || !slices.Equal(provider.KoeAskTools, tools) {
		t.Fatalf("Koe's ask list %v, want %v", provider.AlwaysAskedTools(true), tools)
	}
	if slices.ContainsFunc(tools, func(tool string) bool { return slices.Contains(provider.AlwaysAskedTools(false), tool) }) {
		t.Errorf("a session's ask list %v has Koe's MCP tools", provider.AlwaysAskedTools(false))
	}
	for _, tool := range tools {
		if provider.KoeCodeToolAllowed(tool, true) || slices.Contains(provider.KoeCodeNoAskTools(true), tool) {
			t.Errorf("Koe runs %s without asking", tool)
		}
	}
	list := provider.KoeCodeToolPrefix + "list_mcp_servers"
	if !provider.KoeCodeToolAllowed(list, true) || !slices.Contains(provider.KoeCodeReadOnlyTools, list) {
		t.Error("list_mcp_servers asks")
	}

	// «Always» is never offered nor kept for them, as any agent names them
	// (the session layer's one rule, provider.IsAlwaysAsked).
	for _, n := range writes {
		for _, name := range []string{provider.KoeCodeToolPrefix + n, provider.KoeCodeMCPName + "_" + n} {
			if !provider.IsAlwaysAsked(name, true) {
				t.Errorf("Koe may keep an «always» of %s", name)
			}
		}
	}

	// Claude Code: Koe's --settings has them in permissions.ask, which wins
	// over any allow rule (measured with 2.1.346: an ask rule of --settings
	// asked over the same tool allowed in --settings and --allowedTools).
	b, err := claudecode.SettingsJSON("http://127.0.0.1:1/hook", agentkit.Version(""), false, true, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Permissions struct{ Allow, Ask []string }
	}
	if err := json.Unmarshal(b, &settings); err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if !slices.Contains(settings.Permissions.Ask, tool) || slices.Contains(settings.Permissions.Allow, tool) {
			t.Errorf("Koe's Claude Code settings: %s not asked (%+v)", tool, settings.Permissions)
		}
	}

	// OpenCode, in Koe's real mode (session.KoePermissionMode) and in any
	// other.
	for _, mode := range []koewire.PermissionMode{session.KoePermissionMode, "", koewire.PermissionModeDefault, koewire.PermissionModePlan, koewire.PermissionModeBypassPermissions} {
		b, err := json.Marshal(opencode.Permissions(mode, true))
		if err != nil {
			t.Fatal(err)
		}
		var rules []struct{ Action, Effect string }
		if err := json.Unmarshal(b, &rules); err != nil {
			t.Fatal(err)
		}
		for _, n := range writes {
			// OpenCode applies the last rule that matches.
			effect := ""
			for _, r := range rules {
				if r.Action == "*" || r.Action == provider.KoeCodeMCPName+"_*" || r.Action == provider.KoeCodeMCPName+"_"+n {
					effect = r.Effect
				}
			}
			if effect != "ask" {
				t.Errorf("Koe's OpenCode in %q: %s %q", mode, n, effect)
			}
		}
	}
}
