// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

func orders(reg *Registry) []int64 {
	var out []int64
	for _, p := range reg.Projects {
		out = append(out, *p.SortOrder)
	}
	return out
}

// A file from before project.reorder has no sort_order: its projects get
// their place in the list the first time it changes, so a delete leaves the
// rest their numbers and a new project goes after all of them; a project
// put again (an import) keeps its place.
func TestProjectsOfAnOldFileGetTheirPlace(t *testing.T) {
	reg := &Registry{Projects: []koewire.Project{{ID: "a"}, {ID: "b"}, {ID: "c"}}}
	reg.numberProjects()
	if got := orders(reg); !slices.Equal(got, []int64{1, 2, 3}) {
		t.Fatalf("numbered %v", got)
	}
	reg.Projects = slices.Delete(reg.Projects, 0, 1)
	reg.putProject(koewire.Project{ID: "d"})
	if got := orders(reg); !slices.Equal(got, []int64{2, 3, 4}) {
		t.Fatalf("after a delete and a create: %v, want [2 3 4]", got)
	}
	reg.putProject(koewire.Project{ID: "b", Name: "importado"})
	if p := reg.Projects[0]; p.Name != "importado" || *p.SortOrder != 2 {
		t.Fatalf("a project put again: %+v", p)
	}
}

func TestProjectLookupMatchesList(t *testing.T) {
	store, _, err := OpenStore(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{store: store, tab: sessionTable{projRev: map[string]int64{"b": 7}}}
	if m.Projects() == nil {
		t.Fatal("empty project list must encode as an array")
	}
	if err := store.Update(func(reg *Registry) error {
		reg.Projects = []koewire.Project{{ID: "a"}, {ID: "B", Name: "Web", RootDirectory: new("/web")}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	p, ok := m.Project(" B ")
	if !ok || p.ID != "b" || p.Rev != 7 || p.SortOrder == nil || *p.SortOrder != 2 || p.RootDirectory == nil {
		t.Fatalf("lookup: %+v, found %t", p, ok)
	}
	*p.RootDirectory = "changed"
	*p.SortOrder = 99
	listed := m.Projects()[1]
	if *listed.RootDirectory != "/web" || *listed.SortOrder != 2 || listed.Rev != p.Rev {
		t.Fatalf("list after mutating lookup: %+v", listed)
	}
	if _, ok := m.Project("missing"); ok {
		t.Fatal("found missing project")
	}
}
