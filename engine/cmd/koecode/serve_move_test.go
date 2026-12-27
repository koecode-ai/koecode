// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"errors"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// A session without a project keeps its tasks in a list of its own; moved to
// one, they go with it, and out of it they stay on the project's board.
func TestMovedSessionTakesItsTasks(t *testing.T) {
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, nil, nil)
	c := r.dialKoeWire(t)
	project := rpctest.Decode[koewire.ProjectCreateResult](t, c.Call(koewire.MethodProjectCreate, map[string]any{
		"name": "Shop", "root_directory": t.TempDir()})).Project
	loose, err := r.engine.mgr.Create(t.Context(), session.CreateRequest{Name: "Loose", Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	rpctest.Decode[koewire.TaskCreateResult](t, c.Call(koewire.MethodTaskCreate, map[string]any{
		"scope": "session", "scope_id": loose.ID(), "title": "Follow me"}))
	board := func(scope, id string) []koewire.Task {
		return rpctest.Decode[koewire.TaskListResult](t, c.Call(koewire.MethodTaskList, map[string]any{"scope": scope, "scope_id": id})).Tasks
	}
	for _, target := range []*string{&project.ID, nil} {
		rpctest.Decode[koewire.SessionMoveResult](t, c.Call(koewire.MethodSessionMove, &koewire.SessionMoveParams{SessionID: loose.ID(), ProjectID: target}))
		if got := board("project", project.ID); len(got) != 1 || got[0].Title != "Follow me" {
			t.Errorf("moved to %v, the project's tasks = %+v", target, got)
		}
		if got := board("session", loose.ID()); len(got) != 0 {
			t.Errorf("moved to %v, the session's own tasks = %+v", target, got)
		}
	}
}

// The tasks are saved after the session. When that fails the client gets an
// error, and the same move again takes them, though the session is already in
// the project.
func TestMoveAgainTakesTheTasksLeftBehind(t *testing.T) {
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, nil, nil)
	c := r.dialKoeWire(t)
	project := rpctest.Decode[koewire.ProjectCreateResult](t, c.Call(koewire.MethodProjectCreate, map[string]any{
		"name": "Shop", "root_directory": t.TempDir()})).Project
	loose, err := r.engine.mgr.Create(t.Context(), session.CreateRequest{Name: "Loose", Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	rpctest.Decode[koewire.TaskCreateResult](t, c.Call(koewire.MethodTaskCreate, map[string]any{
		"scope": "session", "scope_id": loose.ID(), "title": "Follow me"}))
	failed := false
	r.engine.mgr.OnJoinedProject(func(sessionID, projectID string, area *string) error {
		if !failed {
			failed = true
			return errors.New("disk full")
		}
		_, err := r.engine.tasks.MoveToProject(sessionID, projectID, area)
		return err
	})
	move := &koewire.SessionMoveParams{SessionID: loose.ID(), ProjectID: &project.ID}
	if res := c.Call(koewire.MethodSessionMove, move); res.Error == nil {
		t.Fatal("the move whose tasks were not saved gave no error")
	}
	for range 2 {
		rpctest.Decode[koewire.SessionMoveResult](t, c.Call(koewire.MethodSessionMove, move))
		got := rpctest.Decode[koewire.TaskListResult](t, c.Call(koewire.MethodTaskList, map[string]any{"scope": "project", "scope_id": project.ID})).Tasks
		if len(got) != 1 || got[0].Title != "Follow me" || got[0].Area == nil || *got[0].Area != "Loose" {
			t.Errorf("moved again, the project's tasks = %+v", got)
		}
	}
}
