// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// «New session» in a project it creates sends its session in
// project.create (main_session): the project's one session is that one,
// named, in its folder and started, with no session.create nor
// project.update after it. A main session the engine cannot make (a folder
// missing or outside the root, an agent it does not run) makes nothing,
// not even the folder.
func TestKoeWireProjectCreateWithItsMainSession(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	api := filepath.Join(f.cwd, "api")
	if err := os.Mkdir(api, 0o755); err != nil {
		t.Fatal(err)
	}
	name, cwd, start := "Backend", "api", true
	res := rpctest.Decode[koewire.ProjectCreateResult](t, a.Call(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{
		Name: "Web", RootDirectory: f.cwd, MainSession: &koewire.ProjectMainSession{Name: &name, Cwd: &cwd, Start: &start}}))
	if res.Project.MainSessionID == nil || *res.Project.MainSessionID != res.Session.ID ||
		res.Session.Name != "Backend" || res.Session.FullPath != api {
		t.Fatalf("project %+v, main session %+v", res.Project, res.Session)
	}
	waitSessionRunning(t, a, res.Session.ID)
	if n := len(f.m.Sessions()); n != 1 {
		t.Fatalf("%d sessions, want the main one alone", n)
	}

	root := filepath.Join(t.TempDir(), "new")
	// A folder that exists outside the root: the main session lives in the
	// project's folder.
	outside, up := t.TempDir(), "../"+filepath.Base(f.cwd)
	missing, unknown := "missing", "no-such-agent"
	for _, c := range []struct {
		main   koewire.ProjectMainSession
		code   koewire.RPCErrorCode
		detail string
		arg    string
		value  string
	}{
		{main: koewire.ProjectMainSession{Cwd: &missing}, code: koewire.RPCErrorCodeInvalidParams, detail: texts.CodeProjectBadPath},
		{main: koewire.ProjectMainSession{Cwd: &outside}, code: koewire.RPCErrorCodeInvalidParams, detail: texts.CodeProjectBadPath, arg: "path", value: outside},
		{main: koewire.ProjectMainSession{Cwd: &up}, code: koewire.RPCErrorCodeInvalidParams, detail: texts.CodeProjectBadPath},
		// An engine without the catalogue runs no agent by its id: the
		// refusal names it.
		{main: koewire.ProjectMainSession{Agent: &unknown}, code: koewire.RPCErrorCodeUnavailable, detail: texts.CodeProviderUnavailable, arg: "agent", value: unknown},
	} {
		main := c.main
		res := a.Call(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{Name: "Api", RootDirectory: root, MainSession: &main})
		if res.Error == nil || res.Error.Code != c.code || res.Error.Detail == nil || res.Error.Detail.Code != c.detail {
			t.Errorf("project.create with %+v: %+v", c.main, res)
		} else if c.arg != "" && res.Error.Detail.Args[c.arg] != c.value {
			t.Errorf("project.create with %+v: %s %v, want %q", c.main, c.arg, res.Error.Detail.Args[c.arg], c.value)
		}
		if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the folder of a refused project was made: %v", err)
		}
	}
	if n := len(f.m.Projects()); n != 1 {
		t.Fatalf("%d projects after the refusals", n)
	}
}

// main_session.model is session.create's: the main session keeps it, the
// project's model stays as given, and without it the session takes the
// project's. One the agent does not offer is taken as session.create takes
// it: the agent says so when it starts.
func TestKoeWireProjectCreateMainSessionModel(t *testing.T) {
	f := newDispatchFixtureWith(t, script.Script{}, func(c *session.Config) { c.Agents = setupCatalog() })
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	kept := func(id string) string {
		rec, _ := f.m.Store().Session(id)
		return rec.Model
	}
	for _, c := range []struct {
		name           string
		project, model *string
		want           string
	}{
		{name: "none"},
		{name: "the project's", project: new("opus"), want: "opus"},
		{name: "its own", project: new("opus"), model: new("sonnet"), want: "sonnet"},
		{name: "its own alone", model: new("sonnet"), want: "sonnet"},
		{name: "not offered", project: new("opus"), model: new("gpt-5.5"), want: "gpt-5.5"},
	} {
		params := &koewire.ProjectCreateParams{Name: "Web", RootDirectory: t.TempDir(), Model: c.project,
			MainSession: &koewire.ProjectMainSession{Model: c.model}}
		if c.project != nil {
			params.Agent = new("claude_code")
		}
		res := rpctest.Decode[koewire.ProjectCreateResult](t, a.Call(koewire.MethodProjectCreate, params))
		if got := kept(res.Session.ID); got != c.want {
			t.Errorf("%s: main session's model %q, want %q", c.name, got, c.want)
		}
		if got := optional(res.Project.Model); got != optional(c.project) {
			t.Errorf("%s: project's model %s, want %s", c.name, got, optional(c.project))
		}
		made := rpctest.Decode[koewire.SessionCreateResult](t, a.Call(koewire.MethodSessionCreate,
			&koewire.SessionCreateParams{ProjectID: res.Project.ID, Model: c.model}))
		if got := kept(made.Session.ID); got != c.want {
			t.Errorf("%s: session.create keeps the model %q, want %q as the main session", c.name, got, c.want)
		}
	}
}
