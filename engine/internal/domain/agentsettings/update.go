// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentsettings

import (
	"context"
	"errors"
	"slices"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Field names a value that can go back to its default (reset).
type Field string

// The common fields.
const (
	FieldSessionAgent    Field = "session_agent"
	FieldPlanAgent       Field = "plan_agent"
	FieldStartOnUse      Field = "start_on_use"
	FieldRestoreSessions Field = "restore_sessions"
	FieldCoAuthorship    Field = "co_authorship"
)

// Each agent's fields.
const (
	FieldPermissionMode Field = "permission_mode"
	FieldModel          Field = "model"
	FieldEffort         Field = "effort"
	FieldNewSession     Field = "new_session"
	FieldPlans          Field = "plans"
)

// Update is a partial change of the settings: nil fields stay as they
// are. Resets apply first, then the values given.
type Update struct {
	SessionAgent    *string
	PlanAgent       *string
	StartOnUse      *bool
	RestoreSessions *bool
	CoAuthorship    *bool
	// Reset are the common fields that go back to their default.
	Reset  []Field
	Agents []AgentUpdate
}

// AgentUpdate is a partial change of one agent's configuration.
type AgentUpdate struct {
	ID             string
	PermissionMode *koewire.PermissionMode
	Model          *string
	Effort         *string
	NewSession     *bool
	Plans          *bool
	// ResetAll: every value of the agent goes back to its default.
	ResetAll bool
	// Reset are the fields that go back to their default.
	Reset []Field
}

// Changes say what an update changed.
type Changes struct {
	// Any: something changed (agents.settings_changed).
	Any bool
	// Catalog: a default mode, model or effort changed, so the catalogue's entries
	// changed too (agents.changed).
	Catalog bool
}

// ErrInvalid is the sentinel of every rejected change.
var ErrInvalid = errors.New("invalid agent settings")

// Error is a rejected change: it wraps ErrInvalid and carries its
// localized text (an RpcError's detail).
type Error struct{ Text koewire.Text }

func (e *Error) Error() string { return e.Text.Text }
func (e *Error) Unwrap() error { return ErrInvalid }

func invalid(t koewire.Text) error { return &Error{Text: t} }

// Update applies u as a whole: the result is checked against the
// catalogue before anything is saved, and an invalid one changes nothing
// (an *Error, or an *provider.AgentError for an unknown agent).
func (s *Store) Update(ctx context.Context, u Update) (Settings, Changes, error) {
	infos := s.catalog.List(ctx)
	var ch Changes
	err := s.file.Update(func(v *saved) error {
		before := view(*v, infos)
		if err := apply(v, u, infos); err != nil {
			return err
		}
		if err := validate(*v, infos); err != nil {
			return err
		}
		ch = diff(before, view(*v, infos))
		if !ch.Any {
			return jsonfile.ErrUnchanged
		}
		return nil
	})
	if err != nil {
		return Settings{}, Changes{}, err
	}
	return view(s.file.Snapshot(), infos), ch, nil
}

func apply(v *saved, u Update, infos []provider.AgentInfo) error {
	for _, f := range u.Reset {
		switch f {
		case FieldSessionAgent:
			v.SessionAgent = ""
		case FieldPlanAgent:
			v.PlanAgent = ""
		case FieldStartOnUse:
			v.StartOnUse = nil
		case FieldRestoreSessions:
			v.RestoreSessions = new(true)
		case FieldCoAuthorship:
			v.CoAuthorshipOff = nil
		}
	}
	if u.SessionAgent != nil {
		if _, ok := lookup(infos, *u.SessionAgent); !ok {
			return provider.AgentUnknownError(*u.SessionAgent)
		}
		v.SessionAgent = *u.SessionAgent
	}
	if u.PlanAgent != nil {
		if _, ok := lookup(infos, *u.PlanAgent); !ok {
			return provider.AgentUnknownError(*u.PlanAgent)
		}
		v.PlanAgent = *u.PlanAgent
	}
	if u.StartOnUse != nil {
		v.StartOnUse = new(*u.StartOnUse)
	}
	if u.RestoreSessions != nil {
		v.RestoreSessions = new(*u.RestoreSessions)
	}
	if u.CoAuthorship != nil {
		v.CoAuthorshipOff = new(!*u.CoAuthorship)
	}
	for _, au := range u.Agents {
		info, ok := lookup(infos, au.ID)
		if !ok {
			return provider.AgentUnknownError(au.ID)
		}
		a, err := applyAgent(v.Agents[au.ID], au, info)
		if err != nil {
			return err
		}
		if v.Agents == nil {
			v.Agents = map[string]savedAgent{}
		}
		v.Agents[au.ID] = a
		if a.empty() {
			delete(v.Agents, au.ID)
		}
	}
	return nil
}

func applyAgent(a savedAgent, u AgentUpdate, info provider.AgentInfo) (savedAgent, error) {
	if u.ResetAll {
		a = savedAgent{}
	}
	for _, f := range u.Reset {
		switch f {
		case FieldPermissionMode:
			a.PermissionMode = ""
		case FieldModel:
			a.Model = ""
		case FieldEffort:
			a.Effort = ""
		case FieldNewSession:
			a.Hidden = nil
		case FieldPlans:
			a.Plans = nil
		}
	}
	if u.PermissionMode != nil {
		if !slices.Contains(info.PermissionModes, *u.PermissionMode) {
			return a, invalid(texts.AgentSettingsModeNotOffered(info.Name, string(*u.PermissionMode)))
		}
		a.PermissionMode = *u.PermissionMode
	}
	if u.Model != nil {
		if len(info.Models) == 0 {
			return a, invalid(texts.AgentSettingsNoModels(info.Name))
		}
		if !offersModel(info, *u.Model) {
			return a, invalid(texts.AgentSettingsModelNotOffered(info.Name, *u.Model))
		}
		a.Model = *u.Model
	}
	if u.Effort != nil {
		if !offersEffort(info, *u.Effort) {
			return a, invalid(texts.AgentSettingsEffortNotOffered(info.Name, *u.Effort))
		}
		a.Effort = *u.Effort
	}
	if u.NewSession != nil {
		a.Hidden = new(!*u.NewSession)
	}
	if u.Plans != nil {
		if *u.Plans && !info.Unattended {
			return a, invalid(texts.AgentSettingsNotUnattended(info.Name))
		}
		a.Plans = new(*u.Plans)
	}
	return a, nil
}

// validate checks the saved defaults agree with the agents' switches: the
// default session agent shows in «New session», the default plan agent is
// allowed in plans.
func validate(v saved, infos []provider.AgentInfo) error {
	s := view(v, infos)
	if v.SessionAgent != "" {
		if c, ok := s.Agent(v.SessionAgent); ok && !c.NewSession {
			return invalid(texts.AgentSettingsDefaultHidden(name(infos, v.SessionAgent)))
		}
	}
	if v.PlanAgent != "" {
		if c, ok := s.Agent(v.PlanAgent); ok && !c.Plans {
			return invalid(texts.AgentSettingsDefaultNotInPlans(name(infos, v.PlanAgent)))
		}
	}
	return nil
}

// diff is what changed from a to b.
func diff(a, b Settings) Changes {
	var ch Changes
	if a.SessionAgent != b.SessionAgent || a.SessionAgentSaved != b.SessionAgentSaved ||
		a.PlanAgent != b.PlanAgent || a.PlanAgentSaved != b.PlanAgentSaved ||
		a.StartOnUse != b.StartOnUse ||
		a.RestoreSessions != b.RestoreSessions || a.RestoreSessionsSaved != b.RestoreSessionsSaved ||
		a.CoAuthorship != b.CoAuthorship || a.CoAuthorshipSaved != b.CoAuthorshipSaved {
		ch.Any = true
	}
	for i := range b.Agents {
		x, y := a.Agents[i], b.Agents[i]
		if x.PermissionMode != y.PermissionMode || x.EffectivePermissionMode != y.EffectivePermissionMode ||
			x.Model != y.Model || x.EffectiveModel != y.EffectiveModel ||
			x.Effort != y.Effort || x.EffectiveEffort != y.EffectiveEffort {
			ch.Any, ch.Catalog = true, true
		}
		if x.NewSession != y.NewSession || x.NewSessionSaved != y.NewSessionSaved ||
			x.Plans != y.Plans || x.PlansSaved != y.PlansSaved {
			ch.Any = true
		}
	}
	return ch
}

func lookup(infos []provider.AgentInfo, id string) (provider.AgentInfo, bool) {
	i := slices.IndexFunc(infos, func(info provider.AgentInfo) bool { return info.ID == id })
	if i < 0 {
		return provider.AgentInfo{}, false
	}
	return infos[i], true
}

func name(infos []provider.AgentInfo, id string) string {
	if info, ok := lookup(infos, id); ok && info.Name != "" {
		return info.Name
	}
	return id
}

// Import is what the Mac kept before the engine had agent settings.
type Import struct {
	// PermissionMode is the Mac's one mode for every agent ("default" too);
	// nil when it sends none.
	PermissionMode *koewire.PermissionMode
	// CoAuthorship: the Mac kept the AI co-authorship; nil when it sends
	// none.
	CoAuthorship *bool
}

// Imported says what an import applied.
type Imported struct {
	PermissionMode bool
	CoAuthorship   bool
}

// Import applies the Mac's values only where the engine has none saved:
// its mode as Claude Code's default mode (skipped when Claude Code does
// not offer it) and its co-authorship. Repeating it changes nothing.
func (s *Store) Import(ctx context.Context, in Import) (Settings, Imported, Changes, error) {
	infos := s.catalog.List(ctx)
	var done Imported
	var ch Changes
	err := s.file.Update(func(v *saved) error {
		before := view(*v, infos)
		done = Imported{}
		if in.PermissionMode != nil && v.Agents[ClaudeCode].PermissionMode == "" {
			if info, ok := lookup(infos, ClaudeCode); ok && slices.Contains(info.PermissionModes, *in.PermissionMode) {
				if v.Agents == nil {
					v.Agents = map[string]savedAgent{}
				}
				a := v.Agents[ClaudeCode]
				a.PermissionMode = *in.PermissionMode
				v.Agents[ClaudeCode] = a
				done.PermissionMode = true
			} else {
				s.log.Info("agent settings: the Mac's permission mode is not one Claude Code offers; not imported", "mode", *in.PermissionMode)
			}
		}
		if in.CoAuthorship != nil && v.CoAuthorshipOff == nil {
			v.CoAuthorshipOff = new(!*in.CoAuthorship)
			done.CoAuthorship = true
		}
		ch = diff(before, view(*v, infos))
		if !done.PermissionMode && !done.CoAuthorship {
			return jsonfile.ErrUnchanged
		}
		return nil
	})
	if err != nil {
		return Settings{}, Imported{}, Changes{}, err
	}
	return view(s.file.Snapshot(), infos), done, ch, nil
}

// Forget deletes the settings of the agent with that id (the user removed
// it from the catalogue): a default agent that was it goes back to the
// default. changed tells whether anything was saved for it.
func (s *Store) Forget(id string) (changed bool, err error) {
	err = s.file.Update(func(v *saved) error {
		if _, ok := v.Agents[id]; ok {
			delete(v.Agents, id)
			changed = true
		}
		if v.SessionAgent == id {
			v.SessionAgent, changed = "", true
		}
		if v.PlanAgent == id {
			v.PlanAgent, changed = "", true
		}
		if !changed {
			return jsonfile.ErrUnchanged
		}
		return nil
	})
	return changed, err
}
