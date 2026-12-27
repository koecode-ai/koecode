// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package knowledge_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/knowledge"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/busrec"
	"koecode.ai/engine/internal/testutil/denied"
	"koecode.ai/engine/internal/wire/koewire"
)

// clock moves one second each time it is read (whole seconds, so what
// entry.json keeps is what the index had).
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(time.Second)
	return c.t
}

const (
	projectID = "6f1c2a7e-3b9d-4c1e-9a4f-0d2b8e7c5a11"
	unknownID = "0a0b0c0d-0e0f-4a1b-8c2d-3e4f5a6b7c8d"
)

type fixture struct {
	dir   string
	pub   *busrec.Recorder
	clock *clock
	ids   int
	procs []knowledge.Scope
	mu    sync.Mutex
	s     *knowledge.Store
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{dir: filepath.Join(t.TempDir(), knowledge.DirName), pub: &busrec.Recorder{}, clock: &clock{t: time.Unix(1_800_000_000, 0)}}
	f.reopen(t)
	return f
}

// reopen opens the store again on the same folder (an engine restart).
func (f *fixture) reopen(t *testing.T) {
	t.Helper()
	s, err := knowledge.Open(knowledge.Config{
		Dir:           f.dir,
		Publisher:     f.pub,
		ProjectExists: func(id string) bool { return id == projectID },
		ProceduresChanged: func(sc knowledge.Scope) {
			f.mu.Lock()
			f.procs = append(f.procs, sc)
			f.mu.Unlock()
		},
		Now: f.clock.now,
		NewID: func() string {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.ids++
			return fmt.Sprintf("AAAAAAAA-0000-4000-8000-%012d", f.ids)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.s = s
}

func (f *fixture) takeProcs() []knowledge.Scope {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.procs
	f.procs = nil
	return out
}

func ptr[T any](v T) *T { return &v }

func procedure(title, desc, body string) knowledge.Draft {
	return knowledge.Draft{Kind: ptr(koewire.KnowledgeKindProcedure), Title: &title, Description: &desc, Body: &body}
}

func note(title, desc, body string) knowledge.Draft {
	return knowledge.Draft{Kind: ptr(koewire.KnowledgeKindNote), Title: &title, Description: &desc, Body: &body}
}

func (f *fixture) save(t *testing.T, sc knowledge.Scope, d knowledge.Draft) koewire.KnowledgeEntry {
	t.Helper()
	e, err := f.s.Save(sc, d, knowledge.User)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// A procedure is a skill folder with SKILL.md, entry.json in the
// app's format and the plugin manifest.
func TestSaveCreatesPluginFolder(t *testing.T) {
	f := newFixture(t)
	e := f.save(t, knowledge.Global(), procedure("Publicar una versión", `Cuando hay que "publicar"`, "\n1. Etiquetar\n2. Subir\n"))

	if e.ID != "aaaaaaaa-0000-4000-8000-000000000001" || e.Slug != "publicar-una-version" || e.Kind != koewire.KnowledgeKindProcedure {
		t.Fatalf("entry = %+v", e)
	}
	if e.Author != koewire.KnowledgeAuthorUser || e.AuthorSession != nil || !e.Reviewed {
		t.Fatalf("author/reviewed = %v %v %v", e.Author, e.AuthorSession, e.Reviewed)
	}
	if e.CreatedAt != e.UpdatedAt || e.CreatedAt != 1_800_000_001_000 || len(e.Tags) != 0 || e.Tags == nil {
		t.Fatalf("dates/tags = %d %d %v", e.CreatedAt, e.UpdatedAt, e.Tags)
	}

	folder := filepath.Join(f.dir, "global", "skills", "publicar-una-version")
	wantDoc := "---\nname: publicar-una-version\ndescription: \"Cuando hay que \\\"publicar\\\"\"\n---\n\n1. Etiquetar\n2. Subir\n"
	if got := readFile(t, filepath.Join(folder, "SKILL.md")); got != wantDoc {
		t.Fatalf("SKILL.md = %q, want %q", got, wantDoc)
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(folder, "entry.json"))), &meta); err != nil {
		t.Fatal(err)
	}
	wantMeta := map[string]any{
		"id": "AAAAAAAA-0000-4000-8000-000000000001", "kind": "procedure", "slug": "publicar-una-version",
		"title": "Publicar una versión", "description": `Cuando hay que "publicar"`, "tags": []any{},
		"createdAt": "2027-01-15T08:00:01Z", "updatedAt": "2027-01-15T08:00:01Z",
		"author": map[string]any{"user": map[string]any{}}, "reviewed": true,
	}
	if !reflect.DeepEqual(meta, wantMeta) {
		t.Fatalf("entry.json = %v\nwant %v", meta, wantMeta)
	}
	var man map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(f.dir, "global", ".claude-plugin", "plugin.json"))), &man); err != nil {
		t.Fatal(err)
	}
	if man["name"] != "global" || man["version"] != "1.0.0" {
		t.Fatalf("plugin.json = %v", man)
	}

	evs := f.pub.Take()
	if len(evs) != 1 || evs[0].Topic != (session.Topic{Kind: session.TopicEngine}) {
		t.Fatalf("events = %+v", evs)
	}
	up, ok := evs[0].Frame.(*koewire.KnowledgeUpsert)
	if !ok || up.Scope != koewire.KnowledgeScopeGlobal || up.ProjectID != nil || !reflect.DeepEqual(up.Entry, e) {
		t.Fatalf("upsert = %+v", evs[0].Frame)
	}

	// A project's: its own plugin, named project, and its topic.
	pe := f.save(t, knowledge.Project(strings.ToUpper(projectID)), note("Decisión", "Por qué", "Porque sí"))
	if !exists(filepath.Join(f.dir, "projects", projectID, "notes", pe.Slug, "NOTE.md")) {
		t.Fatal("project note missing")
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(f.dir, "projects", projectID, ".claude-plugin", "plugin.json"))), &man); err != nil || man["name"] != "project" {
		t.Fatalf("project plugin.json = %v %v", man, err)
	}
	evs = f.pub.Take()
	if len(evs) != 1 || evs[0].Topic != session.ProjectTopic(projectID) {
		t.Fatalf("project events = %+v", evs)
	}
	if up := evs[0].Frame.(*koewire.KnowledgeUpsert); up.ProjectID == nil || *up.ProjectID != projectID {
		t.Fatalf("project upsert = %+v", up)
	}
}

// The index is loaded from disk on restart, the folder being the
// truth about kind and slug.
func TestReopenLoadsIndex(t *testing.T) {
	f := newFixture(t)
	a := f.save(t, knowledge.Global(), procedure("Alfa", "a", "cuerpo"))
	b, err := f.s.Save(knowledge.Project(projectID), note("Beta", "b", "nota"), knowledge.Author{Kind: koewire.KnowledgeAuthorSession, Session: "web"})
	if err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	g, _ := f.s.List(knowledge.Global())
	p, _ := f.s.List(knowledge.Project(projectID))
	if !reflect.DeepEqual(g, []koewire.KnowledgeEntry{a}) || !reflect.DeepEqual(p, []koewire.KnowledgeEntry{b}) {
		t.Fatalf("after restart:\n%+v\n%+v\nwant %+v %+v", g, p, a, b)
	}
	if b.Author != koewire.KnowledgeAuthorSession || *b.AuthorSession != "web" || b.Reviewed {
		t.Fatalf("session author = %+v", b)
	}

	// A folder moved by hand: kind and slug follow the folder.
	if err := os.Rename(filepath.Join(f.dir, "global", "skills", "alfa"), filepath.Join(f.dir, "global", "notes", "otra")); err != nil {
		if err := os.MkdirAll(filepath.Join(f.dir, "global", "notes"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(f.dir, "global", "skills", "alfa"), filepath.Join(f.dir, "global", "notes", "otra")); err != nil {
			t.Fatal(err)
		}
	}
	f.reopen(t)
	g, _ = f.s.List(knowledge.Global())
	if len(g) != 1 || g[0].Kind != koewire.KnowledgeKindNote || g[0].Slug != "otra" {
		t.Fatalf("moved = %+v", g)
	}
}

// The app's entry.json (Swift's JSONEncoder: spaces around colons, upper
// case id, ISO dates, session author) loads as is; an unreadable one is
// left out.
func TestLoadsAppEntries(t *testing.T) {
	dir := filepath.Join(t.TempDir(), knowledge.DirName)
	folder := filepath.Join(dir, "projects", projectID, "skills", "desplegar")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	app := `{
  "author" : {
    "session" : {
      "name" : "KoeCode web"
    }
  },
  "createdAt" : "2026-11-03T10:00:00Z",
  "description" : "Cuando se publica la web",
  "id" : "5B0D1E7C-9A3F-4E2B-8C1D-7F6E5D4C3B2A",
  "kind" : "note",
  "reviewed" : false,
  "slug" : "otro-slug",
  "tags" : [
    "web"
  ],
  "title" : "Desplegar",
  "updatedAt" : "2026-11-04T11:30:15Z"
}`
	if err := os.WriteFile(filepath.Join(folder, "entry.json"), []byte(app), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "SKILL.md"), []byte("---\nname: desplegar\ndescription: \"x\"\n---\n\nPasos\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "projects", projectID, "notes", "rota")
	if err := os.MkdirAll(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "entry.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := knowledge.Open(knowledge.Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.List(knowledge.Project(projectID))
	if err != nil {
		t.Fatal(err)
	}
	want := koewire.KnowledgeEntry{
		ID: "5b0d1e7c-9a3f-4e2b-8c1d-7f6e5d4c3b2a", Kind: koewire.KnowledgeKindProcedure, Slug: "desplegar",
		Title: "Desplegar", Description: "Cuando se publica la web", Tags: []string{"web"},
		CreatedAt: time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC).UnixMilli(),
		UpdatedAt: time.Date(2026, 11, 4, 11, 30, 15, 0, time.UTC).UnixMilli(),
		Author:    koewire.KnowledgeAuthorSession, AuthorSession: ptr("KoeCode web"),
	}
	if !reflect.DeepEqual(list, []koewire.KnowledgeEntry{want}) {
		t.Fatalf("list = %+v\nwant %+v", list, want)
	}
	doc, err := s.Get(knowledge.Project(projectID), want.ID)
	if err != nil || doc.Body != "Pasos" {
		t.Fatalf("get = %+v %v", doc, err)
	}
}

// Slugs are unique per scope across kinds; an explicit one taken is
// a conflict that changes nothing; a derived one gets -2, -3…
func TestSlugs(t *testing.T) {
	f := newFixture(t)
	g := knowledge.Global()
	a := f.save(t, g, procedure("Desplegar", "d", "b"))
	b := f.save(t, g, note("Desplegar", "d", "b"))
	c := f.save(t, g, procedure("¡Desplegar!", "d", "b"))
	if a.Slug != "desplegar" || b.Slug != "desplegar-2" || c.Slug != "desplegar-3" {
		t.Fatalf("slugs = %s %s %s", a.Slug, b.Slug, c.Slug)
	}
	f.pub.Take()

	before, _ := f.s.List(g)
	_, err := f.s.Save(g, knowledge.Draft{ID: b.ID, Slug: ptr(" Desplegar "), Title: ptr("Otro")}, knowledge.User)
	if !errors.Is(err, knowledge.ErrSlugTaken) || rpc.Code(err) != koewire.RPCErrorCodeConflict ||
		err.Error() != "another entry of this scope is already called 'desplegar'" {
		t.Fatalf("taken: %v (%s)", err, rpc.Code(err))
	}
	_, err = f.s.Save(g, knowledge.Draft{Kind: ptr(koewire.KnowledgeKindNote), Slug: ptr("desplegar-3"), Title: ptr("x"), Description: ptr("x"), Body: ptr("x")}, knowledge.User)
	if !errors.Is(err, knowledge.ErrSlugTaken) {
		t.Fatalf("taken by a procedure: %v", err)
	}
	after, _ := f.s.List(g)
	if !reflect.DeepEqual(before, after) || len(f.pub.Take()) != 0 || !exists(filepath.Join(f.dir, "global", "notes", "desplegar-2", "NOTE.md")) {
		t.Fatalf("a conflict changed something: %+v", after)
	}

	// Its own slug is not taken; an invalid one is invalid_params.
	if _, err := f.s.Save(g, knowledge.Draft{ID: a.ID, Slug: ptr("desplegar")}, knowledge.User); err != nil {
		t.Fatal(err)
	}
	_, err = f.s.Save(g, knowledge.Draft{ID: a.ID, Slug: ptr("¡¿?!")}, knowledge.User)
	if !errors.Is(err, knowledge.ErrInvalidSlug) || rpc.Code(err) != koewire.RPCErrorCodeInvalidParams ||
		err.Error() != "invalid slug '¡¿?!': use lowercase letters, digits and hyphens" {
		t.Fatalf("invalid: %v", err)
	}

	// Long titles: at most 64, the suffix inside the limit; no title
	// letters at all gives "entry".
	long := strings.Repeat("palabra ", 12)
	l1 := f.save(t, g, note(long, "d", "b"))
	l2 := f.save(t, g, note(long, "d", "b"))
	if len(l1.Slug) > 64 || strings.HasSuffix(l1.Slug, "-") || len(l2.Slug) > 64 || !strings.HasSuffix(l2.Slug, "-2") ||
		!strings.HasPrefix(l2.Slug, l1.Slug[:62]) {
		t.Fatalf("long slugs = %q %q", l1.Slug, l2.Slug)
	}
	if e := f.save(t, g, note("¿?", "d", "b")); e.Slug != "entry" {
		t.Fatalf("no letters = %q", e.Slug)
	}
	if e := f.save(t, g, procedure("x", "d", "b")); e.Slug != "x" {
		t.Fatalf("slug = %q", e.Slug)
	}
	// An explicit slug is normalised; Ｗｅｂ (full width) folds.
	if e := f.save(t, g, knowledge.Draft{Kind: ptr(koewire.KnowledgeKindNote), Slug: ptr("Ｗｅｂ  Ñandú"), Title: ptr("t"), Description: ptr("d"), Body: ptr("b")}); e.Slug != "web-nandu" {
		t.Fatalf("normalised = %q", e.Slug)
	}
}

// The required fields, with their English messages.
func TestRequiredFields(t *testing.T) {
	f := newFixture(t)
	g := knowledge.Global()
	cases := []struct {
		d    knowledge.Draft
		want error
		msg  string
	}{
		{knowledge.Draft{Kind: ptr(koewire.KnowledgeKindNote), Title: ptr("  "), Description: ptr("d"), Body: ptr("b")}, knowledge.ErrTitleRequired, "`title` is required"},
		{knowledge.Draft{Kind: ptr(koewire.KnowledgeKindNote), Title: ptr("t"), Description: ptr("\n"), Body: ptr("b")}, knowledge.ErrSummaryRequired, "`description` is required: one line saying when to use the entry"},
		{knowledge.Draft{Title: ptr("t"), Description: ptr("d"), Body: ptr("b")}, knowledge.ErrKindRequired, "`kind` is required when creating an entry: \"procedure\" (how to do something, served as a skill) or \"note\" (information)"},
		{knowledge.Draft{Kind: ptr(koewire.KnowledgeKindNote), Title: ptr("t"), Description: ptr("d"), Body: ptr(" \n ")}, knowledge.ErrBodyRequired, "`body` is required when creating an entry"},
		{knowledge.Draft{Kind: ptr(koewire.KnowledgeKindNote), Title: ptr("t"), Description: ptr("d")}, knowledge.ErrBodyRequired, "`body` is required when creating an entry"},
	}
	for _, c := range cases {
		_, err := f.s.Save(g, c.d, knowledge.User)
		if !errors.Is(err, c.want) || err.Error() != c.msg || rpc.Code(err) != koewire.RPCErrorCodeInvalidParams {
			t.Errorf("%+v: %v (%s)", c.d, err, rpc.Code(err))
		}
	}
	if _, err := f.s.Save(g, knowledge.Draft{Kind: ptr(koewire.KnowledgeKind("skill")), Title: ptr("t"), Description: ptr("d"), Body: ptr("b")}, knowledge.User); rpc.Code(err) != koewire.RPCErrorCodeInvalidParams {
		t.Errorf("unknown kind: %v", err)
	}
	if _, err := f.s.Save(g, knowledge.Draft{ID: unknownID, Title: ptr("t")}, knowledge.User); !errors.Is(err, knowledge.ErrNotFound) || rpc.Code(err) != koewire.RPCErrorCodeNotFound {
		t.Errorf("unknown entry: %v", err)
	}
	if exists(filepath.Join(f.dir, "global")) || len(f.pub.Take()) != 0 {
		t.Error("a refused save wrote something")
	}
}

// An update changes only what it is given; tags lower case without
// repeats, the description one line, the folder moves with the slug; a body
// left out is kept under a new frontmatter.
func TestUpdate(t *testing.T) {
	f := newFixture(t)
	g := knowledge.Global()
	d := procedure("Informe", "Cómo se monta\nel informe", "Paso 1")
	d.Tags = []string{" Web", "web", "", "Datos "}
	e := f.save(t, g, d)
	if e.Description != "Cómo se monta el informe" || !reflect.DeepEqual(e.Tags, []string{"web", "datos"}) {
		t.Fatalf("normalised = %q %v", e.Description, e.Tags)
	}
	// An agent's version, then the user's.
	agent, err := f.s.Save(g, knowledge.Draft{ID: e.ID, Title: ptr("Informe mensual")}, knowledge.Author{Kind: koewire.KnowledgeAuthorOrchestrator})
	if err != nil || agent.Author != koewire.KnowledgeAuthorOrchestrator || agent.Reviewed || agent.Description != e.Description ||
		agent.Slug != "informe" || agent.CreatedAt != e.CreatedAt || agent.UpdatedAt <= e.UpdatedAt || !reflect.DeepEqual(agent.Tags, e.Tags) {
		t.Fatalf("agent save = %+v %v", agent, err)
	}
	u, err := f.s.Save(g, knowledge.Draft{ID: strings.ToUpper(e.ID), Slug: ptr("informe-mensual"), Description: ptr("Nueva"), Tags: []string{}}, knowledge.User)
	if err != nil || u.Slug != "informe-mensual" || !u.Reviewed || u.Author != koewire.KnowledgeAuthorUser || len(u.Tags) != 0 || u.Title != "Informe mensual" {
		t.Fatalf("user save = %+v %v", u, err)
	}
	if exists(filepath.Join(f.dir, "global", "skills", "informe")) {
		t.Fatal("old folder left behind")
	}
	want := "---\nname: informe-mensual\ndescription: \"Nueva\"\n---\n\nPaso 1\n"
	if got := readFile(t, filepath.Join(f.dir, "global", "skills", "informe-mensual", "SKILL.md")); got != want {
		t.Fatalf("SKILL.md = %q", got)
	}
	doc, err := f.s.Get(g, e.ID)
	if err != nil || doc.Body != "Paso 1" {
		t.Fatalf("get = %+v %v", doc, err)
	}
	if _, err := f.s.Save(g, knowledge.Draft{ID: e.ID, Body: ptr("  Paso 2\n\n")}, knowledge.User); err != nil {
		t.Fatal(err)
	}
	if doc, _ := f.s.Get(g, e.ID); doc.Body != "Paso 2" {
		t.Fatalf("body = %q", doc.Body)
	}
	if _, err := f.s.Save(g, knowledge.Draft{ID: e.ID, Title: ptr(" ")}, knowledge.User); !errors.Is(err, knowledge.ErrTitleRequired) {
		t.Fatalf("blank title on update: %v", err)
	}
	if _, err := f.s.Save(g, knowledge.Draft{ID: e.ID}, knowledge.Author{Kind: "robot"}); err == nil {
		t.Fatal("unknown author accepted")
	}
}

// set_kind moves the folder and the document, keeping author and
// review mark.
func TestSetKind(t *testing.T) {
	f := newFixture(t)
	sc := knowledge.Project(projectID)
	e, err := f.s.Save(sc, procedure("Desplegar", "d", "Pasos"), knowledge.Author{Kind: koewire.KnowledgeAuthorSession, Session: "web"})
	if err != nil {
		t.Fatal(err)
	}
	attached := filepath.Join(f.dir, "projects", projectID, "skills", "desplegar", "deploy.sh")
	if err := os.WriteFile(attached, []byte("echo"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.pub.Take()
	n, err := f.s.SetKind(sc, e.ID, koewire.KnowledgeKindNote)
	if err != nil {
		t.Fatal(err)
	}
	if n.Kind != koewire.KnowledgeKindNote || n.Author != koewire.KnowledgeAuthorSession || *n.AuthorSession != "web" || n.Reviewed || n.Slug != e.Slug {
		t.Fatalf("set_kind = %+v", n)
	}
	base := filepath.Join(f.dir, "projects", projectID)
	if exists(filepath.Join(base, "skills", "desplegar")) || exists(filepath.Join(base, "notes", "desplegar", "SKILL.md")) ||
		!exists(filepath.Join(base, "notes", "desplegar", "NOTE.md")) || !exists(filepath.Join(base, "notes", "desplegar", "deploy.sh")) {
		t.Fatal("folder not moved to notes/ with NOTE.md")
	}
	if doc, err := f.s.Get(sc, e.ID); err != nil || doc.Body != "Pasos" || !reflect.DeepEqual(doc.Files, []string{"deploy.sh"}) {
		t.Fatalf("get = %+v %v", doc, err)
	}
	if evs := f.pub.Take(); len(evs) != 1 {
		t.Fatalf("events = %+v", evs)
	}
	if _, err := f.s.SetKind(sc, e.ID, "skill"); rpc.Code(err) != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("bad kind: %v", err)
	}
	if _, err := f.s.SetKind(sc, unknownID, koewire.KnowledgeKindNote); !errors.Is(err, knowledge.ErrNotFound) {
		t.Fatalf("unknown entry: %v", err)
	}
}

// mark_reviewed changes only the mark (and the date).
func TestMarkReviewed(t *testing.T) {
	f := newFixture(t)
	g := knowledge.Global()
	e, err := f.s.Save(g, note("Historia", "d", "Texto"), knowledge.Author{Kind: koewire.KnowledgeAuthorOrchestrator})
	if err != nil {
		t.Fatal(err)
	}
	f.pub.Take()
	r, err := f.s.MarkReviewed(g, e.ID)
	if err != nil || !r.Reviewed || r.Author != koewire.KnowledgeAuthorOrchestrator || r.Title != e.Title || r.Slug != e.Slug {
		t.Fatalf("mark = %+v %v", r, err)
	}
	if doc, _ := f.s.Get(g, e.ID); doc.Body != "Texto" {
		t.Fatalf("body = %q", doc.Body)
	}
	if evs := f.pub.Take(); len(evs) != 1 {
		t.Fatalf("events = %+v", evs)
	}
	again, err := f.s.MarkReviewed(g, e.ID)
	if err != nil || !reflect.DeepEqual(again, r) || len(f.pub.Take()) != 0 {
		t.Fatalf("again = %+v %v", again, err)
	}
	if _, err := f.s.MarkReviewed(g, unknownID); !errors.Is(err, knowledge.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	f.reopen(t)
	if l, _ := f.s.List(g); !l[0].Reviewed {
		t.Fatal("mark lost on restart")
	}
}

// delete moves the folder to the engine's trash.
func TestDelete(t *testing.T) {
	f := newFixture(t)
	sc := knowledge.Project(projectID)
	e := f.save(t, sc, procedure("Borrar", "d", "b"))
	keep := f.save(t, sc, note("Queda", "d", "b"))
	f.pub.Take()
	if err := f.s.Delete(sc, e.ID); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(f.dir, "projects", projectID, "skills", "borrar")) {
		t.Fatal("folder still in the plugin")
	}
	trashed, _ := filepath.Glob(filepath.Join(f.dir, ".trash", "projects", projectID, "skills", "borrar-*", "SKILL.md"))
	if len(trashed) != 1 {
		t.Fatalf("trash = %v", trashed)
	}
	evs := f.pub.Take()
	if len(evs) != 1 || evs[0].Topic != session.ProjectTopic(projectID) {
		t.Fatalf("events = %+v", evs)
	}
	rm, ok := evs[0].Frame.(*koewire.KnowledgeRemoved)
	if !ok || rm.EntryID != e.ID || rm.Scope != koewire.KnowledgeScopeProject || *rm.ProjectID != projectID {
		t.Fatalf("removed = %+v", evs[0].Frame)
	}
	if _, err := f.s.Get(sc, e.ID); !errors.Is(err, knowledge.ErrNotFound) {
		t.Fatalf("get after delete: %v", err)
	}
	if err := f.s.Delete(sc, e.ID); !errors.Is(err, knowledge.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	// The same slug again, deleted again: a second trash folder.
	again := f.save(t, sc, procedure("Borrar", "d", "b"))
	if again.Slug != "borrar" {
		t.Fatalf("slug reused = %q", again.Slug)
	}
	if err := f.s.Delete(sc, again.ID); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	if l, _ := f.s.List(sc); len(l) != 1 || l[0].ID != keep.ID {
		t.Fatalf("after restart = %+v", l)
	}
}

// get gives the body without frontmatter and the attached files.
func TestGet(t *testing.T) {
	f := newFixture(t)
	g := knowledge.Global()
	e := f.save(t, g, procedure("Datos", "d", "# Título\n\nTexto con ---\n---\nmás"))
	folder := filepath.Join(f.dir, "global", "skills", "datos")
	for _, p := range []string{"scripts/bajar.sh", "a.txt", "scripts/sub/b.py"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(folder, p)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, p), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	doc, err := f.s.Get(g, strings.ToUpper(e.ID))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Body != "# Título\n\nTexto con ---\n---\nmás" || !reflect.DeepEqual(doc.Files, []string{"a.txt", "scripts/bajar.sh", "scripts/sub/b.py"}) ||
		doc.Folder != folder || !reflect.DeepEqual(doc.Entry, e) {
		t.Fatalf("doc = %+v", doc)
	}
	if _, err := f.s.Get(g, unknownID); !errors.Is(err, knowledge.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	// Find by id or slug, in the scopes in order.
	if sc, fe, ok := f.s.Find("DATOS", []knowledge.Scope{knowledge.Project(projectID), g}); !ok || sc != g || fe.ID != e.ID {
		t.Fatalf("find slug = %v %+v %v", sc, fe, ok)
	}
	if _, fe, ok := f.s.Find(strings.ToUpper(e.ID), []knowledge.Scope{g}); !ok || fe.Slug != "datos" {
		t.Fatalf("find id = %+v %v", fe, ok)
	}
	if _, _, ok := f.s.Find("nada", []knowledge.Scope{g}); ok {
		t.Fatal("found nothing")
	}
}

// A search matches every word and ranks by field.
func TestSearch(t *testing.T) {
	f := newFixture(t)
	g, p := knowledge.Global(), knowledge.Project(projectID)
	long := strings.Repeat("ñ", 170) + " versión"
	// Per word: title 6 + slug 5 (publicar-version).
	title := f.save(t, g, note("Publicar versión", "nada", "texto"))
	// Body only: 1 per word.
	body := f.save(t, g, note("Otra cosa", "nada", "Primera línea\n  Cómo PUBLICAR una Versión  \notra publicar"))
	// Description only, in the project: 3 per word.
	desc := f.save(t, p, note("Tercera", "Al publicar la versión", "x"))
	// Tags 4 + body 1 per word.
	tagged := f.save(t, g, knowledge.Draft{Kind: ptr(koewire.KnowledgeKindNote), Title: ptr("Cuarta"), Description: ptr("d"),
		Body: ptr(long + "\npublicar"), Tags: []string{"Publicar", "Versión"}})
	// Misses "version".
	f.save(t, g, note("Solo publicar", "d", "sin la otra palabra"))
	// Slug only: 5 per word; ties with tagged and is more recent.
	slug := f.save(t, g, knowledge.Draft{Kind: ptr(koewire.KnowledgeKindNote), Slug: ptr("version-publicar"), Title: ptr("Quinta"), Description: ptr("d"), Body: ptr("b")})

	type got struct {
		id    string
		score int64
	}
	collect := func(hits []koewire.KnowledgeHit) []got {
		var out []got
		for _, h := range hits {
			out = append(out, got{h.Entry.ID, h.Score})
		}
		return out
	}

	// One-letter words are ignored; accents and case do not count.
	hits, err := f.s.Search("publicar VERSIÓN x", []knowledge.Scope{g, p}, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []got{{title.ID, 22}, {slug.ID, 10}, {tagged.ID, 10}, {desc.ID, 6}, {body.ID, 2}}
	if g := collect(hits); !reflect.DeepEqual(g, want) {
		t.Fatalf("hits = %+v, want %+v", g, want)
	}
	if hits[0].Snippet != nil || hits[1].Snippet != nil {
		t.Fatalf("snippets without a body hit = %v %v", hits[0].Snippet, hits[1].Snippet)
	}
	if s := hits[4].Snippet; s == nil || *s != "Cómo PUBLICAR una Versión" {
		t.Fatalf("body snippet = %v", s)
	}
	if s := hits[2].Snippet; s == nil || len([]rune(*s)) != 158 || !strings.HasSuffix(*s, "…") || !strings.HasPrefix(*s, "ñññ") {
		t.Fatalf("long snippet = %v", s)
	}
	if hits[3].Scope != koewire.KnowledgeScopeProject || *hits[3].ProjectID != projectID || hits[0].ProjectID != nil {
		t.Fatalf("scopes = %+v %+v", hits[3], hits[0])
	}

	// Every word must appear: "la" (two letters) leaves only desc.
	hits, _ = f.s.Search("¿Publicar la versión?", []knowledge.Scope{g, p}, 0)
	if g := collect(hits); !reflect.DeepEqual(g, []got{{desc.ID, 9}}) {
		t.Fatalf("all words = %+v", g)
	}

	// Only one scope; nothing for a query without words.
	if hits, _ := f.s.Search("publicar version", []knowledge.Scope{p}, 0); len(hits) != 1 {
		t.Fatalf("project only = %+v", hits)
	}
	if hits, err := f.s.Search("a ¿?", []knowledge.Scope{g}, 0); err != nil || hits == nil || len(hits) != 0 {
		t.Fatalf("no words = %+v %v", hits, err)
	}

	// At most 10 by default.
	for i := range 12 {
		f.save(t, g, note(fmt.Sprintf("Límite %d", i), "d", "b"))
	}
	if hits, _ := f.s.Search("limite", []knowledge.Scope{g}, 0); len(hits) != 10 {
		t.Fatalf("limit = %d", len(hits))
	}
	if hits, _ := f.s.Search("limite", []knowledge.Scope{g}, 3); len(hits) != 3 {
		t.Fatalf("limit 3 = %d", len(hits))
	}
}

func TestTokens(t *testing.T) {
	got := knowledge.Tokens("¡Hola, MÚNDO! a b 2b c3-d ñandú")
	want := []string{"hola", "mundo", "2b", "c3", "nandu"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tokens = %v", got)
	}
}

// A project the engine does not have is not_found for every
// operation, and no folder is created.
func TestUnknownProject(t *testing.T) {
	f := newFixture(t)
	sc := knowledge.Project(unknownID)
	_, err1 := f.s.List(sc)
	_, err2 := f.s.Get(sc, unknownID)
	_, err3 := f.s.Save(sc, procedure("t", "d", "b"), knowledge.User)
	_, err4 := f.s.SetKind(sc, unknownID, koewire.KnowledgeKindNote)
	_, err5 := f.s.MarkReviewed(sc, unknownID)
	err6 := f.s.Delete(sc, unknownID)
	_, err7 := f.s.Search("algo", []knowledge.Scope{knowledge.Global(), sc}, 0)
	for i, err := range []error{err1, err2, err3, err4, err5, err6, err7} {
		if !errors.Is(err, knowledge.ErrNotFound) || rpc.Code(err) != koewire.RPCErrorCodeNotFound {
			t.Errorf("op %d: %v", i+1, err)
		}
	}
	if exists(filepath.Join(f.dir, "projects")) || len(f.pub.Take()) != 0 {
		t.Fatal("something was created for an unknown project")
	}
	for _, bad := range []knowledge.Scope{knowledge.Project(""), knowledge.Project("nope"), {Kind: "team"}} {
		if _, err := f.s.List(bad); !errors.Is(err, knowledge.ErrBadScope) || rpc.Code(err) != koewire.RPCErrorCodeInvalidParams {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if sc := knowledge.ScopeOf(koewire.KnowledgeScopeGlobal, ptr(projectID)); sc != knowledge.Global() {
		t.Errorf("global with a project id = %v", sc)
	}
}

// Edge case: a failed disk write leaves the index as it was and answers
// internal.
func TestDiskFailureRollsBack(t *testing.T) {
	f := newFixture(t)
	g := knowledge.Global()
	e := f.save(t, g, procedure("Fija", "d", "b"))
	f.pub.Take()
	f.takeProcs()
	skills := filepath.Join(f.dir, "global", "skills")
	entry := filepath.Join(skills, "fija")
	reopenEntry := denied.Writes(t, entry)
	before, _ := f.s.List(g)

	// The document cannot be written.
	_, err := f.s.Save(g, knowledge.Draft{ID: e.ID, Title: ptr("Otra")}, knowledge.User)
	if err == nil || rpc.Code(err) != koewire.RPCErrorCodeInternal {
		t.Fatalf("write: %v (%s)", err, rpc.Code(err))
	}
	// A new entry cannot get its folder.
	reopenSkills := denied.Writes(t, skills)
	if _, err := f.s.Save(g, procedure("Nueva", "d", "b"), knowledge.User); err == nil || rpc.Code(err) != koewire.RPCErrorCodeInternal {
		t.Fatalf("create: %v", err)
	}
	after, _ := f.s.List(g)
	if !reflect.DeepEqual(before, after) || len(f.pub.Take()) != 0 || len(f.takeProcs()) != 0 {
		t.Fatalf("index changed: %+v", after)
	}
	// Moving to notes/ works (notes/ is writable), then the document fails
	// inside the moved folder: the move is undone.
	reopenSkills()
	if _, err := f.s.SetKind(g, e.ID, koewire.KnowledgeKindNote); err == nil {
		t.Fatal("set_kind into a read-only folder worked")
	}
	if !exists(filepath.Join(entry, "SKILL.md")) || exists(filepath.Join(f.dir, "global", "notes", "fija")) {
		t.Fatal("failed move not undone")
	}
	reopenEntry()
	if doc, err := f.s.Get(g, e.ID); err != nil || doc.Body != "b" || doc.Entry.Kind != koewire.KnowledgeKindProcedure {
		t.Fatalf("get after failures = %+v %v", doc, err)
	}
}

// What tells ProceduresChanged: a procedure's text, kind or slug, or its
// deletion; not a note, nor only the review mark.
func TestProceduresChanged(t *testing.T) {
	f := newFixture(t)
	g, p := knowledge.Global(), knowledge.Project(projectID)
	proc, _ := f.s.Save(p, procedure("Proc", "d", "b"), knowledge.Author{Kind: koewire.KnowledgeAuthorOrchestrator})
	n := f.save(t, g, note("Nota", "d", "b"))
	if got := f.takeProcs(); !reflect.DeepEqual(got, []knowledge.Scope{p}) {
		t.Fatalf("create = %v", got)
	}
	if _, err := f.s.MarkReviewed(p, proc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Save(g, knowledge.Draft{ID: n.ID, Body: ptr("otro")}, knowledge.User); err != nil {
		t.Fatal(err)
	}
	if got := f.takeProcs(); len(got) != 0 {
		t.Fatalf("mark/note = %v", got)
	}
	if _, err := f.s.SetKind(g, n.ID, koewire.KnowledgeKindProcedure); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SetKind(p, proc.ID, koewire.KnowledgeKindNote); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Delete(g, n.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.takeProcs(); !reflect.DeepEqual(got, []knowledge.Scope{g, p, g}) {
		t.Fatalf("set_kind/delete = %v", got)
	}
	if err := f.s.Delete(p, proc.ID); err != nil { // a note now
		t.Fatal(err)
	}
	if got := f.takeProcs(); len(got) != 0 {
		t.Fatalf("note delete = %v", got)
	}
}

// List sorts by title ignoring case, with an accented letter beside its plain
// one.
func TestListOrder(t *testing.T) {
	f := newFixture(t)
	g := knowledge.Global()
	for _, title := range []string{"beta", "Álamo", "alfa", "Zeta", "éter"} {
		f.save(t, g, note(title, "d", "b"))
	}
	l, _ := f.s.List(g)
	var titles []string
	for _, e := range l {
		titles = append(titles, e.Title)
	}
	if want := []string{"Álamo", "alfa", "beta", "éter", "Zeta"}; !reflect.DeepEqual(titles, want) {
		t.Fatalf("order = %v", titles)
	}
	if l, err := f.s.List(knowledge.Project(projectID)); err != nil || l == nil || len(l) != 0 {
		t.Fatalf("empty project = %v %v", l, err)
	}
}

// Concurrent saves of the same title all land, each with its own slug.
func TestConcurrentSaves(t *testing.T) {
	f := newFixture(t)
	g := knowledge.Global()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := f.s.Save(g, procedure("Igual", "d", "b"), knowledge.User); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Go(func() { _, _ = f.s.Search("igual", []knowledge.Scope{g}, 0) })
	wg.Wait()
	l, _ := f.s.List(g)
	seen := map[string]bool{}
	for _, e := range l {
		seen[e.Slug] = true
	}
	if len(l) != 8 || len(seen) != 8 {
		t.Fatalf("entries = %d, slugs = %v", len(l), seen)
	}
	f.reopen(t)
	if l2, _ := f.s.List(g); len(l2) != 8 {
		t.Fatalf("after restart = %d", len(l2))
	}
}

// An entry saved again with the id its client made is the one there, as it
// is now, and nobody is told; the same id in another scope is taken.
func TestSaveRepeatedWithItsID(t *testing.T) {
	f := newFixture(t)
	d := procedure("Publicar", "Al publicar", "1. Etiquetar")
	d.NewID = "bbbbbbbb-0000-4000-8000-000000000001"
	first := f.save(t, knowledge.Global(), d)
	if first.ID != d.NewID {
		t.Fatalf("id %q, want the client's", first.ID)
	}
	f.pub.Take()
	if again := f.save(t, knowledge.Global(), d); !reflect.DeepEqual(again, first) {
		t.Fatalf("repeated %+v, want %+v", again, first)
	}
	if evs := f.pub.Take(); len(evs) != 0 {
		t.Fatalf("events %+v, want none", evs)
	}
	if _, err := f.s.Save(knowledge.Project(projectID), d, knowledge.User); rpc.Code(err) != koewire.RPCErrorCodeConflict {
		t.Fatalf("another scope: %v, want conflict", err)
	}
}

// The folder of an entry that cannot be loaded is not in the index, and is
// taken all the same: a new entry of that name gets another folder, one
// that asks for its slug is refused, and what the folder holds stays.
func TestCreateKeepsAnUnreadableEntry(t *testing.T) {
	for name, metadata := range map[string]string{"damaged": `{"id": "AAAA`, "missing": ""} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			g := knowledge.Global()
			f.save(t, g, note("Diario", "d", "The first text"))
			folder := filepath.Join(f.dir, "global", "notes", "diario")
			meta := filepath.Join(folder, "entry.json")
			if err := os.Remove(meta); err != nil {
				t.Fatal(err)
			}
			if metadata != "" {
				if err := os.WriteFile(meta, []byte(metadata), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			f.reopen(t)
			before := tree(t, folder)

			if e := f.save(t, g, note("Diario", "d", "Another text")); e.Slug != "diario-2" {
				t.Errorf("slug %q, want diario-2", e.Slug)
			}
			asked := note("Diario", "d", "Another text")
			asked.Slug = ptr("diario")
			if _, err := f.s.Save(g, asked, knowledge.User); !errors.Is(err, knowledge.ErrSlugTaken) {
				t.Errorf("create with its slug: %v, want ErrSlugTaken", err)
			}
			other := f.save(t, g, note("Otra", "d", "b"))
			if _, err := f.s.Save(g, knowledge.Draft{ID: other.ID, Slug: ptr("diario")}, knowledge.User); !errors.Is(err, knowledge.ErrSlugTaken) {
				t.Errorf("move to its slug: %v, want ErrSlugTaken", err)
			}
			if after := tree(t, folder); !reflect.DeepEqual(before, after) {
				t.Errorf("the folder changed: %v, want %v", after, before)
			}
		})
	}
}

// An edit whose entry.json cannot be replaced leaves the text, the
// metadata, the folder and the index as they were, also after a restart.
func TestEditFailedHalfwayChangesNothing(t *testing.T) {
	procedure := koewire.KnowledgeKindProcedure
	for name, move := range map[string]knowledge.Draft{
		"in place":        {},
		"to another slug": {Slug: ptr("otro")},
		"to another kind": {Kind: &procedure},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			g := knowledge.Global()
			e := f.save(t, g, note("Diario", "Before", "The first text"))
			folder := filepath.Join(f.dir, "global", "notes", "diario")
			before := tree(t, folder)
			// A folder that is not empty in the file's place: nothing replaces it.
			meta := filepath.Join(folder, "entry.json")
			saved := readFile(t, meta)
			if err := os.Remove(meta); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(meta, "x"), 0o700); err != nil {
				t.Fatal(err)
			}
			move.ID, move.Description, move.Body = e.ID, ptr("After"), ptr("The new text")
			if _, err := f.s.Save(g, move, knowledge.User); err == nil {
				t.Fatal("the edit did not fail")
			}
			if err := os.RemoveAll(meta); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(meta, []byte(saved), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, when := range []string{"before a restart", "after a restart"} {
				doc, err := f.s.Get(g, e.ID)
				if err != nil || doc.Body != "The first text" || doc.Entry.Description != "Before" {
					t.Errorf("%s: %+v, %v", when, doc, err)
				}
				f.reopen(t)
			}
			if after := tree(t, folder); !reflect.DeepEqual(before, after) {
				t.Errorf("the folder changed: %v, want %v", after, before)
			}
		})
	}
}

// A trash that cannot be looked into fails the deletion, which keeps the
// entry and lets the store go on.
func TestDeleteWithoutTrash(t *testing.T) {
	f := newFixture(t)
	g := knowledge.Global()
	e := f.save(t, g, note("Diario", "d", "b"))
	if err := os.WriteFile(filepath.Join(f.dir, ".trash"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Delete(g, e.ID); err == nil {
		t.Fatal("deleted")
	}
	if doc, err := f.s.Get(g, e.ID); err != nil || doc.Body != "b" {
		t.Fatalf("after the failed deletion: %+v, %v", doc, err)
	}
}
