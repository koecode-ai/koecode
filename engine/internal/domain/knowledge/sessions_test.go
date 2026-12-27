// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package knowledge_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/domain/knowledge"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestPluginDirs: the plugin folders a session loads are the global one
// for every session and the project's for a project's, each created with its
// plugin.json while still empty; nothing else is created.
func TestPluginDirs(t *testing.T) {
	f := newFixture(t)
	global := filepath.Join(f.dir, "global")
	project := filepath.Join(f.dir, "projects", projectID)

	if got := f.s.PluginDirs(""); !reflect.DeepEqual(got, []string{global}) {
		t.Fatalf("no project = %v", got)
	}
	if _, err := os.Stat(project); !os.IsNotExist(err) {
		t.Fatalf("project folder made without a project: %v", err)
	}
	if got := f.s.PluginDirs("not-a-uuid"); !reflect.DeepEqual(got, []string{global}) {
		t.Fatalf("bad project id = %v", got)
	}
	if got := f.s.PluginDirs(strings.ToUpper(projectID)); !reflect.DeepEqual(got, []string{global, project}) {
		t.Fatalf("project = %v", got)
	}
	for dir, name := range map[string]string{global: "global", project: "project"} {
		manifest := readFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"))
		if !strings.Contains(manifest, `"name": "`+name+`"`) {
			t.Errorf("%s manifest = %s", name, manifest)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 {
			t.Errorf("%s holds %v (%v)", name, entries, err)
		}
	}
	// A second call keeps the manifest as it is (the user may edit it).
	path := filepath.Join(global, ".claude-plugin", "plugin.json")
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.s.PluginDirs("")
	if got := readFile(t, path); got != "{}\n" {
		t.Fatalf("manifest rewritten: %s", got)
	}
	// The empty folders do not make entries.
	f.reopen(t)
	if l, _ := f.s.List(knowledge.Project(projectID)); len(l) != 0 {
		t.Fatalf("entries = %v", l)
	}
}

// reloads is a knowledge.Sessions that records the projects it is told.
type reloads struct {
	mu  sync.Mutex
	ids []string
}

func (r *reloads) ReloadKnowledge(projectID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ids = append(r.ids, projectID)
}

func (r *reloads) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.ids
	r.ids = nil
	return out
}

// TestRegisterReloadsSessions, at the store's edge: the
// sessions hear of a procedure's change with its scope's project ("" for
// global), and of nothing else.
func TestRegisterReloadsSessions(t *testing.T) {
	r := &reloads{}
	s, err := knowledge.Register(rpc.NewRegistry(nil), knowledge.Deps{
		Dir:           filepath.Join(t.TempDir(), knowledge.DirName),
		ProjectExists: func(id string) bool { return id == projectID },
		Sessions:      r,
	})
	if err != nil {
		t.Fatal(err)
	}
	g, p := knowledge.Global(), knowledge.Project(projectID)
	proc, err := s.Save(p, procedure("Desplegar", "Cuándo", "Pasos"), knowledge.User)
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.Save(g, note("Nota", "Cuándo", "Texto"), knowledge.User)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.take(); !reflect.DeepEqual(got, []string{projectID}) {
		t.Fatalf("after create = %q", got)
	}
	if _, err := s.SetKind(g, n.ID, koewire.KnowledgeKindProcedure); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(p, proc.ID); err != nil {
		t.Fatal(err)
	}
	if got := r.take(); !reflect.DeepEqual(got, []string{"", projectID}) {
		t.Fatalf("after set_kind and delete = %q", got)
	}
}
