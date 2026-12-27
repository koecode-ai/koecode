// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/busrec"
	"koecode.ai/engine/internal/wire/koewire"
)

const (
	projA = "aaaaaaaa-0000-4000-8000-000000000001"
	projB = "bbbbbbbb-0000-4000-8000-000000000002"
)

type fixture struct {
	dir string
	pub *busrec.Recorder
	s   *plans.Store

	// mu guards the clock and the ids: the store calls Config.Now and
	// Config.NewID from the run service's goroutines at once (a plan.upsert
	// under the store's lock while an alert publishes outside it).
	mu   sync.Mutex
	now  time.Time
	next int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{dir: filepath.Join(t.TempDir(), plans.DirName), pub: &busrec.Recorder{}, now: time.UnixMilli(1_700_000_000_000)}
	f.reopen(t)
	return f
}

// reopen opens the store again on the same folder (an engine restart).
func (f *fixture) reopen(t *testing.T) {
	t.Helper()
	s, err := plans.Open(plans.Config{
		Dir: f.dir, Publisher: f.pub,
		Now: func() time.Time {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.now = f.now.Add(time.Second)
			return f.now
		},
		NewID: f.id,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.s = s
}

// id is the next id: plans and steps share the sequence.
func (f *fixture) id() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", f.next)
}

// createSteps makes a plan of proj with one step, «One».
func (f *fixture) createSteps(t *testing.T, proj string) plans.Record {
	t.Helper()
	rec, err := f.s.Create(proj, func(r *plans.Record) error {
		r.Plan.Title = "Plan"
		r.Plan.Steps = []koewire.PlanStep{{ID: f.id(), Number: 1, Title: "One", Kind: koewire.PlanStepKindWork,
			Mode: koewire.PlanStepModeSerial, DependsOn: []string{}}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// upserts are the plan.upsert published since the last call.
func (f *fixture) upserts(t *testing.T) []*koewire.PlanUpsert {
	t.Helper()
	var out []*koewire.PlanUpsert
	for _, ev := range f.pub.Take() {
		if u, ok := ev.Frame.(*koewire.PlanUpsert); ok {
			if ev.Topic != session.ProjectTopic(u.ProjectID) {
				t.Errorf("topic %+v for project %s", ev.Topic, u.ProjectID)
			}
			out = append(out, u)
		}
	}
	return out
}

func readFile(t *testing.T, path string) plans.Record {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var r plans.Record
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// The store calls its clock and its ids from several goroutines at once:
// the run service publishes an alert outside the store's lock while an
// Update publishes its plan.upsert under it. The fixture's clock and ids
// take that (with -race, a fixture that does not fails here).
func TestFixtureClockAndIDsTakeConcurrentCalls(t *testing.T) {
	f := newFixture(t)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			_ = f.s.Now()
			_ = f.s.NewID()
		})
	}
	wg.Wait()
}

// Numbers are per project from 1 (supuesto f); each plan is a file; a new
// plan publishes plan.upsert with all its steps, with their status, which
// is never stored.
func TestCreate(t *testing.T) {
	f := newFixture(t)
	a1 := f.createSteps(t, projA)
	a2 := f.createSteps(t, projA)
	b1 := f.createSteps(t, strings.ToUpper(projB))
	if a1.Plan.Number != 1 || a2.Plan.Number != 2 || b1.Plan.Number != 1 || b1.Plan.ProjectID != projB {
		t.Fatalf("numbers %d %d %d, project %s", a1.Plan.Number, a2.Plan.Number, b1.Plan.Number, b1.Plan.ProjectID)
	}
	if a1.Plan.Status != koewire.PlanStatusDrafting || a1.Plan.CreatedAt == 0 || a1.Version != 1 {
		t.Errorf("new plan %+v", a1.Plan)
	}
	disk := readFile(t, f.s.FilePath(a1.Plan.ID))
	if disk.Plan.ID != a1.Plan.ID || len(disk.Plan.Steps) != 1 {
		t.Fatalf("file %+v", disk.Plan)
	}
	if disk.Plan.Steps[0].Status != nil {
		t.Error("status stored for the step")
	}
	ups := f.upserts(t)
	if len(ups) != 3 || len(ups[0].Plan.Steps) != 1 || len(ups[0].StepIDs) != 1 {
		t.Fatalf("upserts %+v", ups)
	}
	if st := ups[0].Plan.Steps[0].Status; st == nil || *st != koewire.PlanStepStatusReady {
		t.Errorf("status not sent: %v", st)
	}
	if got := f.s.List(projA); len(got) != 2 || got[0].Plan.Number != 2 {
		t.Errorf("list newest first: %d", len(got))
	}
	if len(f.s.All()) != 3 {
		t.Error("All")
	}
	// fn cannot change what identifies the plan.
	r, err := f.s.Update(a1.Plan.ID, func(r *plans.Record) error {
		r.Plan.ID, r.Plan.ProjectID, r.Plan.Number = "x", projB, 9
		return nil
	})
	if err != nil || r.Plan.ID != a1.Plan.ID || r.Plan.ProjectID != projA || r.Plan.Number != 1 {
		t.Errorf("identity changed: %+v %v", r.Plan, err)
	}
	if _, err := f.s.Create("not-a-uuid", nil); rpc.Code(err) != koewire.RPCErrorCodeInvalidParams {
		t.Errorf("bad project: %v", err)
	}
}

// A file that cannot be read is set aside and its plan left out; the
// others load.
func TestCorruptFile(t *testing.T) {
	f := newFixture(t)
	good := f.createSteps(t, projA)
	bad := f.createSteps(t, projA)
	if err := os.WriteFile(f.s.FilePath(bad.Plan.ID), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	if _, err := f.s.Get(good.Plan.ID); err != nil {
		t.Errorf("good plan: %v", err)
	}
	if _, err := f.s.Get(bad.Plan.ID); rpc.Code(err) != koewire.RPCErrorCodeNotFound {
		t.Errorf("corrupt plan loaded: %v", err)
	}
	matches, _ := filepath.Glob(filepath.Join(f.dir, bad.Plan.ID+".corrupt-*.json"))
	if len(matches) != 1 || exists(f.s.FilePath(bad.Plan.ID)) {
		t.Errorf("not set aside: %v", matches)
	}
	// Reopening again keeps the copy and does not read it.
	f.reopen(t)
	if len(f.s.List(projA)) != 1 {
		t.Error("list after reopen")
	}
	// The next number counts the plans the store has.
	if n := f.createSteps(t, projA).Plan.Number; n != 2 {
		t.Errorf("next number %d", n)
	}
}

func TestOpenRetiresOnlyOldPlanRecords(t *testing.T) {
	f := newFixture(t)
	keep := f.createSteps(t, projA)
	path := f.s.FilePath(keep.Plan.ID)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := f.id()
	record := f.s.FilePath(old)
	write(t, record, fmt.Sprintf(`{"version":1,"plan":{"id":%q,"project_id":%q,"number":2,"title":"Old","status":"running","components":[{"id":"c"}],"tasks":[{"id":"t","component_id":"c"}]}}`, old, projA))
	folder := f.s.Documents().PlanFolder(old)
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(folder, "notes.md")
	write(t, note, "keep")
	other := f.s.FilePath(f.id())
	write(t, other, string(before))
	foreignID := f.id()
	foreign := f.s.FilePath(foreignID)
	unrelated := fmt.Sprintf(`{"plan":{"id":%q},"note":"keep"}`, foreignID)
	write(t, foreign, unrelated)
	futureID := f.id()
	future := f.s.FilePath(futureID)
	newer := fmt.Sprintf(`{"version":2,"plan":{"id":%q,"project_id":%q}}`, futureID, projA)
	write(t, future, newer)
	draft := f.createSteps(t, projA)
	empty, err := f.s.Update(draft.Plan.ID, func(r *plans.Record) error { r.Plan.Steps = nil; return nil })
	if err != nil || !empty.Document {
		t.Fatalf("remove last step: %v, document %v", err, empty.Document)
	}
	f.pub.Take()
	f.reopen(t)
	if all := f.s.All(); len(all) != 2 {
		t.Fatalf("plans after restart: %+v", all)
	}
	for _, want := range []plans.Record{keep, empty} {
		if got, err := f.s.Get(want.Plan.ID); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("after restart: %v %+v", err, got)
		}
	}
	if _, err := os.Stat(record); !os.IsNotExist(err) {
		t.Fatalf("old record: %v", err)
	}
	for file, want := range map[string]string{note: "keep", path: string(before), other: string(before), foreign: unrelated, future: newer} {
		if got, err := os.ReadFile(file); err != nil || string(got) != want {
			t.Errorf("changed %s: %v", file, err)
		}
	}
	if events := f.pub.Take(); len(events) != 0 {
		t.Errorf("published during restart: %v", events)
	}
}

func TestUpdateDelta(t *testing.T) {
	f := newService(t)
	rec := f.stepPlan(t, many(3))
	ids := []string{rec.Plan.Steps[0].ID, rec.Plan.Steps[1].ID, rec.Plan.Steps[2].ID}
	f.upserts(t)

	// Renaming the second step changes only that step.
	if _, err := f.s.Update(rec.Plan.ID, func(r *plans.Record) error {
		r.Step(ids[1]).Title = "Renamed"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ups := f.upserts(t)
	if len(ups) != 1 || len(ups[0].Plan.Steps) != 1 || ups[0].Plan.Steps[0].ID != ids[1] ||
		*ups[0].Plan.Steps[0].Status != koewire.PlanStepStatusPending || len(ups[0].StepIDs) != 3 {
		t.Fatalf("delta %+v", ups)
	}
	// Skipping the first also makes the second ready, without touching it.
	if _, err := f.s.Update(rec.Plan.ID, func(r *plans.Record) error {
		r.Step(ids[0]).SkippedAt = new(int64(1))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ups = f.upserts(t)
	if len(ups) != 1 || len(ups[0].Plan.Steps) != 2 || ups[0].Plan.Steps[1].ID != ids[1] ||
		*ups[0].Plan.Steps[1].Status != koewire.PlanStepStatusReady {
		t.Fatalf("status delta %+v", ups)
	}
	// A plan field alone: no step, every id.
	if _, err := f.s.Update(rec.Plan.ID, func(r *plans.Record) error { r.Plan.Goal = "why"; return nil }); err != nil {
		t.Fatal(err)
	}
	if ups = f.upserts(t); len(ups) != 1 || len(ups[0].Plan.Steps) != 0 || ups[0].Plan.Goal != "why" || len(ups[0].StepIDs) != 3 {
		t.Fatalf("plan field %+v", ups)
	}
	// Nothing changes: nothing saved or published.
	if _, err := f.s.Update(rec.Plan.ID, func(r *plans.Record) error { r.Plan.Goal = "why"; return nil }); err != nil {
		t.Fatal(err)
	}
	if ups = f.upserts(t); len(ups) != 0 {
		t.Errorf("no-op published %d", len(ups))
	}
	// A change of the brief must be sent even though the list omits the text.
	if _, err := f.s.Update(rec.Plan.ID, func(r *plans.Record) error {
		r.Step(ids[2]).Brief = new("Changed")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if ups = f.upserts(t); len(ups) != 1 || len(ups[0].Plan.Steps) != 1 || ups[0].Plan.Steps[0].ID != ids[2] {
		t.Errorf("brief change %+v", ups)
	}
	if _, err := f.s.Update("00000000-0000-4000-8000-999999999999", func(*plans.Record) error { return nil }); rpc.Code(err) != koewire.RPCErrorCodeNotFound || err.Error() != "plan not found" {
		t.Errorf("missing plan: %v", err)
	}
}

// A cycle, a broken reference or a failing fn reject the whole change:
// nothing is saved or published.
func TestUpdateRejectsWhole(t *testing.T) {
	f := newService(t)
	rec := f.stepPlan(t, many(2))
	f.upserts(t)
	before, err := os.ReadFile(f.s.FilePath(rec.Plan.ID))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(r *plans.Record) error{
		"cycle":              func(r *plans.Record) error { r.Plan.Steps[0].DependsOn = []string{r.Plan.Steps[1].ID}; return nil },
		"dependency missing": func(r *plans.Record) error { r.Plan.Steps[0].DependsOn = []string{"nope"}; return nil },
		"parent missing":     func(r *plans.Record) error { r.Plan.Steps[1].ParentID = new("nope"); return nil },
		"number repeated":    func(r *plans.Record) error { r.Plan.Steps[1].Number = 1; return nil },
		"self":               func(r *plans.Record) error { r.Plan.Steps[0].DependsOn = []string{r.Plan.Steps[0].ID}; return nil },
		"fn fails":           func(r *plans.Record) error { r.Plan.Title = "changed"; return errors.New("no") },
	}
	for name, fn := range cases {
		_, err := f.s.Update(rec.Plan.ID, fn)
		if err == nil {
			t.Fatalf("%s: accepted", name)
		}
		if name == "cycle" && !strings.Contains(err.Error(), "dependency cycle: #1 «Step 1» → #2 «Step 2»") {
			t.Errorf("cycle text: %q", err)
		}
	}
	after, _ := os.ReadFile(f.s.FilePath(rec.Plan.ID))
	if string(before) != string(after) {
		t.Error("file changed")
	}
	if got, _ := f.s.Get(rec.Plan.ID); !reflect.DeepEqual(got, rec) {
		t.Errorf("plan changed: %+v", got.Plan)
	}
	if ups := f.upserts(t); len(ups) != 0 {
		t.Errorf("published %d", len(ups))
	}
}
