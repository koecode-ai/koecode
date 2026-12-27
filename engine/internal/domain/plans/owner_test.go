// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"maps"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// ownerFixture is a run service over projA's plans with the sessions
// «web» and «api» of projA, «beta» of projB and Koe («koe»).
type ownerFixture struct {
	*svcFixture
	runs     *plans.RunService
	sessions map[string]string
	changes  []plans.OwnerChange
}

func newOwnerFixture(t *testing.T) *ownerFixture {
	t.Helper()
	f := &ownerFixture{svcFixture: newService(t), sessions: map[string]string{"web": projA, "api": projA, "beta": projB, "koe": projA}}
	f.start(t)
	return f
}

// start (re)creates the run service on the fixture's store.
func (f *ownerFixture) start(t *testing.T) {
	t.Helper()
	var err error
	f.runs, err = plans.NewRunService(plans.RunConfig{
		Service: f.svc, Settings: plans.Settings{WorktreeRoot: t.TempDir()},
		IsOrchestrator: func(id string) bool { return id == "koe" },
		SessionProject: func(id string) (string, bool) { p, ok := f.sessions[id]; return p, ok },
		OwnerChanged:   func(c plans.OwnerChange) { f.changes = append(f.changes, c) },
	})
	if err != nil {
		t.Fatal(err)
	}
}

// launched is a running plan of projA started by startedBy ("" from a
// client).
func (f *ownerFixture) launched(t *testing.T, startedBy string) plans.Record {
	t.Helper()
	rec := f.newStepsPlan(t, "Owned")
	rec, err := f.s.Update(rec.Plan.ID, func(r *plans.Record) error {
		r.Plan.Run = &koewire.PlanRunInfo{Branch: "plan/1-owned", Worktrees: []koewire.PlanWorktree{}}
		if startedBy != "" {
			r.Plan.Run.StartedBy = str(startedBy)
		}
		r.Plan.Status = koewire.PlanStatusRunning
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// owner is the plan's owner as the log writes it: «koe», «user» or the
// session.
func (f *ownerFixture) owner(t *testing.T, planID string) string {
	t.Helper()
	rec := f.get(t, planID)
	return f.runs.Owner(&rec).String()
}

// owned is a running plan of projA saved with the owner o.
func (f *ownerFixture) owned(t *testing.T, o plans.PlanOwner) plans.Record {
	t.Helper()
	rec := f.launched(t, o.Session())
	rec, err := f.s.Update(rec.Plan.ID, func(r *plans.Record) error {
		kind := o.Kind
		r.Plan.Run.Owner = &kind
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// The owner of a plan saved without Run.Owner (an older engine's) is
// StartedBy; Koe when it is missing (Koe's or a client's, which that
// engine did not tell apart), is Koe, or no longer exists: never the user.
func TestPlanOwnerIsStartedByOrKoe(t *testing.T) {
	f := newOwnerFixture(t)
	for _, c := range []struct{ startedBy, want string }{
		{"web", "web"}, {"", "koe"}, {"koe", "koe"}, {"gone", "koe"},
	} {
		rec := f.launched(t, c.startedBy)
		if got := f.runs.Owner(&rec).String(); got != c.want {
			t.Errorf("started by %q: owner %q, want %q", c.startedBy, got, c.want)
		}
	}
	unlaunched := f.newStepsPlan(t, "Draft")
	if got := f.runs.Owner(&unlaunched); got != plans.KoeOwner {
		t.Errorf("a plan not launched: owner %v", got)
	}
}

// Run.Owner tells the three owners apart; a plan an older engine saved
// without it gets it when the store opens, from its StartedBy: a session's
// stays the session's, one without StartedBy is Koe's (never the user's), and
// a StartedBy that is Koe is saved as Koe's at the start.
func TestPlanOwnerKindsAndOlderPlans(t *testing.T) {
	f := newOwnerFixture(t)
	for _, o := range []plans.PlanOwner{plans.UserOwner, plans.KoeOwner, plans.SessionOwner("web")} {
		rec := f.owned(t, o)
		if got := f.runs.Owner(&rec); got != o {
			t.Errorf("saved owner %v: read %v", o, got)
		}
	}
	web, none, koe := f.launched(t, "web"), f.launched(t, ""), f.launched(t, "koe")
	f.reopen(t)
	svc, err := plans.NewService(plans.ServiceDeps{Store: f.s, Projects: fakeProjects{projA: {ID: projA, Name: "Alpha"}}})
	if err != nil {
		t.Fatal(err)
	}
	f.svc = svc
	f.start(t)
	f.runs.OwnerGone("")
	for _, c := range []struct {
		id        string
		kind      koewire.PlanOwnerKind
		startedBy string
	}{
		{web.Plan.ID, koewire.PlanOwnerKindSession, "web"},
		{none.Plan.ID, koewire.PlanOwnerKindKoe, ""},
		{koe.Plan.ID, koewire.PlanOwnerKindKoe, ""},
	} {
		run := f.get(t, c.id).Plan.Run
		if run.Owner == nil || *run.Owner != c.kind || (run.StartedBy == nil) != (c.startedBy == "") ||
			run.StartedBy != nil && *run.StartedBy != c.startedBy {
			t.Errorf("plan %s after the start: owner %v, started by %v", c.id, run.Owner, run.StartedBy)
		}
	}
	if len(f.changes) != 0 {
		t.Errorf("the start's migration told changes: %+v", f.changes)
	}
}

// Koe's plans are the launched ones not over that it owns by the owner
// rule: started by Koe, from a client (no StartedBy) or by a session gone;
// not another session's, a draft nor one that is over.
func TestKoeOwnedPlans(t *testing.T) {
	f := newOwnerFixture(t)
	want := map[string]bool{}
	for _, by := range []string{"koe", "", "gone"} {
		want[f.launched(t, by).Plan.ID] = true
	}
	f.launched(t, "web")
	f.newStepsPlan(t, "Draft")
	over := f.launched(t, "koe")
	if _, err := f.s.Update(over.Plan.ID, func(r *plans.Record) error { r.Plan.Status = koewire.PlanStatusMerged; return nil }); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, r := range f.runs.KoeOwned() {
		got[r.Plan.ID] = true
	}
	if !maps.Equal(got, want) {
		t.Fatalf("Koe's plans %v, want %v", got, want)
	}
}

// A client, Koe or the owner reassign it; saved (and kept across a restart),
// published, told for the log, and the next event goes to the new owner only.
func TestReassignPlanOwner(t *testing.T) {
	f := newOwnerFixture(t)
	rec := f.launched(t, "web")
	id := rec.Plan.ID

	f.pub.Take()
	saved, err := f.runs.ReassignOwner(id, plans.SessionOwner("api"), plans.Actor{Kind: plans.ActorSession, SessionID: "web"})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.runs.Owner(&saved).String(); got != "api" {
		t.Fatalf("owner after the owner's reassign: %q", got)
	}
	if len(f.pub.Take()) == 0 {
		t.Error("clients were not sent the plan")
	}
	if len(f.changes) != 1 || f.changes[0].From != plans.SessionOwner("web") || f.changes[0].To != plans.SessionOwner("api") ||
		f.changes[0].By.SessionID != "web" || f.changes[0].Cause != plans.OwnerReassigned || f.changes[0].At.IsZero() {
		t.Fatalf("changes: %+v", f.changes)
	}

	if _, err := f.runs.ReassignOwner(id, plans.KoeOwner, plans.Actor{Kind: plans.ActorOrchestrator, SessionID: "koe"}); err != nil {
		t.Fatal(err)
	}
	if got := f.owner(t, id); got != "koe" {
		t.Fatalf("owner after Koe's reassign to Koe: %q", got)
	}
	if _, err := f.runs.ReassignOwner(id, plans.UserOwner, plans.Actor{Kind: plans.ActorUser, DeviceName: "iPhone"}); err != nil {
		t.Fatal(err)
	}
	if got := f.owner(t, id); got != "user" {
		t.Fatalf("owner after the user took it: %q", got)
	}
	if run := f.get(t, id).Plan.Run; run.StartedBy != nil || *run.Owner != koewire.PlanOwnerKindUser {
		t.Fatalf("the user's plan saved: %v %v", run.StartedBy, run.Owner)
	}
	if _, err := f.runs.ReassignOwner(id, plans.SessionOwner("web"), plans.Actor{Kind: plans.ActorUser, DeviceName: "iPhone"}); err != nil {
		t.Fatal(err)
	}
	if len(f.changes) != 4 || f.changes[2].From != plans.KoeOwner || f.changes[2].To != plans.UserOwner ||
		f.changes[3].From != plans.UserOwner || f.changes[3].To != plans.SessionOwner("web") || f.changes[3].By.Kind != plans.ActorUser {
		t.Fatalf("changes: %+v", f.changes)
	}
	// The same owner again: no change.
	if _, err := f.runs.ReassignOwner(id, plans.SessionOwner("web"), plans.Actor{Kind: plans.ActorUser}); err != nil || len(f.changes) != 4 {
		t.Fatalf("same owner: %v, %d changes", err, len(f.changes))
	}

	f.reopen(t)
	svc, err := plans.NewService(plans.ServiceDeps{Store: f.s, Projects: fakeProjects{projA: {ID: projA, Name: "Alpha"}}})
	if err != nil {
		t.Fatal(err)
	}
	f.svc = svc
	f.start(t)
	if got := f.owner(t, id); got != "web" {
		t.Fatalf("owner after a restart: %q", got)
	}
}

// Refusals with a reason, the owner unchanged.
func TestReassignPlanOwnerRefusals(t *testing.T) {
	f := newOwnerFixture(t)
	rec := f.launched(t, "web")
	id := rec.Plan.ID
	draft := f.newStepsPlan(t, "Draft")
	user := plans.Actor{Kind: plans.ActorUser}
	for _, c := range []struct {
		name, plan string
		to         plans.PlanOwner
		by         plans.Actor
		code       koewire.RPCErrorCode
		text       string
	}{
		{"unknown session", id, plans.SessionOwner("nope"), user, koewire.RPCErrorCodeNotFound, "no session 'nope' on this engine"},
		{"other project", id, plans.SessionOwner("beta"), user, koewire.RPCErrorCodeInvalidParams, "another project"},
		{"no session id", id, plans.PlanOwner{Kind: koewire.PlanOwnerKindSession}, user, koewire.RPCErrorCodeInvalidParams, "needs its session id"},
		{"unknown kind", id, plans.PlanOwner{Kind: "team"}, user, koewire.RPCErrorCodeInvalidParams, "unknown owner 'team'"},
		{"not the owner", id, plans.SessionOwner("api"), plans.Actor{Kind: plans.ActorSession, SessionID: "api"}, koewire.RPCErrorCodeUnauthorized, "only the plan's owner, Koe or the user"},
		{"not the owner, to the user", id, plans.UserOwner, plans.Actor{Kind: plans.ActorSession, SessionID: "api"}, koewire.RPCErrorCodeUnauthorized, "only the plan's owner, Koe or the user"},
		{"not launched", draft.Plan.ID, plans.SessionOwner("api"), user, koewire.RPCErrorCodeConflict, "has not been started"},
	} {
		_, err := f.runs.ReassignOwner(c.plan, c.to, c.by)
		pe, ok := err.(*rpc.Error)
		if !ok || pe.Code != c.code || !strings.Contains(pe.Message, c.text) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if got := f.owner(t, id); got != "web" || len(f.changes) != 0 {
		t.Fatalf("owner after refusals: %q, changes %+v", got, f.changes)
	}
	if _, err := f.s.Update(id, func(r *plans.Record) error { r.Plan.Status = koewire.PlanStatusAborted; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runs.ReassignOwner(id, plans.UserOwner, user); err == nil || !strings.Contains(err.Error(), "the plan is over") {
		t.Errorf("an aborted plan: %v", err)
	}
}

// Deleting the owner session hands its running plans to Koe, saved and told;
// the plans of others keep theirs. Those deleted while the engine was off go
// to Koe at the start (OwnerGone("")).
func TestOwnerGoneHandsThePlanToKoe(t *testing.T) {
	f := newOwnerFixture(t)
	web := f.launched(t, "web")
	api := f.launched(t, "api")
	delete(f.sessions, "web")
	f.runs.OwnerGone("web")
	if rec := f.get(t, web.Plan.ID); rec.Plan.Run.StartedBy != nil || *rec.Plan.Run.Owner != koewire.PlanOwnerKindKoe {
		t.Fatalf("after the owner's deletion: %+v", rec.Plan.Run)
	}
	if got := f.owner(t, api.Plan.ID); got != "api" {
		t.Fatalf("another plan's owner: %q", got)
	}
	if len(f.changes) != 1 || f.changes[0].PlanID != web.Plan.ID || f.changes[0].From != plans.SessionOwner("web") || f.changes[0].To != plans.KoeOwner ||
		f.changes[0].Cause != plans.OwnerDeleted {
		t.Fatalf("changes: %+v", f.changes)
	}

	user := f.owned(t, plans.UserOwner)
	delete(f.sessions, "api")
	f.runs.OwnerGone("")
	if got := f.owner(t, user.Plan.ID); got != "user" {
		t.Fatalf("the user's plan after the start's check: %q", got)
	}
	if rec := f.get(t, api.Plan.ID); rec.Plan.Run.StartedBy != nil || len(f.changes) != 2 {
		t.Fatalf("the start's check: %+v, %d changes", rec.Plan.Run, len(f.changes))
	}
}

// plan.upsert says the owner without ambiguity: a plan given to the user has
// owner user and no started_by.
func TestUpsertSaysTheOwner(t *testing.T) {
	f := newOwnerFixture(t)
	id := f.launched(t, "web").Plan.ID
	f.pub.Take()
	if _, err := f.runs.ReassignOwner(id, plans.UserOwner, plans.Actor{Kind: plans.ActorUser}); err != nil {
		t.Fatal(err)
	}
	var upsert *koewire.PlanUpsert
	for _, ev := range f.pub.Take() {
		if u, ok := ev.Frame.(*koewire.PlanUpsert); ok {
			upsert = u
		}
	}
	if upsert == nil || upsert.Plan.Run == nil || upsert.Plan.Run.Owner == nil || *upsert.Plan.Run.Owner != koewire.PlanOwnerKindUser || upsert.Plan.Run.StartedBy != nil {
		t.Fatalf("plan.upsert of the user's plan: %+v", upsert)
	}
}
