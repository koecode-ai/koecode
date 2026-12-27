// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package knowledge

import (
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// An engine that stopped at any point of a change leaves, once the store
// opens again, the entry as it was or as it was going to be: never the text
// of one with the metadata of the other.
func TestOpenAfterAChangeCutHalfway(t *testing.T) {
	const before, after = "The first text", "The new text"
	note, procedure := koewire.KnowledgeKindNote, koewire.KnowledgeKindProcedure
	for _, c := range []struct {
		name string
		// cut leaves folder, an entry's, as the change next would.
		cut  func(t *testing.T, folder string, next koewire.KnowledgeEntry)
		kind koewire.KnowledgeKind
		body string
	}{
		{"document staged", func(t *testing.T, folder string, next koewire.KnowledgeEntry) {
			stage(t, folder, next, after)
		}, note, before},
		{"metadata replaced", func(t *testing.T, folder string, next koewire.KnowledgeEntry) {
			put(t, filepath.Join(folder, metadataFile), stage(t, folder, next, after))
		}, note, after},
		{"folder moved to another kind", func(t *testing.T, folder string, _ koewire.KnowledgeEntry) {
			toProcedures(t, folder)
		}, procedure, before},
		{"metadata replaced in another kind", func(t *testing.T, folder string, next koewire.KnowledgeEntry) {
			folder = toProcedures(t, folder)
			put(t, filepath.Join(folder, metadataFile), stage(t, folder, next, after))
		}, procedure, after},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			s := open(t, dir)
			title, summary, body := "Diario", before, before
			e, err := s.Save(Global(), Draft{Kind: &note, Title: &title, Description: &summary, Body: &body}, User)
			if err != nil {
				t.Fatal(err)
			}
			next := e
			next.Kind, next.Description = c.kind, after
			c.cut(t, s.entryFolder(Global(), e), next)

			s = open(t, dir)
			doc, err := s.Get(Global(), e.ID)
			if err != nil || doc.Body != c.body || doc.Entry.Description != c.body || doc.Entry.Kind != c.kind {
				t.Fatalf("%+v, %v; want %q", doc, err, c.body)
			}
			if files, _ := os.ReadDir(doc.Folder); len(files) != 2 {
				t.Errorf("files left: %v", files)
			}
		})
	}
}

// A new entry cut before its metadata was written leaves nothing, and its
// slug free.
func TestOpenAfterACreationCutHalfway(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	e := koewire.KnowledgeEntry{Kind: koewire.KnowledgeKindNote, Slug: "diario"}
	folder := s.entryFolder(Global(), e)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	stage(t, folder, e, "text")
	open(t, dir)
	if _, err := os.Lstat(folder); !os.IsNotExist(err) {
		t.Errorf("the folder stayed: %v", err)
	}
}

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// stage writes the document of e as writeFiles does first, and returns the
// entry.json it goes with.
func stage(t *testing.T, folder string, e koewire.KnowledgeEntry, body string) []byte {
	t.Helper()
	meta, err := entryJSON(e)
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(folder, stagedName(meta)), []byte(document(e, body)))
	return meta
}

func put(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func toProcedures(t *testing.T, folder string) string {
	t.Helper()
	to := filepath.Join(filepath.Dir(filepath.Dir(folder)), skillsFolder, filepath.Base(folder))
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(folder, to); err != nil {
		t.Fatal(err)
	}
	return to
}
