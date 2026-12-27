// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/agentsettings"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// agentCatalog is an agent catalogue of fixed entries, in order.
type agentCatalog []provider.AgentInfo

func (c agentCatalog) List(context.Context) []provider.AgentInfo { return c }
func (c agentCatalog) Lookup(_ context.Context, id string) (provider.AgentInfo, bool) {
	for _, info := range c {
		if info.ID == id {
			return info, true
		}
	}
	return provider.AgentInfo{}, false
}
func (c agentCatalog) Add(context.Context, string, string, []string) (provider.AgentInfo, error) {
	return provider.AgentInfo{}, nil
}
func (c agentCatalog) Remove(context.Context, string) error { return nil }

// agentConfigs are the user's agent settings: Claude Code the default of
// sessions, Codex of plans, OpenCode hidden in «New session» and a
// default model for Codex.
type agentConfigs struct{}

func (agentConfigs) For(info provider.AgentInfo) agentsettings.AgentConfig {
	c := agentsettings.AgentConfig{ID: info.ID, NewSession: info.ID != "opencode", Plans: info.Unattended}
	if info.ID == "codex" {
		c.EffectiveModel = "gpt-5.5"
	}
	return c
}
func (agentConfigs) SessionAgent(context.Context) string { return "claude_code" }
func (agentConfigs) PlanAgent(context.Context) string    { return "codex" }

func testAgents() agentCatalog {
	return agentCatalog{
		{ID: "claude_code", Name: "Claude Code", Kind: koewire.AgentProviderClaudeCode, Available: true, Login: provider.AgentLoginOK,
			ModelChoice: true, Unattended: true, Models: []provider.AgentModel{{ID: "opus", Name: "Opus"}, {ID: "sonnet", Name: "Sonnet"}}},
		{ID: "codex", Name: "Codex", Kind: koewire.AgentProviderCodex, Available: true, Login: provider.AgentLoginUnknown,
			ModelChoice: true, Unattended: true, Models: []provider.AgentModel{{ID: "gpt-5.5", Name: "GPT-5.5"}, {ID: "gpt-5.5-mini"}}},
		{ID: "opencode", Name: "OpenCode", Kind: koewire.AgentProviderOpencode, Available: true, Login: provider.AgentLoginOK,
			ModelChoice: true, Unattended: true},
		{ID: "gemini", Name: "Gemini CLI", Kind: koewire.AgentProviderAcp, Command: "gemini",
			UnavailableText: koewire.Text{Code: "agent_not_found", Text: "Gemini CLI's gemini command was not found"}},
		{ID: "old", Name: "Old", Kind: koewire.AgentProviderAcp, Unavailable: provider.AgentTooOld, Version: "0.1.0",
			UnavailableText: koewire.Text{Code: "agent_version_too_old", Text: "Old 0.1.0 is too old"}},
		{ID: "grok", Name: "Grok Build", Kind: koewire.AgentProviderAcp, Command: "grok", Available: true, Login: provider.AgentLoginRequired,
			ModelChoice: true, Preview: true},
		{ID: "user-fixed", Name: "Fixed", Kind: koewire.AgentProviderAcp, Available: true},
	}
}

func newAgentSessionTools(t *testing.T) (*Tools, *liveSessions, string) {
	t.Helper()
	tl, live, root := newSessionTools(t)
	tl.deps.Agents = testAgents()
	tl.deps.AgentSettings = agentConfigs{}
	return tl, live, root
}

// create_session runs the agent and the model asked for, as «New
// session» does: the agent's catalogue id, the model as the agent takes it.
func TestCreateSessionWithAgent(t *testing.T) {
	tl, live, root := newAgentSessionTools(t)
	for i, tc := range []struct {
		name               string
		args               Args
		wantAgent, wantMod string
		wantLines          []string
	}{
		{"no agent: the default, as before", Args{}, "", "", nil},
		{"codex", Args{"agent": "codex"}, "codex", "", []string{"Agent: codex"}},
		{"codex with a model in another case", Args{"agent": " codex ", "model": "GPT-5.5-Mini"}, "codex", "gpt-5.5-mini",
			[]string{"Agent: codex", "Model: gpt-5.5-mini"}},
		{"opencode lists no models: any of its own names", Args{"agent": "opencode", "model": "anthropic/claude-sonnet-4"}, "opencode",
			"anthropic/claude-sonnet-4", []string{"Agent: opencode", "Model: anthropic/claude-sonnet-4"}},
		{"a model alone is the default agent's", Args{"model": "Sonnet"}, "claude_code", "sonnet",
			[]string{"Agent: claude_code", "Model: sonnet"}},
		{"Claude Code's full names", Args{"agent": "claude_code", "model": "claude-opus-5-5[1m]"}, "claude_code", "claude-opus-5-5[1m]", nil},
	} {
		// A folder per case, by number: a name may hold a colon, which no
		// file's name on Windows may.
		args := Args{"path": filepath.Join(root, "agents", strconv.Itoa(i))}
		for k, v := range tc.args {
			args[k] = v
		}
		res := run(tl, "create_session", args)
		if isError(res) {
			t.Errorf("%s: %s", tc.name, text(res))
			continue
		}
		_, _, _, _, created := live.snapshot()
		req := created[len(created)-1]
		if req.Agent != tc.wantAgent || req.Model != tc.wantMod || req.Provider != "" {
			t.Errorf("%s: created agent %q model %q provider %q, want %q %q", tc.name, req.Agent, req.Model, req.Provider, tc.wantAgent, tc.wantMod)
		}
		for _, l := range tc.wantLines {
			if !strings.Contains(text(res), "\n"+l+"\n") {
				t.Errorf("%s: %q lacks %q", tc.name, text(res), l)
			}
		}
		if len(tc.wantLines) == 0 && strings.Contains(text(res), "Agent: ") && tc.wantAgent == "" {
			t.Errorf("%s: %q names an agent", tc.name, text(res))
		}
	}
}

// An agent that cannot start, one the catalogue does not have or a model
// the agent does not offer creates nothing: no session, no folder, no
// project, and the error says why and where to look.
func TestCreateSessionAgentRefused(t *testing.T) {
	tl, live, root := newAgentSessionTools(t)
	for _, tc := range []struct {
		name string
		args Args
		want string
	}{
		{"not installed", Args{"agent": "gemini"},
			"Failed to create session: Gemini CLI's gemini command was not found. Nothing was created; list_agents tells which agents can start"},
		{"installed, too old", Args{"agent": "old"},
			"Failed to create session: Old 0.1.0 is too old. Nothing was created; list_agents tells which agents can start"},
		{"asks to sign in", Args{"agent": "grok"},
			"Failed to create session: Grok Build asks you to sign in: sign in with its own CLI (grok login), then start the session again. Nothing was created; list_agents tells which agents can start"},
		{"unknown", Args{"agent": "manualOnly"},
			`Failed to create session: there is no agent "manualOnly". The agents: claude_code, codex, opencode, gemini, old, grok, user-fixed (list_agents tells which can start)`},
		{"a model the agent does not offer", Args{"agent": "codex", "model": "opus"},
			"Failed to create session: Codex does not offer the model opus. Its models: gpt-5.5, gpt-5.5-mini. Nothing was created"},
		{"another agent's model", Args{"agent": "opencode", "model": "sonnet"},
			"Failed to create session: OpenCode does not offer the model sonnet. Nothing was created"},
		{"not a model of the default agent", Args{"model": "gpt-5.5"},
			"Failed to create session: Claude Code does not offer the model gpt-5.5. Its models: opus, sonnet. Nothing was created"},
		{"an agent without a model choice", Args{"agent": "user-fixed", "model": "x"},
			"Failed to create session: Fixed does not let a session choose its model: leave out `model`"},
	} {
		dir := filepath.Join(root, "refused", strings.ReplaceAll(tc.name, " ", "-"))
		args := Args{"path": dir, "project": "Brand new " + tc.name, "prompt": "go"}
		for k, v := range tc.args {
			args[k] = v
		}
		res := run(tl, "create_session", args)
		if !isError(res) || text(res) != tc.want {
			t.Errorf("%s:\n%s\nwant\n%s", tc.name, text(res), tc.want)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s: the folder was created (%v)", tc.name, err)
		}
		if _, ok := tl.findProjectStrict("Brand new " + tc.name); ok {
			t.Errorf("%s: the project was created", tc.name)
		}
	}
	if _, _, _, prompts, created := live.snapshot(); len(created) != 0 || len(prompts) != 0 {
		t.Errorf("created %+v, prompts %v", created, prompts)
	}
}

// create_session without an agent leaves it to the session's project, the
// one it names or the one that holds the folder; a model alone is checked
// against that project's agent, not the default agent of sessions, and one
// it does not offer creates nothing.
func TestCreateSessionInAProjectWithAnAgent(t *testing.T) {
	const projectID = "0d000000-0000-4000-8000-000000000001"
	for _, tc := range []struct {
		name               string
		args               Args
		wantAgent, wantMod string
		refused            string
	}{
		{"nothing said: the project's", Args{}, "", "", ""},
		{"a model of the project's agent", Args{"model": "GPT-5.5-mini"}, "codex", "gpt-5.5-mini", ""},
		{"a model of the default agent of sessions", Args{"model": "opus"}, "", "",
			"Failed to create session: Codex does not offer the model opus. Its models: gpt-5.5, gpt-5.5-mini. Nothing was created"},
		{"another agent with its model", Args{"agent": "claude_code", "model": "opus"}, "claude_code", "opus", ""},
	} {
		for _, named := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, project named %v", tc.name, named), func(t *testing.T) {
				tl, live, root := newAgentSessionTools(t)
				site := filepath.Join(root, "site")
				live.projects = append(live.projects, koewire.Project{ID: projectID, Name: "Site", RootDirectory: &site, Agent: new("codex")})
				dir := filepath.Join(site, "sub")
				args := Args{"path": dir}
				if named {
					dir = filepath.Join(root, "elsewhere")
					args = Args{"path": dir, "project": "Site"}
				}
				for k, v := range tc.args {
					args[k] = v
				}
				res := run(tl, "create_session", args)
				_, _, _, _, created := live.snapshot()
				if tc.refused != "" {
					if !isError(res) || text(res) != tc.refused || len(created) != 0 {
						t.Fatalf("%s\nwant\n%s\ncreated %+v", text(res), tc.refused, created)
					}
					if _, err := os.Stat(dir); !os.IsNotExist(err) {
						t.Fatalf("the folder was created (%v)", err)
					}
					return
				}
				if isError(res) || len(created) != 1 {
					t.Fatalf("%s, created %+v", text(res), created)
				}
				if req := created[0]; req.ProjectID != projectID || req.Agent != tc.wantAgent || req.Model != tc.wantMod {
					t.Fatalf("created in %q with agent %q, model %q", req.ProjectID, req.Agent, req.Model)
				}
			})
		}
	}
}

// Without the agent catalogue create_session takes no agent nor model,
// and still creates with the default one.
func TestCreateSessionAgentWithoutCatalogue(t *testing.T) {
	tl, live, root := newSessionTools(t)
	res := run(tl, "create_session", Args{"path": filepath.Join(root, "x"), "agent": "codex"})
	if want := "Failed to create session: this engine has no agent catalogue: leave out `agent` and `model`"; text(res) != want {
		t.Errorf("= %q, want %q", text(res), want)
	}
	if res := run(tl, "create_session", Args{"path": filepath.Join(root, "y")}); isError(res) {
		t.Errorf("default = %q", text(res))
	}
	if _, _, _, _, created := live.snapshot(); len(created) != 1 {
		t.Errorf("created = %+v", created)
	}
	if res := run(tl, "list_agents", Args{}); text(res) != "Failed to list agents: the agent catalogue is not available" {
		t.Errorf("list_agents = %q", text(res))
	}
}

// list_agents is the catalogue in its order, with what an agent needs to
// choose one.
func TestListAgents(t *testing.T) {
	tl, _, _ := newAgentSessionTools(t)
	res := run(tl, "list_agents", Args{})
	if isError(res) {
		t.Fatal(text(res))
	}
	var got []map[string]any
	if err := json.Unmarshal([]byte(text(res)), &got); err != nil {
		t.Fatalf("%v: %s", err, text(res))
	}
	want := []map[string]any{
		{"id": "claude_code", "name": "Claude Code", "installed": true, "login": "ok", "can_start": true,
			"default_for_sessions": true, "in_plans": true, "models": []any{"opus", "sonnet"}},
		{"id": "codex", "name": "Codex", "installed": true, "login": "unchecked", "can_start": true,
			"default_for_plans": true, "in_plans": true, "models": []any{"gpt-5.5", "gpt-5.5-mini"}, "default_model": "gpt-5.5"},
		{"id": "opencode", "name": "OpenCode", "installed": true, "login": "ok", "can_start": true, "in_plans": true,
			"hidden_in_new_session": true},
		{"id": "gemini", "name": "Gemini CLI", "installed": false, "login": "", "can_start": false,
			"why_not": "Gemini CLI's gemini command was not found", "in_plans": false, "model_choice": false},
		{"id": "old", "name": "Old", "installed": true, "login": "", "can_start": false,
			"why_not": "Old 0.1.0 is too old", "in_plans": false, "model_choice": false},
		{"id": "grok", "name": "Grok Build", "installed": true, "login": "required", "can_start": false,
			"why_not": "Grok Build asks you to sign in: sign in with its own CLI (grok login), then start the session again", "in_plans": false, "preview": true},
		{"id": "user-fixed", "name": "Fixed", "installed": true, "login": "", "can_start": true, "in_plans": false, "model_choice": false},
	}
	if g, w := canonicalJSON(t, got), canonicalJSON(t, want); g != w {
		t.Errorf("list_agents =\n%s\nwant\n%s", g, w)
	}
}

func canonicalJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
