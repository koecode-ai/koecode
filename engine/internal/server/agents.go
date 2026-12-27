// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// AgentDefaults are the default permission mode, model and effort a new
// session of the agent info describes takes when it has none of its own:
// the user's agent settings over the catalogue's own. The catalogue's
// entries show them (CatalogAgent.default_permission_mode, default_model
// and default_effort).
type AgentDefaults func(info provider.AgentInfo) (mode koewire.PermissionMode, model, effort string)

// AgentsOptions are what agents.* needs besides the catalogue.
type AgentsOptions struct {
	// Defaults are the effective defaults of each agent; nil: the
	// catalogue's own, and no default model.
	Defaults AgentDefaults
	// Removed is called after agents.remove removed the agent with that id
	// (its settings go too).
	Removed func(id string)
	// Listed is called on each agents.list, before the answer: the engine
	// refreshes what the list shows (Claude Code's models) in the
	// background.
	Listed func()
	// SubscriptionUsage is the meter's agents with a window
	// (agents.subscription_usage); refresh also asks the agents again
	// when the figures may be old. nil: none.
	SubscriptionUsage func(refresh bool) []koewire.SubscriptionUsage
}

// RegisterAgents answers agents.list, agents.add, agents.remove and
// agents.subscription_usage with the agent catalogue c; unavailable when
// c is nil. The catalogue's errors
// keep their localized text as the RpcError's detail.
func RegisterAgents(reg *rpc.Registry, c provider.AgentCatalog, opts AgentsOptions) {
	rpc.Handle(reg, koewire.RPCAgentsList, func(call rpc.Call, _ *koewire.AgentsListParams) (*koewire.AgentsListResult, error) {
		if c == nil {
			return nil, errNoAgentCatalog
		}
		if opts.Listed != nil {
			opts.Listed()
		}
		return &koewire.AgentsListResult{Agents: CatalogAgents(c.List(call.Ctx), opts.Defaults)}, nil
	})
	rpc.Handle(reg, koewire.RPCAgentsAdd, func(call rpc.Call, p *koewire.AgentsAddParams) (*koewire.AgentsAddResult, error) {
		if c == nil {
			return nil, errNoAgentCatalog
		}
		info, err := c.Add(call.Ctx, p.Name, p.Command, p.Args)
		if err != nil {
			return nil, agentRPCError(err)
		}
		return &koewire.AgentsAddResult{Agent: CatalogAgent(info, opts.Defaults)}, nil
	})
	rpc.Handle(reg, koewire.RPCAgentsRemove, func(call rpc.Call, p *koewire.AgentsRemoveParams) (*koewire.AgentsRemoveResult, error) {
		if c == nil {
			return nil, errNoAgentCatalog
		}
		if err := c.Remove(call.Ctx, p.ID); err != nil {
			return nil, agentRPCError(err)
		}
		if opts.Removed != nil {
			opts.Removed(p.ID)
		}
		return &koewire.AgentsRemoveResult{}, nil
	})
	rpc.Handle(reg, koewire.RPCAgentsSubscriptionUsage, func(_ rpc.Call, p *koewire.AgentsSubscriptionUsageParams) (*koewire.AgentsSubscriptionUsageResult, error) {
		agents := []koewire.SubscriptionUsage{}
		if opts.SubscriptionUsage != nil {
			agents = opts.SubscriptionUsage(p.Refresh != nil && *p.Refresh)
		}
		return &koewire.AgentsSubscriptionUsageResult{Agents: agents}, nil
	})
}

var errNoAgentCatalog = rpc.New(koewire.RPCErrorCodeUnavailable, "the agent catalogue is not available")

// agentRPCError answers an error of the catalogue: an unknown id is
// not_found, every other *provider.AgentError invalid_params, both with
// its text as detail.
func agentRPCError(err error) error {
	var ae *provider.AgentError
	if !errors.As(err, &ae) {
		return err
	}
	code := koewire.RPCErrorCodeInvalidParams
	if errors.Is(err, provider.ErrAgentUnknown) {
		code = koewire.RPCErrorCodeNotFound
	}
	return rpc.Fail(code, ae.Err.Error(), ae.Text)
}

// startFailedText is why a session's agent did not start, for the
// RpcError's detail: the agent's own text when it says one (signing in, an
// agent the user removed), else session_start_failed with err's message.
func startFailedText(err error) koewire.Text {
	var se *provider.StartError
	if errors.As(err, &se) && se.Message.Code != "" {
		return se.Message
	}
	return texts.SessionStartFailed(err.Error())
}

// CatalogAgents is the KoeWire form of the catalogue's agents, in their order,
// with the effective defaults d (nil: the catalogue's own).
func CatalogAgents(infos []provider.AgentInfo, d AgentDefaults) []koewire.CatalogAgent {
	out := make([]koewire.CatalogAgent, 0, len(infos))
	for _, info := range infos {
		out = append(out, CatalogAgent(info, d))
	}
	return out
}

// CatalogAgent is the KoeWire form of one agent of the catalogue, with the
// effective defaults d (nil: the catalogue's own).
func CatalogAgent(info provider.AgentInfo, d AgentDefaults) koewire.CatalogAgent {
	a := koewire.CatalogAgent{
		ID:              info.ID,
		Name:            info.Name,
		Provider:        info.Kind,
		Origin:          info.Origin,
		Installed:       info.Installed(),
		Login:           info.Login,
		Limitations:     optText(info.Limitations),
		Unavailable:     optText(info.UnavailableText),
		LastError:       optText(info.LastError),
		PermissionModes: info.PermissionModes,
	}
	if command := provider.LoginCommand(info.ID); info.Origin == provider.AgentIncluded && command != "" {
		a.LoginCommand = new(command)
	}
	if info.Preview {
		a.Preview = new(true)
	}
	if info.Version != "" {
		a.Version = new(info.Version)
	}
	if info.InstallURL != "" {
		a.InstallURL = new(info.InstallURL)
	}
	if info.Command != "" {
		a.Command = new(info.Command)
		a.Args = info.Args
	}
	mode, model, effort := info.DefaultPermissionMode, "", ""
	if d != nil {
		mode, model, effort = d(info)
	}
	if effort != "" {
		a.DefaultEffort = new(effort)
	}
	for _, e := range info.Efforts {
		name := e.Name
		if name == "" {
			name = e.ID
		}
		a.Efforts = append(a.Efforts, koewire.PlanModelOption{Value: e.ID, DisplayName: name})
	}
	if mode != "" {
		a.DefaultPermissionMode = new(mode)
	}
	if model != "" {
		a.DefaultModel = new(model)
	}
	for _, m := range info.Models {
		name := m.Name
		if name == "" {
			name = m.ID
		}
		a.Models = append(a.Models, koewire.PlanModelOption{Value: m.ID, DisplayName: name})
	}
	if info.AutoKind != "" {
		a.AutoKind = new(info.AutoKind)
	}
	return a
}

// optText is t, or nil when it is the zero Text.
func optText(t koewire.Text) *koewire.Text {
	if t.Code == "" {
		return nil
	}
	return &t
}
