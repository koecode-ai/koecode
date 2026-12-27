// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tasks_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/busrec"
	"koecode.ai/engine/internal/textedit"
	"koecode.ai/engine/internal/wire/koewire"
)

// clock moves one second each time it is read.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(time.Second)
	return c.t
}

type fixture struct {
	dir      string
	pub      *busrec.Recorder
	clock    *clock
	sessions []koewire.Session
	s        *tasks.Store
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{dir: filepath.Join(t.TempDir(), tasks.DirName), pub: &busrec.Recorder{}, clock: &clock{t: time.UnixMilli(1_700_000_000_000)}}
	f.reopen(t)
	return f
}

// reopen opens the store again on the same folder (an engine restart).
func (f *fixture) reopen(t *testing.T) {
	t.Helper()
	s, err := tasks.Open(f.config())
	if err != nil {
		t.Fatal(err)
	}
	f.s = s
}

func (f *fixture) config() tasks.Config {
	return tasks.Config{
		Dir: f.dir, Publisher: f.pub, Now: f.clock.now,
		Sessions: func() []koewire.Session { return f.sessions },
	}
}

func (f *fixture) create(t *testing.T, sc tasks.Scope, title string, area ...string) koewire.Task {
	t.Helper()
	in := tasks.NewTask{Title: title}
	if len(area) > 0 {
		in.Area = &area[0]
	}
	task, err := f.s.Create(sc, in)
	if err != nil {
		t.Fatalf("create %q: %v", title, err)
	}
	return task
}

func (f *fixture) list(t *testing.T, sc tasks.Scope) []koewire.Task {
	t.Helper()
	list, _, err := f.s.List(sc, tasks.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (f *fixture) setStatus(t *testing.T, id string, st koewire.TaskStatus) koewire.Task {
	t.Helper()
	_, task, err := f.s.Update(nil, id, tasks.Change{Status: &st})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func titles(list []koewire.Task) string {
	out := make([]string, len(list))
	for i, t := range list {
		out[i] = t.Title
	}
	return strings.Join(out, ",")
}

func ptr[T any](v T) *T { return &v }

func newProject() tasks.Scope { return tasks.ProjectScope(ids.UUID()) }

// A new task is pending, without priority, created now, with a
// lower-case id, and its task.upsert goes out with the project's topic.
func TestCreate(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	task := f.create(t, sc, "  Desplegar ", "Web")
	if !ids.IsUUID(task.ID) || task.ID != strings.ToLower(task.ID) {
		t.Errorf("id %q, want a lower-case UUID", task.ID)
	}
	if task.Title != "Desplegar" || task.Status != koewire.TaskStatusPending || task.Priority != koewire.TaskPriorityNone ||
		task.Area == nil || *task.Area != "Web" || task.CompletedAt != nil || task.VerifiedAt != nil || task.Notes != nil {
		t.Errorf("task %+v", task)
	}
	if task.CreatedAt < 1_700_000_000_000 || task.CreatedAt > 1_700_000_100_000 {
		t.Errorf("created_at %d, want milliseconds of the clock", task.CreatedAt)
	}
	evs := f.pub.Take()
	if len(evs) != 1 {
		t.Fatalf("events %+v", evs)
	}
	up, ok := evs[0].Frame.(*koewire.TaskUpsert)
	if !ok || up.Scope != koewire.TaskScopeProject || up.ScopeID != sc.ID || !reflect.DeepEqual(up.Task, task) {
		t.Errorf("event %#v", evs[0].Frame)
	}
	if evs[0].Topic != session.ProjectTopic(sc.ID) {
		t.Errorf("topic %+v", evs[0].Topic)
	}

	// A session without a project: the session's topic.
	ses := tasks.SessionScope(strings.ToUpper(ids.UUID()))
	f.create(t, ses, "Suelta")
	evs = f.pub.Take()
	if len(evs) != 1 || evs[0].Topic != session.SessionTopic(ses.ID) {
		t.Errorf("session scope events %+v", evs)
	}

	// The rest of the rules of task.create.
	if _, err := f.s.Create(sc, tasks.NewTask{Title: "  "}); !errors.Is(err, tasks.ErrEmptyTitle) {
		t.Errorf("blank title: %v", err)
	}
	if _, err := f.s.Create(tasks.Scope{Kind: koewire.TaskScopeProject, ID: "not-a-uuid"}, tasks.NewTask{Title: "x"}); !errors.Is(err, tasks.ErrBadScope) {
		t.Errorf("bad scope id: %v", err)
	}
	if _, err := f.s.Create(tasks.Scope{Kind: "team", ID: ids.UUID()}, tasks.NewTask{Title: "x"}); !errors.Is(err, tasks.ErrBadScope) {
		t.Errorf("bad scope kind: %v", err)
	}
	if _, err := f.s.Create(sc, tasks.NewTask{Title: "x", Priority: "urgent"}); !errors.Is(err, tasks.ErrBadValue) {
		t.Errorf("unknown priority: %v", err)
	}
	high, err := f.s.Create(sc, tasks.NewTask{Title: "Alta", Priority: koewire.TaskPriorityHigh, Notes: ptr("  el requisito ")})
	if err != nil || high.Priority != koewire.TaskPriorityHigh || high.Notes == nil || *high.Notes != "el requisito" {
		t.Errorf("create with priority and notes: %+v %v", high, err)
	}
	if got := titles(f.list(t, sc)); got != "Desplegar,Alta" {
		t.Errorf("new tasks go at the end: %s", got)
	}
}

// An area keeps the spelling the scope already uses, on a task or as
// the task_area of one of its sessions.
func TestCanonicalArea(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	f.create(t, sc, "A", "Web")
	if b := f.create(t, sc, "B", " web "); b.Area == nil || *b.Area != "Web" {
		t.Errorf("area %v, want Web", b.Area)
	}
	other := newProject()
	f.sessions = []koewire.Session{
		{ID: ids.UUID(), ProjectID: &sc.ID, TaskArea: ptr(" App ")},
		{ID: ids.UUID(), ProjectID: &other.ID, TaskArea: ptr("Docs")},
	}
	if c := f.create(t, sc, "C", "app"); c.Area == nil || *c.Area != "App" {
		t.Errorf("area %v, want the session's App", c.Area)
	}
	if d := f.create(t, sc, "D", "docs"); d.Area == nil || *d.Area != "docs" {
		t.Errorf("area %v: another project's session does not count", d.Area)
	}
	if e := f.create(t, sc, "E", "   "); e.Area != nil {
		t.Errorf("blank area %v, want general", e.Area)
	}
	// A loose session's own task_area counts for its scope.
	loose := ids.UUID()
	f.sessions = append(f.sessions, koewire.Session{ID: loose, TaskArea: ptr("Móvil")})
	if g := f.create(t, tasks.SessionScope(loose), "G", "MÓVIL"); g.Area == nil || *g.Area != "Móvil" {
		t.Errorf("area %v, want Móvil", g.Area)
	}

	// Updating the area canonicalizes it too; blank makes it general.
	b := f.list(t, sc)[1]
	_, upd, err := f.s.Update(nil, b.ID, tasks.Change{Area: ptr("APP")})
	if err != nil || upd.Area == nil || *upd.Area != "App" {
		t.Errorf("update area: %+v %v", upd.Area, err)
	}
	_, upd, _ = f.s.Update(nil, b.ID, tasks.Change{Area: ptr(" ")})
	if upd.Area != nil {
		t.Errorf("blank area on update: %v", *upd.Area)
	}
}

// The dates follow the status.
func TestStatusDates(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	task := f.create(t, sc, "Tarea")
	done := f.setStatus(t, task.ID, koewire.TaskStatusDone)
	if done.Status != koewire.TaskStatusDone || done.CompletedAt == nil || done.VerifiedAt != nil {
		t.Fatalf("done %+v", done)
	}
	// The same status again changes nothing, and publishes nothing: nor does
	// the one a client of before sends for a finished task it checked.
	f.pub.Take()
	for _, st := range []koewire.TaskStatus{koewire.TaskStatusDone, koewire.TaskStatusVerified} {
		if again := f.setStatus(t, task.ID, st); !reflect.DeepEqual(again, done) || len(f.pub.Take()) != 0 {
			t.Errorf("%s again: %+v, want %+v and no event", st, again, done)
		}
	}
	for _, st := range []koewire.TaskStatus{koewire.TaskStatusPending, koewire.TaskStatusInProgress} {
		// Straight to verified is done too.
		if over := f.setStatus(t, task.ID, koewire.TaskStatusVerified); over.Status != koewire.TaskStatusDone || over.CompletedAt == nil || over.VerifiedAt != nil {
			t.Errorf("verified %+v", over)
		}
		back := f.setStatus(t, task.ID, st)
		if back.Status != st || back.CompletedAt != nil || back.VerifiedAt != nil {
			t.Errorf("%s %+v", st, back)
		}
	}
	bad := koewire.TaskStatus("blocked")
	if _, _, err := f.s.Update(nil, task.ID, tasks.Change{Status: &bad}); !errors.Is(err, tasks.ErrBadValue) {
		t.Errorf("unknown status: %v", err)
	}
}

// A task stored as verified is a finished one like the rest, with its dates
// and its texts. Its file is not written again for it: only with the list's
// next change, which loses nothing.
func TestVerifiedOfBeforeIsDone(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	checked, open := f.create(t, sc, "Comprobada"), f.create(t, sc, "Abierta")
	path := filepath.Join(f.dir, sc.ID+".json")
	raw := readFile(t, path)
	old := strings.Replace(raw, `"pending"`, `"verified","completed_at":1700000100000,"verified_at":1700000200000,"resolution":"hecho"`, 1)
	if err := os.WriteFile(path, []byte(strings.Replace(old, `"status": "verified"`, `"status":"verified"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	before := readFile(t, path)
	f.reopen(t)
	want := func(when string) {
		t.Helper()
		_, got, err := f.s.Get(nil, checked.ID)
		if err != nil || got.Status != koewire.TaskStatusDone || *got.CompletedAt != 1700000100000 || *got.VerifiedAt != 1700000200000 || *got.Resolution != "hecho" {
			t.Errorf("%s: %+v %v", when, got, err)
		}
		status := koewire.TaskStatusDone
		page, err := f.s.Page(sc, tasks.PageQuery{Filter: tasks.Filter{Status: &status}})
		if err != nil || len(page.Tasks) != 1 || page.Tasks[0].ID != checked.ID || len(page.Finished) != 1 || page.Finished[0].Count != 1 {
			t.Errorf("%s: the finished ones %+v %v", when, page, err)
		}
	}
	want("as read")
	if after := readFile(t, path); after != before {
		t.Errorf("the file was written again:\n%s", after)
	}
	f.setStatus(t, open.ID, koewire.TaskStatusInProgress)
	f.reopen(t)
	want("after a change of the list")
	if after := readFile(t, path); strings.Contains(after, `"verified"`) || len(f.list(t, sc)) != 2 {
		t.Errorf("the file after a change:\n%s", after)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Blank notes or resolution remove the field; text is trimmed.
func TestNotesAndResolution(t *testing.T) {
	f := newFixture(t)
	task := f.create(t, newProject(), "Tarea")
	_, got, err := f.s.Update(nil, task.ID, tasks.Change{Notes: ptr("  requisito\n"), Resolution: ptr(" hecho ")})
	if err != nil || got.Notes == nil || *got.Notes != "requisito" || got.Resolution == nil || *got.Resolution != "hecho" {
		t.Fatalf("set: %+v %v", got, err)
	}
	_, got, err = f.s.Update(nil, task.ID, tasks.Change{Notes: ptr("  "), Resolution: ptr("\n\t")})
	if err != nil || got.Notes != nil || got.Resolution != nil {
		t.Errorf("blank: %+v %v", got, err)
	}
	if _, _, err := f.s.Update(nil, task.ID, tasks.Change{Title: ptr(" ")}); !errors.Is(err, tasks.ErrEmptyTitle) {
		t.Errorf("blank title: %v", err)
	}
	_, got, _ = f.s.Update(nil, task.ID, tasks.Change{Title: ptr(" Nueva "), Priority: ptr(koewire.TaskPriorityMedium)})
	if got.Title != "Nueva" || got.Priority != koewire.TaskPriorityMedium {
		t.Errorf("title and priority: %+v", got)
	}
}

// The pending tasks listed take the places they held, in the new
// order; a finished task does not move; the open tasks rebuilt from the
// events are task.list's, also when a finished one is opened again.
func TestReorder(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	a, b := f.create(t, sc, "A"), f.create(t, sc, "B")
	d := f.create(t, sc, "D")
	c := f.create(t, sc, "C")
	f.setStatus(t, d.ID, koewire.TaskStatusDone)

	// A client's copy of the open tasks, rebuilt from the events.
	var client []string
	apply := func() {
		for _, ev := range f.pub.Take() {
			switch m := ev.Frame.(type) {
			case *koewire.TaskUpsert:
				open := m.Task.Status == koewire.TaskStatusPending || m.Task.Status == koewire.TaskStatusInProgress
				if i := slices.Index(client, m.Task.ID); i < 0 && open {
					client = append(client, m.Task.ID)
				} else if i >= 0 && !open {
					client = slices.Delete(client, i, i+1)
				}
			case *koewire.TaskRemoved:
				client = slices.DeleteFunc(client, func(id string) bool { return slices.Contains(m.TaskIDs, id) })
			case *koewire.TaskReordered:
				client = slices.Clone(m.TaskIDs)
			}
		}
	}
	agree := func(what string) {
		t.Helper()
		apply()
		page, err := f.s.Page(sc, tasks.PageQuery{})
		if err != nil {
			t.Fatal(err)
		}
		var open []string
		for _, task := range page.Tasks {
			if task.Status != koewire.TaskStatusDone {
				open = append(open, task.ID)
			}
		}
		if !slices.Equal(client, open) {
			t.Errorf("%s: rebuilt from events %v, task.list %v", what, client, open)
		}
	}
	agree("created")

	ok, err := f.s.Reorder(sc, []string{c.ID, strings.ToUpper(a.ID), b.ID})
	if err != nil || !ok {
		t.Fatalf("reorder: %v %v", ok, err)
	}
	list := f.list(t, sc)
	if got := titles(list); got != "C,A,D,B" {
		t.Errorf("order %s, want C,A,D,B", got)
	}
	agree("reordered")
	// Opened again, it has the place it had.
	f.setStatus(t, d.ID, koewire.TaskStatusPending)
	agree("opened again")
	f.setStatus(t, d.ID, koewire.TaskStatusDone)

	// A subset keeps the other pending tasks where they are.
	if ok, _ := f.s.Reorder(sc, []string{b.ID, c.ID}); !ok {
		t.Fatal("subset not reordered")
	}
	if got := titles(f.list(t, sc)); got != "B,A,D,C" {
		t.Errorf("order %s, want B,A,D,C", got)
	}
	// The same order again changes nothing.
	f.pub.Take()
	if ok, _ := f.s.Reorder(sc, []string{b.ID, c.ID}); !ok || len(f.pub.Take()) != 0 {
		t.Error("same order: want true and no event")
	}
}

// An id that is not a pending task of the scope, or repeats, leaves
// the list as it is.
func TestReorderRejects(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	a, b := f.create(t, sc, "A"), f.create(t, sc, "B")
	done := f.create(t, sc, "Hecha")
	f.setStatus(t, done.ID, koewire.TaskStatusDone)
	elsewhere := f.create(t, newProject(), "Fuera")
	f.pub.Take()
	for name, order := range map[string][]string{
		"unknown":       {b.ID, a.ID, ids.UUID()},
		"done":          {b.ID, done.ID, a.ID},
		"repeated":      {b.ID, a.ID, b.ID},
		"another scope": {b.ID, a.ID, elsewhere.ID},
	} {
		ok, err := f.s.Reorder(sc, order)
		if err != nil || ok {
			t.Errorf("%s: %v %v, want false", name, ok, err)
		}
		if got := titles(f.list(t, sc)); got != "A,B,Hecha" {
			t.Errorf("%s: order %s", name, got)
		}
	}
	if evs := f.pub.Take(); len(evs) != 0 {
		t.Errorf("events %+v", evs)
	}
}

// update and delete find a task in any scope; an unknown id is not
// found.
func TestFindAcrossScopes(t *testing.T) {
	f := newFixture(t)
	p1, p2 := newProject(), newProject()
	f.create(t, p1, "Uno")
	two := f.create(t, p2, "Dos")
	three := f.create(t, p2, "Tres")

	sc, got, err := f.s.Update(nil, strings.ToUpper(two.ID), tasks.Change{Title: ptr("Dos bis")})
	if err != nil || sc != p2 || got.Title != "Dos bis" {
		t.Errorf("update without scope: %v %+v %v", sc, got, err)
	}
	// A scope given first, then every other.
	if sc, _, err := f.s.Update(&p1, two.ID, tasks.Change{Title: ptr("Dos ter")}); err != nil || sc != p2 {
		t.Errorf("update in the wrong scope: %v %v", sc, err)
	}
	if found, _, err := f.s.Get(nil, three.ID); err != nil || found != p2 {
		t.Errorf("get %v %v", found, err)
	}
	if _, _, err := f.s.Update(nil, ids.UUID(), tasks.Change{Title: ptr("x")}); !errors.Is(err, tasks.ErrNotFound) {
		t.Errorf("update of an unknown id: %v", err)
	}

	f.pub.Take()
	unknown := ids.UUID()
	sc, removed, err := f.s.Delete(nil, []string{unknown, three.ID})
	if err != nil || sc != p2 || !slices.Equal(removed, []string{three.ID}) {
		t.Errorf("delete without scope: %v %v %v", sc, removed, err)
	}
	evs := f.pub.Take()
	if len(evs) != 1 {
		t.Fatalf("events %+v", evs)
	}
	if rm, ok := evs[0].Frame.(*koewire.TaskRemoved); !ok || rm.ScopeID != p2.ID || !slices.Equal(rm.TaskIDs, []string{three.ID}) {
		t.Errorf("event %#v", evs[0].Frame)
	}
	if _, _, err := f.s.Delete(nil, []string{unknown}); !errors.Is(err, tasks.ErrNotFound) {
		t.Errorf("delete of an unknown id: %v", err)
	}
	// With a scope, only its tasks.
	if _, _, err := f.s.Delete(&p1, []string{two.ID}); !errors.Is(err, tasks.ErrNotFound) {
		t.Errorf("delete in another scope: %v", err)
	}
	if got := titles(f.list(t, p2)); got != "Dos ter" {
		t.Errorf("p2 %s", got)
	}
}

// The area filter, the view of an area, and the scope's areas.
func TestListFilters(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	f.create(t, sc, "W1", "web")
	f.create(t, sc, "G1")
	f.create(t, sc, "A1", "app")
	f.create(t, sc, "W2", "Web")
	f.create(t, sc, "G2")
	f.sessions = []koewire.Session{
		{ID: ids.UUID(), ProjectID: &sc.ID, TaskArea: ptr("APP")},
		{ID: ids.UUID(), ProjectID: &sc.ID, TaskArea: ptr("docs")},
		{ID: ids.UUID(), ProjectID: &sc.ID},
	}
	list := func(filter tasks.Filter) (string, []string) {
		t.Helper()
		l, areas, err := f.s.List(sc, filter)
		if err != nil {
			t.Fatal(err)
		}
		return titles(l), areas
	}
	if got, _ := list(tasks.Filter{Area: ptr("WEB")}); got != "W1,W2" {
		t.Errorf("area web: %s", got)
	}
	if got, _ := list(tasks.Filter{Area: ptr("")}); got != "G1,G2" {
		t.Errorf("blank area (general only): %s", got)
	}
	if got, _ := list(tasks.Filter{ViewArea: ptr("web")}); got != "W1,G1,W2,G2" {
		t.Errorf("view web: %s", got)
	}
	if got, _ := list(tasks.Filter{ViewArea: ptr(" ")}); got != "W1,G1,A1,W2,G2" {
		t.Errorf("view of no area: %s", got)
	}
	got, areas := list(tasks.Filter{})
	if got != "W1,G1,A1,W2,G2" {
		t.Errorf("all: %s", got)
	}
	if !slices.Equal(areas, []string{"app", "docs", "web"}) {
		t.Errorf("areas %q", areas)
	}
	if _, _, err := f.s.List(sc, tasks.Filter{Area: ptr("web"), ViewArea: ptr("web")}); !errors.Is(err, tasks.ErrBothFilters) {
		t.Errorf("both filters: %v", err)
	}
	// A scope without tasks lists nothing, and its sessions' areas.
	empty, areas, err := f.s.List(newProject(), tasks.Filter{})
	if err != nil || empty == nil || len(empty) != 0 || len(areas) != 0 {
		t.Errorf("empty scope %v %v %v", empty, areas, err)
	}
}

// After a restart the lists are there, in the same order and with
// the same fields; an unknown scope (a project the engine does not have)
// keeps its tasks too.
func TestRestart(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	loose := tasks.SessionScope(ids.UUID())
	f.create(t, sc, "A", "web")
	b := f.create(t, sc, "B")
	c := f.create(t, sc, "C")
	f.create(t, loose, "Suelta")
	f.s.Update(nil, b.ID, tasks.Change{Status: ptr(koewire.TaskStatusVerified), Notes: ptr("n"), Resolution: ptr("r"), Priority: ptr(koewire.TaskPriorityHigh)})
	f.s.Reorder(sc, []string{c.ID, f.list(t, sc)[0].ID})
	before, beforeLoose := f.list(t, sc), f.list(t, loose)

	f.reopen(t)
	if after := f.list(t, sc); !reflect.DeepEqual(after, before) {
		t.Errorf("after restart\n%+v\nwant\n%+v", after, before)
	}
	if after := f.list(t, loose); !reflect.DeepEqual(after, beforeLoose) {
		t.Errorf("loose session after restart %+v", after)
	}
	if found, _, err := f.s.Get(nil, b.ID); err != nil || found != sc {
		t.Errorf("find after restart: %v %v", found, err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "session-"+loose.ID+".json")); err != nil {
		t.Errorf("loose session's file: %v", err)
	}
}

// An unreadable file is moved aside as *.corrupt-*.json and never written
// over; the scope starts empty, and the file set aside is not a scope.
func TestUnreadableFileSetAside(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	path := filepath.Join(f.dir, sc.ID+".json")
	garbage := []byte("{not json")
	if err := os.WriteFile(path, garbage, 0o600); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	if l := f.list(t, sc); len(l) != 0 {
		t.Errorf("list %+v", l)
	}
	aside, _ := filepath.Glob(filepath.Join(f.dir, sc.ID+".corrupt-*.json"))
	if len(aside) != 1 {
		t.Fatalf("set aside: %v", aside)
	}
	f.create(t, sc, "Nueva")
	if data, err := os.ReadFile(aside[0]); err != nil || string(data) != string(garbage) {
		t.Errorf("the file set aside changed: %q %v", data, err)
	}
	f.reopen(t)
	if got := titles(f.list(t, sc)); got != "Nueva" {
		t.Errorf("after restart %s", got)
	}
	for _, s := range f.s.Scopes() {
		if s != sc {
			t.Errorf("unexpected scope %v", s)
		}
	}
}

// NotesEdits and ResolutionEdits change part of the stored text, in order,
// and save it as a whole text would be (trimmed, published); a refused one
// changes nothing of the task, the other fields given with it included.
func TestNotesAndResolutionEdits(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	task := f.create(t, sc, "Tarea")
	_, _, err := f.s.Update(nil, task.ID, tasks.Change{Notes: ptr("Uno.\nDos.\nTres."), Resolution: ptr("Hecho en a.")})
	if err != nil {
		t.Fatal(err)
	}
	f.pub.Take()
	_, got, err := f.s.Update(nil, strings.ToUpper(task.ID), tasks.Change{
		NotesEdits:      []textedit.Edit{{Old: "Dos.", New: "Dos y medio."}, {Old: ".", New: ";", ReplaceAll: true}},
		ResolutionEdits: []textedit.Edit{{Old: "a.", New: "a; probado.  \n"}},
	})
	if err != nil || *got.Notes != "Uno;\nDos y medio;\nTres;" || *got.Resolution != "Hecho en a; probado." {
		t.Fatalf("edits: %+v %v", got, err)
	}
	if evs := f.pub.Take(); len(evs) != 1 {
		t.Fatalf("events: %+v", evs)
	}

	before := f.list(t, sc)
	refused := []struct {
		ch   tasks.Change
		want error
	}{
		{tasks.Change{Title: ptr("Otra"), NotesEdits: []textedit.Edit{{Old: "Cuatro", New: "4"}}}, textedit.ErrNotFound},
		{tasks.Change{NotesEdits: []textedit.Edit{{Old: "Uno", New: "1"}}, ResolutionEdits: []textedit.Edit{{Old: "", New: "x"}}}, textedit.ErrEmptyOld},
		{tasks.Change{Notes: ptr("x"), NotesEdits: []textedit.Edit{{Old: "Uno", New: "1"}}}, textedit.ErrWholeAndEdits},
		{tasks.Change{NotesEdits: []textedit.Edit{{Old: ";", New: "."}}}, textedit.ErrNotUnique},
		{tasks.Change{NotesEdits: []textedit.Edit{{Old: "Uno", New: strings.Repeat("x", tasks.MaxEditedText)}}}, textedit.ErrTooLarge},
	}
	for _, c := range refused {
		if _, _, err := f.s.Update(nil, task.ID, c.ch); !errors.Is(err, c.want) {
			t.Errorf("%+v: err = %v, want %v", c.ch, err, c.want)
		}
	}
	if after := f.list(t, sc); !reflect.DeepEqual(before, after) || len(f.pub.Take()) != 0 {
		t.Fatalf("a refused edit changed the task: %+v", after)
	}
	// A task without notes has nothing to edit.
	other := f.create(t, newProject(), "Sin notas")
	if _, _, err := f.s.Update(nil, other.ID, tasks.Change{NotesEdits: []textedit.Edit{{Old: "a", New: "b"}}}); !errors.Is(err, textedit.ErrNotFound) {
		t.Fatalf("no notes: %v", err)
	}
}
