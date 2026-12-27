// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/busrec"
	"koecode.ai/engine/internal/wire/koewire"
)

// recorder keeps what the stores publish.
type recorder struct{ busrec.Recorder }

// projectFrames are the frames published to project's topic, the one a
// client that observes the project gets.
func (r *recorder) projectFrames(project string) []koewire.Message {
	var out []koewire.Message
	for _, ev := range r.All() {
		if ev.Topic.Kind == session.TopicProject && strings.EqualFold(ev.Topic.ProjectID, project) {
			out = append(out, ev.Frame)
		}
	}
	return out
}

// fakeSessions are the engine's sessions and projects for the tools.
type fakeSessions struct {
	sessions []koewire.Session
	projects []koewire.Project
}

func (f *fakeSessions) Session(id string) (koewire.Session, bool) {
	for _, s := range f.sessions {
		if strings.EqualFold(s.ID, id) {
			return s, true
		}
	}
	return koewire.Session{}, false
}

func (f *fakeSessions) Project(id string) (koewire.Project, bool) {
	for _, p := range f.projects {
		if strings.EqualFold(p.ID, id) {
			return p, true
		}
	}
	return koewire.Project{}, false
}

func (f *fakeSessions) Projects() []koewire.Project { return f.projects }

func (f *fakeSessions) Sessions() []koewire.Session { return f.sessions }

func (f *fakeSessions) SessionWaits() ([]koewire.Session, map[string]time.Time) {
	return f.sessions, nil
}

const (
	projShop = "0a4f9a8e-0000-4000-8000-000000000001"
	projDocs = "0a4f9a8e-0000-4000-8000-000000000002"
	sesWeb   = "5e550000-0000-4000-8000-0000000000a1"
	sesAPI   = "5e550000-0000-4000-8000-0000000000a2"
	sesLoose = "5e550000-0000-4000-8000-0000000000a3"
)

func newTaskTools(t *testing.T) (*Tools, *tasks.Store) {
	tl, store, _ := newTaskToolsRec(t)
	return tl, store
}

func newTaskToolsRec(t *testing.T) (*Tools, *tasks.Store, *recorder) {
	t.Helper()
	area := func(s string) *string { return &s }
	shop := projShop
	fs := &fakeSessions{
		sessions: []koewire.Session{
			{ID: sesWeb, ProjectID: &shop, TaskArea: area("Web")},
			{ID: sesAPI, ProjectID: &shop, TaskArea: area("api")},
			{ID: sesLoose},
		},
		projects: []koewire.Project{{ID: projShop, Name: "Shop"}, {ID: projDocs, Name: "Shop docs"}},
	}
	rec := &recorder{}
	store, err := tasks.Open(tasks.Config{Dir: t.TempDir(), Publisher: rec, Sessions: func() []koewire.Session { return fs.sessions }})
	if err != nil {
		t.Fatal(err)
	}
	return New(Deps{Sessions: fs, Tasks: store}), store, rec
}

func resultText(t *testing.T, r *koewire.McpCallResult) (string, bool) {
	t.Helper()
	if r == nil || len(r.Content) != 1 || r.Content[0].Text == nil {
		t.Fatalf("result = %+v", r)
	}
	return *r.Content[0].Text, r.IsError != nil && *r.IsError
}

// TestCreateTask: each session's task goes to its own project and area, `area`
// and `project` change them, and the errors.
func TestCreateTask(t *testing.T) {
	tl, store := newTaskTools(t)
	run := func(session string, args Args) (string, bool) {
		t.Helper()
		return resultText(t, tl.Run(Call{Session: session}, "create_task", args))
	}
	only := func(sc tasks.Scope) koewire.Task {
		t.Helper()
		list, _, err := store.List(sc, tasks.Filter{})
		if err != nil || len(list) == 0 {
			t.Fatalf("list %v: %v %v", sc, list, err)
		}
		return list[len(list)-1]
	}

	text, isErr := run(sesWeb, Args{"title": "Fix the cart", "priority": "high", "notes": "It loses items"})
	task := only(tasks.ProjectScope(projShop))
	if isErr || text != "Task created in project 'Shop', area 'Web': Fix the cart (id: "+task.ID+")" {
		t.Fatalf("web: %q %v", text, isErr)
	}
	if task.Area == nil || *task.Area != "Web" || task.Priority != koewire.TaskPriorityHigh || task.Notes == nil || *task.Notes != "It loses items" {
		t.Fatalf("web task = %+v", task)
	}
	text, _ = run(sesAPI, Args{"title": "Rate limit"})
	if task := only(tasks.ProjectScope(projShop)); !strings.HasPrefix(text, "Task created in project 'Shop', area 'api': ") || *task.Area != "api" {
		t.Fatalf("api: %q %+v", text, task)
	}
	// Another area, spelled as the project already has it.
	text, _ = run(sesAPI, Args{"title": "Banner", "area": "WEB", "priority": "urgent"})
	if task := only(tasks.ProjectScope(projShop)); *task.Area != "Web" || task.Priority != koewire.TaskPriorityNone || !strings.Contains(text, "area 'Web'") {
		t.Fatalf("explicit area: %q %+v", text, task)
	}
	// Another project: the caller's area does not go with it.
	text, _ = run(sesWeb, Args{"title": "Write the guide", "project": "shop DOCS"})
	if task := only(tasks.ProjectScope(projDocs)); task.Area != nil || !strings.HasPrefix(text, "Task created in project 'Shop docs': ") {
		t.Fatalf("other project: %q %+v", text, task)
	}
	// A session without a project: its own list, no place.
	text, _ = run(sesLoose, Args{"title": "Loose end"})
	if task := only(tasks.SessionScope(sesLoose)); text != "Task created: Loose end (id: "+task.ID+")" {
		t.Fatalf("loose: %q", text)
	}

	for _, c := range []struct {
		session string
		args    Args
		want    string
	}{
		{sesWeb, Args{"title": ""}, "Missing required parameter: title"},
		{sesWeb, Args{"title": "x", "project": "nope"}, "Failed to create task: project not found: nope"},
		{"5e550000-0000-4000-8000-0000000000ff", Args{"title": "x"}, "Failed to create task: session not found"},
		{sesWeb, Args{"title": "   "}, "Failed to create task: failed to create task"},
	} {
		if text, isErr := run(c.session, c.args); !isErr || text != c.want {
			t.Errorf("%v: %q %v, want %q", c.args, text, isErr, c.want)
		}
	}
}

// listedTasks decodes list_tasks' JSON.
func listedTasks(t *testing.T, r *koewire.McpCallResult) []map[string]any {
	t.Helper()
	text, isErr := resultText(t, r)
	if isErr {
		t.Fatalf("list_tasks: %q", text)
	}
	if text == "No tasks found." {
		return nil
	}
	var out []map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("list_tasks %q: %v", text, err)
	}
	return out
}

func titles(list []map[string]any) []string {
	var out []string
	for _, m := range list {
		out = append(out, m["title"].(string))
	}
	return out
}

// TestListTasks: by default the session's area and the general tasks; `area`,
// `all` and another project widen or change it.
func TestListTasks(t *testing.T) {
	tl, store, rec := newTaskToolsRec(t)
	run := func(session string, args Args) *koewire.McpCallResult {
		t.Helper()
		return tl.Run(Call{Session: session}, "list_tasks", args)
	}
	if text, isErr := resultText(t, run(sesWeb, Args{})); isErr || text != "No tasks found." {
		t.Fatalf("empty: %q %v", text, isErr)
	}
	for _, c := range []struct {
		session string
		args    Args
	}{
		{sesWeb, Args{"title": "Cart", "priority": "high", "notes": "n"}},
		{sesAPI, Args{"title": "Rate limit", "priority": "medium"}},
		{sesWeb, Args{"title": "General", "area": ""}},
		{sesWeb, Args{"title": "Guide", "project": "Shop docs"}},
	} {
		if text, isErr := resultText(t, tl.Run(Call{Session: c.session}, "create_task", c.args)); isErr {
			t.Fatalf("create %v: %q", c.args, text)
		}
	}
	// The event of each task reached the project's topic.
	var upserts []string
	for _, f := range rec.projectFrames(projShop) {
		if u, ok := f.(*koewire.TaskUpsert); ok {
			upserts = append(upserts, u.Task.Title)
		}
	}
	if !slices.Equal(upserts, []string{"Cart", "Rate limit", "General"}) {
		t.Fatalf("task.upsert of Shop: %v", upserts)
	}

	list := listedTasks(t, run(sesWeb, Args{}))
	if !slices.Equal(titles(list), []string{"Cart", "General"}) {
		t.Fatalf("web's view: %v", titles(list))
	}
	cart := list[0]
	if cart["status"] != "pending" || cart["priority"] != "P1" || cart["area"] != "Web" || cart["has_notes"] != true || cart["notes"] != nil || cart["id"] == "" {
		t.Fatalf("cart = %v", cart)
	}
	if _, ok := list[1]["area"]; ok || list[1]["priority"] != "" {
		t.Fatalf("general = %v", list[1])
	}
	for _, c := range []struct {
		session string
		args    Args
		want    []string
	}{
		{sesAPI, Args{}, []string{"Rate limit", "General"}},
		{sesWeb, Args{"all": true}, []string{"Cart", "Rate limit", "General"}},
		{sesWeb, Args{"area": "API"}, []string{"Rate limit"}},
		{sesWeb, Args{"area": ""}, []string{"General"}},
		{sesWeb, Args{"project": "shop docs"}, []string{"Guide"}},
		// Its own project, named: still its view.
		{sesWeb, Args{"project": projShop}, []string{"Cart", "General"}},
		{sesWeb, Args{"all": true, "status": "done"}, nil},
		{sesWeb, Args{"all": true, "status": "bogus"}, []string{"Cart", "Rate limit", "General"}},
	} {
		if got := titles(listedTasks(t, run(c.session, c.args))); !slices.Equal(got, c.want) {
			t.Errorf("%s %v: %v, want %v", c.session, c.args, got, c.want)
		}
	}
	tasksOf, _, _ := store.List(tasks.ProjectScope(projShop), tasks.Filter{})
	if _, _, err := store.Update(nil, tasksOf[1].ID, tasks.Change{Status: ptrTo(koewire.TaskStatusDone)}); err != nil {
		t.Fatal(err)
	}
	if got := titles(listedTasks(t, run(sesWeb, Args{"all": true, "status": "done"}))); !slices.Equal(got, []string{"Rate limit"}) {
		t.Errorf("status done: %v", got)
	}
	for _, c := range []struct {
		session string
		args    Args
		want    string
	}{
		{sesWeb, Args{"project": "nope"}, "Failed to list tasks: project not found: nope"},
		{"5e550000-0000-4000-8000-0000000000ff", Args{}, "Failed to list tasks: session not found"},
	} {
		if text, isErr := resultText(t, run(c.session, c.args)); !isErr || text != c.want {
			t.Errorf("%v: %q %v, want %q", c.args, text, isErr, c.want)
		}
	}
}

// A list longer than a page, with more text than a frame takes, comes in
// pages an agent follows with their cursor; a task's id gives it whole.
func TestListTasksPages(t *testing.T) {
	tl, store, _ := newTaskToolsRec(t)
	long := strings.Repeat("«requisito» ", 1500)
	want := map[string]bool{}
	for i := range 120 {
		task, err := store.Create(tasks.ProjectScope(projShop), tasks.NewTask{Title: fmt.Sprintf("Tarea %d", i), Notes: &long})
		if err != nil {
			t.Fatal(err)
		}
		want[task.ID] = true
	}
	args := Args{"all": true}
	got := map[string]bool{}
	for pages := 1; ; pages++ {
		text, isErr := resultText(t, tl.Run(Call{Session: sesWeb, Budget: koewire.MaxFrameBytes}, "list_tasks", args))
		list, more, _ := strings.Cut(text, "\n\nThere are more tasks")
		if isErr || len(text) > 64<<10 {
			t.Fatalf("page %d: %d bytes, error %v", pages, len(text), isErr)
		}
		var items []map[string]any
		if err := json.Unmarshal([]byte(list), &items); err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			got[item["id"].(string)] = true
		}
		if more == "" {
			if pages != 3 {
				t.Errorf("%d pages, want 3", pages)
			}
			break
		}
		_, cursor, _ := strings.Cut(more, "`cursor` \"")
		args["cursor"] = strings.TrimSuffix(cursor, "\".")
	}
	if !maps.Equal(got, want) {
		t.Errorf("%d tasks listed, want %d", len(got), len(want))
	}

	for id := range want {
		text, isErr := resultText(t, tl.Run(Call{Session: sesLoose}, "list_tasks", Args{"task_id": id}))
		var item map[string]any
		if err := json.Unmarshal([]byte(text), &item); isErr || err != nil || item["id"] != id || item["notes"] != strings.TrimSpace(long) {
			t.Fatalf("whole task: %.100q %v %v", text, isErr, err)
		}
		break
	}
	for id, want := range map[string]string{
		"nope":                                 "Failed to list tasks: invalid task_id",
		"0a4f9a8e-0000-4000-8000-0000000000ee": "Failed to list tasks: task 0a4f9a8e-0000-4000-8000-0000000000ee not found in any project",
	} {
		if text, isErr := resultText(t, tl.Run(Call{Session: sesWeb}, "list_tasks", Args{"task_id": id})); !isErr || text != want {
			t.Errorf("%s: %q %v", id, text, isErr)
		}
	}
}

func ptrTo[T any](v T) *T { return &v }

// TestUpdateAndDeleteTask: the task is found wherever it is, a resolution
// marks it done, and an unknown id is an error.
func TestUpdateAndDeleteTask(t *testing.T) {
	tl, store, rec := newTaskToolsRec(t)
	run := func(session, tool string, args Args) (string, bool) {
		t.Helper()
		return resultText(t, tl.Run(Call{Session: session}, tool, args))
	}
	get := func(id string) koewire.Task {
		t.Helper()
		_, task, err := store.Get(nil, id)
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	if _, isErr := run(sesWeb, "create_task", Args{"title": "Cart"}); isErr {
		t.Fatal("create")
	}
	if _, isErr := run(sesWeb, "create_task", Args{"title": "Guide", "project": "Shop docs"}); isErr {
		t.Fatal("create")
	}
	shop, _, _ := store.List(tasks.ProjectScope(projShop), tasks.Filter{})
	docs, _, _ := store.List(tasks.ProjectScope(projDocs), tasks.Filter{})
	cart, guide := shop[0].ID, docs[0].ID

	// A resolution without status: done.
	upper := strings.ToUpper(cart)
	if text, isErr := run(sesWeb, "update_task", Args{"task_id": upper, "resolution": "Fixed; run the cart test",
		"priority": "medium", "title": "Cart fixed", "area": "API"}); isErr || text != "Task updated: "+upper {
		t.Fatalf("update: %q %v", text, isErr)
	}
	task := get(cart)
	if task.Status != koewire.TaskStatusDone || task.CompletedAt == nil || task.Priority != koewire.TaskPriorityMedium ||
		task.Title != "Cart fixed" || task.Area == nil || *task.Area != "api" || task.Resolution == nil {
		t.Fatalf("updated: %+v", task)
	}
	var last *koewire.TaskUpsert
	for _, f := range rec.projectFrames(projShop) {
		if u, ok := f.(*koewire.TaskUpsert); ok {
			last = u
		}
	}
	if last == nil || last.Task.ID != cart || last.Task.Status != koewire.TaskStatusDone {
		t.Fatalf("no task.upsert of the update: %+v", last)
	}
	// A finished task stays done, also with the status of before; an explicit
	// status wins; an unknown one is ignored; a blank title is ignored.
	run(sesWeb, "update_task", Args{"task_id": cart, "status": "verified"})
	run(sesWeb, "update_task", Args{"task_id": cart, "resolution": "More context"})
	if task := get(cart); task.Status != koewire.TaskStatusDone || *task.Resolution != "More context" {
		t.Fatalf("finished: %+v", task)
	}
	run(sesWeb, "update_task", Args{"task_id": cart, "resolution": "Again", "status": "pending"})
	if task := get(cart); task.Status != koewire.TaskStatusPending || task.CompletedAt != nil {
		t.Fatalf("explicit status: %+v", task)
	}
	run(sesWeb, "update_task", Args{"task_id": cart, "status": "later", "title": "  ", "notes": ""})
	if task := get(cart); task.Status != koewire.TaskStatusPending || task.Title != "Cart fixed" || task.Notes != nil {
		t.Fatalf("ignored values: %+v", task)
	}
	// A task of another project, without naming it.
	if text, isErr := run(sesWeb, "update_task", Args{"task_id": guide, "status": "in_progress"}); isErr || get(guide).Status != koewire.TaskStatusInProgress {
		t.Fatalf("other project: %q %v", text, isErr)
	}

	unknown := "0a4f9a8e-0000-4000-8000-0000000000ee"
	for _, c := range []struct {
		tool string
		args Args
		want string
	}{
		{"update_task", Args{"task_id": unknown, "status": "done"}, "Failed to update task: task " + unknown + " not found in any project"},
		{"update_task", Args{"task_id": "nope"}, "Failed to update task: missing or invalid task_id"},
		{"update_task", Args{"task_id": ""}, "Missing required parameter: task_id"},
		{"delete_task", Args{"task_id": unknown}, "Failed to delete task: task " + unknown + " not found in any project"},
		{"delete_task", Args{"task_id": "nope"}, "Failed to delete task: missing or invalid task_id"},
		{"delete_task", Args{"task_id": ""}, "Missing required parameter: task_id"},
	} {
		if text, isErr := run(sesWeb, c.tool, c.args); !isErr || text != c.want {
			t.Errorf("%s %v: %q %v, want %q", c.tool, c.args, text, isErr, c.want)
		}
	}

	if text, isErr := run(sesAPI, "delete_task", Args{"task_id": guide}); isErr || text != "Task deleted: "+guide {
		t.Fatalf("delete: %q %v", text, isErr)
	}
	if _, _, err := store.Get(nil, guide); err == nil {
		t.Fatal("the task is still there")
	}
	frames := rec.projectFrames(projDocs)
	if rm, ok := frames[len(frames)-1].(*koewire.TaskRemoved); !ok || !slices.Equal(rm.TaskIDs, []string{guide}) {
		t.Fatalf("no task.removed: %+v", frames[len(frames)-1])
	}
}

// update_task's `edits` change part of the notes or the resolution, on the
// stored text, in order; a refused call changes nothing of the task. An
// edited resolution finishes the task as a whole one does.
func TestUpdateTaskEdits(t *testing.T) {
	tl, store, _ := newTaskToolsRec(t)
	run := func(args Args) (string, bool) {
		t.Helper()
		return resultText(t, tl.Run(Call{Session: sesWeb}, "update_task", args))
	}
	if _, isErr := resultText(t, tl.Run(Call{Session: sesWeb}, "create_task", Args{"title": "Cart", "notes": "1. Add items.\n2. Pay.\n3. Pay again."})); isErr {
		t.Fatal("create")
	}
	shop, _, _ := store.List(tasks.ProjectScope(projShop), tasks.Filter{})
	id := shop[0].ID
	get := func() koewire.Task {
		t.Helper()
		list, _, _ := store.List(tasks.ProjectScope(projShop), tasks.Filter{})
		return list[0]
	}
	if _, isErr := run(Args{"task_id": id, "status": "in_progress", "resolution": "Done in cart.go"}); isErr {
		t.Fatal("resolution")
	}
	before := get()

	for _, c := range []struct {
		args Args
		want string
	}{
		{Args{"edits": []any{map[string]any{"field": "notes", "old_string": "Pay", "new_string": "Checkout"}}},
			"Failed to update task: old_string is not unique: it appears 2 times; include more of the text around it so it matches once, or pass replace_all to replace every occurrence"},
		{Args{"title": "Renamed", "edits": []any{map[string]any{"field": "notes", "old_string": "1.", "new_string": "One."}, map[string]any{"field": "resolution", "old_string": "main.go", "new_string": "x"}}},
			"Failed to update task: old_string was not found in the current text: read it again and copy the text to replace exactly, with its spaces and line breaks"},
		{Args{"edits": []any{map[string]any{"old_string": "Pay.", "new_string": "x"}}},
			"Failed to update task: edit 1: `field` must be \"notes\" or \"resolution\""},
		{Args{"notes": "all", "edits": []any{map[string]any{"field": "notes", "old_string": "Pay.", "new_string": "x"}}},
			"Failed to update task: pass `notes` whole or change it with `edits`, not both"},
		{Args{"edits": []any{map[string]any{"field": "notes", "old_string": "", "new_string": "x"}}},
			"Failed to update task: old_string is empty: pass the exact text to replace"},
	} {
		c.args["task_id"] = id
		if text, isErr := run(c.args); !isErr || text != c.want {
			t.Errorf("%v: %q (error %v), want %q", c.args["edits"], text, isErr, c.want)
		}
	}
	if after := get(); !reflect.DeepEqual(before, after) {
		t.Fatalf("a refused call changed the task: %+v", after)
	}

	// Both fields at once; replace_all; the edited resolution finishes it.
	if text, isErr := run(Args{"task_id": id, "edits": []any{
		map[string]any{"field": "notes", "old_string": "2. Pay.\n3. Pay again.", "new_string": "2. Pay."},
		map[string]any{"field": "notes", "old_string": ".", "new_string": ")", "replace_all": true},
		map[string]any{"field": "resolution", "old_string": "cart.go", "new_string": "cart.go; run the cart test"},
	}}); isErr {
		t.Fatalf("edits: %s", text)
	}
	task := get()
	if *task.Notes != "1) Add items)\n2) Pay)" || *task.Resolution != "Done in cart.go; run the cart test" || task.Status != koewire.TaskStatusDone {
		t.Fatalf("edited: %+v", task)
	}
	// Notes edited alone keep the status.
	if _, isErr := run(Args{"task_id": id, "status": "in_progress"}); isErr {
		t.Fatal("status")
	}
	if _, isErr := run(Args{"task_id": id, "edits": []any{map[string]any{"field": "notes", "old_string": "Add items)", "new_string": "Add items)\n1b) Apply a coupon)"}}}); isErr || get().Status != koewire.TaskStatusInProgress {
		t.Fatalf("notes only: %+v", get())
	}
}
