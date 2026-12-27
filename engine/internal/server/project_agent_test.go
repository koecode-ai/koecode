// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// A project's own agent and model over KoeWire:
// project.create, project.update, project.list and project.upsert.

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// setupCatalog has Claude Code, which runs here, and Codex, which is not
// installed, each with its models.
func setupCatalog() fixedCatalog {
	return fixedCatalog{
		{ID: "claude_code", Kind: koewire.AgentProviderClaudeCode, Name: "Claude Code", Available: true, ModelChoice: true},
		{ID: "codex", Kind: koewire.AgentProviderCodex, Name: "Codex", ModelChoice: true,
			UnavailableText: texts.AgentNotFound("Codex", "codex"),
			Models:          []provider.AgentModel{{ID: "gpt-5.5"}}},
	}
}

func optional(p *string) string {
	if p == nil {
		return "absent"
	}
	return *p
}

// wantProjectAgent checks the project's agent and model, "absent" for none.
func wantProjectAgent(t *testing.T, what string, p koewire.Project, agent, model string) {
	t.Helper()
	if optional(p.Agent) != agent || optional(p.Model) != model {
		t.Errorf("%s: agent %s, model %s; want %s, %s", what, optional(p.Agent), optional(p.Model), agent, model)
	}
}

// The agent and the model are set when the project is created, changed and
// removed, and stay when a change does not name them; every answer, the list
// and the project.upsert another client gets carry them.
func TestKoeWireProjectAgent(t *testing.T) {
	f := newDispatchFixtureWith(t, script.Script{}, func(c *session.Config) { c.Agents = setupCatalog() })
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), false)

	created := rpctest.Decode[koewire.ProjectCreateResult](t, a.Call(koewire.MethodProjectCreate,
		&koewire.ProjectCreateParams{Name: "Web", RootDirectory: f.cwd, Agent: new("claude_code"), Model: new("Opus")})).Project
	wantProjectAgent(t, "project.create", created, "claude_code", "opus")

	for _, c := range []struct {
		name                      string
		setName, setAgent, setMod *string
		agent, model              string
	}{
		{name: "another model", setMod: new("sonnet"), agent: "claude_code", model: "sonnet"},
		{name: "only the name", setName: new("Site"), agent: "claude_code", model: "sonnet"},
		{name: "the agent it has", setAgent: new("claude_code"), agent: "claude_code", model: "sonnet"},
		{name: "another agent, not installed", setAgent: new("codex"), agent: "codex", model: "absent"},
		{name: "its model", setMod: new("gpt-5.5"), agent: "codex", model: "gpt-5.5"},
		{name: "no model", setMod: new(""), agent: "codex", model: "absent"},
		{name: "another agent with its model", setAgent: new("claude_code"), setMod: new("haiku"), agent: "claude_code", model: "haiku"},
		{name: "no agent", setAgent: new(""), agent: "absent", model: "absent"},
	} {
		res := rpctest.Decode[koewire.ProjectUpdateResult](t, a.Call(koewire.MethodProjectUpdate,
			&koewire.ProjectUpdateParams{ProjectID: created.ID, Name: c.setName, Agent: c.setAgent, Model: c.setMod}))
		wantProjectAgent(t, c.name, res.Project, c.agent, c.model)
		list := rpctest.Decode[koewire.ProjectListResult](t, a.Call(koewire.MethodProjectList, &koewire.ProjectListParams{}))
		wantProjectAgent(t, c.name+", project.list", list.Projects[0], c.agent, c.model)
		if c.name == "the agent it has" {
			continue // nothing changed: no project.upsert
		}
		testclient.ExpectKoeWireAfter(t, b, nil, func(m *koewire.ProjectUpsert) bool {
			if m.Project.Rev != res.Project.Rev {
				return false
			}
			wantProjectAgent(t, c.name+", project.upsert", m.Project, c.agent, c.model)
			return true
		})
	}
}

// agents.starting says the agent each project's next session runs, and the
// one of a project without its own, and session.create starts that one: the
// project's own when it can run, else the engine's.
func TestKoeWireAgentsStarting(t *testing.T) {
	f := newDispatchFixtureWith(t, script.Script{}, func(c *session.Config) { c.Agents = setupCatalog() })
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	var projects []koewire.Project
	for _, agent := range []*string{nil, new("claude_code"), new("codex")} { // Codex is not installed
		projects = append(projects, rpctest.Decode[koewire.ProjectCreateResult](t, a.Call(koewire.MethodProjectCreate,
			&koewire.ProjectCreateParams{Name: "P" + optional(agent), RootDirectory: t.TempDir(), Agent: agent})).Project)
	}
	said := rpctest.Decode[koewire.AgentsStartingResult](t, a.Call(koewire.MethodAgentsStarting, &koewire.AgentsStartingParams{}))
	if optional(said.Agent) != "claude_code" || len(said.Projects) != len(projects) {
		t.Fatalf("agents.starting: %s and %d projects", optional(said.Agent), len(said.Projects))
	}
	for i, p := range projects {
		if said.Projects[i].ProjectID != p.ID || optional(said.Projects[i].Agent) != "claude_code" {
			t.Errorf("%s: %s", p.Name, optional(said.Projects[i].Agent))
		}
		made := rpctest.Decode[koewire.SessionCreateResult](t, a.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{Cwd: p.RootDirectory, ProjectID: p.ID})).Session
		if made.Provider == nil || string(*made.Provider) != optional(said.Projects[i].Agent) {
			t.Errorf("%s: started %v", p.Name, made.Provider)
		}
	}
}

// An agent the catalogue does not have, a model without an agent and a
// model the agent does not offer are refused whole, with a text of the
// catalogue: no project is made, nor its folder, and none is changed.
func TestKoeWireProjectAgentRefused(t *testing.T) {
	f := newDispatchFixtureWith(t, script.Script{}, func(c *session.Config) { c.Agents = setupCatalog() })
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	refused := func(what string, e *koewire.RPCError, text string) {
		t.Helper()
		if e == nil || e.Code != koewire.RPCErrorCodeInvalidParams || e.Detail == nil || e.Detail.Code != text {
			t.Errorf("%s: %+v, want invalid_params with %s", what, e, text)
		}
	}
	for _, c := range []struct {
		name         string
		agent, model *string
		text         string
	}{
		{"unknown agent", new("gone"), nil, texts.CodeAgentUnknown},
		{"a model without an agent", nil, new("opus"), texts.CodeProjectModelWithoutAgent},
		{"another agent's model", new("codex"), new("opus"), texts.CodeAgentModelNotOffered},
		{"not a model of the default agent", new("claude_code"), new("gpt-5.5"), texts.CodeAgentModelNotOffered},
	} {
		root := filepath.Join(t.TempDir(), "new")
		res := a.Call(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{Name: "Web", RootDirectory: root, Agent: c.agent, Model: c.model})
		refused("project.create: "+c.name, res.Error, c.text)
		if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the folder was made (%v)", c.name, err)
		}
	}
	if n, m := len(f.m.Projects()), len(f.m.Sessions()); n != 0 || m != 0 {
		t.Fatalf("%d projects, %d sessions after refused ones", n, m)
	}

	bare := rpctest.Decode[koewire.ProjectCreateResult](t, a.Call(koewire.MethodProjectCreate,
		&koewire.ProjectCreateParams{Name: "Bare", RootDirectory: t.TempDir()})).Project
	set := rpctest.Decode[koewire.ProjectCreateResult](t, a.Call(koewire.MethodProjectCreate,
		&koewire.ProjectCreateParams{Name: "Set", RootDirectory: t.TempDir(), Agent: new("codex"), Model: new("gpt-5.5")})).Project
	for _, c := range []struct {
		name         string
		project      koewire.Project
		agent, model *string
		text         string
	}{
		{"unknown agent", set, new("gone"), nil, texts.CodeAgentUnknown},
		{"a model without an agent", bare, nil, new("opus"), texts.CodeProjectModelWithoutAgent},
		{"a model with the agent removed", set, new(""), new("gpt-5.5"), texts.CodeProjectModelWithoutAgent},
		{"a model the project's agent does not offer", set, nil, new("opus"), texts.CodeAgentModelNotOffered},
		{"the old model with another agent", set, new("claude_code"), new("gpt-5.5"), texts.CodeAgentModelNotOffered},
	} {
		res := a.Call(koewire.MethodProjectUpdate, &koewire.ProjectUpdateParams{ProjectID: c.project.ID, Name: new("Other"), Agent: c.agent, Model: c.model})
		refused("project.update: "+c.name, res.Error, c.text)
		now, _ := f.m.Project(c.project.ID)
		if now.Name != c.project.Name || now.Rev != c.project.Rev {
			t.Errorf("%s: the project changed: %+v", c.name, now)
		}
		wantProjectAgent(t, c.name, now, optional(c.project.Agent), optional(c.project.Model))
	}
}
