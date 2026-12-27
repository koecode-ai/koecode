// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"context"
	"errors"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// A step may name a catalogue agent. Where none is chosen it uses
// the default agent of the plan's project (defaultAgent): the project's
// own, else the default agent of plans of the user's agent settings (Claude
// Code when there are none). A plan saved before there was a choice has
// none: it runs on that default. The plans
// know agents only by their catalogue id; what runs them is the
// provider.PrintRunners of their kind. The agents the user does not allow
// in plans are never chosen for a role, and no job is launched on one: the
// plan waits for it (held.go).

// AgentSettings is what the plans need of the user's agent settings
// (agentsettings.Store).
type AgentSettings interface {
	RememberPlan(id string)
	// PlanAgent is the default agent of plans.
	PlanAgent(ctx context.Context) string
	// PlanAgentAmong is PlanAgent with the catalogue's agents as infos has
	// them, without reading any.
	PlanAgentAmong(infos []provider.AgentInfo) string
	// PlansAllowed says plans may use the agent of info.
	PlansAllowed(info provider.AgentInfo) bool
}

// planAgent is the default agent of plans of s: Claude Code without
// settings.
func planAgent(s AgentSettings) string {
	if s != nil {
		if id := s.PlanAgent(context.Background()); id != "" {
			return id
		}
	}
	return provider.DefaultAgent
}

// defaultAgent is the agent that works in the plans of project where neither
// the step chooses one: the project's own
// (Project.agent) when the catalogue c has it, it can run unattended and
// the user allows it in plans; else the default agent of plans. One that is
// not so is passed over, so no plan ever waits for it. Everything that asks
// which agent does a plan's work takes it from here: the launches, the
// holds and their notices, and the checks of a model.
func defaultAgent(s AgentSettings, c provider.AgentCatalog, project koewire.Project) string {
	if id := deref(project.Agent); id != "" {
		info, ok := provider.LookupAgent(context.Background(), c, id)
		if ok && info.Unattended && (s == nil || s.PlansAllowed(info)) {
			return id
		}
	}
	return planAgent(s)
}

// defaultModel is the model of an agent of project's plans when none was
// chosen for it: the project's (Project.model) when agent is the project's,
// else "" (the agent's own default).
func defaultModel(project koewire.Project, agent string) string {
	if agent == "" || deref(project.Agent) != agent {
		return ""
	}
	return deref(project.Model)
}

// notInPlans says the user does not allow the agent of info in plans. An
// agent that cannot run unattended is not one of them: launching it fails
// as it always did (provider.ErrNoPrintRunner).
func notInPlans(s AgentSettings, info provider.AgentInfo) bool {
	return s != nil && info.Unattended && !s.PlansAllowed(info)
}

// in plans: invalid_params, with the catalogue's text, when the catalogue
// has none or the user does not allow it.
func (s *Service) plansAgent(id string) (provider.AgentInfo, error) {
	info, err := s.lookupAgent(id)
	if err != nil {
		return provider.AgentInfo{}, err
	}
	if s.settings != nil && !s.settings.PlansAllowed(info) {
		return provider.AgentInfo{}, agentRPCError(provider.AgentNotInPlansError(info))
	}
	return info, nil
}

// lookupAgent is the agent of the catalogue with id: invalid_params, with
// the catalogue's text, when it has none. Without a catalogue only the
// default agent is known.
func (s *Service) lookupAgent(id string) (provider.AgentInfo, error) {
	return lookupAgent(s.catalog, id)
}

// bareAgent is the agent with id when there is no catalogue to say more of
// it: a native one, by its kind.
func bareAgent(id string) provider.AgentInfo {
	return provider.AgentInfo{ID: id, Kind: koewire.AgentProvider(id), ModelChoice: true}
}

func lookupAgent(c provider.AgentCatalog, id string) (provider.AgentInfo, error) {
	if c == nil {
		if id == provider.DefaultAgent {
			return bareAgent(id), nil
		}
	} else if info, ok := provider.LookupAgent(context.Background(), c, id); ok {
		return info, nil
	}
	return provider.AgentInfo{}, agentRPCError(provider.AgentUnknownError(id))
}

// agentRPCError is an *provider.AgentError as invalid_params, with its text.
func agentRPCError(err error) error {
	var ae *provider.AgentError
	if errors.As(err, &ae) {
		return rpc.Fail(koewire.RPCErrorCodeInvalidParams, saidBy(err), ae.Text)
	}
	return rpc.New(koewire.RPCErrorCodeInvalidParams, saidBy(err))
}

// agentTakes: the agent of the catalogue with id takes model (ModelFits);
// invalid_params naming the agent when it does not.
func (s *Service) agentTakes(id, model string) error {
	info, err := s.lookupAgent(id)
	if err != nil {
		return err
	}
	if !provider.ModelFits(info, strings.ToLower(model)) {
		name := info.Name
		if name == "" {
			name = info.ID
		}
		text := texts.PlanModelNotOffered(name, model)
		return rpc.Fail(koewire.RPCErrorCodeInvalidParams, text.Text, text)
	}
	return nil
}

// agentPick is the agent a job runs: resolved when it is launched, so a
// change of the role's agent only reaches the jobs launched afterwards.
type agentPick struct {
	info provider.AgentInfo
	// model is the model chosen for the role, or the project's when none
	// was (defaultModel), when the agent takes it; else "" (the agent's
	// default).
	model string
}

// instructions is the name of the agent's instruction file.
func (a agentPick) instructions() string { return a.info.Instructions() }

// agentChooser chooses the agent and the model of a plan's work. Whoever
// launches an agent and whoever tells which one will be launched ask it,
// so both say the same.
type agentChooser struct {
	// catalog resolves the agent of each job (resolveAgent); nil: every
	// agent id is its kind.
	catalog provider.AgentCatalog
	// settings are the user's agent settings (the default agent of plans
	// and the agents plans may use); nil: Claude Code and every agent.
	settings AgentSettings
	// projects gives a project's own agent and model; nil: none has any.
	projects Projects
}

// asRead is the chooser over the agents as the catalogue's last read saw
// them: it starts no program and calls nobody back, so it may be asked
// under the store's lock. A launch reads the agent again.
func (l agentChooser) asRead() agentChooser {
	if l.catalog == nil {
		return l
	}
	l.catalog = provider.LastRead(l.catalog)
	if l.settings != nil {
		l.settings = settingsAsRead{AgentSettings: l.settings, infos: l.catalog.List(context.Background())}
	}
	return l
}

// settingsAsRead are the agent settings over the agents infos.
type settingsAsRead struct {
	AgentSettings
	infos []provider.AgentInfo
}

func (s settingsAsRead) PlanAgent(context.Context) string { return s.PlanAgentAmong(s.infos) }

// project is the project with that id as it is now, zero when it is gone.
func (l agentChooser) project(id string) koewire.Project {
	if l.projects == nil {
		return koewire.Project{}
	}
	p, _ := l.projects.Project(id)
	return p
}

// planAgent is the default agent of the plans of the project now
// (defaultAgent).
func (l agentChooser) planAgent(projectID string) string {
	return defaultAgent(l.settings, l.catalog, l.project(projectID))
}

// notInPlans says the user does not allow agent (a catalogue id) in plans
// now.
func (l agentChooser) notInPlans(agent string) bool {
	if l.settings == nil || l.catalog == nil {
		return false
	}
	info, ok := provider.LookupAgent(context.Background(), l.catalog, agent)
	return ok && notInPlans(l.settings, info)
}

// agentResolver is who resolves an agent of plans: the agent launcher, and
// the run service as a planner sees it (runHost).
type agentResolver interface {
	planAgent(projectID string) string
	resolveAgent(projectID, id, model string) (agentPick, error)
}

// resolveAgent is the agent with catalogue id id, with model when it takes
// it; model is the one chosen for it, "" for the project's (defaultModel).
// One the catalogue no longer has, or one the user does not allow in
// plans, is an error naming it.
func (l agentChooser) resolveAgent(projectID, id, model string) (agentPick, error) {
	var info provider.AgentInfo
	if l.catalog == nil {
		info = bareAgent(id)
	} else {
		var ok bool
		if info, ok = provider.LookupAgent(context.Background(), l.catalog, id); !ok {
			return agentPick{}, provider.AgentUnknownError(id)
		}
		if notInPlans(l.settings, info) {
			return agentPick{}, provider.AgentNotInPlansError(info)
		}
	}
	if id == provider.DefaultAgent {
		info.InstructionFile = defaultInstructionFile(info)
	}
	if model == "" {
		model = defaultModel(l.project(projectID), id)
	}
	if !provider.ModelFits(info, model) {
		model = ""
	}
	return agentPick{info: info, model: model}, nil
}

// defaultInstructionFile: the default agent's, also without a catalogue.
func defaultInstructionFile(info provider.AgentInfo) string {
	if info.InstructionFile != "" {
		return info.InstructionFile
	}
	return provider.DefaultAgentInstructionFile
}

// apply sets the pick on the job and on its print job.
func (a agentPick) apply(job *AgentJob, pj *provider.PrintJob) {
	job.Agent = a.info.Kind
	job.AgentID = a.info.ID
	pj.Kind = a.info.Kind
	pj.Model = a.model
	if a.info.ID != string(a.info.Kind) {
		pj.Agent = a.info.ID // one of the agents of a provider that runs several
	}
}

// agentUnavailable: the job's agent cannot run now for a reason the user
// fixes outside the plan (installing it, signing in, adding it to the
// catalogue again, allowing it in plans): the step spends nothing and the
// plan waits for it.
func agentUnavailable(err error) bool {
	return errors.Is(err, provider.ErrAgentNotInstalled) || errors.Is(err, provider.ErrAgentNotSignedIn) ||
		errors.Is(err, provider.ErrAgentUnknown) || errors.Is(err, provider.ErrAgentNotInPlans)
}

// agentIDOf is the catalogue id of the agent of pj (apply).
func agentIDOf(pj provider.PrintJob) string {
	if pj.Agent != "" {
		return pj.Agent
	}
	return string(pj.Kind)
}

// agentWaitingText is the notice of a plan that waits for the job's agent,
// unavailable for err: the agent's name, its role and what is missing. The
// caller holds rs.mu.
func (rs *RunService) agentWaitingText(j *runJob, err error) koewire.Text {
	name := j.job.AgentID
	if rec, gerr := rs.svc.store.Get(j.job.PlanID); gerr == nil {
		name = j.planner.agentOf(&rec, j.job, rs.agents.planAgent(rec.Plan.ProjectID))
	}
	name = provider.AgentName(context.Background(), rs.agents.catalog, name)
	missing := koewire.Text{Text: saidBy(err)}
	var ae *provider.AgentError
	if errors.As(err, &ae) {
		missing = ae.Text
	}
	return texts.PlanAgentWaiting(name, j.planner.roleName(j.job), missing)
}
