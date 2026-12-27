// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

func TestResolvePlan(t *testing.T) {
	f := newService(t)
	_, err := f.svc.ResolvePlan(projA, "")
	wantErr(t, err, koewire.RPCErrorCodeNotFound,
		"project 'Alpha' has no open plan; pass `plan` (UUID or number, see list_plans) or create one with create_plan")

	one := f.newStepsPlan(t, "First")
	got, err := f.svc.ResolvePlan(projA, "")
	if err != nil || got.Plan.ID != one.Plan.ID {
		t.Fatalf("ResolvePlan(\"\") = %v, %v", got.Plan.ID, err)
	}

	two := f.newStepsPlan(t, "Second")
	f.setStatus(t, two.Plan.ID, koewire.PlanStatusNeedsAttention)
	_, err = f.svc.ResolvePlan(projA, "")
	wantErr(t, err, koewire.RPCErrorCodeInvalidParams,
		"project 'Alpha' has 2 open plans: 2 «Second» (needsAttention), 1 «First» (drafting); pass `plan` (its number or UUID)")

	if got, err := f.svc.ResolvePlan(projA, "2"); err != nil || got.Plan.ID != two.Plan.ID {
		t.Fatalf("ResolvePlan(2) = %v, %v", got.Plan.ID, err)
	}
	if got, err := f.svc.ResolvePlan(projA, strings.ToUpper(one.Plan.ID)); err != nil || got.Plan.ID != one.Plan.ID {
		t.Fatalf("ResolvePlan(uuid) = %v, %v", got.Plan.ID, err)
	}
	_, err = f.svc.ResolvePlan(projB, one.Plan.ID)
	wantErr(t, err, koewire.RPCErrorCodeNotFound, "plan '"+one.Plan.ID+"' not found in project 'Beta' (see list_plans)")
	_, err = f.svc.ResolvePlan(projA, "7")
	wantErr(t, err, koewire.RPCErrorCodeNotFound, "plan '7' not found in project 'Alpha' (see list_plans)")

	// An archived plan is no longer open, but its number still finds it.
	f.setStatus(t, two.Plan.ID, koewire.PlanStatusArchived)
	if got, err := f.svc.ResolvePlan(projA, ""); err != nil || got.Plan.ID != one.Plan.ID {
		t.Fatalf("ResolvePlan(\"\") after archiving = %v, %v", got.Plan.ID, err)
	}
}

func TestCreatePlan(t *testing.T) {
	f := newService(t)
	_, _, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{Steps: many(1), Title: str("  ")})
	wantErr(t, err, koewire.RPCErrorCodeInvalidParams, "missing `title`")
	_, _, err = f.svc.CreatePlan(f.user, projA, plans.PlanFields{Steps: many(1), Title: str("X"), AgentTimeoutMinutes: ptr(int64(5))})
	wantErr(t, err, koewire.RPCErrorCodeInvalidParams, "agent_timeout_minutes must be between 15 and 720 (0 uses the app setting)")
	if n := len(f.s.List(projA)); n != 0 {
		t.Fatalf("a rejected create left %d plans", n)
	}

	rec, others, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{
		Steps: many(1), Title: str(" Engine "), Goal: str(" Do it \n"), AgentTimeoutMinutes: ptr(int64(90)),
	})
	if err != nil {
		t.Fatal(err)
	}
	p := rec.Plan
	if p.Number != 1 || p.Status != koewire.PlanStatusDrafting || p.Title != "Engine" || p.Goal != "Do it" || len(others) != 0 {
		t.Fatalf("plan = %+v, others %d", p, len(others))
	}
	if p.AgentTimeoutMinutes == nil || *p.AgentTimeoutMinutes != 90 {
		t.Fatal("timeout")
	}
	if !exists(f.s.FilePath(p.ID)) {
		t.Fatal("no plan file")
	}
	second, others, err := f.svc.CreatePlan(f.user, projA, plans.PlanFields{Steps: many(1), Title: str("Two")})
	if err != nil || second.Plan.Number != 2 || len(others) != 1 || others[0].Plan.ID != p.ID {
		t.Fatalf("second = %d, others %v, %v", second.Plan.Number, others, err)
	}
	_, _, err = f.svc.CreatePlan(f.user, "cccccccc-0000-4000-8000-000000000003", plans.PlanFields{Steps: many(1), Title: str("X")})
	wantErr(t, err, koewire.RPCErrorCodeNotFound, "project 'cccccccc-0000-4000-8000-000000000003' not found (use UUID or exact name)")
}

func TestOverlaps(t *testing.T) {
	f := newService(t)
	app := filepath.Join(f.root, "app")
	if err := os.MkdirAll(filepath.Join(app, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(app, "sub"), link); err != nil {
		t.Fatal(err)
	}

	mine := f.newStepsPlan(t, "Mine")

	other := func(title string, st koewire.PlanStatus) plans.Record {
		r := f.newStepsPlan(t, title)
		f.setStatus(t, r.Plan.ID, st)
		return r
	}
	running := other("Running", koewire.PlanStatusRunning)
	other("Drafting", koewire.PlanStatusDrafting)
	other("Merged", koewire.PlanStatusMerged)
	completed := other("Done", koewire.PlanStatusCompleted)

	_, overlaps, err := f.svc.Get(mine.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !plans.FoldersOverlap(folderkey.Resolved(link), folderkey.Resolved(app)) {
		t.Fatal("symlink")
	}
	resolvedRoot, _ := filepath.EvalSymlinks(f.root)
	want := []koewire.PlanFolderOverlap{
		{PlanID: completed.Plan.ID, Number: completed.Plan.Number, Title: "Done", Status: koewire.PlanStatusCompleted, Folders: []string{resolvedRoot}},
		{PlanID: running.Plan.ID, Number: running.Plan.Number, Title: "Running", Status: koewire.PlanStatusRunning, Folders: []string{resolvedRoot}},
	}
	if !reflect.DeepEqual(overlaps, want) {
		t.Fatalf("overlaps =\n%+v\nwant\n%+v", overlaps, want)
	}

	if !plans.FoldersOverlap("/a/b", "/a/b") || !plans.FoldersOverlap("/a", "/a/b") || !plans.FoldersOverlap("/a/b/c", "/a/b") ||
		plans.FoldersOverlap("/a/b", "/a/bc") || plans.FoldersOverlap("/a/b", "/a/c") {
		t.Fatal("FoldersOverlap")
	}
}

func TestArchiveAndDelete(t *testing.T) {
	f := newService(t)
	rec := f.newStepsPlan(t, "Old")
	id := rec.Plan.ID

	f.setStatus(t, id, koewire.PlanStatusRunning)
	_, err := f.svc.Archive(f.user, id)
	wantErr(t, err, koewire.RPCErrorCodeConflict, "plan 1 is running; abort it before archiving it")
	f.setStatus(t, id, koewire.PlanStatusPaused)
	_, err = f.svc.Delete(f.user, id)
	wantErr(t, err, koewire.RPCErrorCodeConflict, "plan 1 is paused; abort it before deleting it")
	f.setStatus(t, id, koewire.PlanStatusDrafting)
	rs, err := plans.NewRunService(plans.RunConfig{Service: f.svc})
	if err != nil {
		t.Fatal(err)
	}
	plans.MarkStarting(rs, id, true)
	_, err = f.svc.Archive(f.user, id)
	wantErr(t, err, koewire.RPCErrorCodeConflict, "plan 1 is being started; wait for it")
	_, err = f.svc.Delete(f.user, id)
	wantErr(t, err, koewire.RPCErrorCodeConflict, "plan 1 is being started; wait for it")
	plans.MarkStarting(rs, id, false)

	r, err := f.svc.Archive(f.user, id)
	if err != nil {
		t.Fatal(err)
	}
	if r.Plan.Status != koewire.PlanStatusArchived || r.Plan.FinishedAt == nil || len(f.svc.OpenPlans(projA)) != 0 || len(f.svc.List(projA)) != 1 {
		t.Fatalf("archived = %+v", r.Plan)
	}
	if !exists(f.s.Documents().PlanDocumentFile(id)) {
		t.Fatal("archiving removed the documents")
	}

	other := f.createSteps(t, projB)
	f.pub.Take()
	gone, err := f.svc.Delete(f.user, id)
	if err != nil || gone.Plan.ID != id {
		t.Fatalf("delete: %+v %v", gone, err)
	}
	evs := f.pub.Take()
	if len(evs) != 1 {
		t.Fatalf("events %d", len(evs))
	}
	if rm, ok := evs[0].Frame.(*koewire.PlanRemoved); !ok || rm.PlanID != id || rm.ProjectID != projA {
		t.Errorf("removed %+v", evs[0].Frame)
	}
	if got, err := f.s.Get(other.Plan.ID); err != nil || !reflect.DeepEqual(got, other) {
		t.Fatalf("other plan after deletion: %+v %v", got, err)
	}
	if _, err := f.s.Delete(other.Plan.ID); err != nil {
		t.Fatal(err)
	}
	if exists(f.s.FilePath(id)) || exists(f.s.Documents().PlanFolder(id)) || len(f.svc.List(projA)) != 0 {
		t.Fatal("something of the deleted plan stayed")
	}
	left, err := os.ReadDir(f.dir)
	if err != nil || len(left) != 0 {
		t.Fatalf("the store's folder holds %v, %v", left, err)
	}
	_, err = f.svc.Delete(f.user, id)
	wantErr(t, err, koewire.RPCErrorCodeNotFound, "plan not found")
	wantDetail(t, err, texts.CodePlanErrorPlanNotFound, nil)
}
