// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

type fakeProjects struct {
	projects map[string]koewire.Project
	sessions []koewire.Session
	// looked, when set, runs after each Project.
	looked func(id string)
}

func (f *fakeProjects) Project(id string) (koewire.Project, bool) {
	p, ok := f.projects[id]
	if f.looked != nil {
		f.looked(id)
	}
	return p, ok
}

func (f *fakeProjects) Projects() []koewire.Project {
	var out []koewire.Project
	for _, p := range f.projects {
		out = append(out, p)
	}
	return out
}

func (f *fakeProjects) Sessions() []koewire.Session { return f.sessions }

func ptr[T any](v T) *T { return &v }

func testSession(id, project, path string, kind koewire.SessionKind, provider *koewire.AgentProvider) koewire.Session {
	return koewire.Session{ID: id, ProjectID: ptr(project), FullPath: path, Kind: kind, Provider: provider}
}

func TestProjectFolders(t *testing.T) {
	base := t.TempDir()
	root := mkdir(t, filepath.Join(base, "repo"))
	app := mkdir(t, filepath.Join(root, "App"))
	web := mkdir(t, filepath.Join(root, "web"))
	link := filepath.Join(base, "link-to-app")
	if err := os.Symlink(app, link); err != nil {
		t.Fatal(err)
	}
	const p1, p2, p3 = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222", "33333333-3333-3333-3333-333333333333"
	claude, opencode := ptr(koewire.AgentProviderClaudeCode), ptr(koewire.AgentProviderOpencode)
	projects := &fakeProjects{
		projects: map[string]koewire.Project{
			p1: {ID: p1, RootDirectory: ptr(root)},
			p2: {ID: p2, MainSessionID: ptr("main")},
			p3: {ID: p3},
		},
		sessions: []koewire.Session{
			testSession("a", p1, app, koewire.SessionKindAgent, claude),
			testSession("b", p1, root, koewire.SessionKindAgent, claude),                        // the root again
			testSession("c", p1, link, koewire.SessionKindAgent, nil),                           // App through a symlink
			testSession("d", p1, web, koewire.SessionKindShell, nil),                            // a shell: not an agent
			testSession("e", p1, web, koewire.SessionKindAgent, opencode),                       // OpenCode gets them too
			testSession("f", p1, filepath.Join(base, "gone"), koewire.SessionKindAgent, claude), // deleted folder
			testSession("g", p2, web, koewire.SessionKindAgent, claude),
			testSession("main", p2, app, koewire.SessionKindAgent, claude),
			testSession("h", p3, web, koewire.SessionKindAgent, claude),
		},
	}
	for id, want := range map[string][]string{
		p1: {root, app, web},
		p2: {app, web}, // no root: the main session's folder first
		p3: {web},
	} {
		got, ok := ProjectFolders(projects, id)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: folders = %v, %v; want %v", id, got, ok, want)
		}
	}
	if _, ok := ProjectFolders(projects, "44444444-4444-4444-4444-444444444444"); ok {
		t.Error("an unknown project has folders")
	}
}
