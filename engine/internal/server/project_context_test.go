// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// The project's context over KoeWire (project.set_context).

import (
	"os"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

const unknownProject = "00000000-0000-4000-8000-000000000000"

// project.set_context sanitizes, records the user's change and publishes
// it with a higher rev; the same text changes nothing, a blank one clears
// it, and an unknown project is not_found.
func TestKoeWireProjectSetContext(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), false)

	created, err := koewire.RPCProjectCreate.ParseResult(a.Call(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: f.cwd}))
	if err != nil {
		t.Fatal(err)
	}
	id := created.Project.ID
	set := func(projectID, text string) (*koewire.RPCResult, koewire.Project) {
		t.Helper()
		res := a.Call(koewire.MethodProjectSetContext, &koewire.ProjectSetContextParams{ProjectID: projectID, Context: text})
		if res.Error != nil {
			return res, koewire.Project{}
		}
		v, err := koewire.RPCProjectSetContext.ParseResult(res)
		if err != nil {
			t.Fatal(err)
		}
		return res, v.Project
	}

	before := time.Now().UnixMilli()
	_, got := set(id, "  Contexto\x00 del\x1b proyecto\n\tcon tab \n")
	if got.Context == nil || *got.Context != "Contexto del proyecto\n\tcon tab" || got.ContextUpdatedBy == nil || *got.ContextUpdatedBy != "user" ||
		got.ContextUpdatedAt == nil || *got.ContextUpdatedAt < before || got.Rev <= created.Project.Rev {
		t.Fatalf("set_context %+v", got)
	}
	up, _ := testclient.ExpectKoeWire(t, b, func(m *koewire.ProjectUpsert) bool { return m.Project.ID == id && m.Project.Context != nil })
	if up.Project.Rev != got.Rev || *up.Project.Context != *got.Context {
		t.Fatalf("project.upsert %+v, want rev %d", up.Project, got.Rev)
	}

	// The same text once sanitized: no change, no event.
	_, same := set(strings.ToUpper(id), "Contexto del proyecto\n\tcon tab\x07")
	if same.Rev != got.Rev || *same.ContextUpdatedAt != *got.ContextUpdatedAt {
		t.Fatalf("unchanged text changed the project: %+v", same)
	}
	if err := f.srv.Publish(session.Topic{Kind: session.TopicEngine}, &koewire.EngineNotice{Level: koewire.EngineNoticeLevelInfo, Message: texts.SessionActionFailed("después")}); err != nil {
		t.Fatal(err)
	}
	for {
		fr, _, err := b.Frame(ctxT(t))
		if err != nil {
			t.Fatal(err)
		}
		if u, ok := fr.Msg.(*koewire.ProjectUpsert); ok {
			t.Fatalf("an unchanged context sent project.upsert %+v", u.Project)
		}
		if _, ok := fr.Msg.(*koewire.EngineNotice); ok {
			break
		}
	}

	// A blank text clears it.
	_, cleared := set(id, " \n\t ")
	if cleared.Context != nil || cleared.Rev <= got.Rev {
		t.Fatalf("cleared %+v", cleared)
	}
	if up, _ := testclient.ExpectKoeWire(t, b, func(m *koewire.ProjectUpsert) bool { return m.Project.ID == id }); up.Project.Context != nil {
		t.Fatalf("project.upsert after clearing %+v", up.Project)
	}
	if p, _ := f.m.Project(id); p.Context != nil {
		t.Fatalf("stored context %q", *p.Context)
	}

	if res, _ := set(unknownProject, "x"); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Fatalf("unknown project: %+v", res)
	}
}

// A session's process cannot set a project's context.
func TestKoeWireProjectSetContextSessionRole(t *testing.T) {
	f := newFixture(t, func(c *server.Config) {
		c.SessionOf = func(pid int) (string, bool) { return "s-1", pid == os.Getpid() }
	})
	c, _ := testclient.HelloKoeWire(t, f.dialLocal(t), true)
	c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	if res := c.Call(koewire.MethodProjectSetContext, nil); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("project.set_context by a session process: %+v", res)
	}
}
