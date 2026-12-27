// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"strconv"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// The service's operations on a plan's steps. Writing them is the MCP
// tools' alone (create_plan with steps, add_steps, update_step,
// remove_step): whoever plans is an agent, and a client only reads
// (plan.get, plan.step).

// AddSteps adds steps to the plan, each with those it holds, inside the
// step parent names ("": the plan itself) and before its child before
// names ("": last) (add_steps). It returns the new steps' ids, each parent
// before its children.
func (s *Service) AddSteps(_ Actor, planID, parent, before string, in []StepInput) (rec Record, created []string, err error) {
	var kept []string
	var what string
	rec, err = s.store.Update(planID, func(r *Record) error {
		var err error
		was := r.adopted()
		if created, err = r.addSteps(s.store.NewID, parent, before, in); err != nil {
			return err
		}
		kept = r.adoptedSince(was)
		if err := s.checkStepAgents(r, created); err != nil {
			return err
		}
		what = s.ownerChanged(r, "added "+stepNumbers(r, created)+ownersNow(r, kept)+
			agentsAgain(r, r.givenBackSince(was), "kept only to cover what a new step covers now"))
		return nil
	})
	if err != nil {
		return Record{}, nil, err
	}
	return s.editedSteps(rec, what), created, nil
}

// ownerChanged is what, a change of the plan's steps by its owner, once
// the plan keeps it among its owner's decisions: the changes of a launched
// plan, in the save of the change itself. A plan that is being defined
// keeps none: its steps are its definition.
func (s *Service) ownerChanged(r *Record, what string) string {
	if r.launched() {
		r.decided(Decision{Kind: DecisionChanged, Text: what}, s.store.Now().UnixMilli())
	}
	return what
}

// adopted are the ids of the plan's steps its owner made its own of those
// an agent added (ownerKeeps).
func (r *Record) adopted() map[string]bool {
	out := map[string]bool{}
	for id, sp := range r.StepsPrivate {
		if sp.Adopted != "" {
			out[id] = true
		}
	}
	return out
}

// adoptedSince are the ids of the steps its owner made its own since was
// (adopted), in plan order.
func (r *Record) adoptedSince(was map[string]bool) []string {
	var out []string
	for i := range r.Plan.Steps {
		if id := r.Plan.Steps[i].ID; r.stepPrivate(id).Adopted != "" && !was[id] {
			out = append(out, id)
		}
	}
	return out
}

// givenBackSince are the ids of the steps that were its owner's in was
// (adopted) and are again the agent's that added them (givenBack), in plan
// order.
func (r *Record) givenBackSince(was map[string]bool) []string {
	var out []string
	for i := range r.Plan.Steps {
		if id := r.Plan.Steps[i].ID; was[id] && r.stepPrivate(id).Adopted == "" {
			out = append(out, id)
		}
	}
	return out
}

// ownersNow says, for the record of a change of its owner, which steps an
// agent had added are its owner's from that change; "" when none.
func ownersNow(rec *Record, kept []string) string {
	if len(kept) == 0 {
		return ""
	}
	return "; " + stepNumbers(rec, kept) + " kept as its owner's, of what an agent added"
}

// agentsAgain says, for the record of a change of its owner, which steps
// it had kept are again the agent's that added them (givenBack), and what
// they had been kept for (why), which that change did away with; "" when
// none.
func agentsAgain(rec *Record, back []string, why string) string {
	if len(back) == 0 {
		return ""
	}
	return "; " + stepNumbers(rec, back) + ", " + why + ", left again to the agent that added it"
}

// editedSteps is the record a change of the plan's steps saved, as it is
// once the run service took it up when the plan was launched: the change,
// what, is recorded among the plan's events, and what it left ready starts.
func (s *Service) editedSteps(rec Record, what string) Record {
	if !rec.launched() || s.stepsEdited == nil {
		return rec
	}
	s.stepsEdited(rec.Plan.ID, what)
	return s.store.latest(rec.Plan.ID, rec)
}

// stepNumbers names the steps with those ids by their numbers, for the
// record of a change: «step #3», «steps #3, #4».
func stepNumbers(rec *Record, ids []string) string {
	numbers := make([]string, 0, len(ids))
	for _, id := range ids {
		if st := rec.Step(id); st != nil {
			numbers = append(numbers, "#"+itoa(st.Number))
		}
	}
	if len(numbers) == 1 {
		return "step " + numbers[0]
	}
	return "steps " + strings.Join(numbers, ", ")
}

// UpdateStep changes the step ref names (update_step). It returns the
// step's id. A call that leaves the step as it was is no change of the
// plan: it is not kept among its owner's decisions nor among its events.
func (s *Service) UpdateStep(_ Actor, planID, ref string, c StepChanges) (rec Record, stepID string, err error) {
	var what string
	rec, err = s.store.Update(planID, func(r *Record) error {
		was := r.adopted()
		id, changed, err := r.updateStep(ref, c, s.store.Now().UnixMilli())
		if err != nil {
			return err
		}
		stepID = id
		if err := s.checkStepAgents(r, []string{stepID}); err != nil {
			return err
		}
		if !changed {
			return nil
		}
		what = "changed " + stepNumbers(r, []string{stepID})
		if c.Unfreeze {
			what += ": its frozen contract, which waits for approval again"
		}
		what = s.ownerChanged(r, what+ownersNow(r, r.adoptedSince(was))+agentsAgain(r, r.givenBackSince(was), "kept only for what was changed"))
		return nil
	})
	if err != nil {
		return Record{}, "", err
	}
	if what == "" {
		return rec, stepID, nil
	}
	return s.editedSteps(rec, what), stepID, nil
}

// RemoveStep removes the step ref names with every step it holds
// (remove_step). removed are those steps, the named one first; detached
// the ids of the steps that depended on one of them, which no longer do.
func (s *Service) RemoveStep(_ Actor, planID, ref string) (rec Record, removed []koewire.PlanStep, detached []string, err error) {
	var what string
	rec, err = s.store.Update(planID, func(r *Record) error {
		var err error
		was := r.adopted()
		if removed, detached, err = r.removeStep(ref); err != nil {
			return err
		}
		what = "removed step " + StepName(&removed[0])
		if held := len(removed) - 1; held > 0 {
			what += " with the " + strconv.Itoa(held) + " it held"
		}
		what = s.ownerChanged(r, what+agentsAgain(r, r.givenBackSince(was), "kept only for what was removed"))
		return nil
	})
	if err != nil {
		return Record{}, nil, nil, err
	}
	return s.editedSteps(rec, what), removed, detached, nil
}

// checkStepAgents: the agent each of the steps names is one of the
// catalogue the user allows in plans, and takes the step's model; so does
// the agent that does a step that names a model alone, the default one of
// the plan's project (Service.planAgent).
func (s *Service) checkStepAgents(r *Record, steps []string) error {
	for _, id := range steps {
		st := r.Step(id)
		agent := s.planAgent(r.Plan.ProjectID)
		if st.Agent != nil {
			if _, err := s.plansAgent(*st.Agent); err != nil {
				return err
			}
			agent = *st.Agent
		}
		if st.Model != nil {
			if err := s.agentTakes(agent, *st.Model); err != nil {
				return err
			}
		}
	}
	return nil
}

// registerSteps serves the reading of a plan's steps: plan.step, a step in
// full. The plan's list of steps goes with the plan (plan.get,
// plan.upsert).
func (s *Service) registerSteps(reg *rpc.Registry) {
	rpc.Handle(reg, koewire.RPCPlanStep, func(_ rpc.Call, p *koewire.PlanStepParams) (*koewire.PlanStepResult, error) {
		if err := uuidParams("plan_id", p.PlanID, "step_id", p.StepID); err != nil {
			return nil, err
		}
		rec, err := s.store.Get(p.PlanID)
		if err != nil {
			return nil, err
		}
		step, ok := boardStep(&rec, ids.Norm(p.StepID), s.store.launches(&rec))
		if !ok {
			return nil, errStepNotFound(p.StepID)
		}
		return &koewire.PlanStepResult{Step: step}, nil
	})
}
