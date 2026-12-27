// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentsettings

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// FileName is the settings' file inside the engine's agents folder
// (<state>/agents, next to the user's agents).
const FileName = "settings.json"

// ClaudeCode is the catalogue id of the agent that is the default of
// sessions and plans when it can run (the user's rule: Claude Code by
// default when there are several).
const ClaudeCode = provider.DefaultAgent

// saved is the settings' file: the values kept across restarts. A missing or
// empty field is the default.
type saved struct {
	SessionAgent    string `json:"session_agent,omitempty"`
	PlanAgent       string `json:"plan_agent,omitempty"`
	StartOnUse      *bool  `json:"start_on_use,omitempty"`
	RestoreSessions *bool  `json:"restore_sessions,omitempty"`
	// CoAuthorshipOff: commits drop the AI co-authorship. nil is not saved
	// (the default: it is left out, as with true).
	CoAuthorshipOff *bool `json:"co_authorship_off,omitempty"`
	// Agents are each agent's saved values, by catalogue id.
	Agents map[string]savedAgent `json:"agents,omitempty"`
}

// savedAgent is one agent's saved values; zero fields are not saved.
type savedAgent struct {
	PermissionMode koewire.PermissionMode `json:"permission_mode,omitempty"`
	Model          string                 `json:"model,omitempty"`
	// Effort is the default effort, one of the agent's efforts.
	Effort string `json:"effort,omitempty"`
	// Hidden: it does not show in «New session».
	Hidden *bool `json:"hidden,omitempty"`
	// Plans: whether plans may use it.
	Plans *bool `json:"plans,omitempty"`
}

func (a savedAgent) empty() bool {
	return a.PermissionMode == "" && a.Model == "" && a.Effort == "" && a.Hidden == nil && a.Plans == nil
}

// Settings are the agent settings as clients read them: what is saved and
// what applies.
type Settings struct {
	// SessionAgent is the default agent of new sessions (effective);
	// SessionAgentSaved is the one saved, "" when none.
	SessionAgent      string
	SessionAgentSaved string
	// PlanAgent is the default agent of plans (effective); PlanAgentSaved
	// the one saved.
	PlanAgent            string
	PlanAgentSaved       string
	StartOnUse           bool
	RestoreSessions      bool
	RestoreSessionsSaved bool
	// CoAuthorship: commits keep the AI co-authorship; false unless the
	// user turned it on. CoAuthorshipSaved: the value is saved.
	CoAuthorship      bool
	CoAuthorshipSaved bool
	// Agents are one per catalogue agent, in the catalogue's order.
	Agents []AgentConfig
}

// Agent is the configuration of the agent with that id; false when the
// catalogue has none.
func (s Settings) Agent(id string) (AgentConfig, bool) {
	i := slices.IndexFunc(s.Agents, func(a AgentConfig) bool { return a.ID == id })
	if i < 0 {
		return AgentConfig{}, false
	}
	return s.Agents[i], true
}

// AgentConfig is one agent's configuration: what is saved and what
// applies.
type AgentConfig struct {
	ID string
	// PermissionMode is the saved default mode, "" when none;
	// EffectivePermissionMode the one new sessions take: the saved one
	// while the agent offers it, else the catalogue's.
	PermissionMode          koewire.PermissionMode
	EffectivePermissionMode koewire.PermissionMode
	// Model is the saved default model, "" when none; EffectiveModel the
	// one new sessions take: the saved one while the agent offers it, else
	// "" (the agent's choice).
	Model          string
	EffectiveModel string
	// Effort is the saved default effort, "" when none; EffectiveEffort
	// the one new sessions take: the saved one while the agent offers it,
	// else "" (the agent's own).
	Effort          string
	EffectiveEffort string
	// NewSession: it shows in «New session»; NewSessionSaved: it is saved.
	NewSession      bool
	NewSessionSaved bool
	// Plans: plans may use it (never when it cannot run unattended);
	// PlansSaved: it is saved.
	Plans      bool
	PlansSaved bool
}

// Store keeps the agent settings. It is safe for concurrent use.
type Store struct {
	file    *jsonfile.File[saved]
	catalog provider.AgentCatalog
	log     *slog.Logger
	events  Events
}

// Open opens the settings in dir/settings.json against the catalogue c. A
// missing file is the defaults; an unreadable one is moved aside, with a
// log line, and the defaults apply.
func Open(dir string, c provider.AgentCatalog, log *slog.Logger) (*Store, error) {
	if log == nil {
		log = slog.Default()
	}
	f, recovered, err := jsonfile.Open[saved](filepath.Join(dir, FileName), jsonfile.Options[saved]{})
	if err != nil {
		return nil, err
	}
	if recovered != "" {
		log.Warn("agent settings: the file could not be read; moved aside, the defaults apply", "moved_to", recovered)
	}
	return &Store{file: f, catalog: c, log: log}, nil
}

// Path is the settings' file.
func (s *Store) Path() string { return s.file.Path() }

// Settings are the settings now, one entry per catalogue agent.
func (s *Store) Settings(ctx context.Context) Settings {
	return view(s.file.Snapshot(), s.catalog.List(ctx))
}

// For is the configuration of the agent info describes (a catalogue
// entry), without looking for any CLI.
func (s *Store) For(info provider.AgentInfo) AgentConfig {
	var a savedAgent
	s.file.View(func(v *saved) { a = v.Agents[info.ID] })
	return agentConfig(info, a)
}

// PlansAllowed says plans may use the agent info describes (never one
// that cannot run unattended).
func (s *Store) PlansAllowed(info provider.AgentInfo) bool { return s.For(info).Plans }

// LaunchDefaults are the default permission mode and model a new or
// resumed session of the agent info describes takes when it has none of
// its own. A saved value the agent no longer offers is not used (the
// catalogue's default applies) and a log line says so.
func (s *Store) LaunchDefaults(info provider.AgentInfo) (mode koewire.PermissionMode, model string) {
	c := s.For(info)
	if c.PermissionMode != "" && c.PermissionMode != c.EffectivePermissionMode {
		s.log.Warn("agent settings: the agent no longer offers its saved default mode; its own default applies",
			"agent", info.ID, "saved", c.PermissionMode, "applied", c.EffectivePermissionMode)
	}
	if c.Model != "" && c.EffectiveModel == "" {
		s.log.Warn("agent settings: the agent no longer offers its saved default model; it chooses its own",
			"agent", info.ID, "saved", c.Model)
	}
	return c.EffectivePermissionMode, c.EffectiveModel
}

// LaunchEffort is the effort a session of the agent info describes is
// launched with: the saved default while the agent offers it, else ""
// (the agent's own). A saved level the agent no longer offers is ignored
// with a log line.
func (s *Store) LaunchEffort(info provider.AgentInfo) string {
	c := s.For(info)
	if c.Effort != "" && c.EffectiveEffort == "" {
		s.log.Warn("agent settings: the agent no longer offers its saved default effort; it uses its own",
			"agent", info.ID, "saved", c.Effort)
	}
	return c.EffectiveEffort
}

func (v *saved) restoreSessions() bool { return v.RestoreSessions == nil || *v.RestoreSessions }

func (v *saved) startOnUse() bool { return v.StartOnUse == nil || *v.StartOnUse }

func (s *Store) StartOnUse() (on bool) {
	s.file.View(func(v *saved) { on = v.startOnUse() })
	return
}

// RestoreSessions also distinguishes an unsaved preference for the one-time Mac import.
func (s *Store) RestoreSessions() (on, savedValue bool) {
	s.file.View(func(v *saved) {
		on, savedValue = v.restoreSessions(), v.RestoreSessions != nil
	})
	return
}

// CoAuthorship tells whether commits keep the AI co-authorship: only when
// the user turned it on (saved); off by default.
func (s *Store) CoAuthorship() bool {
	on := false
	s.file.View(func(v *saved) { on = coAuthorship(*v) })
	return on
}

// coAuthorship is the co-authorship of v: on only when saved on.
func coAuthorship(v saved) bool { return v.CoAuthorshipOff != nil && !*v.CoAuthorshipOff }

// DisableCommitAttribution tells whether commits drop the AI co-authorship:
// the «no AI attribution» rule of every session and plan worker
// (provider.SessionConfig and plans.RunConfig.DisableCommitAttribution).
func (s *Store) DisableCommitAttribution() bool { return !s.CoAuthorship() }

// SessionAgent is the default agent of new sessions now.
func (s *Store) SessionAgent(ctx context.Context) string { return s.Settings(ctx).SessionAgent }

// PlanAgent is the default agent of plans now.
func (s *Store) PlanAgent(ctx context.Context) string { return s.Settings(ctx).PlanAgent }

// PlanAgentAmong is PlanAgent with the catalogue's agents as infos has
// them, without reading any.
func (s *Store) PlanAgentAmong(infos []provider.AgentInfo) string {
	return view(s.file.Snapshot(), infos).PlanAgent
}

// RememberSession keeps the automatic choice only when the new session
// actually used it. A project or a one-off choice cannot nominate another.
func (s *Store) RememberSession(id string) {
	s.remember(id, FieldSessionAgent)
}

// RememberPlan is the same for a plan with a step that uses the default.
func (s *Store) RememberPlan(id string) {
	s.remember(id, FieldPlanAgent)
}

func (s *Store) remember(id string, field Field) {
	var skip bool
	s.file.View(func(v *saved) {
		skip = field == FieldSessionAgent && v.SessionAgent != "" || field == FieldPlanAgent && v.PlanAgent != ""
	})
	if skip {
		return
	}
	infos := s.catalog.List(context.Background())
	if info, ok := lookup(infos, id); !ok || provider.AgentCanRun(info) != nil {
		return // Never pin the placeholder for an empty catalogue.
	}
	var changed bool
	err := s.file.Update(func(v *saved) error {
		// Check and save together so a concurrent settings change wins.
		st := view(*v, infos)
		cfg, _ := st.Agent(id)
		session := v.SessionAgent == "" && st.SessionAgent == id && cfg.NewSession
		plan := v.PlanAgent == "" && st.PlanAgent == id && cfg.Plans
		if field == FieldSessionAgent && !session || field == FieldPlanAgent && !plan {
			return jsonfile.ErrUnchanged
		}
		if session {
			v.SessionAgent = id
		}
		if plan {
			v.PlanAgent = id
		}
		changed = true
		return nil
	})
	if err != nil {
		s.log.Warn("could not save default agents", "err", err)
	} else if changed {
		s.events.changed(view(s.file.Snapshot(), infos).KoeWire(), Changes{Any: true})
	}
}

// view is the settings v against the catalogue's agents infos.
func view(v saved, infos []provider.AgentInfo) Settings {
	out := Settings{
		SessionAgentSaved:    v.SessionAgent,
		PlanAgentSaved:       v.PlanAgent,
		StartOnUse:           v.startOnUse(),
		RestoreSessionsSaved: v.RestoreSessions != nil,
		RestoreSessions:      v.restoreSessions(),
		CoAuthorship:         coAuthorship(v),
		CoAuthorshipSaved:    v.CoAuthorshipOff != nil,
	}
	for _, info := range infos {
		out.Agents = append(out.Agents, agentConfig(info, v.Agents[info.ID]))
	}
	out.SessionAgent = pickDefault(v.SessionAgent, infos, out, func(c AgentConfig) bool { return c.NewSession })
	out.PlanAgent = pickDefault(v.PlanAgent, infos, out, func(c AgentConfig) bool { return c.Plans })
	return out
}

// pickDefault is a default agent: the saved one while the catalogue has it,
// else Claude Code when it can run (installed, not asking to sign in) and
// fits, else the first matching stable agent, then a preview, else Claude Code.
func pickDefault(savedID string, infos []provider.AgentInfo, s Settings, fits func(AgentConfig) bool) string {
	if savedID != "" && slices.ContainsFunc(infos, func(i provider.AgentInfo) bool { return i.ID == savedID }) {
		return savedID
	}
	runs := func(info provider.AgentInfo) bool {
		c, _ := s.Agent(info.ID)
		return info.Available && info.Login != provider.AgentLoginRequired && fits(c)
	}
	if i := slices.IndexFunc(infos, func(i provider.AgentInfo) bool { return i.ID == ClaudeCode }); i >= 0 && runs(infos[i]) {
		return ClaudeCode
	}
	for _, preview := range []bool{false, true} {
		for _, info := range infos {
			if info.Preview == preview && runs(info) {
				return info.ID
			}
		}
	}
	return ClaudeCode
}

// agentConfig is the configuration of the agent info describes, given its
// saved values a.
func agentConfig(info provider.AgentInfo, a savedAgent) AgentConfig {
	c := AgentConfig{
		ID:                      info.ID,
		PermissionMode:          a.PermissionMode,
		EffectivePermissionMode: info.DefaultPermissionMode,
		Model:                   a.Model,
		Effort:                  a.Effort,
		NewSession:              a.Hidden == nil || !*a.Hidden,
		NewSessionSaved:         a.Hidden != nil,
		Plans:                   info.Unattended && (a.Plans == nil || *a.Plans),
		PlansSaved:              a.Plans != nil,
	}
	if c.EffectivePermissionMode == "" {
		c.EffectivePermissionMode = provider.NewSessionMode(info.PermissionModes)
	}
	if a.PermissionMode != "" && slices.Contains(info.PermissionModes, a.PermissionMode) {
		c.EffectivePermissionMode = a.PermissionMode
	}
	if a.Model != "" && offersModel(info, a.Model) {
		c.EffectiveModel = a.Model
	}
	if a.Effort != "" && offersEffort(info, a.Effort) {
		c.EffectiveEffort = a.Effort
	}
	return c
}

func offersEffort(info provider.AgentInfo, effort string) bool {
	return slices.ContainsFunc(info.Efforts, func(e provider.AgentEffort) bool { return e.ID == effort })
}

func offersModel(info provider.AgentInfo, model string) bool {
	return slices.ContainsFunc(info.Models, func(m provider.AgentModel) bool { return m.ID == model })
}
