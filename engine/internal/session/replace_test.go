// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

const (
	importP = "5e0b7c2a-1d3f-4a6b-8c9d-0e1f2a3b4c5d"
	importQ = "9a8b7c6d-5e4f-4321-8765-0fedcba98765"
)

// importRecord is a session of the app as legacy.import hands it over.
func importRecord(id, name, dir, agentID string) session.Record {
	kind := koewire.AgentProviderClaudeCode
	return session.Record{
		Session: koewire.Session{
			ID: id, Name: name, Kind: koewire.SessionKindAgent, Path: filepath.Base(dir), FullPath: dir,
			Provider: &kind,
		},
		AgentSessionID: agentID,
		CreatedAt:      time.Date(2025, 11, 5, 0, 0, 0, 0, time.UTC),
	}
}

// legacy.import's replacement of a project: the project and its sessions
// are the app's, the engine's old session of the project is gone, another
// project's stays, and clients see it all on the bus. Repeating it changes
// nothing more.
func TestReplaceProject(t *testing.T) {
	m := newStubManager(t, newStubProvider(), nil)
	dir := t.TempDir()
	if _, err := m.CreateProject(koewire.Project{ID: importQ, Name: "API", Color: "red", Icon: "server.rack"}); err != nil {
		t.Fatal(err)
	}
	inQ, err := m.Create(context.Background(), session.CreateRequest{Name: "API", Cwd: dir, ProjectID: importQ, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateProject(koewire.Project{ID: importP, Name: "Antes", Color: "gray", Icon: "folder.fill"}); err != nil {
		t.Fatal(err)
	}
	old, err := m.Create(context.Background(), session.CreateRequest{Name: "Antes", Cwd: dir, ProjectID: importP, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}

	sub := m.Subscribe(session.SubscribeOptions{})
	defer sub.Close()
	root := filepath.Join(dir, "web")
	mainID := "C1A2B3C4-D5E6-4F70-8192-A3B4C5D6E7F8"
	p := koewire.Project{ID: "5E0B7C2A-1D3F-4A6B-8C9D-0E1F2A3B4C5D", Name: "Web", Color: "blue", Icon: "globe", RootDirectory: &root, MainSessionID: &mainID}
	area := "web"
	role := importRecord("E3C4D5E6-F708-4192-A3B4-C5D6E7F8091A", "Frontend", filepath.Join(root, "frontend"), "")
	role.Session.TaskArea = &area
	role.Session.SortOrder = 1
	koe := importRecord("A0B1C2D3-E4F5-4607-8819-2A3B4C5D6E7F", "Koe", dir, "k")
	koe.Session.IsOrchestrator = true
	recs := []session.Record{importRecord(mainID, "Web", root, "3f6c1a2e"), role, koe}

	removed, err := m.ReplaceProject(p, recs)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != old.ID() {
		t.Errorf("removed = %v, want [%s]", removed, old.ID())
	}
	got, ok := m.Project(importP)
	if !ok || got.Name != "Web" || got.Color != "blue" || *got.RootDirectory != root || *got.MainSessionID != "c1a2b3c4-d5e6-4f70-8192-a3b4c5d6e7f8" {
		t.Fatalf("P = %+v", got)
	}
	if _, ok := m.Session(old.ID()); ok {
		t.Error("the engine's old session of P is still there")
	}
	if _, ok := m.Session(inQ.ID()); !ok {
		t.Error("Q's session is gone")
	}
	if _, ok := m.Session("a0b1c2d3-e4f5-4607-8819-2a3b4c5d6e7f"); ok {
		t.Error("the orchestrator was imported")
	}
	if _, ok := m.Orchestrator(); ok {
		t.Error("the engine has an orchestrator")
	}
	s, ok := m.Session("c1a2b3c4-d5e6-4f70-8192-a3b4c5d6e7f8")
	if !ok || s.ProjectID == nil || *s.ProjectID != importP || s.FullPath != root || s.Status != koewire.SessionStatusStopped ||
		s.AgentSessionID == nil || *s.AgentSessionID != "3f6c1a2e" || s.Role != nil || s.Provider == nil || *s.Provider != koewire.AgentProviderClaudeCode {
		t.Errorf("main = %+v", s)
	}
	s, ok = m.Session("e3c4d5e6-f708-4192-a3b4-c5d6e7f8091a")
	if !ok || s.TaskArea == nil || *s.TaskArea != "web" || s.AgentSessionID != nil || s.SortOrder != 1 {
		t.Errorf("role = %+v", s)
	}
	if rec, _ := m.Store().Session(mainID); !rec.CreatedAt.Equal(recs[0].CreatedAt) || rec.AgentSessionID != "3f6c1a2e" {
		t.Errorf("main's record = %+v", rec)
	}

	// The bus: the project, the session gone and the two imported.
	var frames []koewire.Message
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for len(frames) < 4 {
		ev, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("after %d frames: %v", len(frames), err)
		}
		frames = append(frames, ev.Frame)
	}
	if u, ok := frames[0].(*koewire.ProjectUpsert); !ok || u.Project.Name != "Web" || u.Project.Rev < 2 {
		t.Errorf("frame 0 = %#v", frames[0])
	}
	if r, ok := frames[1].(*koewire.SessionRemoved); !ok || r.SessionID != old.ID() {
		t.Errorf("frame 1 = %#v", frames[1])
	}
	for _, f := range frames[2:] {
		if u, ok := f.(*koewire.SessionUpsert); !ok || *u.Session.ProjectID != importP {
			t.Errorf("frame = %#v", f)
		}
	}

	// Again with the main session alone: Frontend goes; nothing else
	// changes.
	if removed, err = m.ReplaceProject(p, recs[:1]); err != nil || len(removed) != 1 || removed[0] != "e3c4d5e6-f708-4192-a3b4-c5d6e7f8091a" {
		t.Fatalf("again: removed %v, %v", removed, err)
	}
	var ofP int
	for _, s := range m.Sessions() {
		if s.ProjectID != nil && *s.ProjectID == importP {
			ofP++
		}
	}
	if ofP != 1 || len(m.Projects()) != 2 || len(m.Sessions()) != 2 {
		t.Errorf("%d sessions of P, %d projects, %d sessions", ofP, len(m.Projects()), len(m.Sessions()))
	}
}

// A running session of the project, or one that is imported, is a conflict
// and nothing changes.
func TestReplaceProjectWithARunningSession(t *testing.T) {
	m := newStubManager(t, newStubProvider(), nil)
	dir := t.TempDir()
	if _, err := m.CreateProject(koewire.Project{ID: importP, Name: "Antes", Color: "gray", Icon: "folder.fill"}); err != nil {
		t.Fatal(err)
	}
	run, err := m.Create(context.Background(), session.CreateRequest{Cwd: dir, ProjectID: importP})
	if err != nil {
		t.Fatal(err)
	}
	other, err := m.Create(context.Background(), session.CreateRequest{Cwd: dir})
	if err != nil {
		t.Fatal(err)
	}
	before := m.Store().Snapshot()
	p := koewire.Project{ID: importP, Name: "Web", Color: "blue", Icon: "globe"}
	if _, err := m.ReplaceProject(p, nil); !errors.Is(err, session.ErrRunning) {
		t.Errorf("a running session of P: %v, want ErrRunning", err)
	}
	if err := m.Close(context.Background(), run.ID()); err != nil {
		t.Fatal(err)
	}
	// The running session is not P's but one of those imported.
	if _, err := m.ReplaceProject(p, []session.Record{importRecord(other.ID(), "x", dir, "")}); !errors.Is(err, session.ErrRunning) {
		t.Errorf("an imported session running: %v, want ErrRunning", err)
	}
	after := m.Store().Snapshot()
	if got, _ := m.Project(importP); got.Name != "Antes" || len(after.Sessions) != len(before.Sessions) || len(after.Projects) != 1 {
		t.Errorf("changed: P = %+v, %d sessions", got, len(after.Sessions))
	}
}

// An imported session with the engine's orchestrator's id is refused: the
// import never touches Koe.
func TestReplaceProjectKeepsTheOrchestrator(t *testing.T) {
	m := newStubManager(t, newStubProvider(), nil)
	koe, err := m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir(), Orchestrator: true, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	p := koewire.Project{ID: importP, Name: "Web", Color: "blue", Icon: "globe"}
	if _, err := m.ReplaceProject(p, []session.Record{importRecord(koe.ID(), "Koe", t.TempDir(), "")}); !errors.Is(err, session.ErrReplaceConflict) {
		t.Errorf("err = %v, want ErrReplaceConflict", err)
	}
	if s, ok := m.Orchestrator(); !ok || s.ID != koe.ID() || s.ProjectID != nil {
		t.Errorf("orchestrator = %+v, %v", s, ok)
	}
	if _, ok := m.Project(importP); ok {
		t.Error("P was created")
	}
}
