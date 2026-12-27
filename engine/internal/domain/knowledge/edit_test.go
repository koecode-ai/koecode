// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package knowledge_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/knowledge"
	"koecode.ai/engine/internal/textedit"
	"koecode.ai/engine/internal/wire/koewire"
)

// BodyEdits change part of the body, which is saved as a whole body would
// be: the document on disk, a newer updated_at, the author and the review
// mark by who edited, knowledge.upsert, the procedures' reload and the
// search.
func TestSaveBodyEdits(t *testing.T) {
	f := newFixture(t)
	p := knowledge.Project(projectID)
	e := f.save(t, p, procedure("Desplegar", "Cómo se despliega", "Paso 1: compilar.\nPaso 2: subir a staging."))
	f.pub.Take()
	f.takeProcs()

	agent := knowledge.Author{Kind: koewire.KnowledgeAuthorSession, Session: "Motor"}
	got, err := f.s.Save(p, knowledge.Draft{ID: e.ID, BodyEdits: []textedit.Edit{{Old: "subir a staging", New: "publicar con sst"}}}, agent)
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	if got.Reviewed || got.Author != koewire.KnowledgeAuthorSession || got.AuthorSession == nil || *got.AuthorSession != "Motor" ||
		got.UpdatedAt <= e.UpdatedAt || got.CreatedAt != e.CreatedAt || got.Slug != e.Slug || got.Title != e.Title {
		t.Fatalf("edited entry = %+v", got)
	}
	want := "Paso 1: compilar.\nPaso 2: publicar con sst."
	if doc, _ := f.s.Get(p, e.ID); doc.Body != want {
		t.Fatalf("body = %q", doc.Body)
	}
	if skill := readFile(t, filepath.Join(f.dir, "projects", projectID, "skills", e.Slug, "SKILL.md")); !strings.HasSuffix(skill, want+"\n") {
		t.Fatalf("SKILL.md = %q", skill)
	}
	evs := f.pub.Take()
	if len(evs) != 1 {
		t.Fatalf("events = %+v", evs)
	}
	if up, ok := evs[0].Frame.(*koewire.KnowledgeUpsert); !ok || !reflect.DeepEqual(up.Entry, got) {
		t.Fatalf("upsert = %+v", evs[0].Frame)
	}
	if procs := f.takeProcs(); !reflect.DeepEqual(procs, []knowledge.Scope{p}) {
		t.Fatalf("procedures changed = %v", procs)
	}
	hits, err := f.s.Search("sst", []knowledge.Scope{p}, 0)
	if err != nil || len(hits) != 1 || hits[0].Entry.ID != e.ID {
		t.Fatalf("search = %+v %v", hits, err)
	}

	// The user's edits, with another field: reviewed; replace_all changes
	// every occurrence, and the edits go in order.
	got, err = f.s.Save(p, knowledge.Draft{ID: strings.ToUpper(e.ID), Title: ptr("Despliegue"), BodyEdits: []textedit.Edit{
		{Old: "Paso", New: "Step", ReplaceAll: true}, {Old: "Step 1", New: "Step one"}}}, knowledge.User)
	if err != nil || !got.Reviewed || got.Author != koewire.KnowledgeAuthorUser || got.Title != "Despliegue" {
		t.Fatalf("user edit = %+v %v", got, err)
	}
	if doc, _ := f.s.Get(p, e.ID); doc.Body != "Step one: compilar.\nStep 2: publicar con sst." {
		t.Fatalf("body = %q", doc.Body)
	}
}

// A refused edit changes nothing: not the document, not the entry nor its
// other fields, and nothing is published.
func TestSaveBodyEditsRefused(t *testing.T) {
	f := newFixture(t)
	g := knowledge.Global()
	e := f.save(t, g, note("Nota", "d", "uno dos uno"))
	f.pub.Take()
	path := filepath.Join(f.dir, "global", "notes", e.Slug, "NOTE.md")
	before := readFile(t, path)

	cases := []struct {
		name string
		edit textedit.Edit
		err  error
	}{
		{"absent", textedit.Edit{Old: "tres", New: "3"}, textedit.ErrNotFound},
		{"repeated", textedit.Edit{Old: "uno", New: "1"}, textedit.ErrNotUnique},
		{"empty old", textedit.Edit{Old: "", New: "x"}, textedit.ErrEmptyOld},
		{"same", textedit.Edit{Old: "2", New: "2"}, textedit.ErrNoChange},
		{"too large", textedit.Edit{Old: "2 uno", New: strings.Repeat("x", knowledge.MaxEditedBody)}, textedit.ErrTooLarge},
	}
	for _, c := range cases {
		d := knowledge.Draft{ID: e.ID, Title: ptr("Otra"), BodyEdits: []textedit.Edit{{Old: "dos", New: "2"}, c.edit}}
		if _, err := f.s.Save(g, d, knowledge.User); !errors.Is(err, c.err) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.err)
		}
	}
	if _, err := f.s.Save(g, knowledge.Draft{ID: e.ID, Body: ptr("x"), BodyEdits: []textedit.Edit{{Old: "dos", New: "2"}}}, knowledge.User); !errors.Is(err, textedit.ErrWholeAndEdits) {
		t.Errorf("body and edits: %v", err)
	}
	if after := readFile(t, path); after != before {
		t.Fatalf("document changed: %q", after)
	}
	if list, _ := f.s.List(g); len(list) != 1 || !reflect.DeepEqual(list[0], e) {
		t.Fatalf("entry changed: %+v", list)
	}
	if evs := f.pub.Take(); len(evs) != 0 {
		t.Fatalf("events = %+v", evs)
	}

	// Another scope's entry, or one that does not exist, is not found;
	// edits cannot create an entry.
	edit := []textedit.Edit{{Old: "dos", New: "2"}}
	if _, err := f.s.Save(knowledge.Project(projectID), knowledge.Draft{ID: e.ID, BodyEdits: edit}, knowledge.User); !errors.Is(err, knowledge.ErrNotFound) {
		t.Fatalf("other scope: %v", err)
	}
	if _, err := f.s.Save(g, knowledge.Draft{ID: unknownID, BodyEdits: edit}, knowledge.User); !errors.Is(err, knowledge.ErrNotFound) {
		t.Fatalf("unknown entry: %v", err)
	}
	created := note("Nueva", "d", "")
	created.Body, created.BodyEdits = nil, edit
	if _, err := f.s.Save(g, created, knowledge.User); !errors.Is(err, knowledge.ErrBodyRequired) {
		t.Fatalf("edits on a new entry: %v", err)
	}
}
