// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package voicevocab

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

func TestDormantProjectVocabulary(t *testing.T) {
	project := koewire.Project{ID: "project", Name: "KoeCode", RootDirectory: new(t.TempDir())}
	var sessions []koewire.Session
	for _, name := range []string{"Motor", "Web KoeCode"} {
		sessions = append(sessions, koewire.Session{
			Name: name, ProjectID: &project.ID, FullPath: *project.RootDirectory,
			Status: koewire.SessionStatusRunning, Dormant: new(true),
		})
	}
	f := &Follower{
		d:     Deps{ListDir: func(string) []koewire.FileEntry { return nil }},
		roots: make(map[string]*listing),
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	defer func() { f.closed = true }()
	v := f.forProject(project.ID, sessions, []koewire.Project{project})
	if len(f.roots) != 0 {
		t.Fatal("scheduled a directory read before any agent used the root")
	}
	for _, name := range []string{"KoeCode", "Motor", "Web KoeCode"} {
		if !slices.Contains(v.Terms, name) {
			t.Errorf("missing %q in %v", name, v.Terms)
		}
	}
	sessions[0].Dormant = nil
	f.forProject(project.ID, sessions, []koewire.Project{project})
	if f.roots[project.ID] == nil {
		t.Fatal("no directory read after the first agent started in the root")
	}
}
