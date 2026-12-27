// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// What a step is launched with (PlanStep.launch): its agent and its model,
// chosen in one place (agentChooser) for the launch itself and for telling
// it before. A step that has not started says what it would be launched
// with now, derived when it is sent and sent again when something outside
// the plan changes it (refreshLaunches); beginStep keeps in the step what
// its agent was launched with.

// launchOf is what a step would be launched with now.
type launchOf func(*koewire.PlanStep) koewire.PlanStepLaunch

// stepPick is the agent and the model the step s of a plan of the project
// is launched with; an error when it cannot be launched on its agent.
func stepPick(a agentResolver, projectID string, s *koewire.PlanStep) (agentPick, error) {
	return a.resolveAgent(projectID, stepAgent(s, a.planAgent(projectID)), deref(s.Model))
}

// stepLaunch is stepPick as clients get it. A step whose agent cannot be
// launched waits for that agent, so it says it, with the model the step
// asks for.
func stepLaunch(a agentResolver, projectID string, s *koewire.PlanStep) koewire.PlanStepLaunch {
	pick, err := stepPick(a, projectID, s)
	if err != nil {
		return koewire.PlanStepLaunch{Agent: stepAgent(s, a.planAgent(projectID)), Model: s.Model}
	}
	return koewire.PlanStepLaunch{Agent: pick.info.ID, Model: koewire.OptString(pick.model)}
}

// toLaunch says the step s of the plan p has an agent to be launched, none
// yet: the plan is open, and the step holds no others, has not started and
// is not settled.
func (t StepTree) toLaunch(p *koewire.Plan, s *koewire.PlanStep) bool {
	return IsOpen(p.Status) && len(t.kids[s.ID]) == 0 && s.StartedAt == nil && !stepSettled(s)
}

// chooseWith sets who chooses the agents of the steps (NewService).
func (s *Store) chooseWith(c agentChooser) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.choose = c
}

// launches is the launchOf of the plan of r, over the agents as the
// catalogue last read them: it reads them once, when the first step asks.
func (s *Store) launches(r *Record) launchOf {
	var now *agentChooser
	return func(st *koewire.PlanStep) koewire.PlanStepLaunch {
		if now == nil {
			now = new(s.choose.asRead())
		}
		return stepLaunch(now, r.Plan.ProjectID, st)
	}
}

// launchesTold records what the steps just sent said they would be
// launched with. Called with s.mu held.
func (s *Store) launchesTold(planID string, sent []koewire.PlanStep) {
	told := s.told[planID]
	if told == nil {
		told = map[string]koewire.PlanStepLaunch{}
		if s.told == nil {
			s.told = map[string]map[string]koewire.PlanStepLaunch{}
		}
		s.told[planID] = told
	}
	for i := range sent {
		if l := sent[i].Launch; l != nil {
			told[sent[i].ID] = *l
		} else {
			delete(told, sent[i].ID)
		}
	}
}

// refreshLaunches sends again (plan.upsert) the steps of the open plans of
// the project ("": of every one) that would be launched with something
// else than the clients were last told: the agent settings, the project's
// agent or model, or the catalogue changed.
func (s *Store) refreshLaunches(projectID string) {
	projectID = ids.Norm(projectID)
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, f := range s.plans {
		r := f.Snapshot()
		if !HasSteps(&r.Plan) || !IsOpen(r.Plan.Status) || (projectID != "" && r.Plan.ProjectID != projectID) {
			continue
		}
		launch, tree := s.launches(&r), TreeOf(&r.Plan)
		var changed []string
		for i := range r.Plan.Steps {
			st := &r.Plan.Steps[i]
			if !tree.toLaunch(&r.Plan, st) {
				continue
			}
			if told, ok := s.told[id][st.ID]; !ok || !sameJSON(told, launch(st)) {
				changed = append(changed, st.ID)
			}
		}
		if len(changed) > 0 {
			s.publishUpsert(&r, changed)
		}
	}
}

// AgentsChanged: the agent catalogue changed, and with it maybe what the
// steps that have not started would be launched with (refreshLaunches). It
// may be called from a read of the catalogue, under any lock, so it only
// leaves the work to be done.
func (s *Service) AgentsChanged() {
	if !s.refreshing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		s.refreshing.Store(false)
		s.store.refreshLaunches("")
	}()
}
