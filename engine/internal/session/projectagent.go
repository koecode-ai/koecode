// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// A project's own agent and model (Project.agent, Project.model). The agent
// is one more link of the chain that chooses a new session's agent
// (createAgent, defaultAgent); the model goes with it (modelFor). The plans
// take them through their own chain (plans.defaultAgent).

// ErrModelWithoutAgent: a project is given a model and has no agent.
var ErrModelWithoutAgent = errors.New("a project's model without an agent")

// projectDefault is what a project gives a new session that names no agent
// or no model; zero for none.
type projectDefault struct{ agent, model string }

// projectDefaultOf is p's.
func projectDefaultOf(p koewire.Project) projectDefault {
	var d projectDefault
	if p.Agent != nil {
		d.agent = *p.Agent
	}
	if p.Model != nil {
		d.model = *p.Model
	}
	return d
}

// projectDefaultFor is the one of the project of a new session of req; none
// for Koe, which is in no project.
func (m *Manager) projectDefaultFor(req CreateRequest) projectDefault {
	if req.Orchestrator || req.ProjectID == "" {
		return projectDefault{}
	}
	p, ok := m.Project(req.ProjectID)
	if !ok {
		return projectDefault{}
	}
	return projectDefaultOf(p)
}

// modelFor is the model of a new session that runs the agent of kind (kept
// its kept catalogue id, createAgent): asked, the one it asks for, else the
// project's when that is the project's agent, else none. It is saved with
// the session, so a later change of the project does not change it.
func (d projectDefault) modelFor(asked string, kind koewire.AgentProvider, kept string) string {
	if strings.TrimSpace(asked) != "" || d.agent == "" || d.agent != catalogID(kind, kept) {
		return asked
	}
	return d.model
}

// catalogID is the catalogue id of the agent of a session of kind that
// keeps the id kept (keptAgent): a native agent's is its kind.
func catalogID(kind koewire.AgentProvider, kept string) string {
	if kept != "" {
		return kept
	}
	return string(kind)
}

// NewSessionAgent is the catalogue id of the agent a new session of the
// project ("": of none) runs when it names neither an agent nor a provider:
// the one Create gives it. Its error is Create's, when no agent can run.
func (m *Manager) NewSessionAgent(ctx context.Context, projectID string) (string, error) {
	return m.startingAgent(ctx, m.projectDefaultFor(CreateRequest{ProjectID: projectID}))
}

// startingAgent is NewSessionAgent for a project with the default def. It
// logs nothing of an agent it passes over: no session starts here.
func (m *Manager) startingAgent(ctx context.Context, def projectDefault) (string, error) {
	kind, kept, err := m.createAgent(ctx, CreateRequest{}, def, slog.New(slog.DiscardHandler))
	if err != nil {
		return "", err
	}
	return catalogID(kind, kept), nil
}

// StartingAgents is NewSessionAgent for every project, and for one without
// an agent of its own (one not made yet): agents.starting, with which a
// form shows the agent a session will run before it is made. An agent is
// absent when none can run, and Create refuses the session.
func (m *Manager) StartingAgents(ctx context.Context) *koewire.AgentsStartingResult {
	// The projects that share an agent start on the same one: each is
	// looked up once.
	known := map[string]*string{}
	starting := func(def projectDefault) *string {
		id, ok := known[def.agent]
		if !ok {
			agent, _ := m.startingAgent(ctx, def) // "" when none can run
			id = koewire.OptString(agent)
			known[def.agent] = id
		}
		return id
	}
	projects := m.Projects()
	res := &koewire.AgentsStartingResult{Agent: starting(projectDefault{}), Projects: make([]koewire.ProjectStartingAgent, 0, len(projects))}
	for _, p := range projects {
		res.Projects = append(res.Projects, koewire.ProjectStartingAgent{ProjectID: p.ID, Agent: starting(projectDefaultOf(p))})
	}
	return res
}

// CheckProjectAgent is agent (a catalogue id) and model as a project keeps
// them; both may be "". An agent the catalogue does not have, or a model it
// does not offer, is an *provider.AgentError (ErrAgentUnknown,
// ErrModelNotOffered); so is a model without an agent
// (ErrModelWithoutAgent). An agent that is not installed is fine: the
// project's sessions run it once it is.
func (m *Manager) CheckProjectAgent(ctx context.Context, agent, model string) (string, string, error) {
	agent, model = strings.TrimSpace(agent), strings.TrimSpace(model)
	if agent == "" {
		if model != "" {
			return "", "", &provider.AgentError{Err: ErrModelWithoutAgent, Text: texts.ProjectModelWithoutAgent()}
		}
		return "", "", nil
	}
	info, ok := provider.LookupAgent(ctx, m.cfg.Agents, agent)
	if !ok {
		return "", "", provider.AgentUnknownError(agent)
	}
	model, err := provider.ChooseModel(info, model)
	if err != nil {
		return "", "", err
	}
	return agent, model, nil
}

// ChangeProjectAgent is the agent and the model the project keeps after a
// change that gives agent, model or both (nil: not given), checked
// (CheckProjectAgent) and not saved. Another agent, or none, leaves the
// model it had behind.
func (m *Manager) ChangeProjectAgent(ctx context.Context, p koewire.Project, agent, model *string) (string, string, error) {
	d := projectDefaultOf(p)
	if agent != nil {
		if id := strings.TrimSpace(*agent); id != d.agent {
			d = projectDefault{agent: id}
		}
	}
	if model != nil {
		d.model = *model
	} else if agent != nil && d == projectDefaultOf(p) {
		return d.agent, d.model, nil // the agent it has: nothing to check
	}
	return m.CheckProjectAgent(ctx, d.agent, d.model)
}
