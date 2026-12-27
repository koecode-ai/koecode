// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package workspace_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/workspacetest"
	"koecode.ai/engine/internal/wire/koewire"
)

// The core is the resolver the assembly hands to the areas.
var _ workspace.Resolver = (*session.Manager)(nil)

const (
	sessionInProject = "11111111-1111-4111-8111-111111111111"
	sessionAlone     = "22222222-2222-4222-8222-222222222222"
	projectWithRoot  = "33333333-3333-4333-8333-333333333333"
	projectNoRoot    = "44444444-4444-4444-8444-444444444444"
)

func ptr(s string) *string { return &s }

func resolver() workspacetest.Resolver {
	return workspacetest.Resolver{
		Sessions: map[string]koewire.Session{
			sessionInProject: {ID: sessionInProject, ProjectID: ptr(projectWithRoot), FullPath: testutil.Path("/work/app/sub/")},
			sessionAlone:     {ID: sessionAlone, FullPath: testutil.Path("/work/alone")},
		},
		Projects: map[string]koewire.Project{
			projectWithRoot: {ID: projectWithRoot, Name: "app", RootDirectory: ptr(testutil.Path("/work/app"))},
			projectNoRoot:   {ID: projectNoRoot, Name: "loose"},
		},
	}
}

// TestResolve: a call names a session or a project, exactly one of the
// two fields; an unknown id is not_found; a project without
// root_directory is invalid_params.
func TestResolve(t *testing.T) {
	r := resolver()
	cases := []struct {
		name     string
		sid, pid *string
		want     workspace.Scope
		err      error
		code     koewire.RPCErrorCode
	}{
		{
			name: "session of a project",
			sid:  ptr(strings.ToUpper(sessionInProject)),
			want: workspace.Scope{SessionID: sessionInProject, ProjectID: projectWithRoot, Root: testutil.Path("/work/app/sub"),
				Topic: session.ProjectTopic(projectWithRoot)},
		},
		{
			name: "session without a project",
			sid:  ptr(sessionAlone),
			want: workspace.Scope{SessionID: sessionAlone, Root: testutil.Path("/work/alone"),
				Topic: session.SessionTopic(sessionAlone)},
		},
		{
			name: "project",
			pid:  ptr(projectWithRoot),
			want: workspace.Scope{ProjectID: projectWithRoot, Root: testutil.Path("/work/app"),
				Topic: session.ProjectTopic(projectWithRoot)},
		},
		{name: "neither", err: workspace.ErrScope, code: koewire.RPCErrorCodeInvalidParams},
		{name: "empty strings", sid: ptr(""), pid: ptr(" "), err: workspace.ErrScope, code: koewire.RPCErrorCodeInvalidParams},
		{name: "both", sid: ptr(sessionAlone), pid: ptr(projectWithRoot), err: workspace.ErrScope, code: koewire.RPCErrorCodeInvalidParams},
		{name: "unknown session", sid: ptr("99999999-9999-4999-8999-999999999999"), err: workspace.ErrUnknownSession, code: koewire.RPCErrorCodeNotFound},
		{name: "unknown project", pid: ptr("99999999-9999-4999-8999-999999999999"), err: workspace.ErrUnknownProject, code: koewire.RPCErrorCodeNotFound},
		{name: "project without root_directory", pid: ptr(projectNoRoot), err: workspace.ErrNoRoot, code: koewire.RPCErrorCodeInvalidParams},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := workspace.Resolve(r, tc.sid, tc.pid)
			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Fatalf("err = %v, want %v", err, tc.err)
				}
				if c := rpc.Code(err); c != tc.code {
					t.Fatalf("code = %s, want %s", c, tc.code)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("scope = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestResolveWithManager is the resolver the core implements: a stopped
// (saved, not running) session is valid, and a project without
// root_directory is invalid_params.
func TestResolveWithManager(t *testing.T) {
	fake := fakeprovider.New(t, script.Script{})
	m, err := session.NewManager(session.Config{StateDir: t.TempDir(), Providers: fake.Providers(), Grace: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })

	root := t.TempDir()
	proj, err := m.CreateProject(koewire.Project{Name: "app", RootDirectory: &root})
	if err != nil {
		t.Fatal(err)
	}
	loose, err := m.CreateProject(koewire.Project{Name: "loose"})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := m.Create(context.Background(), session.CreateRequest{Name: "s", Cwd: root, ProjectID: proj.ID, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}

	sid := strings.ToUpper(rec.ID()) // as protocol 2 sent it
	sc, err := workspace.Resolve(m, &sid, nil)
	if err != nil {
		t.Fatalf("stopped session: %v", err)
	}
	if sc.Root != root || sc.SessionID != strings.ToLower(rec.ID()) || sc.Topic != session.ProjectTopic(proj.ID) {
		t.Fatalf("stopped session scope = %+v", sc)
	}
	if sc, err = workspace.Resolve(m, nil, &proj.ID); err != nil || sc.Root != root {
		t.Fatalf("project scope = %+v, %v", sc, err)
	}
	if _, err = workspace.Resolve(m, nil, &loose.ID); !errors.Is(err, workspace.ErrNoRoot) || rpc.Code(err) != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("project without root: %v (%s)", err, rpc.Code(err))
	}
	unknown := "99999999-9999-4999-8999-999999999999"
	if _, err = workspace.Resolve(m, &unknown, nil); rpc.Code(err) != koewire.RPCErrorCodeNotFound {
		t.Fatalf("unknown session: %v", err)
	}
}

// TestNaturalOrder is the order of files.list and git.repos: numbers as
// numbers, case ignored, ties by bytes.
func TestNaturalOrder(t *testing.T) {
	want := []string{"a", "B", "c", "file1", "File2", "file2", "file10", "file010b", "file10b", "x9y", "x10y", "Zeta", "zz"}
	got := slices.Clone(want)
	slices.Reverse(got)
	slices.SortFunc(got, workspace.CompareNatural)
	if !slices.Equal(got, want) {
		t.Fatalf("order = %q, want %q", got, want)
	}
	pairs := [][2]string{{"file2", "file10"}, {"a", "b"}, {"a", "B"}, {"A", "b"}, {"img9.png", "img12.png"}, {"v1.9", "v1.10"}, {"ab", "abc"}}
	for _, p := range pairs {
		if !workspace.LessNatural(p[0], p[1]) || workspace.LessNatural(p[1], p[0]) {
			t.Errorf("%q < %q does not hold", p[0], p[1])
		}
	}
	if workspace.CompareNatural("same", "same") != 0 {
		t.Error("a name is not equal to itself")
	}
	// Digits longer than any integer still compare.
	if !workspace.LessNatural("n99999999999999999999999", "n100000000000000000000000") {
		t.Error("long numbers")
	}
}

// TestSkippedDirectories checks the folders skipped by name.
func TestSkippedDirectories(t *testing.T) {
	for _, name := range []string{".git", "node_modules", "DerivedData", ".claude", "__pycache__", "target", "dist"} {
		if !workspace.SkippedDirectory(name) {
			t.Errorf("%s is not skipped", name)
		}
	}
	for _, name := range []string{"src", "Build", "NODE_MODULES", ".github", ""} {
		if workspace.SkippedDirectory(name) {
			t.Errorf("%s is skipped", name)
		}
	}
	if n := len(workspace.SkippedDirectories()); n != 27 {
		t.Errorf("%d skipped directories, want the app's 27", n)
	}
}
