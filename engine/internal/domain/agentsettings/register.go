// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentsettings

import (
	"errors"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// Events is how the settings' changes reach the clients.
type Events struct {
	// Publish sends an engine-wide event to every client
	// (agents.settings_changed).
	Publish func(koewire.Message)
	// CatalogChanged publishes the catalogue again (agents.changed): a
	// default mode or model changed, and the entries show the effective
	// ones.
	CatalogChanged func()
	// Changed hears of every change, after it is saved and published
	// (the plans apply it).
	Changed func()
}

// Register answers agents.settings, agents.update_settings and
// agents.import_settings with s; the registry checks the roles (the import is the Mac app's alone). Every change
// reaches the clients through ev. A rejected change is invalid_params with
// its localized text as detail. They are unavailable when s is nil.
func Register(reg *rpc.Registry, s *Store, ev Events) {
	if s != nil {
		s.events = ev
	}
	rpc.Handle(reg, koewire.RPCAgentsSettings, func(call rpc.Call, _ *koewire.AgentsSettingsParams) (*koewire.AgentsSettingsResult, error) {
		if s == nil {
			return nil, errUnavailable
		}
		return &koewire.AgentsSettingsResult{Settings: s.Settings(call.Ctx).KoeWire()}, nil
	})
	rpc.Handle(reg, koewire.RPCAgentsUpdateSettings, func(call rpc.Call, p *koewire.AgentsUpdateSettingsParams) (*koewire.AgentsUpdateSettingsResult, error) {
		if s == nil {
			return nil, errUnavailable
		}
		st, ch, err := s.Update(call.Ctx, updateOf(p))
		if err != nil {
			return nil, rpcError(err)
		}
		out := st.KoeWire()
		ev.changed(out, ch)
		return &koewire.AgentsUpdateSettingsResult{Settings: out, Changed: ch.Any}, nil
	})
	rpc.Handle(reg, koewire.RPCAgentsImportSettings, func(call rpc.Call, p *koewire.AgentsImportSettingsParams) (*koewire.AgentsImportSettingsResult, error) {
		if s == nil {
			return nil, errUnavailable
		}
		st, done, ch, err := s.Import(call.Ctx, Import{PermissionMode: p.PermissionMode, CoAuthorship: p.CoAuthorship})
		if err != nil {
			return nil, rpcError(err)
		}
		out := st.KoeWire()
		ev.changed(out, ch)
		return &koewire.AgentsImportSettingsResult{
			Settings:              out,
			PermissionModeApplied: done.PermissionMode,
			CoAuthorshipApplied:   done.CoAuthorship,
		}, nil
	})
}

var errUnavailable = rpc.New(koewire.RPCErrorCodeUnavailable, "the agent settings are not available")

// changed publishes what a change ch to st changed.
func (ev Events) changed(st koewire.AgentSettings, ch Changes) {
	if !ch.Any {
		return
	}
	if ev.Publish != nil {
		ev.Publish(&koewire.AgentsSettingsChanged{Settings: st})
	}
	if ch.Catalog && ev.CatalogChanged != nil {
		ev.CatalogChanged()
	}
	if ev.Changed != nil {
		ev.Changed()
	}
}

// rpcError answers a rejected change: invalid_params with its text as
// detail (an unknown agent included, which agents.remove calls not_found).
func rpcError(err error) error {
	var se *Error
	if errors.As(err, &se) {
		return rpc.Fail(koewire.RPCErrorCodeInvalidParams, se.Text.Text, se.Text)
	}
	var ae *provider.AgentError
	if errors.As(err, &ae) {
		return rpc.Fail(koewire.RPCErrorCodeInvalidParams, ae.Err.Error(), ae.Text)
	}
	return err
}

// updateOf is the Update agents.update_settings asks for.
func updateOf(p *koewire.AgentsUpdateSettingsParams) Update {
	u := Update{
		SessionAgent:    p.SessionAgent,
		PlanAgent:       p.PlanAgent,
		CoAuthorship:    p.CoAuthorship,
		StartOnUse:      p.StartOnUse,
		RestoreSessions: p.RestoreSessions,
		Reset:           fields(p.Reset),
	}
	for _, a := range p.Agents {
		u.Agents = append(u.Agents, AgentUpdate{
			ID:             a.ID,
			PermissionMode: a.PermissionMode,
			Model:          a.Model,
			Effort:         a.Effort,
			NewSession:     a.NewSession,
			Plans:          a.Plans,
			ResetAll:       a.ResetAll != nil && *a.ResetAll,
			Reset:          fields(a.Reset),
		})
	}
	return u
}

func fields(in []koewire.AgentSettingsField) []Field {
	out := make([]Field, len(in))
	for i, f := range in {
		out[i] = Field(f)
	}
	return out
}

// KoeWire is the settings as KoeWire sends them (AgentSettings).
func (s Settings) KoeWire() koewire.AgentSettings {
	out := koewire.AgentSettings{
		SessionAgent:      s.SessionAgent,
		SessionAgentSaved: optTrue(s.SessionAgentSaved != ""),
		PlanAgent:         s.PlanAgent,
		PlanAgentSaved:    optTrue(s.PlanAgentSaved != ""),
		CoAuthorship:      s.CoAuthorship,
		CoAuthorshipSaved: optTrue(s.CoAuthorshipSaved),
		Agents:            make([]koewire.AgentConfig, 0, len(s.Agents)),
		StartOnUse:        new(s.StartOnUse),
		RestoreSessions:   new(s.RestoreSessions),
	}
	for _, a := range s.Agents {
		out.Agents = append(out.Agents, a.KoeWire())
	}
	return out
}

// KoeWire is the agent's configuration as KoeWire sends it (AgentConfig).
func (c AgentConfig) KoeWire() koewire.AgentConfig {
	out := koewire.AgentConfig{
		ID:              c.ID,
		PermissionMode:  optString(c.PermissionMode),
		Model:           optString(c.Model),
		EffectiveModel:  optString(c.EffectiveModel),
		Effort:          optString(c.Effort),
		EffectiveEffort: optString(c.EffectiveEffort),
		NewSession:      c.NewSession,
		NewSessionSaved: optTrue(c.NewSessionSaved),
		Plans:           c.Plans,
		PlansSaved:      optTrue(c.PlansSaved),
	}
	out.EffectivePermissionMode = optString(c.EffectivePermissionMode)
	return out
}

// optTrue is a pointer to true, or nil (absent: false).
func optTrue(b bool) *bool {
	if !b {
		return nil
	}
	return new(true)
}

// optString is a pointer to v, or nil when it is empty.
func optString[T ~string](v T) *T {
	if v == "" {
		return nil
	}
	return &v
}
