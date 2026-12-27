// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tasks_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/busrec"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// registered is a registry with the tasks methods, as serve.go makes it.
func registered(t *testing.T) (*rpc.Registry, *busrec.Recorder) {
	t.Helper()
	reg := rpc.NewRegistry(nil)
	pub := &busrec.Recorder{}
	_, err := tasks.Register(reg, tasks.Deps{
		Dir: filepath.Join(t.TempDir(), tasks.DirName), Publisher: pub,
	})
	if err != nil {
		t.Fatal(err)
	}
	return reg, pub
}

var client = rpctest.Principal(rpc.RoleDevice)

func call(t *testing.T, reg *rpc.Registry, r *koewire.RPC) *koewire.RPCResult {
	t.Helper()
	return rpctest.Dispatch(t, reg, client, r)
}

func wantCode(t *testing.T, name string, res *koewire.RPCResult, code koewire.RPCErrorCode) {
	t.Helper()
	if res.Error == nil || res.Error.Code != code {
		t.Errorf("%s: %+v (error %+v), want %s", name, res, res.Error, code)
	}
}

// The five methods through the registry: params in, results and events out.
func TestMethods(t *testing.T) {
	reg, pub := registered(t)
	project := ids.UUID()

	created, err := koewire.RPCTaskCreate.ParseResult(call(t, reg, koewire.RPCTaskCreate.NewCall("1", &koewire.TaskCreateParams{
		Scope: koewire.TaskScopeProject, ScopeID: strings.ToUpper(project), Title: "Desplegar", Area: ptr("Web"),
	})))
	if err != nil || created.Task.Title != "Desplegar" || created.Task.Status != koewire.TaskStatusPending ||
		created.Task.Priority != koewire.TaskPriorityNone || *created.Task.Area != "Web" {
		t.Fatalf("task.create %+v %v", created, err)
	}
	other, _ := koewire.RPCTaskCreate.ParseResult(call(t, reg, koewire.RPCTaskCreate.NewCall("2", &koewire.TaskCreateParams{
		Scope: koewire.TaskScopeProject, ScopeID: project, Title: "Probar", Area: ptr(" web "), Priority: ptr(koewire.TaskPriorityHigh),
	})))
	if *other.Task.Area != "Web" || other.Task.Priority != koewire.TaskPriorityHigh {
		t.Errorf("second task %+v", other.Task)
	}
	if evs := pub.Take(); len(evs) != 2 || evs[0].Topic.ProjectID != project {
		t.Errorf("events %+v", evs)
	}

	list, err := koewire.RPCTaskList.ParseResult(call(t, reg, koewire.RPCTaskList.NewCall("3", &koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: project})))
	if err != nil || len(list.Tasks) != 2 || list.Tasks[0].ID != created.Task.ID || !slices.Equal(list.Areas, []string{"Web"}) {
		t.Errorf("task.list %+v %v", list, err)
	}

	// Without scope: found wherever it is, and the scope comes back.
	upd, err := koewire.RPCTaskUpdate.ParseResult(call(t, reg, koewire.RPCTaskUpdate.NewCall("4", &koewire.TaskUpdateParams{
		TaskID: created.Task.ID, Status: ptr(koewire.TaskStatusDone), Resolution: ptr(" hecho "),
	})))
	if err != nil || upd.Scope != koewire.TaskScopeProject || upd.ScopeID != project || upd.Task.CompletedAt == nil || *upd.Task.Resolution != "hecho" {
		t.Errorf("task.update %+v %v", upd, err)
	}

	third, _ := koewire.RPCTaskCreate.ParseResult(call(t, reg, koewire.RPCTaskCreate.NewCall("5", &koewire.TaskCreateParams{Scope: koewire.TaskScopeProject, ScopeID: project, Title: "Tercera"})))
	reo, err := koewire.RPCTaskReorder.ParseResult(call(t, reg, koewire.RPCTaskReorder.NewCall("6", &koewire.TaskReorderParams{
		Scope: koewire.TaskScopeProject, ScopeID: project, TaskIDs: []string{third.Task.ID, other.Task.ID},
	})))
	if err != nil || !reo.Reordered {
		t.Errorf("task.reorder %+v %v", reo, err)
	}
	reo, _ = koewire.RPCTaskReorder.ParseResult(call(t, reg, koewire.RPCTaskReorder.NewCall("7", &koewire.TaskReorderParams{
		Scope: koewire.TaskScopeProject, ScopeID: project, TaskIDs: []string{created.Task.ID},
	})))
	if reo.Reordered {
		t.Error("task.reorder of a done task: reordered")
	}

	del, err := koewire.RPCTaskDelete.ParseResult(call(t, reg, koewire.RPCTaskDelete.NewCall("8", &koewire.TaskDeleteParams{TaskIDs: []string{created.Task.ID, ids.UUID()}})))
	if err != nil || del.ScopeID != project || !slices.Equal(del.TaskIDs, []string{created.Task.ID}) {
		t.Errorf("task.delete %+v %v", del, err)
	}
	list, _ = koewire.RPCTaskList.ParseResult(call(t, reg, koewire.RPCTaskList.NewCall("9", &koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: project})))
	if titles(list.Tasks) != "Tercera,Probar" {
		t.Errorf("final list %s", titles(list.Tasks))
	}
}

// The errors of the methods and their codes.
func TestMethodErrors(t *testing.T) {
	reg, _ := registered(t)
	project := ids.UUID()
	for name, tc := range map[string]struct {
		r    *koewire.RPC
		code koewire.RPCErrorCode
	}{
		"empty title":      {koewire.RPCTaskCreate.NewCall("1", &koewire.TaskCreateParams{Scope: koewire.TaskScopeProject, ScopeID: project, Title: " "}), koewire.RPCErrorCodeInvalidParams},
		"bad scope id":     {koewire.RPCTaskCreate.NewCall("2", &koewire.TaskCreateParams{Scope: koewire.TaskScopeProject, ScopeID: "proyecto", Title: "x"}), koewire.RPCErrorCodeInvalidParams},
		"bad scope":        {koewire.RPCTaskList.NewCall("3", &koewire.TaskListParams{Scope: "team", ScopeID: project}), koewire.RPCErrorCodeInvalidParams},
		"malformed cursor": {koewire.RPCTaskList.NewCall("3", &koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: project, Cursor: ptr("2")}), koewire.RPCErrorCodeInvalidParams},
		"get unknown":      {koewire.RPCTaskGet.NewCall("3", &koewire.TaskGetParams{TaskID: ids.UUID()}), koewire.RPCErrorCodeNotFound},
		"too long":         {koewire.RPCTaskCreate.NewCall("3", &koewire.TaskCreateParams{Scope: koewire.TaskScopeProject, ScopeID: project, Title: "x", Notes: ptr(strings.Repeat("x", tasks.MaxTaskText))}), koewire.RPCErrorCodeInvalidParams},
		"unknown priority": {koewire.RPCTaskCreate.NewCall("5", &koewire.TaskCreateParams{Scope: koewire.TaskScopeProject, ScopeID: project, Title: "x", Priority: ptr(koewire.TaskPriority("urgent"))}), koewire.RPCErrorCodeInvalidParams},
		"update unknown":   {koewire.RPCTaskUpdate.NewCall("6", &koewire.TaskUpdateParams{TaskID: ids.UUID(), Title: ptr("x")}), koewire.RPCErrorCodeNotFound},
		"delete unknown":   {koewire.RPCTaskDelete.NewCall("7", &koewire.TaskDeleteParams{TaskIDs: []string{ids.UUID()}}), koewire.RPCErrorCodeNotFound},
		"scope without id": {koewire.RPCTaskDelete.NewCall("8", &koewire.TaskDeleteParams{Scope: ptr(koewire.TaskScopeProject), TaskIDs: []string{ids.UUID()}}), koewire.RPCErrorCodeInvalidParams},
	} {
		wantCode(t, name, call(t, reg, tc.r), tc.code)
	}
}

// At the registry: the session role may not call the methods.
func TestMethodsAuthorization(t *testing.T) {
	reg, _ := registered(t)
	list := koewire.RPCTaskList.NewCall("1", &koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: ids.UUID()})
	wantCode(t, "session role", rpctest.Dispatch(t, reg, rpctest.Principal(rpc.RoleSession), list), koewire.RPCErrorCodeUnauthorized)
	for _, role := range []rpc.Role{rpc.RoleDevice, rpc.RoleCLI, rpc.RoleMacApp} {
		if res := rpctest.Dispatch(t, reg, rpctest.Principal(role), list); res.Error != nil {
			t.Errorf("%s: %+v", role, res.Error)
		}
	}
}

// task.create with the id its client made: repeating it returns the task as
// it is now, adds none and says nothing; the same id for another list is a
// conflict, and one that is not a UUID invalid_params.
func TestCreateRepeatedWithItsID(t *testing.T) {
	reg, pub := registered(t)
	project, id := ids.UUID(), ids.UUID()
	create := func(scope, id string) *koewire.RPCResult {
		return call(t, reg, koewire.RPCTaskCreate.NewCall("1", &koewire.TaskCreateParams{
			ID: &id, Scope: koewire.TaskScopeProject, ScopeID: scope, Title: "Desplegar",
		}))
	}
	if res, err := koewire.RPCTaskCreate.ParseResult(create(project, strings.ToUpper(id))); err != nil || res.Task.ID != id {
		t.Fatalf("task.create %+v %v, want the client's id %s", res, err, id)
	}
	call(t, reg, koewire.RPCTaskUpdate.NewCall("2", &koewire.TaskUpdateParams{TaskID: id, Title: ptr("Publicar")}))
	pub.Take()
	if res, err := koewire.RPCTaskCreate.ParseResult(create(project, id)); err != nil || res.Task.ID != id || res.Task.Title != "Publicar" {
		t.Fatalf("repeated %+v %v, want the task it made", res, err)
	}
	wantCode(t, "another list", create(ids.UUID(), id), koewire.RPCErrorCodeConflict)
	wantCode(t, "not a UUID", create(project, "mine"), koewire.RPCErrorCodeInvalidParams)
	if evs := pub.Take(); len(evs) != 0 {
		t.Fatalf("events %+v, want none", evs)
	}
	list, err := koewire.RPCTaskList.ParseResult(call(t, reg, koewire.RPCTaskList.NewCall("3", &koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: project})))
	if err != nil || len(list.Tasks) != 1 {
		t.Fatalf("list %+v %v, want the one task", list, err)
	}
}
