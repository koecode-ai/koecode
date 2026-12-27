// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// The project tasks over KoeWire; what each call does is
// tested in internal/domain/tasks.

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

const taskProject = "cccccccc-0000-4000-8000-000000000003"

// A task one client creates reaches every client.
func TestKoeWireTasks(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), false)

	area := "Web"
	// a's event may come before the result.
	res, before := a.CallKeep(koewire.MethodTaskCreate, &koewire.TaskCreateParams{Scope: koewire.TaskScopeProject, ScopeID: strings.ToUpper(taskProject), Title: "Desplegar", Area: &area})
	created, err := koewire.RPCTaskCreate.ParseResult(res)
	if err != nil {
		t.Fatalf("task.create: %v (%+v)", err, res.Error)
	}
	task := created.Task
	if task.ID != strings.ToLower(task.ID) || task.Status != koewire.TaskStatusPending || task.Priority != koewire.TaskPriorityNone ||
		task.Area == nil || *task.Area != "Web" || task.CreatedAt < time.Now().Add(-time.Minute).UnixMilli() {
		t.Fatalf("created %+v", task)
	}
	for i, c := range []*testclient.KoeWire{a, b} {
		frames := before
		if i > 0 {
			frames = nil
		}
		up, fr := testclient.ExpectKoeWireAfter(t, c, frames, func(m *koewire.TaskUpsert) bool { return m.Task.ID == task.ID })
		if fr.Seq == nil || up.Scope != koewire.TaskScopeProject || up.ScopeID != taskProject || up.Task.Title != "Desplegar" {
			t.Fatalf("task.upsert %+v seq %v", up, fr.Seq)
		}
	}

	list, err := koewire.RPCTaskList.ParseResult(b.Call(koewire.MethodTaskList, &koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: taskProject}))
	if err != nil || len(list.Tasks) != 1 || list.Tasks[0].Title != "Desplegar" {
		t.Fatalf("task.list: %+v %v", list, err)
	}
}

// A board whose texts together pass a frame is listed whole: by pages, its
// tasks without their long texts.
func TestKoeWireTasksLongerThanAFrame(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	scope := tasks.ProjectScope(taskProject)
	notes := strings.Repeat("«requisito» ", 800)
	const total = 250
	for i := range total {
		if _, err := f.tasks.Create(scope, tasks.NewTask{Title: fmt.Sprint(i), Notes: &notes}); err != nil {
			t.Fatal(err)
		}
	}
	if total*len(notes) < 2*koewire.MaxFrameBytes {
		t.Fatal("the board fits in a frame")
	}
	list := func(c *testclient.KoeWire, cursor *string) *koewire.TaskListResult {
		t.Helper()
		res, err := koewire.RPCTaskList.ParseResult(c.Call(koewire.MethodTaskList, &koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: taskProject, Cursor: cursor}))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	paged := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	var got []string
	for page := list(paged, nil); ; page = list(paged, page.Cursor) {
		for _, task := range page.Tasks {
			got = append(got, task.Title)
			if task.Notes != nil || task.HasNotes == nil {
				t.Fatalf("the list has the notes of %s", task.Title)
			}
		}
		if page.Cursor == nil {
			break
		}
	}
	if len(got) != total || got[0] != "0" || got[total-1] != fmt.Sprint(total-1) {
		t.Errorf("%d tasks by pages, want %d in order", len(got), total)
	}

	first := list(paged, nil)
	whole, err := koewire.RPCTaskGet.ParseResult(paged.Call(koewire.MethodTaskGet, &koewire.TaskGetParams{TaskID: first.Tasks[0].ID}))
	if err != nil || whole.Task.Notes == nil || *whole.Task.Notes != strings.TrimSpace(notes) || whole.ScopeID != taskProject {
		t.Errorf("task.get: %v", err)
	}
}

// A session's process has no access to task.*.
func TestKoeWireTasksSessionRoleIsUnauthorized(t *testing.T) {
	f := newFixture(t, func(c *server.Config) {
		c.SessionOf = func(pid int) (string, bool) { return "s-1", pid == os.Getpid() }
	})
	c, _ := testclient.HelloKoeWire(t, f.dialLocal(t), true)
	c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	for _, m := range []string{koewire.MethodTaskList, koewire.MethodTaskGet, koewire.MethodTaskCreate, koewire.MethodTaskUpdate, koewire.MethodTaskDelete, koewire.MethodTaskReorder} {
		if res := c.Call(m, nil); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
			t.Errorf("%s by a session process: %+v", m, res)
		}
	}
}
