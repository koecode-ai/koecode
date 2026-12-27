// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/textedit"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The definition operations of the Service: the MCP tools
// (create_plan … delete_plan) and the KoeWire methods (plan.archive …
// plan.delete) call these, with references (the MCP tools) or ids (KoeWire,
// which resolve the same way). Each is one Store.Update: all or nothing.

// PlanFields are a plan's fields to set; nil leaves one as it is.
type PlanFields struct {
	Title *string
	Goal  *string
	// GoalEdits change part of the stored goal instead of Goal (never both),
	// in order, all or nothing (textedit.Resolve); update_plan only.
	GoalEdits []textedit.Edit
	// AgentTimeoutMinutes is 15–720; 0 goes back to the engine's setting.
	AgentTimeoutMinutes *int64
	// MaxAddedSteps is the most steps the agents of a plan made of steps
	// may add while it runs; negative goes back to the engine's default.
	MaxAddedSteps *int64
	// Steps is the initial tree
	// (addSteps); create_plan only.
	Steps []StepInput
}

// MaxEditedText is the most bytes a plan's goal may
// have after its edits: the most a whole write can carry, since it reaches
// the engine in one KoeWire frame.
const MaxEditedText = koewire.MaxFrameBytes

// apply is update_plan: title and goal only while drafting; the time limit
// and the models while the plan is open, also running.
func (f PlanFields) apply(r *Record) error {
	goal, err := textedit.Resolve(f.Goal, f.GoalEdits, r.Plan.Goal, MaxEditedText)
	if err != nil {
		return err
	}
	if f.Title != nil || goal != nil {
		if err := r.updateTitleGoal(f.Title, goal); err != nil {
			return err
		}
	}
	if f.AgentTimeoutMinutes != nil {
		if err := r.setAgentTimeout(*f.AgentTimeoutMinutes); err != nil {
			return err
		}
	}
	if f.MaxAddedSteps != nil {
		if err := r.setMaxAddedSteps(*f.MaxAddedSteps); err != nil {
			return err
		}
	}
	return nil
}

// NoStepsText is why a plan without steps is not created: a plan is made
// of steps, and the way to them is a template.
const NoStepsText = "a plan is made of steps, and this one has none: start from a template " +
	"(plan_templates lists them, and with `name` gives one's guide and the skeleton to adapt and pass in `steps`)"

// CreatePlan makes a plan of the project, drafting, with the next number,
// made of f.Steps (create_plan). One without steps is refused
// (NoStepsText): a plan is made of steps. It also returns the project's
// other open plans, for create_plan's note.
func (s *Service) CreatePlan(_ Actor, projectID string, f PlanFields) (Record, []Record, error) {
	projectID = ids.Norm(projectID)
	if _, ok := s.projects.Project(projectID); !ok {
		return Record{}, nil, rpc.New(koewire.RPCErrorCodeNotFound, "project '"+projectID+"' not found (use UUID or exact name)")
	}
	if f.Title == nil || strings.TrimSpace(*f.Title) == "" {
		return Record{}, nil, rpc.New(koewire.RPCErrorCodeInvalidParams, "missing `title`")
	}
	if len(f.Steps) == 0 {
		return Record{}, nil, rpc.New(koewire.RPCErrorCodeInvalidParams, NoStepsText)
	}
	others := s.OpenPlans(projectID)
	rec, err := s.store.Create(projectID, func(r *Record) error {
		r.Plan.Title = strings.TrimSpace(*f.Title)
		if f.Goal != nil {
			r.Plan.Goal = strings.TrimSpace(*f.Goal)
		}
		if f.AgentTimeoutMinutes != nil {
			if err := r.setAgentTimeout(*f.AgentTimeoutMinutes); err != nil {
				return err
			}
		}
		if f.MaxAddedSteps != nil {
			if err := r.setMaxAddedSteps(*f.MaxAddedSteps); err != nil {
				return err
			}
		}
		created, err := r.addSteps(s.store.NewID, "", "", f.Steps)
		if err != nil {
			return err
		}
		return s.checkStepAgents(r, created)
	})
	if err != nil {
		return Record{}, nil, err
	}
	if s.settings != nil && usesDefault(rec) {
		if id := s.asRead().planAgent(projectID); id != deref(s.project(projectID).Agent) {
			s.settings.RememberPlan(id)
		}
	}
	return rec, others, nil
}

func usesDefault(rec Record) bool {
	tree := TreeOf(&rec.Plan)
	for _, step := range rec.Plan.Steps {
		if step.Agent == nil && len(tree.kids[step.ID]) == 0 {
			return true
		}
	}
	return false
}

// UpdatePlan changes the plan's fields (update_plan).
func (s *Service) UpdatePlan(_ Actor, planID string, f PlanFields) (Record, error) {
	return s.store.Update(planID, func(r *Record) error {
		return f.apply(r)
	})
}

// retireProblem is why the plan cannot be retired yet: a running or paused
// plan is aborted first, so nothing of it is lost by accident; one being
// started is waited for.
func (s *Service) retireProblem(p *koewire.Plan, deleting bool) error {
	if p.Status == koewire.PlanStatusRunning || p.Status == koewire.PlanStatusPaused {
		verb := "archiving"
		if deleting {
			verb = "deleting"
		}
		return rpc.New(koewire.RPCErrorCodeConflict,
			"plan "+itoa(p.Number)+" is "+AppStatus(p.Status)+"; abort it before "+verb+" it")
	}
	if s.starting != nil && s.starting(p.ID) {
		return rpc.New(koewire.RPCErrorCodeConflict, "plan "+itoa(p.Number)+" is being started; wait for it")
	}
	if s.integrating != nil && s.integrating(p.ID) {
		return errIntegrating(p)
	}
	return nil
}

func errIntegrating(p *koewire.Plan) *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeConflict, "plan "+itoa(p.Number)+" is being integrated; wait for it", texts.PlanErrorIntegrating())
}

// copiesKept is why the plan cannot be archived or deleted for what its
// working copies hold: its workspace goes with it (afterRetire), and what
// was committed in a copy that is off its branch is in no branch
// (copiesNotOff). It is asked before anything of the plan changes, outside
// the store's lock: it runs git. A plan that was never launched has no
// copies.
func copiesKept(rec *Record) error {
	if rec.Plan.Run == nil {
		return nil
	}
	return copiesNotOff(rec.Plan.Run)
}

// afterRetire hands a plan just archived or deleted to the run service,
// which removes its workspace.
func (s *Service) afterRetire(rec Record, actor Actor) {
	if s.retired != nil && rec.Plan.Run != nil {
		s.retired(rec, actor)
	}
}

// Archive closes the plan and keeps it (archive_plan, plan.archive): it
// leaves the open plans. With a working
// copy of the plan off its branch nothing is archived (copiesKept).
func (s *Service) Archive(actor Actor, planID string) (Record, error) {
	rec, err := s.store.Get(planID)
	if err != nil {
		return Record{}, err
	}
	if err := s.retireProblem(&rec.Plan, false); err != nil {
		return Record{}, err
	}
	if err := copiesKept(&rec); err != nil {
		return Record{}, err
	}
	saved, err := s.store.Update(rec.Plan.ID, func(r *Record) error {
		// Checked again under the lock: the plan may have started meanwhile.
		if err := s.retireProblem(&r.Plan, false); err != nil {
			return err
		}
		r.Plan.Status = koewire.PlanStatusArchived
		r.DiskPausedAt = 0
		if r.Plan.FinishedAt == nil {
			now := s.store.Now().UnixMilli()
			r.Plan.FinishedAt = &now
		}
		return nil
	})
	if err == nil {
		s.afterRetire(saved, actor)
	}
	return saved, err
}

// Delete removes the plan, its file and its documents folder: nothing of it
// stays (delete_plan, plan.delete).
// Who may delete (only the orchestrator by MCP) is the caller's to check.
// With a working copy of the plan off its branch nothing is deleted
// (copiesKept).
func (s *Service) Delete(actor Actor, planID string) (Record, error) {
	rec, err := s.store.Get(planID)
	if err != nil {
		return Record{}, err
	}
	if err := s.retireProblem(&rec.Plan, true); err != nil {
		return Record{}, err
	}
	if err := copiesKept(&rec); err != nil {
		return Record{}, err
	}
	// Checked again under the lock: the plan may have started meanwhile.
	deleted, err := s.store.DeleteIf(rec.Plan.ID, func(r *Record) error { return s.retireProblem(&r.Plan, true) })
	if err == nil {
		s.afterRetire(deleted, actor)
	}
	return deleted, err
}
