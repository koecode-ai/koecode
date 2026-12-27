// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package knowledge_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/knowledge"
	"koecode.ai/engine/internal/testutil/denied"
	"koecode.ai/engine/internal/wire/koewire"
)

// tree is every folder and file under dir, each file with its bytes (or a
// mark when it cannot be read).
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if d.IsDir() {
			got[rel+"/"] = ""
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			got[rel] = "unreadable: " + err.Error()
			return nil
		}
		got[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// A metadata-only update whose current document cannot be read fails and
// changes nothing: not the folder, not the document, not entry.json, not
// the index. It never writes the document again with an empty body.
func TestMetadataUpdateOfUnreadableDocumentChangesNothing(t *testing.T) {
	cases := []struct {
		name   string
		break_ func(t *testing.T, doc string)
	}{
		{"missing", func(t *testing.T, doc string) {
			if err := os.Remove(doc); err != nil {
				t.Fatal(err)
			}
		}},
		{"not readable", func(t *testing.T, doc string) {
			denied.Reads(t, doc)
		}},
	}
	updates := []struct {
		name  string
		draft func(id string) knowledge.Draft
	}{
		{"description", func(id string) knowledge.Draft {
			return knowledge.Draft{ID: id, Description: ptr("Otra descripción")}
		}},
		{"slug", func(id string) knowledge.Draft {
			return knowledge.Draft{ID: id, Slug: ptr("informe-nuevo")}
		}},
	}
	for _, c := range cases {
		for _, u := range updates {
			t.Run(c.name+"/"+u.name, func(t *testing.T) {
				f := newFixture(t)
				g := knowledge.Global()
				e := f.save(t, g, procedure("Informe", "d", "Paso 1\nPaso 2"))
				doc := filepath.Join(f.dir, "global", "skills", "informe", "SKILL.md")
				c.break_(t, doc)
				before := tree(t, f.dir)
				listed, _ := f.s.List(g)
				f.pub.Take()
				f.takeProcs()

				_, err := f.s.Save(g, u.draft(e.ID), knowledge.User)
				if err == nil || !strings.Contains(err.Error(), doc) {
					t.Fatalf("save = %v, want an error naming %s", err, doc)
				}
				if after := tree(t, f.dir); !reflect.DeepEqual(before, after) {
					t.Fatalf("disk changed:\nbefore %q\nafter  %q", before, after)
				}
				if now, _ := f.s.List(g); !reflect.DeepEqual(listed, now) {
					t.Fatalf("index changed: %+v", now)
				}
				if evs := f.pub.Take(); len(evs) != 0 {
					t.Fatalf("events = %+v", evs)
				}
				if procs := f.takeProcs(); len(procs) != 0 {
					t.Fatalf("procedures changed = %v", procs)
				}
			})
		}
	}
}

// A metadata-only update of a readable document keeps its body, also when
// it moves the entry to another slug or kind.
func TestMetadataUpdateKeepsBody(t *testing.T) {
	f := newFixture(t)
	g := knowledge.Global()
	e := f.save(t, g, procedure("Informe", "d", "Paso 1\nPaso 2"))
	if _, err := f.s.Save(g, knowledge.Draft{ID: e.ID, Slug: ptr("informe-nuevo"), Description: ptr("Nueva")}, knowledge.User); err != nil {
		t.Fatal(err)
	}
	want := "---\nname: informe-nuevo\ndescription: \"Nueva\"\n---\n\nPaso 1\nPaso 2\n"
	if got := readFile(t, filepath.Join(f.dir, "global", "skills", "informe-nuevo", "SKILL.md")); got != want {
		t.Fatalf("SKILL.md = %q", got)
	}
	if _, err := f.s.SetKind(g, e.ID, koewire.KnowledgeKindNote); err != nil {
		t.Fatal(err)
	}
	if doc, err := f.s.Get(g, e.ID); err != nil || doc.Body != "Paso 1\nPaso 2" || doc.Entry.Slug != "informe-nuevo" {
		t.Fatalf("get = %+v %v", doc, err)
	}
	if exists(filepath.Join(f.dir, "global", "skills", "informe-nuevo")) {
		t.Fatal("old folder left behind")
	}
}
