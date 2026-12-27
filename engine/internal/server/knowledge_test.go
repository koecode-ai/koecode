// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// The knowledge base over KoeWire (knowledge.*).

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/knowledge"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// knowledgeProject makes a project of the engine (with id, when not "").
func (f *dispatchFixture) knowledgeProject(t *testing.T, id string) string {
	t.Helper()
	p, err := f.m.CreateProject(koewire.Project{ID: id, Name: "Proyecto", RootDirectory: &f.cwd})
	if err != nil {
		t.Fatal(err)
	}
	return p.ID
}

// knowledge.* over KoeWire: what a client saves is the user's and reviewed, and
// reaches the other clients as knowledge.upsert (a
// project's on its topic, the global ones on the engine's); list, get,
// search, set_kind, mark_reviewed and delete; conflict, invalid_params and
// not_found.
func TestKoeWireKnowledge(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	id := f.knowledgeProject(t, "")
	projectScope := koewire.KnowledgeScopeProject

	call := func(method string, params any) *koewire.RPCResult {
		t.Helper()
		return a.Call(method, params)
	}
	saved := func(res *koewire.RPCResult) koewire.KnowledgeEntry {
		t.Helper()
		v, err := koewire.RPCKnowledgeSave.ParseResult(res)
		if err != nil {
			t.Fatalf("knowledge.save: %v (%+v)", err, res.Error)
		}
		return v.Entry
	}
	code := func(res *koewire.RPCResult, want koewire.RPCErrorCode) {
		t.Helper()
		if res.Error == nil || res.Error.Code != want {
			t.Fatalf("result %+v, want %s", res, want)
		}
	}

	// A procedure in the project: its folder, the user's, an event to b.
	proc := saved(call(koewire.MethodKnowledgeSave, &koewire.KnowledgeSaveParams{
		Scope: projectScope, ProjectID: &id, Kind: ptr(koewire.KnowledgeKindProcedure),
		Title: ptr("Publicar una versión"), Description: ptr("Cuando haya que publicar."),
		Tags: []string{"Release", "release"}, Body: ptr("1. Sube el build.\n"),
	}))
	if proc.Slug != "publicar-una-version" || proc.Author != koewire.KnowledgeAuthorUser || !proc.Reviewed ||
		!slices.Equal(proc.Tags, []string{"release"}) || proc.ID != strings.ToLower(proc.ID) {
		t.Fatalf("saved %+v", proc)
	}
	folder := f.knowledge.Folder(knowledge.Project(id))
	if _, err := os.Stat(filepath.Join(folder, "skills", "publicar-una-version", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	up, _ := testclient.ExpectKoeWire(t, b, func(m *koewire.KnowledgeUpsert) bool { return m.Entry.ID == proc.ID })
	if up.Scope != projectScope || up.ProjectID == nil || *up.ProjectID != id {
		t.Fatalf("knowledge.upsert %+v", up)
	}

	// A global note reaches b too (the engine's topic).
	note := saved(call(koewire.MethodKnowledgeSave, &koewire.KnowledgeSaveParams{
		Scope: koewire.KnowledgeScopeGlobal, Kind: ptr(koewire.KnowledgeKindNote),
		Title: ptr("Por qué MessagePack"), Description: ptr("Antes de cambiar el códec."), Body: ptr("Es más compacto.\n"),
	}))
	if up, _ := testclient.ExpectKoeWire(t, b, func(m *koewire.KnowledgeUpsert) bool { return m.Entry.ID == note.ID }); up.Scope != koewire.KnowledgeScopeGlobal || up.ProjectID != nil {
		t.Fatalf("global knowledge.upsert %+v", up)
	}

	// list, get and search.
	res := call(koewire.MethodKnowledgeList, &koewire.KnowledgeListParams{Scope: projectScope, ProjectID: &id})
	list, err := koewire.RPCKnowledgeList.ParseResult(res)
	if err != nil || len(list.Entries) != 1 || list.Entries[0].ID != proc.ID {
		t.Fatalf("knowledge.list %+v %v", list, err)
	}
	got, err := koewire.RPCKnowledgeGet.ParseResult(call(koewire.MethodKnowledgeGet, &koewire.KnowledgeGetParams{Scope: projectScope, ProjectID: &id, EntryID: strings.ToUpper(proc.ID)}))
	if err != nil || got.Body != "1. Sube el build." || len(got.Files) != 0 {
		t.Fatalf("knowledge.get %+v %v", got, err)
	}
	found, err := koewire.RPCKnowledgeSearch.ParseResult(call(koewire.MethodKnowledgeSearch, &koewire.KnowledgeSearchParams{Query: "publicar", ProjectID: &id}))
	if err != nil || len(found.Hits) != 1 || found.Hits[0].Entry.ID != proc.ID || found.Hits[0].Scope != projectScope {
		t.Fatalf("knowledge.search %+v %v", found, err)
	}
	both, err := koewire.RPCKnowledgeSearch.ParseResult(call(koewire.MethodKnowledgeSearch, &koewire.KnowledgeSearchParams{Query: "cambiar", ProjectID: &id}))
	if err != nil || len(both.Hits) != 1 || both.Hits[0].Entry.ID != note.ID {
		t.Fatalf("search of the global note %+v %v", both, err)
	}
	if only, err := koewire.RPCKnowledgeSearch.ParseResult(call(koewire.MethodKnowledgeSearch, &koewire.KnowledgeSearchParams{Query: "cambiar", Scope: &projectScope, ProjectID: &id})); err != nil || len(only.Hits) != 0 {
		t.Fatalf("search of the project only %+v", only)
	}

	// The rules of save.
	code(call(koewire.MethodKnowledgeSave, &koewire.KnowledgeSaveParams{
		Scope: projectScope, ProjectID: &id, EntryID: &note.ID, Slug: ptr("publicar-una-version"),
	}), koewire.RPCErrorCodeNotFound) // the note is global, not the project's
	code(call(koewire.MethodKnowledgeSave, &koewire.KnowledgeSaveParams{
		Scope: projectScope, ProjectID: &id, Kind: ptr(koewire.KnowledgeKindNote), Slug: ptr("publicar-una-version"),
		Title: ptr("Otra"), Description: ptr("Otra."), Body: ptr("x"),
	}), koewire.RPCErrorCodeConflict)
	res = call(koewire.MethodKnowledgeSave, &koewire.KnowledgeSaveParams{
		Scope: projectScope, ProjectID: &id, Kind: ptr(koewire.KnowledgeKindNote), Description: ptr("Otra."), Body: ptr("x"),
	})
	code(res, koewire.RPCErrorCodeInvalidParams)
	if res.Error.Message != knowledge.ErrTitleRequired.Error() {
		t.Fatalf("missing title: %q", res.Error.Message)
	}
	unknown := unknownProject
	code(call(koewire.MethodKnowledgeList, &koewire.KnowledgeListParams{Scope: projectScope, ProjectID: &unknown}), koewire.RPCErrorCodeNotFound)
	code(call(koewire.MethodKnowledgeSave, &koewire.KnowledgeSaveParams{
		Scope: projectScope, ProjectID: &unknown, Kind: ptr(koewire.KnowledgeKindNote), Title: ptr("T"), Description: ptr("D"), Body: ptr("x"),
	}), koewire.RPCErrorCodeNotFound)
	if _, err := os.Stat(f.knowledge.Folder(knowledge.Project(unknown))); !os.IsNotExist(err) {
		t.Fatalf("folder of an unknown project: %v", err)
	}

	// set_kind keeps author and mark; mark_reviewed an agent's entry.
	kind, err := koewire.RPCKnowledgeSetKind.ParseResult(call(koewire.MethodKnowledgeSetKind, &koewire.KnowledgeSetKindParams{Scope: projectScope, ProjectID: &id, EntryID: proc.ID, Kind: koewire.KnowledgeKindNote}))
	if err != nil || kind.Entry.Kind != koewire.KnowledgeKindNote || kind.Entry.Author != koewire.KnowledgeAuthorUser || !kind.Entry.Reviewed {
		t.Fatalf("knowledge.set_kind %+v %v", kind, err)
	}
	if _, err := os.Stat(filepath.Join(folder, "notes", "publicar-una-version", "NOTE.md")); err != nil {
		t.Fatal(err)
	}
	agent, err := f.knowledge.Save(knowledge.Global(), knowledge.Draft{
		Kind: ptr(koewire.KnowledgeKindNote), Title: ptr("De un agente"), Description: ptr("Sin revisar."), Body: ptr("x"),
	}, knowledge.Author{Kind: koewire.KnowledgeAuthorOrchestrator})
	if err != nil || agent.Reviewed {
		t.Fatalf("agent's entry %+v %v", agent, err)
	}
	marked, err := koewire.RPCKnowledgeMarkReviewed.ParseResult(call(koewire.MethodKnowledgeMarkReviewed, &koewire.KnowledgeMarkReviewedParams{Scope: koewire.KnowledgeScopeGlobal, EntryID: agent.ID}))
	if err != nil || !marked.Entry.Reviewed || marked.Entry.Author != koewire.KnowledgeAuthorOrchestrator {
		t.Fatalf("knowledge.mark_reviewed %+v %v", marked, err)
	}

	// delete: knowledge.removed; a second time, not_found.
	if res := call(koewire.MethodKnowledgeDelete, &koewire.KnowledgeDeleteParams{Scope: projectScope, ProjectID: &id, EntryID: proc.ID}); res.Error != nil {
		t.Fatalf("knowledge.delete %+v", res.Error)
	}
	rm, _ := testclient.ExpectKoeWire(t, b, func(m *koewire.KnowledgeRemoved) bool { return m.EntryID == proc.ID })
	if rm.Scope != projectScope || rm.ProjectID == nil || *rm.ProjectID != id {
		t.Fatalf("knowledge.removed %+v", rm)
	}
	code(call(koewire.MethodKnowledgeDelete, &koewire.KnowledgeDeleteParams{Scope: projectScope, ProjectID: &id, EntryID: proc.ID}), koewire.RPCErrorCodeNotFound)
}

// A session's process cannot use the knowledge base.
func TestKoeWireKnowledgeSessionRole(t *testing.T) {
	f := newFixture(t, func(c *server.Config) {
		c.SessionOf = func(pid int) (string, bool) { return "s-1", pid == os.Getpid() }
	})
	c, _ := testclient.HelloKoeWire(t, f.dialLocal(t), true)
	c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	for _, m := range []string{koewire.MethodKnowledgeList, koewire.MethodKnowledgeSave, koewire.MethodKnowledgeSearch} {
		if res := c.Call(m, nil); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
			t.Fatalf("%s by a session process: %+v", m, res)
		}
	}
}
