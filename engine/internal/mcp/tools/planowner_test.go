// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// set_plan_owner: the owner, Koe or the user
// reassign a launched plan to Koe, the user or a session of its project; anyone else,
// an unknown session or one of another project is refused with the reason.
// That the change is saved and kept across a restart is the run service's
// (plans' TestReassignPlanOwner).
func TestPlanToolsSetPlanOwner(t *testing.T) {
	f := newPlanFixture(t)
	id := f.basic(t)
	f.fails(t, f.std, "set_plan_owner", Args{"owner": "koe"}, "set_plan_owner failed: plans cannot be started: this engine runs no plans")

	ls := f.tl.deps.Sessions.(*liveSessions)
	pa, pb := planProjA, planProjB
	ls.sessions = append(ls.sessions, koewire.Session{ID: "s-2", Name: "api", ProjectID: &pa}, koewire.Session{ID: "s-3", Name: "beta", ProjectID: &pb})
	var changes []plans.OwnerChange
	runs, err := plans.NewRunService(plans.RunConfig{
		Service: f.svc, Settings: plans.Settings{WorktreeRoot: t.TempDir()},
		IsOrchestrator: func(id string) bool { return id == "koe" },
		SessionProject: func(id string) (string, bool) {
			for _, s := range ls.Sessions() {
				if ids.Norm(s.ID) == ids.Norm(id) {
					if s.ProjectID == nil {
						return "", true
					}
					return *s.ProjectID, true
				}
			}
			return "", false
		},
		OwnerChanged: func(c plans.OwnerChange) { changes = append(changes, c) },
	})
	if err != nil {
		t.Fatal(err)
	}
	f.tl.deps.Launcher = runs
	if provider.KoeCodeToolAllowed("set_plan_owner", true) {
		t.Error("set_plan_owner is in Koe's pre-approved list")
	}
	f.fails(t, f.std, "set_plan_owner", Args{"owner": "api"}, "set_plan_owner failed: the plan has not been started: it has no owner yet")
	if _, err := f.store.Update(id, func(r *plans.Record) error {
		started := "s-1"
		r.Plan.Run = &koewire.PlanRunInfo{Branch: "plan/1-web", Worktrees: []koewire.PlanWorktree{}, StartedBy: &started}
		r.Plan.Status = koewire.PlanStatusRunning
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	api := Call{Session: "s-2"}

	f.fails(t, f.std, "set_plan_owner", nil, "set_plan_owner failed: missing `owner`: «koe», «user» or a session of the plan's project (UUID or exact name)")
	f.fails(t, f.std, "set_plan_owner", Args{"owner": "nope"}, "set_plan_owner failed: no session 'nope' on this engine: the owner must be «koe», «user» or a session of the plan's project")
	f.fails(t, f.std, "set_plan_owner", Args{"owner": "beta"},
		"set_plan_owner failed: that session is in another project: the owner must be Koe, the user or a session of the plan's project (Alpha)")
	f.fails(t, api, "set_plan_owner", Args{"owner": "api"},
		"set_plan_owner failed: only the plan's owner, Koe or the user can change its owner, and this session is not its owner")
	if len(changes) != 0 {
		t.Fatalf("refusals changed the owner: %+v", changes)
	}

	out := f.ok(t, "set_plan_owner", Args{"owner": "api"})
	eq(t, "owner", out["owner"], "api")
	out, failure := f.call(t, f.koe, "set_plan_owner", Args{"project": "Alpha", "owner": "koe"})
	if failure != "" {
		t.Fatal(failure)
	}
	eq(t, "owner", out["owner"], "koe")
	rec, err := f.store.Get(id)
	if err != nil || rec.Plan.Run.StartedBy != nil || rec.Plan.Run.Owner == nil || *rec.Plan.Run.Owner != koewire.PlanOwnerKindKoe {
		t.Fatalf("saved owner: %+v %v", rec.Plan.Run, err)
	}
	out, failure = f.call(t, f.koe, "set_plan_owner", Args{"project": "Alpha", "owner": "user"})
	if failure != "" {
		t.Fatal(failure)
	}
	eq(t, "owner", out["owner"], "user")
	rec, err = f.store.Get(id)
	if err != nil || rec.Plan.Run.StartedBy != nil || rec.Plan.Run.Owner == nil || *rec.Plan.Run.Owner != koewire.PlanOwnerKindUser {
		t.Fatalf("saved owner: %+v %v", rec.Plan.Run, err)
	}
	if len(changes) != 3 || changes[0].To != plans.SessionOwner("s-2") || changes[1].By.Kind != plans.ActorOrchestrator ||
		changes[1].To != plans.KoeOwner || changes[2].From != plans.KoeOwner || changes[2].To != plans.UserOwner {
		t.Fatalf("changes: %+v", changes)
	}
}
