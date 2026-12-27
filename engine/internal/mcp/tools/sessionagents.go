// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"fmt"
	"strings"

	"koecode.ai/engine/internal/domain/agentsettings"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The agents a session may create a session with: list_agents reads the
// engine's agent catalogue, the one agents.list serves the apps, with the
// user's agent settings; create_session's `agent` and `model` are checked
// against it before anything is created.

// AgentSettings are the user's agent settings (*agentsettings.Store): each
// agent's configuration and the default agents of sessions and of plans.
type AgentSettings interface {
	For(info provider.AgentInfo) agentsettings.AgentConfig
	SessionAgent(ctx context.Context) string
	PlanAgent(ctx context.Context) string
}

func (t *Tools) addSessionAgentTools() {
	t.funcs["list_agents"] = tool("list_agents", toolSpec{
		unavailable: unless("the agent catalogue is not available", func() bool { return t.deps.Agents != nil }),
		failed:      heading("Failed to list agents: "),
	}, t.listAgents)
}

// MARK: - list_agents

// listAgents is the catalogue, in its order, as the agent needs it to
// choose: whether a session of each can start now and why not, its models,
// and the defaults.
func (t *Tools) listAgents(c Call, _ Args) (*koewire.McpCallResult, error) {
	sessionAgent, planAgent := t.defaultAgents(c.Ctx)
	infos := t.deps.Agents.List(c.Ctx)
	out := make([]map[string]any, 0, len(infos))
	for _, info := range infos {
		d := map[string]any{
			"id":        info.ID,
			"name":      agentName(info),
			"installed": info.Installed(),
			"login":     string(info.Login),
		}
		if err := provider.AgentCanRun(info); err != nil {
			d["can_start"] = false
			d["why_not"] = err.Error()
		} else {
			d["can_start"] = true
		}
		if info.ID == sessionAgent {
			d["default_for_sessions"] = true
		}
		if info.ID == planAgent {
			d["default_for_plans"] = true
		}
		var config agentsettings.AgentConfig
		if t.deps.AgentSettings != nil {
			config = t.deps.AgentSettings.For(info)
		} else {
			config = agentsettings.AgentConfig{NewSession: true, Plans: info.Unattended}
		}
		d["in_plans"] = config.Plans
		if !config.NewSession {
			// The user hid it from «New session»: it can still be asked for.
			d["hidden_in_new_session"] = true
		}
		if !info.ModelChoice {
			d["model_choice"] = false
		} else if len(info.Models) > 0 {
			models := make([]string, 0, len(info.Models))
			for _, m := range info.Models {
				models = append(models, m.ID)
			}
			d["models"] = models
		}
		if config.EffectiveModel != "" {
			d["default_model"] = config.EffectiveModel
		}
		if info.Preview {
			d["preview"] = true
		}
		if info.Limitations.Text != "" {
			d["limitations"] = info.Limitations.Text
		}
		out = append(out, d)
	}
	return Text(jsonText(out)), nil
}

// defaultAgents are the catalogue ids of the default agent of sessions and
// of plans: the settings', else Claude Code.
func (t *Tools) defaultAgents(ctx context.Context) (sessions, plans string) {
	if t.deps.AgentSettings == nil {
		return provider.DefaultAgent, provider.DefaultAgent
	}
	return t.deps.AgentSettings.SessionAgent(ctx), t.deps.AgentSettings.PlanAgent(ctx)
}

func agentName(info provider.AgentInfo) string {
	if info.Name != "" {
		return info.Name
	}
	return info.ID
}

// MARK: - create_session's agent

// sessionAgent checks create_session's `agent` and `model` before anything
// is created, as «New session» lets the user choose: an agent of the
// catalogue that can start now (provider.AgentCanRun) and a model it
// offers (provider.ChooseModel). A model without an agent is
// one of the agent a session of its project ("": of none) runs when it
// names none (Lifecycle.NewSessionAgent). It answers the agent's catalogue
// id and the model as the agent takes it; both "" when none was asked for,
// so the session gets its project's agent and model, or the defaults.
func (t *Tools) sessionAgent(ctx context.Context, projectID, id, model string) (string, string, error) {
	id, model = strings.TrimSpace(id), strings.TrimSpace(model)
	if id == "" && model == "" {
		return "", "", nil
	}
	if t.deps.Agents == nil {
		return "", "", toolFailure("this engine has no agent catalogue: leave out `agent` and `model`")
	}
	if id == "" {
		var err error
		if id, err = t.deps.Lifecycle.NewSessionAgent(ctx, projectID); err != nil {
			return "", "", toolFailure(err.Error() + ". Nothing was created; list_agents tells which agents can start")
		}
	}
	info, ok := provider.LookupAgent(ctx, t.deps.Agents, id)
	if !ok {
		return "", "", toolFailure(fmt.Sprintf("there is no agent %q. The agents: %s (list_agents tells which can start)",
			id, strings.Join(t.agentIDs(ctx), ", ")))
	}
	if err := provider.AgentCanRun(info); err != nil {
		return "", "", toolFailure(err.Error() + ". Nothing was created; list_agents tells which agents can start")
	}
	if model == "" {
		return id, "", nil
	}
	if !info.ModelChoice {
		return "", "", toolFailure(agentName(info) + " does not let a session choose its model: leave out `model`")
	}
	chosen, err := provider.ChooseModel(info, model)
	if err != nil {
		msg := err.Error()
		if ids := modelIDs(info); len(ids) > 0 {
			msg += ". Its models: " + strings.Join(ids, ", ")
		}
		return "", "", toolFailure(msg + ". Nothing was created")
	}
	return id, chosen, nil
}

// agentIDs are the catalogue's ids, in its order.
func (t *Tools) agentIDs(ctx context.Context) []string {
	infos := t.deps.Agents.List(ctx)
	ids := make([]string, 0, len(infos))
	for _, info := range infos {
		ids = append(ids, info.ID)
	}
	return ids
}

func modelIDs(info provider.AgentInfo) []string {
	ids := make([]string, 0, len(info.Models))
	for _, m := range info.Models {
		ids = append(ids, m.ID)
	}
	return ids
}
