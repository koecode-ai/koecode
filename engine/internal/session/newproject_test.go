// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// NewProject saves the project with its main session: at its root, named
// after it, saved and not started, the project's main_session_id. The
// session is published before the project, and the project only with it.
func TestNewProjectMakesItsMainSession(t *testing.T) {
	ctx := context.Background()
	m := newStubManager(t, newStubProvider(), nil)
	sub := m.Subscribe(session.SubscribeOptions{})
	defer sub.Close()
	root := filepath.Join(t.TempDir(), "Ejemplo")
	p, main, err := m.NewProject(ctx, session.NewProjectRequest{Name: " Ejemplo ", Root: root, MakeRoot: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Ejemplo" || p.MainSessionID == nil || *p.MainSessionID != main.ID() {
		t.Fatalf("project %+v, main %s", p, main.ID())
	}
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		t.Fatalf("root not made: %v", err)
	}
	s, ok := m.Session(main.ID())
	if !ok || s.Name != "Ejemplo" || s.FullPath != root || s.ProjectID == nil || *s.ProjectID != p.ID || s.Status != koewire.SessionStatusStopped {
		t.Fatalf("main session %+v", s)
	}
	if len(m.Running()) != 0 {
		t.Fatalf("running %v", m.Running())
	}

	// The events, in order: the session, then the project that names it.
	var order []string
	for len(order) < 2 {
		ev := nextEvent(t, sub)
		switch f := ev.Frame.(type) {
		case *koewire.SessionUpsert:
			if f.Session.ID == main.ID() {
				order = append(order, "session")
			}
		case *koewire.ProjectUpsert:
			if f.Project.MainSessionID == nil || *f.Project.MainSessionID != main.ID() {
				t.Fatalf("project.upsert without its main session: %+v", f.Project)
			}
			order = append(order, "project")
		}
	}
	if order[0] != "session" || order[1] != "project" {
		t.Fatalf("events %v, want the session before the project", order)
	}
}

// The main session is the one asked for: its name, a folder inside the
// root, started.
func TestNewProjectMainSessionAsAsked(t *testing.T) {
	ctx := context.Background()
	m := newStubManager(t, newStubProvider(), nil)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	p, main, err := m.NewProject(ctx, session.NewProjectRequest{Name: "Web", Root: root,
		Main: session.CreateRequest{Name: "Backend", Cwd: "api"}, Start: true})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := m.Session(main.ID())
	if s.Name != "Backend" || s.FullPath != filepath.Join(root, "api") || *p.MainSessionID != s.ID {
		t.Fatalf("main session %+v", s)
	}
	if running := m.Running(); len(running) != 1 || running[0] != s.ID {
		t.Fatalf("running %v, want the main session", running)
	}
	if n := len(m.Sessions()); n != 1 {
		t.Fatalf("%d sessions, want only the main one", n)
	}
}

// A project is made when no agent is installed (the welcome): its main
// session is saved on the default agent, and starting it says what is
// missing, as for any session whose agent is not installed.
func TestNewProjectWithoutAgentInstalled(t *testing.T) {
	ctx := context.Background()
	claude := provider.AgentInfo{ID: "claude_code", Kind: koewire.AgentProviderClaudeCode, Name: "Claude Code",
		UnavailableText: texts.AgentNotFound("Claude Code", "claude")}
	stub := newStubProvider()
	stub.openErr = provider.AgentNotInstalledError(claude)
	m := newStubManager(t, stub, func(c *session.Config) { c.Agents = listCatalog{claude} })
	if _, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true}); !errors.Is(err, provider.ErrAgentNotInstalled) {
		t.Fatalf("a session without its agent installed: %v", err)
	}

	p, main, err := m.NewProject(ctx, session.NewProjectRequest{Name: "Web", Root: t.TempDir()})
	if err != nil {
		t.Fatalf("NewProject without an agent installed: %v", err)
	}
	s, _ := m.Session(main.ID())
	if s.Provider == nil || *s.Provider != koewire.AgentProviderClaudeCode || *p.MainSessionID != s.ID {
		t.Fatalf("main session %+v", s)
	}

	// Started at once: both saved, the start's refusal returned.
	p2, main2, err := m.NewProject(ctx, session.NewProjectRequest{Name: "Api", Root: t.TempDir(), Start: true})
	if !errors.Is(err, provider.ErrAgentNotInstalled) || main2.ID() == "" || p2.ID == "" {
		t.Fatalf("NewProject started without an agent: %v, %+v", err, main2)
	}
	if _, ok := m.Project(p2.ID); !ok {
		t.Fatal("the project went with its failed start")
	}
	if _, ok := m.Session(main2.ID()); !ok {
		t.Fatal("the main session went with its failed start")
	}
}

// With no agent installed, the main session takes the default agent of
// sessions that the settings name, when the engine runs its kind, before
// the engine's first provider: the agent the user chose is the one that
// says what is missing. One the engine does not know gives way to the
// first provider.
func TestNewProjectWithoutAgentInstalledTakesTheSettingsAgent(t *testing.T) {
	ctx := context.Background()
	none := fourAgents()
	for i := range none {
		none[i].Available = false
	}
	e := newLaunchEngine(t, none)
	e.d.session = "gemini"
	_, main, err := e.m.NewProject(ctx, session.NewProjectRequest{Name: "Web", Root: t.TempDir()})
	if err != nil {
		t.Fatalf("NewProject with the settings' agent not installed: %v", err)
	}
	s, _ := e.m.Session(main.ID())
	if s.Provider == nil || *s.Provider != koewire.AgentProviderAcp || s.Agent == nil || *s.Agent != "gemini" {
		t.Fatalf("main session %+v, want the settings' agent", s)
	}

	e.d.session = "no-such-agent"
	_, main, err = e.m.NewProject(ctx, session.NewProjectRequest{Name: "Api", Root: t.TempDir()})
	if err != nil {
		t.Fatalf("NewProject with an unknown agent in the settings: %v", err)
	}
	s, _ = e.m.Session(main.ID())
	if s.Provider == nil || *s.Provider != koewire.AgentProviderClaudeCode || s.Agent != nil {
		t.Fatalf("main session %+v, want the first provider", s)
	}
}

// A refusal saves nothing, makes no folder and publishes nothing.
func TestNewProjectRefusalsLeaveNothing(t *testing.T) {
	ctx := context.Background()
	notFound := texts.AgentNotFound("codex", "codex")
	m := newStubManager(t, newStubProvider(), func(c *session.Config) {
		c.Agents = listCatalog{
			{ID: "claude_code", Kind: koewire.AgentProviderClaudeCode, Name: "Claude Code", Available: true},
			{ID: "codex", Kind: koewire.AgentProviderCodex, Name: "Codex", UnavailableText: notFound},
		}
	})
	sub := m.Subscribe(session.SubscribeOptions{})
	defer sub.Close()
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "new")
	isFolderError := func(err error) bool {
		var fe *session.FolderError
		return errors.As(err, &fe)
	}
	// A folder that exists, outside the root: the main session lives in
	// the project's folder (the root or one inside it).
	outside := filepath.Join(dir, "elsewhere")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	isOutside := func(err error) bool { return isFolderError(err) && errors.Is(err, session.ErrOutsideRoot) }
	for _, c := range []struct {
		what string
		req  session.NewProjectRequest
		is   func(error) bool
	}{
		{"Koe as a name", session.NewProjectRequest{Name: "K.O.E"}, func(err error) bool {
			return errors.Is(err, session.ErrProjectName) && errors.Is(err, session.ErrNameReserved)
		}},
		{"a name too long", session.NewProjectRequest{Name: strings.Repeat("x", session.MaxSessionName+1)}, func(err error) bool {
			return errors.Is(err, session.ErrProjectName) && errors.Is(err, session.ErrNameTooLong)
		}},
		{"a main session's name", session.NewProjectRequest{Name: "Web", Main: session.CreateRequest{Name: "a ⟦b⟧"}}, session.IsNameError},
		{"an agent not installed", session.NewProjectRequest{Name: "Web", Main: session.CreateRequest{Agent: "codex"}}, func(err error) bool {
			return errors.Is(err, provider.ErrAgentNotInstalled)
		}},
		{"a missing subfolder", session.NewProjectRequest{Name: "Web", Main: session.CreateRequest{Cwd: "missing"}}, isFolderError},
		{"a root that is a file", session.NewProjectRequest{Name: "Web", Root: file}, isFolderError},
		{"a folder outside the root", session.NewProjectRequest{Name: "Web", Main: session.CreateRequest{Cwd: outside}}, isOutside},
		{"a relative folder out of the root", session.NewProjectRequest{Name: "Web", Main: session.CreateRequest{Cwd: "../elsewhere"}}, isOutside},
	} {
		req := c.req
		if req.Root == "" {
			req.Root = root
		}
		req.MakeRoot = true
		p, main, err := m.NewProject(ctx, req)
		if !c.is(err) || p.ID != "" || main.ID() != "" {
			t.Errorf("%s: %v, %+v, %+v", c.what, err, p, main)
		}
		if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the root was made (%v)", c.what, err)
		}
	}
	if len(m.Projects()) != 0 || len(m.Sessions()) != 0 {
		t.Errorf("after the refusals: %d projects, %d sessions", len(m.Projects()), len(m.Sessions()))
	}
	if n := sub.Pending(); n != 0 {
		t.Errorf("%d events published by refusals", n)
	}
}

// The main session's folder may be given absolute when it is inside the
// root.
func TestNewProjectMainSessionInsideTheRootAbsolute(t *testing.T) {
	m := newStubManager(t, newStubProvider(), nil)
	root := t.TempDir()
	api := filepath.Join(root, "api")
	if err := os.Mkdir(api, 0o755); err != nil {
		t.Fatal(err)
	}
	_, main, err := m.NewProject(context.Background(), session.NewProjectRequest{Name: "Web", Root: root,
		Main: session.CreateRequest{Cwd: api}})
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := m.Session(main.ID()); s.FullPath != api {
		t.Fatalf("main session in %q, want %q", s.FullPath, api)
	}
}

// A root NewProject made goes again when the project cannot be saved,
// with every folder it made for it; a root that was there stays.
func TestNewProjectUnsavedRemovesTheRootItMade(t *testing.T) {
	state := t.TempDir()
	m := newStubManager(t, newStubProvider(), func(c *session.Config) { c.StateDir = state })
	// The registry cannot be written: a folder, not empty, where its file
	// goes, so the write's rename fails on every system.
	registry := filepath.Join(state, session.RegistryFile)
	if err := os.Remove(registry); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(registry, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	parent := filepath.Join(dir, "projects")
	root := filepath.Join(parent, "web")
	p, main, err := m.NewProject(context.Background(), session.NewProjectRequest{Name: "Web", Root: root, MakeRoot: true})
	if err == nil || p.ID != "" || main.ID() != "" {
		t.Fatalf("NewProject with a registry that cannot be written: %v, %+v, %+v", err, p, main)
	}
	if _, err := os.Stat(parent); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the folders made for the root stay: %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("a folder that was there went: %v", err)
	}

	existing := t.TempDir()
	if _, _, err := m.NewProject(context.Background(), session.NewProjectRequest{Name: "Api", Root: existing, MakeRoot: true}); err == nil {
		t.Fatal("NewProject saved with a registry that cannot be written")
	}
	if _, err := os.Stat(existing); err != nil {
		t.Fatalf("a root that was there went: %v", err)
	}
	if len(m.Projects()) != 0 || len(m.Sessions()) != 0 {
		t.Fatalf("%d projects, %d sessions", len(m.Projects()), len(m.Sessions()))
	}
}

// A project's name is its main session's: a rename takes only a name a
// session can take, and a refused one changes nothing.
func TestUpdateProjectNameItsMainSessionTakes(t *testing.T) {
	m := newStubManager(t, newStubProvider(), nil)
	p, _, err := m.NewProject(context.Background(), session.NewProjectRequest{Name: "Web", Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Koe", strings.Repeat("x", session.MaxSessionName+1), "[KoeCode] web"} {
		if err := m.UpdateProject(p.ID, func(p *koewire.Project) { p.Name = name }); !errors.Is(err, session.ErrProjectName) {
			t.Errorf("rename to %q: %v", name, err)
		}
	}
	if got, _ := m.Project(p.ID); got.Name != "Web" {
		t.Errorf("name after refused renames: %q", got.Name)
	}
}

// nextEvent is sub's next event, failing the test after 5 s.
func nextEvent(t *testing.T, sub *session.Subscription) session.Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ev, err := sub.Next(ctx)
	if err != nil {
		t.Fatalf("no event: %v", err)
	}
	return ev
}

func TestRestoreMainSessions(t *testing.T) {
	dir := t.TempDir()
	store, _, err := session.OpenStore(dir, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	a, b := t.TempDir(), t.TempDir()
	for _, p := range []koewire.Project{{ID: "a", Name: "Several", RootDirectory: &a}, {ID: "b", Name: "Single", RootDirectory: &b}, {ID: "c", Name: "Empty"}} {
		if err := store.PutProject(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []koewire.Session{
		{ID: "one", ProjectID: new("a"), Name: "API", FullPath: a},
		{ID: "two", ProjectID: new("a"), Name: "UI", FullPath: a},
		{ID: "three", ProjectID: new("b"), Name: "Single", FullPath: b},
	} {
		if err := store.PutSession(session.Record{Session: s}); err != nil {
			t.Fatal(err)
		}
	}
	var saved string
	for round := range 2 {
		m := newStubManager(t, newStubProvider(), func(cfg *session.Config) { cfg.StateDir = dir })
		first, _ := m.Project("a")
		second, _ := m.Project("b")
		empty, _ := m.Project("c")
		if len(m.Sessions()) != 4 || first.MainSessionID == nil || second.MainSessionID == nil || *second.MainSessionID != "three" || empty.RootDirectory != nil || empty.MainSessionID != nil {
			t.Fatalf("registry: %+v", m.Store().Snapshot())
		}
		main, ok := m.Session(*first.MainSessionID)
		if !ok || main.Status != koewire.SessionStatusStopped || main.Name != "Several" || main.FullPath != a || main.ProjectID == nil || *main.ProjectID != "a" {
			t.Fatalf("main: %+v", main)
		}
		if err := m.MoveSession(main.ID, "b"); !errors.Is(err, session.ErrMainSession) {
			t.Fatal(err)
		}
		if err := m.Delete(t.Context(), main.ID); !errors.Is(err, session.ErrMainSession) {
			t.Fatal(err)
		}
		if err := m.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(store.Path())
		if err != nil {
			t.Fatal(err)
		}
		if round == 1 && saved != string(data) {
			t.Fatal("second startup changed registry")
		}
		saved = string(data)
	}
}

func TestMainOnImportAndFolderChange(t *testing.T) {
	m := newStubManager(t, newStubProvider(), nil)
	p := koewire.Project{ID: "legacy", Name: "Demo", MainSessionID: new("missing")}
	root := t.TempDir()
	rec := session.Record{Session: koewire.Session{ID: "work", Name: "Backend", FullPath: root}}
	if _, err := m.ReplaceProject(p, []session.Record{rec}); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Project(p.ID)
	if got.RootDirectory == nil || *got.RootDirectory != root || got.MainSessionID == nil || *got.MainSessionID == "work" || len(m.Sessions()) != 2 {
		t.Fatalf("import: %+v", got)
	}
	if _, err := m.ReplaceProject(koewire.Project{ID: "other", Name: "Other"}, []session.Record{{Session: koewire.Session{ID: *got.MainSessionID}}}); !errors.Is(err, session.ErrMainSession) {
		t.Fatalf("import took main: %v", err)
	}
	empty, err := m.CreateProject(koewire.Project{Name: "Empty"})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.UpdateProject(empty.ID, func(project *koewire.Project) { project.RootDirectory = &root }); err != nil {
		t.Fatal(err)
	}
	updated, _ := m.Project(empty.ID)
	if updated.MainSessionID == nil || len(m.Sessions()) != 3 {
		t.Fatalf("updated: %+v", updated)
	}
}
