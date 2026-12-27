// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// openOf is whether each saved session is open (Record.Open), by name.
func openOf(m *session.Manager) map[string]bool {
	out := map[string]bool{}
	for _, r := range m.Store().Sessions() {
		out[r.Session.Name] = r.Open
	}
	return out
}

// drainOpened empties p.opened.
func drainOpened(p *stubProvider) {
	for {
		select {
		case <-p.opened:
		default:
			return
		}
	}
}

// A session is open while its agent runs and stays open
// when the engine stops (Shutdown); the next manager reopens the open ones,
// Koe first, then the projects' main sessions, then the rest in their
// order. One the user closed, or whose agent ended by itself, is not open.
func TestReopenSessions(t *testing.T) {
	dir := t.TempDir()
	onDir := func(c *session.Config) { c.StateDir = dir }
	p := newStubProvider()
	m := newStubManager(t, p, onDir)
	ctx := context.Background()
	proj, err := m.CreateProject(koewire.Project{Name: "Proyecto"})
	if err != nil {
		t.Fatal(err)
	}
	create := func(req session.CreateRequest) session.Record {
		t.Helper()
		req.Cwd = t.TempDir()
		rec, err := m.Create(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	create(session.CreateRequest{Name: "otra", ProjectID: proj.ID})
	main := create(session.CreateRequest{Name: "principal", ProjectID: proj.ID})
	closed := create(session.CreateRequest{Name: "cerrada", ProjectID: proj.ID})
	ended := create(session.CreateRequest{Name: "terminada", ProjectID: proj.ID})
	create(session.CreateRequest{Name: "Koe", Orchestrator: true})
	mainID := main.ID()
	if err := m.UpdateProject(proj.ID, func(p *koewire.Project) { p.MainSessionID = &mainID }); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(ctx, closed.ID()); err != nil {
		t.Fatal(err)
	}
	p.session(ended.ID()).end()
	within(t, 5*time.Second, "the agent's end", func() { _ = m.Wait(ctx, ended.ID()) })
	want := map[string]bool{"Proyecto": false, "otra": true, "principal": true, "cerrada": false, "terminada": false, "Koe": true}
	if got := openOf(m); !maps.Equal(got, want) {
		t.Fatalf("open before the stop %v, want %v", got, want)
	}
	if err := m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if got := openOf(m); !maps.Equal(got, want) {
		t.Fatalf("open after the stop %v, want %v", got, want)
	}

	drainOpened(p)
	m2 := newStubManager(t, p, onDir)
	started := m2.ReopenSessions(ctx, time.Millisecond)
	names := map[string]string{}
	for _, r := range m2.Store().Sessions() {
		names[r.ID()] = r.Session.Name
	}
	var order []string
	for _, id := range started {
		order = append(order, names[id])
	}
	if !slices.Equal(order, []string{"Koe", "principal", "otra"}) {
		t.Errorf("reopened %v, want Koe, principal, otra", order)
	}
	var opened []string
	for range 3 {
		opened = append(opened, names[<-p.opened])
	}
	// Starts are scheduled in order but may reach the provider out of order.
	slices.Sort(opened)
	slices.Sort(order)
	if !slices.Equal(opened, order) {
		t.Errorf("providers opened %v", opened)
	}
	select {
	case id := <-p.opened:
		t.Errorf("%s opened too", names[id])
	default:
	}
	for _, r := range m2.Store().Sessions() {
		if r.Open && r.AgentSessionID != "agent-"+r.ID() {
			t.Errorf("%s resumed with agent %q", r.Session.Name, r.AgentSessionID)
		}
	}
	// A second pass finds them running and leaves them be.
	if again := m2.ReopenSessions(ctx, time.Millisecond); len(again) != 0 {
		t.Errorf("reopened again %v", again)
	}
}

// A session that does not start again is no longer open: the next start
// does not try it. A closed manager reopens nothing.
func TestReopenSessionsFailure(t *testing.T) {
	dir := t.TempDir()
	onDir := func(c *session.Config) { c.StateDir = dir }
	p := newStubProvider()
	m := newStubManager(t, p, onDir)
	ctx := context.Background()
	if _, err := m.Create(ctx, session.CreateRequest{Name: "una", Cwd: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if err := m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}

	closedMgr := newStubManager(t, p, onDir)
	if err := closedMgr.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if got := closedMgr.ReopenSessions(ctx, time.Millisecond); len(got) != 0 || !openOf(closedMgr)["una"] {
		t.Fatalf("a closed manager reopened %v, open %v", got, openOf(closedMgr))
	}

	p.openErr = errors.New("no arranca")
	m2 := newStubManager(t, p, onDir)
	if got := m2.ReopenSessions(ctx, time.Millisecond); len(got) != 0 {
		t.Fatalf("reopened %v", got)
	}
	if openOf(m2)["una"] {
		t.Error("a session that failed to start is still open")
	}
}

func TestRestoreOnUsePendingWork(t *testing.T) {
	dir := t.TempDir()
	onDir := func(c *session.Config) { c.StateDir = dir }
	p := newStubProvider()
	m := newStubManager(t, p, onDir)
	ids := map[string]string{}
	for _, name := range []string{"Koe", "queue", "plan", "idle"} {
		r, err := m.Create(t.Context(), session.CreateRequest{Name: name, Cwd: t.TempDir(), Orchestrator: name == "Koe"})
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = r.ID()
	}
	if err := m.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	drainOpened(p)
	m = newStubManager(t, p, onDir)
	m.SetPlanNeeds(ids["plan"], []string{"plan"}, 1)
	m.RestoreOnUse(func(id string) int {
		if id == ids["queue"] {
			return 1
		}
		return 0
	})
	got := m.ReopenSessions(t.Context(), 0)
	if len(got) != 3 || slices.Contains(got, ids["idle"]) {
		t.Fatalf("unexpected starts: %v", got)
	}
	if err := m.AnswerQuestion(t.Context(), ids["idle"], "old", 0, 0); !errors.Is(err, session.ErrNoPendingQuery) {
		t.Fatalf("old question: %v", err)
	}
	if err := m.AnswerPermission(t.Context(), ids["idle"], m.RequestID(ids["idle"], "old"), provider.PermissionAnswer{}); !errors.Is(err, session.ErrNoPendingQuery) {
		t.Fatalf("old permission: %v", err)
	}
	if !m.Reopening(ids["idle"]) {
		t.Fatal("stale answer started the agent")
	}
	m.SetPlanNeeds(ids["idle"], []string{"later"}, 2)
	within(t, 5*time.Second, "new plan need", func() {
		for !slices.Contains(m.Running(), ids["idle"]) {
			<-p.opened
		}
	})
}
