// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// statusLauncher is the run service as plan_status sees it: an owner by
// plan and the plan's last events.
type statusLauncher struct {
	fakeLauncher
	owners map[string]plans.PlanOwner
	events map[string][]plans.RecentEvent
}

func (l *statusLauncher) Owner(rec *plans.Record) plans.PlanOwner {
	if o, ok := l.owners[rec.Plan.ID]; ok {
		return o
	}
	return plans.KoeOwner
}
func (l *statusLauncher) RecentEvents(id string) []plans.RecentEvent {
	return l.events[id]
}

// text runs tool for c and returns its text, failing the test on an error.
func (f *planFixture) text(t *testing.T, c Call, tool string, args Args) string {
	t.Helper()
	res := f.tl.Run(c, tool, args)
	if res == nil || len(res.Content) != 1 || res.Content[0].Text == nil {
		t.Fatalf("%s: %+v", tool, res)
	}
	if res.IsError != nil && *res.IsError {
		t.Fatalf("%s(%v): %s", tool, args, *res.Content[0].Text)
	}
	return *res.Content[0].Text
}

// launch marks the plan launched, owned by startedBy (nil: Koe).
func (f *planFixture) launch(t *testing.T, id string, st koewire.PlanStatus, startedBy *string) {
	t.Helper()
	if _, err := f.store.Update(id, func(r *plans.Record) error {
		r.Plan.Run = &koewire.PlanRunInfo{Branch: "plan/x", Worktrees: []koewire.PlanWorktree{}, StartedBy: startedBy}
		r.Plan.Status = st
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// plan_status: with a plan, its summary with its
// owner and last events; without one, a line per launched plan of the
// engine for Koe and of the project for a session; read only, so Koe and
// the sessions run it without asking, and the sessions with plan tools
// see it.
func TestPlanToolsPlanStatus(t *testing.T) {
	f := newPlanFixture(t)
	web := f.basic(t)
	draft := f.createSteps(t, Args{"title": "Draft"})
	draftID := draft["plan"].(map[string]any)["id"].(string)
	beta := f.createSteps(t, Args{"project": "Beta", "title": "Api"})
	betaID := beta["plan"].(map[string]any)["id"].(string)
	old := f.createSteps(t, Args{"title": "Old"})
	oldID := old["plan"].(map[string]any)["id"].(string)
	owner := "s-1"
	f.launch(t, web, koewire.PlanStatusRunning, &owner)
	f.launch(t, betaID, koewire.PlanStatusNeedsAttention, nil)
	f.launch(t, oldID, koewire.PlanStatusMerged, nil)
	at := time.UnixMilli(1_800_000_000_000)
	f.tl.deps.Launcher = &statusLauncher{
		owners: map[string]plans.PlanOwner{web: plans.SessionOwner("s-1")},
		events: map[string][]plans.RecentEvent{web: {{At: at, Kind: plans.RunStepDone, Line: "#1 «Login»: done"}}},
	}

	// One plan: Koe names it by number and project, or by its UUID alone.
	got := f.text(t, f.koe, "plan_status", Args{"project": "Alpha", "plan": "1"})
	for _, want := range []string{
		"Plan 1 «Web» of project Alpha: running. Owner: session «web».",
		"Steps (2, those an agent does): ",
		"- " + at.Local().Format("Mon 2 Jan 15:04") + " #1 «Login»: done",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("plan_status lacks %q:\n%s", want, got)
		}
	}
	if utf8.RuneCountInString(got) > plans.StatusMax {
		t.Errorf("too long: %d", utf8.RuneCountInString(got))
	}
	if byID := f.text(t, f.koe, "plan_status", Args{"plan": web}); byID != got {
		t.Errorf("by UUID:\n%s\nwant\n%s", byID, got)
	}
	got = f.text(t, f.std, "plan_status", Args{"plan": draftID})
	if !strings.Contains(got, "Owner: none (not launched).") || !strings.Contains(got, "No events since the engine started.") {
		t.Errorf("a draft plan:\n%s", got)
	}
	got = f.text(t, f.koe, "plan_status", Args{"project": "Beta", "plan": "1"})
	if !strings.HasPrefix(got, "Plan 1 «Api» of project Beta: needsAttention. Owner: Koe.") {
		t.Errorf("Koe's plan:\n%s", got)
	}

	// Without a plan: the engine's launched plans for Koe, the project's
	// for a session; drafts and plans over are left out.
	lineWeb := "Plan 1 «Web» (project Alpha): running, 0/2 steps done or skipped, 0 running, 0 stopped, owner session «web»"
	lineBeta := "Plan 1 «Api» (project Beta): needsAttention, 0/2 steps done or skipped, 0 running, 0 stopped, owner Koe"
	got = f.text(t, f.koe, "plan_status", Args{})
	if !strings.Contains(got, lineWeb) || !strings.Contains(got, lineBeta) || strings.Count(got, "\n") != 2 {
		t.Errorf("Koe's plans:\n%s", got)
	}
	got = f.text(t, f.std, "plan_status", Args{})
	if !strings.HasPrefix(got, "Launched plans of project Alpha") || !strings.Contains(got, lineWeb) || strings.Count(got, "\n") != 1 {
		t.Errorf("the session's plans:\n%s", got)
	}
	if got = f.text(t, f.std, "plan_status", Args{"project": "Beta"}); !strings.Contains(got, lineBeta) || strings.Contains(got, "Alpha") {
		t.Errorf("the project asked for:\n%s", got)
	}
	f.launch(t, betaID, koewire.PlanStatusAborted, nil)
	if got = f.text(t, f.koe, "plan_status", Args{"project": "Beta"}); got != "No launched plan in project Beta." {
		t.Errorf("no plan: %q", got)
	}
	f.fails(t, Call{Session: "lone"}, "plan_status", Args{}, "plan_status failed: this session has no project; pass `project` (UUID or exact name)")

	// Read only: nobody is asked; the sessions with plan tools see it, the
	// plan agents do not.
	if !provider.KoeCodeToolAllowed(provider.KoeCodeToolPrefix+"plan_status", true) || !provider.KoeCodeToolAllowed(provider.KoeCodeToolPrefix+"plan_status", false) {
		t.Error("plan_status is not in the pre-approved lists")
	}
	for role, want := range map[catalog.Role]bool{
		catalog.RoleOrchestrator: true, catalog.RoleStandard: true,
		catalog.RoleWorker: false, catalog.RoleReviewer: false, catalog.RoleContractWriter: false,
	} {
		if _, ok := catalog.LookupForRole(role, "plan_status"); ok != want {
			t.Errorf("%s sees plan_status: %v, want %v", role, ok, want)
		}
	}
}
