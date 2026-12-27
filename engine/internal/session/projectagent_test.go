// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// projectAgents is fourAgents with the models each offers, and missing-acp, an
// ACP agent that is not installed.
func projectAgents() listCatalog {
	cat := append(fourAgents(), provider.AgentInfo{ID: "missing-acp", Kind: koewire.AgentProviderAcp})
	for i := range cat {
		cat[i].ModelChoice = true
	}
	cat[1].Models = []provider.AgentModel{{ID: "gpt-5.5"}}
	return cat
}

// setProjectAgent gives the project an agent and a model as the registry
// may hold them, also ones the catalogue no longer has.
func setProjectAgent(t *testing.T, m *session.Manager, id, agent, model string) {
	t.Helper()
	if err := m.UpdateProject(id, func(p *koewire.Project) { p.Agent, p.Model = koewire.OptString(agent), koewire.OptString(model) }); err != nil {
		t.Fatal(err)
	}
}

// deref is *p, "" for nil.
func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// agentOf is the catalogue id of the agent of rec.
func agentOf(rec session.Record) string {
	if rec.Session.Agent != nil {
		return *rec.Session.Agent
	}
	if rec.Session.Provider == nil {
		return ""
	}
	return string(*rec.Session.Provider)
}

// The agent and the model of a new session: its own, else its project's
// agent while that one can run, else as without a project's agent; the
// project's model only when the session runs the project's agent and asks
// for none. NewSessionAgent says the same agent before the session exists.
func TestProjectAgentOfNewSession(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name                       string
		projectAgent, projectModel string
		req                        session.CreateRequest
		agent, model               string
	}{
		{"none of its own", "", "", session.CreateRequest{}, "opencode", ""},
		{"native", "codex", "gpt-5.5", session.CreateRequest{}, "codex", "gpt-5.5"},
		{"native without a model", "codex", "", session.CreateRequest{}, "codex", ""},
		{"ACP", "gemini", "gemini-pro", session.CreateRequest{}, "gemini", "gemini-pro"},
		{"unknown to the catalogue", "gone", "m", session.CreateRequest{}, "opencode", ""},
		{"not installed", "missing-acp", "m", session.CreateRequest{}, "opencode", ""},
		{"a model of the session", "codex", "gpt-5.5", session.CreateRequest{Model: "other"}, "codex", "other"},
		{"another agent", "codex", "gpt-5.5", session.CreateRequest{Agent: "gemini"}, "gemini", ""},
		{"another provider", "codex", "gpt-5.5", session.CreateRequest{Provider: koewire.AgentProviderClaudeCode}, "claude_code", ""},
		{"the same agent, named", "codex", "gpt-5.5", session.CreateRequest{Agent: "codex"}, "codex", "gpt-5.5"},
		{"the same provider, named", "codex", "gpt-5.5", session.CreateRequest{Provider: koewire.AgentProviderCodex}, "codex", "gpt-5.5"},
		{"another ACP agent", "gemini", "gemini-pro", session.CreateRequest{Agent: "qwen"}, "qwen", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			cat := append(projectAgents(), provider.AgentInfo{ID: "qwen", Kind: koewire.AgentProviderAcp, Available: true, ModelChoice: true})
			e := newLaunchEngine(t, cat)
			e.d.session = "opencode"
			p, _, err := e.m.NewProject(ctx, session.NewProjectRequest{Name: "Web", Root: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			setProjectAgent(t, e.m, p.ID, c.projectAgent, c.projectModel)
			if c.req.Agent == "" && c.req.Provider == "" {
				if id, err := e.m.NewSessionAgent(ctx, p.ID); err != nil || id != c.agent {
					t.Errorf("NewSessionAgent = %q, %v; want %q", id, err, c.agent)
				}
			}
			req := c.req
			req.Cwd, req.ProjectID = t.TempDir(), p.ID
			rec, err := e.m.Create(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			if got := agentOf(rec); got != c.agent {
				t.Fatalf("agent %q, want %q", got, c.agent)
			}
			if got := e.opened(t, *rec.Session.Provider, rec.ID()).Model; got != c.model {
				t.Fatalf("started with the model %q, want %q", got, c.model)
			}
		})
	}
}

// What StartingAgents announces for each project, and for one without an
// agent of its own, is the agent that Create then starts: also when the
// project's, or the default agent of sessions, cannot run. With none that
// can, it announces none and Create refuses the session.
func TestStartingAgentsAreTheOnesThatStart(t *testing.T) {
	ctx := context.Background()
	own := []string{"", "codex", "gemini", "missing-acp", "gone"} // missing-acp is not installed, gone is in no catalogue
	for _, c := range []struct {
		name, session string
		missing       []string
		byDefault     string
		want          []string // by own
	}{
		{"a default agent of sessions", "opencode", nil, "opencode", []string{"opencode", "codex", "gemini", "opencode", "opencode"}},
		{"it cannot run either", "missing-acp", nil, "claude_code", []string{"claude_code", "codex", "gemini", "claude_code", "claude_code"}},
		{"the projects' are gone", "opencode", []string{"codex", "gemini"}, "opencode", []string{"opencode", "opencode", "opencode", "opencode", "opencode"}},
		{"none can run", "opencode", []string{"claude_code", "opencode", "codex", "gemini"}, "", make([]string, len(own))},
	} {
		t.Run(c.name, func(t *testing.T) {
			cat := projectAgents()
			for i := range cat {
				cat[i].Available = cat[i].Available && !slices.Contains(c.missing, cat[i].ID)
			}
			e := newLaunchEngine(t, cat)
			e.d.session = c.session
			for i, agent := range own {
				p, _, err := e.m.NewProject(ctx, session.NewProjectRequest{Name: fmt.Sprint("P", i), Root: t.TempDir()})
				if err != nil {
					t.Fatal(err)
				}
				setProjectAgent(t, e.m, p.ID, agent, "")
			}
			said := e.m.StartingAgents(ctx)
			if deref(said.Agent) != c.byDefault {
				t.Errorf("without an agent of its own: %q, want %q", deref(said.Agent), c.byDefault)
			}
			projects := e.m.Projects()
			if len(said.Projects) != len(projects) {
				t.Fatalf("%d projects announced, want %d", len(said.Projects), len(projects))
			}
			for i, p := range projects {
				got := said.Projects[i]
				if got.ProjectID != p.ID || deref(got.Agent) != c.want[i] {
					t.Errorf("project with %q: announced %+v %q, want %q", own[i], got.ProjectID, deref(got.Agent), c.want[i])
				}
				rec, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), ProjectID: p.ID})
				if (err != nil) != (got.Agent == nil) {
					t.Fatalf("project with %q: announced %q, Create: %v", own[i], deref(got.Agent), err)
				}
				if err == nil && agentOf(rec) != deref(got.Agent) {
					t.Errorf("project with %q: announced %q, started %q", own[i], deref(got.Agent), agentOf(rec))
				}
			}
		})
	}
}

// The main session of a new project follows the same rule, with the agent
// the project is created with: also when that one cannot run, and when no
// agent can.
func TestProjectAgentOfItsMainSession(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name                       string
		projectAgent, projectModel string
		main                       session.CreateRequest
		nothingInstalled           bool
		agent, model               string
	}{
		{name: "none of its own", agent: "opencode"},
		{name: "native", projectAgent: "codex", projectModel: "gpt-5.5", agent: "codex", model: "gpt-5.5"},
		{name: "ACP", projectAgent: "gemini", projectModel: "gemini-pro", agent: "gemini", model: "gemini-pro"},
		{name: "not installed", projectAgent: "missing-acp", projectModel: "m", agent: "opencode"},
		{name: "another agent", projectAgent: "codex", projectModel: "gpt-5.5", main: session.CreateRequest{Agent: "gemini"}, agent: "gemini"},
		{name: "a model of its own", projectAgent: "codex", projectModel: "gpt-5.5", main: session.CreateRequest{Model: " other "}, agent: "codex", model: "other"},
		{name: "another agent with a model", projectAgent: "codex", projectModel: "gpt-5.5", main: session.CreateRequest{Agent: "gemini", Model: "gemini-pro"}, agent: "gemini", model: "gemini-pro"},
		{name: "nothing installed", projectAgent: "codex", projectModel: "gpt-5.5", nothingInstalled: true, agent: "opencode"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cat := projectAgents()
			if c.nothingInstalled {
				for i := range cat {
					cat[i].Available = false
				}
			}
			e := newLaunchEngine(t, cat)
			e.d.session = "opencode"
			p, main, err := e.m.NewProject(ctx, session.NewProjectRequest{Name: "Web", Root: t.TempDir(),
				Agent: c.projectAgent, Model: c.projectModel, Main: c.main})
			if err != nil {
				t.Fatal(err)
			}
			if deref(p.Agent) != c.projectAgent || deref(p.Model) != c.projectModel {
				t.Fatalf("project's agent %q, model %q", deref(p.Agent), deref(p.Model))
			}
			if agentOf(main) != c.agent || main.Model != c.model {
				t.Fatalf("main session on %q with %q, want %q with %q", agentOf(main), main.Model, c.agent, c.model)
			}
		})
	}
}

// A project created with an agent or a model it cannot keep is refused
// whole: no project, no session, no folder.
func TestNewProjectAgentRefused(t *testing.T) {
	e := newLaunchEngine(t, projectAgents())
	for _, c := range []struct {
		agent, model string
		want         error
	}{
		{"gone", "", provider.ErrAgentUnknown},
		{"", "gpt-5.5", session.ErrModelWithoutAgent},
		{"codex", "opus", provider.ErrModelNotOffered},
	} {
		root := filepath.Join(t.TempDir(), "new")
		_, _, err := e.m.NewProject(context.Background(), session.NewProjectRequest{Name: "Web", Root: root, MakeRoot: true, Agent: c.agent, Model: c.model})
		if !errors.Is(err, c.want) {
			t.Errorf("%q %q: %v, want %v", c.agent, c.model, err, c.want)
		}
		if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%q %q: the folder was made (%v)", c.agent, c.model, err)
		}
	}
	if len(e.m.Projects()) != 0 || len(e.m.Sessions()) != 0 {
		t.Errorf("%d projects, %d sessions", len(e.m.Projects()), len(e.m.Sessions()))
	}
}

// The project's agent and model are of the sessions created from then on:
// one that exists resumes with its own after the project changes.
func TestProjectAgentChangeKeepsItsSessions(t *testing.T) {
	ctx := context.Background()
	e := newLaunchEngine(t, projectAgents())
	p, _, err := e.m.NewProject(ctx, session.NewProjectRequest{Name: "Web", Root: t.TempDir(), Agent: "codex", Model: "gpt-5.5"})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), ProjectID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	setProjectAgent(t, e.m, p.ID, "gemini", "gemini-pro")
	if err := e.m.Close(ctx, rec.ID()); err != nil {
		t.Fatal(err)
	}
	waitStopped(t, e.m, rec.ID())
	if err := e.m.Resume(ctx, rec.ID()); err != nil {
		t.Fatal(err)
	}
	if got := e.opened(t, koewire.AgentProviderCodex, rec.ID()).Model; got != "gpt-5.5" {
		t.Fatalf("resumed with the model %q, want its own", got)
	}
}

// Who follows the projects' agents hears of another one, or of another
// model of the same, with the agent it was, and of no other change.
func TestProjectAgentChangedIsTold(t *testing.T) {
	var told []string
	e := newLaunchEngine(t, projectAgents(), func(c *session.Config) {
		c.ProjectAgentChanged = func(_, was string) { told = append(told, was) }
	})
	p, _, err := e.m.NewProject(context.Background(), session.NewProjectRequest{Name: "Web", Root: t.TempDir(), Agent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	setProjectAgent(t, e.m, p.ID, "codex", "gpt-5.5")
	if err := e.m.UpdateProject(p.ID, func(p *koewire.Project) { p.Name = "Site" }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(told, []string{"codex"}) {
		t.Fatalf("told %q of another model and another name, want the model's alone", told)
	}
	setProjectAgent(t, e.m, p.ID, "gemini", "")
	setProjectAgent(t, e.m, p.ID, "", "")
	if !slices.Equal(told, []string{"codex", "codex", "gemini"}) {
		t.Fatalf("told %q", told)
	}
}

// Koe is in no project: it takes neither the agent nor the model of one,
// also when it is asked for in a project.
func TestKoeTakesNoProjectAgent(t *testing.T) {
	ctx := context.Background()
	e := newLaunchEngine(t, projectAgents())
	p, _, err := e.m.NewProject(ctx, session.NewProjectRequest{Name: "Web", Root: t.TempDir(), Agent: "codex", Model: "gpt-5.5"})
	if err != nil {
		t.Fatal(err)
	}
	koe, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), ProjectID: p.ID, Orchestrator: true})
	if err != nil {
		t.Fatal(err)
	}
	if agentOf(koe) != "claude_code" || koe.Model != "" {
		t.Fatalf("Koe on %q with the model %q", agentOf(koe), koe.Model)
	}
}

// The registry keeps the project's agent and model; one written before they
// existed opens as it was, its project without them, and its new sessions
// run what they ran.
func TestProjectAgentInTheRegistry(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	const before = `{
  "version": 2,
  "projects": [{"id": "0b1c2d3e-4f50-6172-8394-a5b6c7d8e9f0", "name": "Web", "color": "blue", "icon": "globe",
    "root_directory": "/tmp/web", "sort_order": 1}],
  "sessions": []
}`
	if err := os.WriteFile(filepath.Join(dir, session.RegistryFile), []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	open := func() *launchEngine {
		e := newLaunchEngine(t, projectAgents(), func(c *session.Config) { c.StateDir = dir })
		e.d.session = "opencode"
		return e
	}
	e := open()
	if e.m.Recovered() != "" {
		t.Fatal("the registry was set aside")
	}
	p := e.m.Projects()[0]
	if p.Name != "Web" || p.Agent != nil || p.Model != nil {
		t.Fatalf("project %+v", p)
	}
	in, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), ProjectID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if agentOf(in) != "opencode" || in.Model != "" || agentOf(out) != agentOf(in) || out.Model != in.Model {
		t.Fatalf("a session in the project runs %q %q, one outside %q %q", agentOf(in), in.Model, agentOf(out), out.Model)
	}

	setProjectAgent(t, e.m, p.ID, "codex", "gpt-5.5")
	if err := e.m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if p := open().m.Projects()[0]; deref(p.Agent) != "codex" || deref(p.Model) != "gpt-5.5" {
		t.Fatalf("reopened: agent %q, model %q", deref(p.Agent), deref(p.Model))
	}
}

// A model without an agent says so with a text of its own.
func TestModelWithoutAgentText(t *testing.T) {
	e := newLaunchEngine(t, projectAgents())
	_, _, err := e.m.CheckProjectAgent(context.Background(), " ", "opus")
	var ae *provider.AgentError
	if !errors.As(err, &ae) || ae.Text.Code != texts.CodeProjectModelWithoutAgent {
		t.Fatalf("%v", err)
	}
}
