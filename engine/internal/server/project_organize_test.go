// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// project.delete, project.reorder and main_session_id in project.update: the engine is the only source of the
// projects, their order and each one's main session.

import (
	"context"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

func createProjects(t *testing.T, c *testclient.KoeWire, root string, names ...string) []koewire.Project {
	t.Helper()
	var out []koewire.Project
	for _, n := range names {
		out = append(out, rpctest.Decode[koewire.ProjectCreateResult](t, c.Call(koewire.MethodProjectCreate,
			&koewire.ProjectCreateParams{Name: n, RootDirectory: root})).Project)
	}
	return out
}

func projectIDs(ps []koewire.Project) []string {
	ids := make([]string, len(ps))
	for i, p := range ps {
		ids[i] = p.ID
	}
	return ids
}

// A new project goes last; project.reorder saves the order project.list
// returns, and the other client gets project.upsert for each project that
// moved, with its sort_order. A list that is not exactly the projects is
// invalid_params and changes nothing.
func TestKoeWireProjectReorder(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	ps := createProjects(t, a, f.cwd, "Uno", "Dos", "Tres")
	for i, p := range ps {
		if p.SortOrder == nil || *p.SortOrder != int64(i+1) {
			t.Fatalf("project %s created with sort_order %v, want %d", p.Name, p.SortOrder, i+1)
		}
	}

	order := []string{ps[2].ID, ps[0].ID, ps[1].ID}
	got := rpctest.Decode[koewire.ProjectReorderResult](t, a.Call(koewire.MethodProjectReorder, &koewire.ProjectReorderParams{ProjectIDs: order})).Projects
	if !slices.Equal(projectIDs(got), order) {
		t.Fatalf("reorder answered %v, want %v", projectIDs(got), order)
	}
	for _, id := range order {
		want := int64(slices.Index(order, id) + 1)
		testclient.ExpectKoeWire(t, b, func(u *koewire.ProjectUpsert) bool {
			return u.Project.ID == id && u.Project.SortOrder != nil && *u.Project.SortOrder == want
		})
	}
	list := rpctest.Decode[koewire.ProjectListResult](t, b.Call(koewire.MethodProjectList, &koewire.ProjectListParams{})).Projects
	if !slices.Equal(projectIDs(list), order) {
		t.Fatalf("project.list %v, want %v", projectIDs(list), order)
	}

	// After a delete the others keep their numbers, and a new project goes
	// after all of them.
	if res := a.Call(koewire.MethodProjectDelete, &koewire.ProjectDeleteParams{ProjectID: ps[0].ID}); res.Error != nil {
		t.Fatal(res.Error)
	}
	cuatro := createProjects(t, a, f.cwd, "Cuatro")[0]
	if cuatro.SortOrder == nil || *cuatro.SortOrder != 4 {
		t.Fatalf("a project created after a delete has sort_order %v, want 4", cuatro.SortOrder)
	}

	now := rpctest.Decode[koewire.ProjectListResult](t, a.Call(koewire.MethodProjectList, &koewire.ProjectListParams{})).Projects
	for what, ids := range map[string][]string{
		"one missing":  {ps[2].ID, ps[1].ID},
		"one repeated": {ps[2].ID, ps[1].ID, ps[1].ID},
		"one unknown":  {ps[2].ID, ps[1].ID, unknownProject},
		"empty":        {},
	} {
		res := a.Call(koewire.MethodProjectReorder, &koewire.ProjectReorderParams{ProjectIDs: ids})
		if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams || res.Error.Detail == nil {
			t.Errorf("%s: %+v, want invalid_params with a detail", what, res.Error)
		}
	}
	after := rpctest.Decode[koewire.ProjectListResult](t, a.Call(koewire.MethodProjectList, &koewire.ProjectListParams{})).Projects
	if !slices.Equal(projectIDs(after), projectIDs(now)) {
		t.Errorf("a refused reorder changed the order: %v, was %v", projectIDs(after), projectIDs(now))
	}
}

// project.delete removes the project and leaves its sessions, the main one
// too, without a project; the other client gets project.removed and the
// sessions' patches. An unknown project is not_found.
func TestKoeWireProjectDelete(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	ps := createProjects(t, a, f.cwd, "Borrar", "Queda")
	id := ps[0].ID
	main, err := f.m.Create(context.Background(), session.CreateRequest{Name: "Borrar", Cwd: f.cwd, ProjectID: id, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.m.Create(context.Background(), session.CreateRequest{Name: "Otra", Cwd: f.cwd, ProjectID: id, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	mainID := main.ID()
	if err := f.m.UpdateProject(id, func(p *koewire.Project) { p.MainSessionID = &mainID }); err != nil {
		t.Fatal(err)
	}

	if res := a.Call(koewire.MethodProjectDelete, &koewire.ProjectDeleteParams{ProjectID: id}); res.Error != nil {
		t.Fatal(res.Error)
	}
	testclient.ExpectKoeWire(t, b, func(r *koewire.ProjectRemoved) bool { return r.ProjectID == id })
	for _, sid := range []string{mainID, other.ID()} {
		s, ok := f.m.Session(sid)
		if !ok || s.ProjectID != nil {
			t.Errorf("session %s after the delete: %+v (exists %v)", sid, s.ProjectID, ok)
		}
	}
	if _, ok := f.m.Project(id); ok {
		t.Error("the project is still there")
	}
	list := rpctest.Decode[koewire.ProjectListResult](t, b.Call(koewire.MethodProjectList, &koewire.ProjectListParams{})).Projects
	if !slices.Equal(projectIDs(list), []string{ps[1].ID}) {
		t.Errorf("project.list %v", projectIDs(list))
	}
	if res := a.Call(koewire.MethodProjectDelete, &koewire.ProjectDeleteParams{ProjectID: id}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Errorf("deleting it again: %+v, want not_found", res.Error)
	}
}

// While one of its sessions works on a turn the project cannot be deleted:
// unavailable, with a detail naming the session, and nothing changes.
func TestKoeWireProjectDeleteRefusesABusyProject(t *testing.T) {
	// The turn never ends: no Stop.
	f := newDispatchFixture(t, script.Script{Turns: [][]script.Step{{script.Say("trabajando"), script.Sleep(60_000)}}})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	id := createProjects(t, a, f.cwd, "Ocupado")[0].ID
	sid := f.createSessionKoeWire(t, a, id)
	if err := f.m.SendPrompt(context.Background(), sid, session.Prompt{Text: "hola"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if s, _ := f.m.Session(sid); s.Activity == koewire.SessionActivityWorking {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the session never worked")
		}
		time.Sleep(20 * time.Millisecond)
	}
	res := a.Call(koewire.MethodProjectDelete, &koewire.ProjectDeleteParams{ProjectID: id})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnavailable || res.Error.Detail == nil {
		t.Fatalf("deleting a busy project: %+v, want unavailable with a detail", res.Error)
	}
	if _, ok := f.m.Project(id); !ok {
		t.Error("the refused delete removed the project")
	}
	if s, _ := f.m.Session(sid); s.ProjectID == nil || *s.ProjectID != id {
		t.Errorf("the refused delete took the session out of the project: %+v", s.ProjectID)
	}
}

// main_session_id makes another of the project's sessions the main one,
// and the other client gets the project with it; a new name then renames
// the new main session. A session of another project is invalid_params,
// an unknown one not_found, and neither changes anything.
func TestKoeWireProjectUpdateMainSession(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	ps := createProjects(t, a, f.cwd, "Proyecto", "Ajeno")
	id := ps[0].ID
	newSession := func(name, project string) string {
		t.Helper()
		s, err := f.m.Create(context.Background(), session.CreateRequest{Name: name, Cwd: f.cwd, ProjectID: project, NoStart: true})
		if err != nil {
			t.Fatal(err)
		}
		return s.ID()
	}
	first, second, foreign := newSession("Proyecto", id), newSession("Segunda", id), newSession("Ajena", ps[1].ID)
	if err := f.m.UpdateProject(id, func(p *koewire.Project) { p.MainSessionID = &first }); err != nil {
		t.Fatal(err)
	}

	got := rpctest.Decode[koewire.ProjectUpdateResult](t, a.Call(koewire.MethodProjectUpdate,
		&koewire.ProjectUpdateParams{ProjectID: id, MainSessionID: &second})).Project
	if got.MainSessionID == nil || *got.MainSessionID != second {
		t.Fatalf("main session %v, want %s", got.MainSessionID, second)
	}
	testclient.ExpectKoeWire(t, b, func(u *koewire.ProjectUpsert) bool {
		return u.Project.ID == id && u.Project.MainSessionID != nil && *u.Project.MainSessionID == second
	})
	name := "Renombrado"
	rpctest.Decode[koewire.ProjectUpdateResult](t, a.Call(koewire.MethodProjectUpdate, &koewire.ProjectUpdateParams{ProjectID: id, Name: &name}))
	if s, _ := f.m.Session(second); s.Name != name {
		t.Errorf("the new main session is named %q, want %q", s.Name, name)
	}
	if s, _ := f.m.Session(first); s.Name == name {
		t.Error("the old main session was renamed")
	}

	before, _ := f.m.Project(id)
	missing := "6f9619ff-8b86-4011-b42d-00c04fc964ff"
	for what, tc := range map[string]struct {
		session string
		code    koewire.RPCErrorCode
	}{
		"a session of another project": {foreign, koewire.RPCErrorCodeInvalidParams},
		"an unknown session":           {missing, koewire.RPCErrorCodeNotFound},
	} {
		res := a.Call(koewire.MethodProjectUpdate, &koewire.ProjectUpdateParams{ProjectID: id, MainSessionID: &tc.session})
		if res.Error == nil || res.Error.Code != tc.code {
			t.Errorf("%s: %+v, want %s", what, res.Error, tc.code)
		}
	}
	if p, _ := f.m.Project(id); p.Rev != before.Rev || *p.MainSessionID != second {
		t.Errorf("a refused update changed the project: %+v", p)
	}
}
