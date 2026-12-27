// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// update_session's changes: a new name and another project,
// saved and published; Koe never joins a project.
func TestRenameAndMoveSession(t *testing.T) {
	m := newStubManager(t, newStubProvider(), nil)
	ctx := context.Background()
	rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Name: "Worker", NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	koe, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Name: session.KoeName, Orchestrator: true, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	proj, err := m.CreateProject(koewire.Project{Name: "App", Color: "blue", Icon: "folder.fill"})
	if err != nil {
		t.Fatal(err)
	}
	sub := m.Subscribe(session.SubscribeOptions{SessionID: rec.ID()})
	defer sub.Close()

	if err := m.RenameSession(rec.ID(), " Backend "); err != nil {
		t.Fatal(err)
	}
	if err := m.RenameSession(rec.ID(), "  "); !errors.Is(err, session.ErrNoSessionName) {
		t.Errorf("blank name: %v", err)
	}
	if err := m.MoveSession(rec.ID(), proj.ID); err != nil {
		t.Fatal(err)
	}
	s, _ := m.Session(rec.ID())
	if s.Name != "Backend" || s.ProjectID == nil || *s.ProjectID != proj.ID || s.TaskArea == nil || *s.TaskArea != "Backend" {
		t.Fatalf("session: %+v", s)
	}
	saved, _ := m.Store().Session(rec.ID())
	if saved.Session.Name != "Backend" || saved.Session.ProjectID == nil {
		t.Fatalf("saved: %+v", saved.Session)
	}
	if err := m.MoveSession(rec.ID(), ""); err != nil {
		t.Fatal(err)
	}
	if s, _ := m.Session(rec.ID()); s.ProjectID != nil || s.TaskArea == nil {
		t.Errorf("out of the project: %+v", s)
	}
	if err := m.MoveSession(rec.ID(), "00000000-0000-0000-0000-000000000000"); !errors.Is(err, session.ErrNotFound) {
		t.Errorf("unknown project: %v", err)
	}
	if err := m.RenameSession("00000000-0000-0000-0000-000000000000", "x"); !errors.Is(err, session.ErrNotFound) {
		t.Errorf("unknown session: %v", err)
	}
	for _, name := range []string{"Jefe", session.KoeName} {
		if err := m.RenameSession(koe.ID(), name); !errors.Is(err, session.ErrOrchestratorName) {
			t.Errorf("Koe renamed %q: %v", name, err)
		}
	}
	if err := m.MoveSession(koe.ID(), proj.ID); !errors.Is(err, session.ErrOrchestratorProject) {
		t.Errorf("Koe into a project: %v", err)
	}
	if s, _ := m.Session(koe.ID()); s.ProjectID != nil {
		t.Errorf("Koe: %+v", s)
	}
	// Each change was a session.patch.
	patches := 0
	for sub.Pending() > 0 {
		ev, err := sub.Next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if p, ok := ev.Frame.(*koewire.SessionPatch); ok && p.SessionID == rec.ID() {
			patches++
		}
	}
	if patches != 3 {
		t.Errorf("%d session.patch, want 3", patches)
	}
}

// Koe is never deleted, running or not: it stays saved and as it was.
func TestKoeIsNotDeleted(t *testing.T) {
	m := newStubManager(t, newStubProvider(), nil)
	ctx := context.Background()
	koe, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Name: session.KoeName, Orchestrator: true})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := m.Session(koe.ID())
	if err := m.Delete(ctx, koe.ID()); !errors.Is(err, session.ErrOrchestratorDelete) {
		t.Fatalf("running Koe: %v", err)
	}
	if s, ok := m.Session(koe.ID()); !ok || s.Status != before.Status {
		t.Errorf("Koe after the refusal: %+v, want %s", s, before.Status)
	}
	if err := m.Close(ctx, koe.ID()); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(ctx, koe.ID()); !errors.Is(err, session.ErrOrchestratorDelete) {
		t.Errorf("closed Koe: %v", err)
	}
	if _, ok := m.Store().Session(koe.ID()); !ok {
		t.Error("Koe is no longer saved")
	}
}
