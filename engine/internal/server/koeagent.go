// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"errors"
	"log/slog"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The KoeWire methods of Koe's agent: koe.agent reads
// the setting and the agents that could run Koe, and koe.update_agent
// changes it. Only the user's clients change it (x-auth): neither a script
// nor a session, so Koe's own tools cannot.

// KoeAgents is the session manager as the methods of Koe's agent use it.
type KoeAgents interface {
	KoeAgents(ctx context.Context) []session.KoeAgentOption
	CurrentKoeAgent() string
	KoeAgentStateOf(ctx context.Context, id string) session.KoeAgentState
	ChangeKoeAgent(ctx context.Context, id string) (bool, error)
}

// RegisterKoeAgent registers koe.agent and koe.update_agent on reg.
func RegisterKoeAgent(ctx context.Context, reg *rpc.Registry, mgr KoeAgents, log *slog.Logger) {
	rpc.Handle(reg, koewire.RPCKoeAgent, func(rpc.Call, *koewire.KoeAgentParams) (*koewire.KoeAgentResult, error) {
		out := &koewire.KoeAgentResult{Agents: []koewire.KoeAgentOption{}}
		for _, o := range mgr.KoeAgents(ctx) {
			out.Agents = append(out.Agents, koewire.KoeAgentOption{
				Agent: o.Info.ID, Name: o.Info.Name, Provider: o.Info.Kind, State: koeAgentStateToKoeWire(o.State),
			})
		}
		if id := mgr.CurrentKoeAgent(); id != "" {
			st := koeAgentStateToKoeWire(mgr.KoeAgentStateOf(ctx, id))
			out.Agent, out.State = &id, &st
		}
		return out, nil
	})
	rpc.Handle(reg, koewire.RPCKoeUpdateAgent, func(c rpc.Call, p *koewire.KoeUpdateAgentParams) (*koewire.KoeUpdateAgentResult, error) {
		changed, err := mgr.ChangeKoeAgent(ctx, p.Agent)
		if err != nil {
			return nil, KoeAgentRefusal(err)
		}
		role, client := rpc.RoleUnauthenticated, ""
		if c.Principal != nil {
			role, client = c.Principal.Role, c.Principal.ClientID
		}
		log.Info("koe: a client changes Koe's agent", "role", string(role), "client", client, "agent", p.Agent, "changed", changed)
		return &koewire.KoeUpdateAgentResult{Agent: mgr.CurrentKoeAgent(), Changed: changed}, nil
	})
}

// koeAgentStateToKoeWire is st as KoeWire says it: an agent the catalogue no longer
// has is not installed.
func koeAgentStateToKoeWire(st session.KoeAgentState) koewire.KoeAgentState {
	if st == session.KoeAgentUnknown {
		return koewire.KoeAgentStateNotInstalled
	}
	return koewire.KoeAgentState(st)
}

// KoeAgentRefusal is err, a refused change of Koe's agent, as KoeWire says it:
// invalid_params for an agent that cannot run Koe, conflict while Koe is
// busy; any other error is the engine's.
func KoeAgentRefusal(err error) error {
	if ae, ok := errors.AsType[*session.KoeAgentError](err); ok {
		return rpc.Fail(koewire.RPCErrorCodeInvalidParams, ae.Error(), ae.Text())
	}
	if be, ok := errors.AsType[*session.KoeBusyError](err); ok {
		return rpc.Fail(koewire.RPCErrorCodeConflict, be.Error(), texts.KoeAgentBusy())
	}
	if errors.Is(err, session.ErrKoeAgentNoSetting) {
		return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "%s", err.Error())
	}
	return err
}
