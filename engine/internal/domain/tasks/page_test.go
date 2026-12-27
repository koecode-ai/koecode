// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tasks_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/wire/koewire"
)

// pages reads the whole list page by page, as a client does, keeping the
// first copy of a task given twice; between runs change after each page.
func pages(t *testing.T, s *tasks.Store, sc tasks.Scope, q tasks.PageQuery, between func(page int)) []koewire.Task {
	t.Helper()
	var out []koewire.Task
	for n := 1; ; n++ {
		page, err := s.Page(sc, q)
		if err != nil {
			t.Fatalf("page %d: %v", n, err)
		}
		for _, task := range page.Tasks {
			if !slices.ContainsFunc(out, func(o koewire.Task) bool { return o.ID == task.ID }) {
				out = append(out, task)
			}
		}
		if page.Cursor == "" {
			return out
		}
		if n > 100 {
			t.Fatal("the pages do not end")
		}
		q.Cursor = page.Cursor
		if between != nil {
			between(n)
		}
	}
}

// The pages of a list have every task once: the open ones in the scope's
// order, then the finished ones, the last finished first.
func TestPages(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	var made []koewire.Task
	for i := range 11 {
		made = append(made, f.create(t, sc, fmt.Sprint(i)))
	}
	for _, i := range []int{8, 1, 5, 3} {
		f.setStatus(t, made[i].ID, koewire.TaskStatusDone)
	}
	f.setStatus(t, made[4].ID, koewire.TaskStatusInProgress)
	const want = "0,2,4,6,7,9,10,3,5,1,8"
	for _, limit := range []int{0, 1, 3, 7, 8, 11, 1000} {
		if got := titles(pages(t, f.s, sc, tasks.PageQuery{Limit: limit}, nil)); got != want {
			t.Errorf("limit %d: %s, want %s", limit, got, want)
		}
	}
	page, err := f.s.Page(sc, tasks.PageQuery{Filter: tasks.Filter{Status: ptr(koewire.TaskStatusDone)}, Limit: 2})
	if err != nil || titles(page.Tasks) != "3,5" || page.Cursor == "" {
		t.Errorf("done: %s %q %v", titles(page.Tasks), page.Cursor, err)
	}
	for _, cursor := range []string{"x", "open:1", "open:-1:a", "finished:x:y", "later:1:a"} {
		if _, err := f.s.Page(sc, tasks.PageQuery{Cursor: cursor}); !errors.Is(err, tasks.ErrBadCursor) {
			t.Errorf("cursor %q: %v", cursor, err)
		}
	}
}

// A list that changes between two pages still gives every task that was
// there all along.
func TestPagesOfAListThatChanges(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	var made []koewire.Task
	for i := range 12 {
		made = append(made, f.create(t, sc, fmt.Sprint(i)))
	}
	for _, i := range []int{0, 1, 2} {
		f.setStatus(t, made[i].ID, koewire.TaskStatusDone)
	}
	got := pages(t, f.s, sc, tasks.PageQuery{Limit: 2}, func(page int) {
		switch page {
		case 1: // Given already, it goes behind one that is not.
			if ok, err := f.s.Reorder(sc, []string{made[11].ID, made[3].ID}); !ok || err != nil {
				t.Fatal(ok, err)
			}
		case 2:
			if _, _, err := f.s.Delete(nil, []string{made[4].ID}); err != nil {
				t.Fatal(err)
			}
		case 3:
			f.setStatus(t, made[5].ID, koewire.TaskStatusDone)
		}
	})
	for i, task := range made {
		if i != 4 && !slices.ContainsFunc(got, func(o koewire.Task) bool { return o.ID == task.ID }) {
			t.Errorf("task %d is in no page", i)
		}
	}
}

// Whatever the tasks have, a page fits in its budget and leaves the long
// texts out, saying they are there; Get gives them.
func TestPageFitsItsBudget(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	long := strings.Repeat("á\"\n", 4000)
	for i := range 60 {
		task, err := f.s.Create(sc, tasks.NewTask{Title: fmt.Sprint(i, strings.Repeat("<", 300)), Notes: &long})
		if err != nil {
			t.Fatal(err)
		}
		if i%2 == 0 {
			if _, _, err := f.s.Update(nil, task.ID, tasks.Change{Status: ptr(koewire.TaskStatusDone), Resolution: &long}); err != nil {
				t.Fatal(err)
			}
		}
	}
	const budget = 32 << 10
	q := tasks.PageQuery{Budget: budget}
	seen := 0
	for {
		page, err := f.s.Page(sc, q)
		if err != nil {
			t.Fatal(err)
		}
		res := koewire.RPCTaskList.NewResult("1", &koewire.TaskListResult{Tasks: page.Tasks, Areas: page.Areas, Finished: page.Finished})
		for name, encode := range map[string]func(koewire.Frame) ([]byte, error){"msgpack": koewire.Encode, "json": koewire.EncodeJSON} {
			if data, err := encode(koewire.Frame{Msg: res}); err != nil || len(data) > budget {
				t.Fatalf("a page of %d tasks takes %d bytes of %s, over %d (%v)", len(page.Tasks), len(data), name, budget, err)
			}
		}
		for _, task := range page.Tasks {
			done := task.Status == koewire.TaskStatusDone
			if task.Notes != nil || task.Resolution != nil || task.HasNotes == nil || !*task.HasNotes || (task.ResolutionExcerpt != nil) != done {
				t.Fatalf("summary %+v", task)
			}
			if done && (utf8.RuneCountInString(*task.ResolutionExcerpt) != 280 || !strings.HasPrefix(long, *task.ResolutionExcerpt)) {
				t.Fatalf("excerpt %q", *task.ResolutionExcerpt)
			}
		}
		seen += len(page.Tasks)
		if page.Cursor == "" {
			break
		}
		q.Cursor = page.Cursor
	}
	if seen != 60 {
		t.Errorf("%d tasks in the pages, want 60", seen)
	}
	stored := f.list(t, sc)[0]
	where, whole, err := f.s.Get(nil, strings.ToUpper(stored.ID))
	if err != nil || where != sc || *whole.Notes != strings.TrimSpace(long) || *whole.Resolution != strings.TrimSpace(long) || whole.HasNotes != nil {
		t.Errorf("get: %v %v", where, err)
	}
	// Reading leaves the stored list as it was.
	if after := f.list(t, sc)[0]; after.Notes == nil || after.HasNotes != nil || after.ResolutionExcerpt != nil {
		t.Errorf("the stored task changed: %+v", after)
	}
}

// How many finished tasks each area has goes with every page and with the
// events that may change it, whatever a reader has loaded.
func TestFinishedCounts(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	web, general := f.create(t, sc, "W", "Web"), f.create(t, sc, "G")
	f.create(t, sc, "Open", "Web")
	counts := func(list []koewire.TaskAreaCount) string {
		var out []string
		for _, c := range list {
			area := "-"
			if c.Area != nil {
				area = *c.Area
			}
			out = append(out, fmt.Sprint(area, "=", c.Count))
		}
		return strings.Join(out, " ")
	}
	last := func() string {
		evs := f.pub.Take()
		for i := len(evs) - 1; i >= 0; i-- {
			switch m := evs[i].Frame.(type) {
			case *koewire.TaskUpsert:
				return counts(m.Finished)
			case *koewire.TaskRemoved:
				return counts(m.Finished)
			}
		}
		return "no event"
	}
	f.setStatus(t, web.ID, koewire.TaskStatusDone)
	f.setStatus(t, general.ID, koewire.TaskStatusDone)
	if got := last(); got != "-=1 Web=1" {
		t.Errorf("both done: %s", got)
	}
	page, err := f.s.Page(sc, tasks.PageQuery{Limit: 1, Filter: tasks.Filter{Area: ptr("web")}})
	if err != nil || counts(page.Finished) != "-=1 Web=1" {
		t.Errorf("page: %s %v", counts(page.Finished), err)
	}
	f.setStatus(t, web.ID, koewire.TaskStatusPending)
	if got := last(); got != "-=1" {
		t.Errorf("one open again: %s", got)
	}
	if _, _, err := f.s.Delete(nil, []string{general.ID}); err != nil {
		t.Fatal(err)
	}
	if got := last(); got != "" {
		t.Errorf("the other deleted: %s", got)
	}
}

// A task takes no more text than a frame: one written past it is refused,
// and one stored before the limit can still change, but not grow.
func TestTaskTextLimit(t *testing.T) {
	f := newFixture(t)
	sc := newProject()
	task := f.create(t, sc, "Tarea")
	if _, _, err := f.s.Update(nil, task.ID, tasks.Change{Notes: ptr(strings.Repeat("n", tasks.MaxTaskText/2)), Resolution: ptr(strings.Repeat("r", tasks.MaxTaskText/2))}); !errors.Is(err, tasks.ErrTooLong) {
		t.Fatalf("too long: %v", err)
	}
	old := f.create(t, sc, "Antigua")
	huge := strings.Repeat("n", tasks.MaxTaskText+10)
	old.Notes = &huge
	if _, err := f.s.ReplaceList(sc, []koewire.Task{old}); err != nil {
		t.Fatal(err)
	}
	f.pub.Take()
	if _, got, err := f.s.Update(nil, old.ID, tasks.Change{Status: ptr(koewire.TaskStatusDone)}); err != nil || got.Notes != nil || !*got.HasNotes {
		t.Errorf("status of an old one: %v", err)
	}
	if m := f.pub.Take()[0].Frame.(*koewire.TaskUpsert); m.Task.Notes != nil || m.Task.HasNotes == nil {
		t.Error("the event of an old one has its notes whole")
	}
	if _, _, err := f.s.Update(nil, old.ID, tasks.Change{Notes: ptr(huge + "n")}); !errors.Is(err, tasks.ErrTooLong) {
		t.Errorf("an old one that grows: %v", err)
	}
	if _, whole, err := f.s.Get(nil, old.ID); err != nil || *whole.Notes != huge {
		t.Errorf("an old one lost its notes: %v", err)
	}
}
