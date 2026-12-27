// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// Every project has its main session from the moment it exists: the engine
// makes it with the project (project.create, Koe's create_project), in one
// write, so no project is left for a client to complete and no client
// ever sees a project without it.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// A project one client creates reaches another, without it asking, with
// its main session: the session's session.upsert first, then the
// project's project.upsert with main_session_id, and never a
// project.upsert without it. The answer carries the session too.
func TestKoeWireProjectCreateMakesItsMainSession(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), false)

	res := rpctest.Decode[koewire.ProjectCreateResult](t, a.Call(koewire.MethodProjectCreate,
		&koewire.ProjectCreateParams{Name: "Ejemplo", RootDirectory: f.cwd}))
	created := res.Project
	if created.MainSessionID == nil || res.Session.ID != *created.MainSessionID {
		t.Fatalf("project.create answered a project without its main session: %+v, %+v", created, res.Session)
	}
	mainID := *created.MainSessionID
	s := res.Session
	if s.Name != "Ejemplo" || s.FullPath != f.cwd || s.ProjectID == nil || *s.ProjectID != created.ID ||
		s.Kind != koewire.SessionKindAgent || s.Status != koewire.SessionStatusStopped {
		t.Fatalf("main session %+v", s)
	}
	var seen []string
	for !slices.Contains(seen, "project") {
		fr, _, err := b.Frame(testutil.Context(t, testclient.CallWait))
		if err != nil {
			t.Fatalf("waiting for the project: %v (seen %v)", err, seen)
		}
		switch m := fr.Msg.(type) {
		case *koewire.SessionUpsert:
			if m.Session.ID == mainID {
				seen = append(seen, "session")
			}
		case *koewire.ProjectUpsert:
			if m.Project.ID != created.ID {
				continue
			}
			if m.Project.MainSessionID == nil || *m.Project.MainSessionID != mainID {
				t.Fatalf("project.upsert without its main session: %+v", m.Project)
			}
			seen = append(seen, "project")
		}
	}
	if !slices.Equal(seen, []string{"session", "project"}) {
		t.Fatalf("events %v, want the main session's before the project's", seen)
	}
	if len(f.m.Running()) != 0 {
		t.Fatalf("the main session started: %v", f.m.Running())
	}
}

// A refused project.create saves nothing, makes no folder and announces
// nothing; a name the main session cannot carry is refused as the
// project's.
func TestKoeWireProjectCreateRefusedLeavesNothing(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	root := filepath.Join(t.TempDir(), "new")
	res, before := a.CallKeep(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{Name: "Koe", RootDirectory: root})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams || res.Error.Detail == nil ||
		res.Error.Detail.Code != texts.CodeProjectNameNotAllowed {
		t.Fatalf("project.create Koe: %+v", res)
	}
	for _, fr := range before {
		switch fr.Msg.(type) {
		case *koewire.ProjectUpsert, *koewire.SessionUpsert, *koewire.ProjectRemoved, *koewire.SessionRemoved:
			t.Errorf("a refused project.create announced %T", fr.Msg)
		}
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder of a refused project was made: %v", err)
	}
	if n, m := len(f.m.Projects()), len(f.m.Sessions()); n != 0 || m != 0 {
		t.Fatalf("%d projects, %d sessions after a refused project.create", n, m)
	}
}

// Another main session leaves the one before as a regular session of the
// project, whether it ever ran or not: nothing is deleted.
func TestKoeWireProjectMainSessionReplacedStays(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	created := rpctest.Decode[koewire.ProjectCreateResult](t, a.Call(koewire.MethodProjectCreate,
		&koewire.ProjectCreateParams{Name: "Web", RootDirectory: f.cwd})).Project
	first := *created.MainSessionID

	other := f.createSessionKoeWire(t, a, created.ID)
	res, before := a.CallKeep(koewire.MethodProjectUpdate, &koewire.ProjectUpdateParams{ProjectID: created.ID, MainSessionID: &other})
	if res.Error != nil {
		t.Fatal(res.Error)
	}
	testclient.ExpectKoeWireAfter(t, a, before, func(m *koewire.ProjectUpsert) bool {
		return m.Project.ID == created.ID && m.Project.MainSessionID != nil && *m.Project.MainSessionID == other
	})
	for _, fr := range before {
		if m, is := fr.Msg.(*koewire.SessionRemoved); is {
			t.Errorf("session.removed %s on a change of main session", m.SessionID)
		}
	}
	if s, ok := f.m.Session(first); !ok || s.ProjectID == nil || *s.ProjectID != created.ID {
		t.Fatalf("the main session before, which never ran: %+v, %v", s, ok)
	}
	if p, _ := f.m.Project(created.ID); p.MainSessionID == nil || *p.MainSessionID != other {
		t.Fatalf("project %+v, want main %s", p, other)
	}
}

// project.create works with no agent installed (the welcome): its main
// session is saved on the default agent, which says what is missing when
// it starts.
func TestKoeWireProjectCreateWithoutAgentInstalled(t *testing.T) {
	claude := provider.AgentInfo{ID: "claude_code", Kind: koewire.AgentProviderClaudeCode, Name: "Claude Code",
		UnavailableText: texts.AgentNotFound("Claude Code", "claude")}
	f := newDispatchFixtureWith(t, script.Script{}, func(c *session.Config) { c.Agents = fixedCatalog{claude} })
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	res := a.Call(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{Name: "Web", RootDirectory: f.cwd})
	if res.Error != nil {
		t.Fatalf("project.create without an agent installed: %+v", res.Error)
	}
	created := rpctest.Decode[koewire.ProjectCreateResult](t, res)
	if created.Project.MainSessionID == nil || created.Session.Provider == nil || *created.Session.Provider != koewire.AgentProviderClaudeCode {
		t.Fatalf("project %+v, main session %+v", created.Project, created.Session)
	}
}

// A project's new name is its main session's too: one the session cannot
// take is refused as the project's, and nothing changes.
func TestKoeWireProjectRenameItsMainSessionCannotTake(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	created := rpctest.Decode[koewire.ProjectCreateResult](t, a.Call(koewire.MethodProjectCreate,
		&koewire.ProjectCreateParams{Name: "Web", RootDirectory: f.cwd})).Project
	name := "Koe"
	res := a.Call(koewire.MethodProjectUpdate, &koewire.ProjectUpdateParams{ProjectID: created.ID, Name: &name})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams || res.Error.Detail == nil ||
		res.Error.Detail.Code != texts.CodeProjectNameNotAllowed {
		t.Fatalf("project.update to Koe: %+v", res)
	}
	p, _ := f.m.Project(created.ID)
	s, _ := f.m.Session(*created.MainSessionID)
	if p.Name != "Web" || s.Name != "Web" {
		t.Fatalf("after a refused rename: project %q, main session %q", p.Name, s.Name)
	}
}

// fixedCatalog is an agent catalogue of fixed entries.
type fixedCatalog []provider.AgentInfo

func (c fixedCatalog) List(context.Context) []provider.AgentInfo { return slices.Clone(c) }

func (c fixedCatalog) Lookup(_ context.Context, id string) (provider.AgentInfo, bool) {
	i := slices.IndexFunc(c, func(a provider.AgentInfo) bool { return a.ID == id })
	if i < 0 {
		return provider.AgentInfo{}, false
	}
	return c[i], true
}

func (fixedCatalog) Add(context.Context, string, string, []string) (provider.AgentInfo, error) {
	return provider.AgentInfo{}, errors.New("fixed catalogue")
}

func (fixedCatalog) Remove(context.Context, string) error { return errors.New("fixed catalogue") }
