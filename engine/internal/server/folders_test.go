// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// folders.list: the folders of the engine's
// machine, to choose a project's.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// foldersFixture is an engine whose user's home is home.
func foldersFixture(t *testing.T) (f *dispatchFixture, home string) {
	t.Helper()
	f = newDispatchFixture(t, script.Script{})
	home = filepath.Join(t.TempDir(), "home")
	mkdirs(t, home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return f, home
}

func mkdirs(t *testing.T, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// listFolders asks for path ("": none) as a paired device.
func (f *dispatchFixture) listFolders(t *testing.T, path string) *koewire.RPCResult {
	t.Helper()
	params := map[string]any{}
	if path != "" {
		params["path"] = path
	}
	return rpctest.Dispatch(t, f.srv.Registry(), rpctest.Principal(rpc.RoleDevice),
		&koewire.RPC{ID: "l", Method: koewire.MethodFoldersList, Params: params})
}

func (f *dispatchFixture) folders(t *testing.T, path string) koewire.FoldersListResult {
	t.Helper()
	return rpctest.Decode[koewire.FoldersListResult](t, f.listFolders(t, path))
}

func folderNames(res koewire.FoldersListResult) []string {
	out := []string{}
	for _, e := range res.Folders {
		out = append(out, e.Name)
	}
	return out
}

// Without a path, the home; only its visible folders, in natural order; a
// path may start with ~; and each listing leads up to the root of the file
// system, which has no parent.
func TestKoeWireFoldersList(t *testing.T) {
	f, home := foldersFixture(t)
	mkdirs(t, filepath.Join(home, "web10"), filepath.Join(home, "Web2"), filepath.Join(home, "api", "v1"), filepath.Join(home, ".hidden"))
	if err := os.WriteFile(filepath.Join(home, "a-file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	res := f.folders(t, "")
	if res.Path != home || res.Parent == nil || *res.Parent != filepath.Dir(home) || res.Truncated != nil || res.ProjectID != nil {
		t.Fatalf("home: %+v", res)
	}
	if got := folderNames(res); !slices.Equal(got, []string{"api", "Web2", "web10"}) {
		t.Fatalf("home's folders %q", got)
	}
	if res := f.folders(t, "~/api"); res.Path != filepath.Join(home, "api") || !slices.Equal(folderNames(res), []string{"v1"}) {
		t.Fatalf("~/api: %+v", res)
	}
	// A folder without any is an empty list, not an error.
	if res := f.folders(t, filepath.Join(home, "web10")); len(res.Folders) != 0 {
		t.Fatalf("an empty folder: %+v", res)
	}
	// A child's path is its folder's, a slash and its name, on any system.
	if res := f.folders(t, home+"/api/v1"); res.Path != filepath.Join(home, "api", "v1") {
		t.Fatalf("a child by a slash: %+v", res)
	}
	at := res
	for steps := 0; at.Parent != nil; steps++ {
		if steps > 50 {
			t.Fatal("no root above the home")
		}
		at = f.folders(t, *at.Parent)
	}
	if filepath.Dir(at.Path) != at.Path {
		t.Fatalf("%s has no parent and is not a root", at.Path)
	}
}

// Every folder that is not hidden shows, also those files.list skips by
// their name: any of them may be, or already be, a project's root.
func TestKoeWireFoldersListAnyName(t *testing.T) {
	f, home := foldersFixture(t)
	want := []string{"build", "Carthage", "DerivedData", "dist", "node_modules", "out", "plain", "Pods", "target", "venv"}
	for _, name := range want {
		mkdirs(t, filepath.Join(home, name))
	}
	mkdirs(t, filepath.Join(home, ".build"), filepath.Join(home, "only", "build"))
	want = slices.Insert(want, 5, "only")
	project := rpctest.Decode[koewire.ProjectCreateResult](t, rpctest.Dispatch(t, f.srv.Registry(), rpctest.Principal(rpc.RoleDevice),
		&koewire.RPC{ID: "c", Method: koewire.MethodProjectCreate, Params: map[string]any{"name": "Target", "root_directory": filepath.Join(home, "target")}})).Project.ID
	res := f.folders(t, "")
	if got := folderNames(res); !slices.Equal(got, want) {
		t.Fatalf("home's folders %q, want %q", got, want)
	}
	for _, e := range res.Folders {
		wantID := "absent"
		if e.Name == "target" {
			wantID = project
		}
		if got := optional(e.ProjectID); got != wantID {
			t.Errorf("%s is the project %s, want %s", e.Name, got, wantID)
		}
	}
	if got := folderNames(f.folders(t, "~/only")); !slices.Equal(got, []string{"build"}) {
		t.Errorf("~/only's folders %q", got)
	}
}

// A folder that already is a project's root says whose, as an entry and as
// the folder listed, also when the project keeps it through a symbolic link.
func TestKoeWireFoldersListProjects(t *testing.T) {
	f, home := foldersFixture(t)
	code := filepath.Join(home, "code")
	mkdirs(t, filepath.Join(code, "plain"), filepath.Join(code, "web"), filepath.Join(code, "linked", "inside"))
	project := func(name, root string) string {
		t.Helper()
		return rpctest.Decode[koewire.ProjectCreateResult](t, rpctest.Dispatch(t, f.srv.Registry(), rpctest.Principal(rpc.RoleDevice),
			&koewire.RPC{ID: "c", Method: koewire.MethodProjectCreate, Params: map[string]any{"name": name, "root_directory": root}})).Project.ID
	}
	want := map[string]string{"web": project("Web", filepath.Join(code, "web")), "plain": "", "linked": ""}
	link := filepath.Join(home, "link")
	if err := os.Symlink(code, link); err != nil {
		t.Logf("no symbolic links here: %v", err)
		link = code
	}
	want["linked"] = project("Linked", filepath.Join(link, "linked"))
	for _, dir := range []string{code, link} {
		res := f.folders(t, dir)
		if len(res.Folders) != len(want) {
			t.Fatalf("%s: %+v", dir, res.Folders)
		}
		for _, e := range res.Folders {
			if got := optional(e.ProjectID); got != want[e.Name] && (want[e.Name] != "" || got != "absent") {
				t.Errorf("%s: %s is the project %s, want %q", dir, e.Name, got, want[e.Name])
			}
		}
	}
	if res := f.folders(t, filepath.Join(code, "linked")); optional(res.ProjectID) != want["linked"] {
		t.Errorf("the folder listed: %+v", res)
	}
	// It is read every time, and reading makes nothing.
	if ents, err := os.ReadDir(filepath.Join(code, "plain")); err != nil || len(ents) != 0 {
		t.Errorf("plain has %v, %v", ents, err)
	}
}

// An answer has 1000 folders at most, and says when there are more.
func TestKoeWireFoldersListLimit(t *testing.T) {
	f, home := foldersFixture(t)
	for i := range 1000 {
		mkdirs(t, filepath.Join(home, fmt.Sprintf("d%d", i)))
	}
	// Files do not count.
	if err := os.WriteFile(filepath.Join(home, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if res := f.folders(t, ""); len(res.Folders) != 1000 || res.Truncated != nil {
		t.Fatalf("the limit: %d folders, truncated %v", len(res.Folders), res.Truncated)
	}
	mkdirs(t, filepath.Join(home, "d1000"))
	res := f.folders(t, "")
	if len(res.Folders) != 1000 || res.Truncated == nil || !*res.Truncated || res.Folders[999].Name != "d999" {
		t.Fatalf("over the limit: %d folders, truncated %v", len(res.Folders), res.Truncated)
	}
}

// Each thing that stops a listing has its own text.
func TestKoeWireFoldersListErrors(t *testing.T) {
	f, home := foldersFixture(t)
	file := filepath.Join(home, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	closed := filepath.Join(home, "closed")
	mkdirs(t, closed)
	for _, c := range []struct {
		name, path string
		code       koewire.RPCErrorCode
		text       string
	}{
		{"missing", filepath.Join(home, "gone"), koewire.RPCErrorCodeNotFound, texts.CodeFolderNotFound},
		{"a file", file, koewire.RPCErrorCodeInvalidParams, texts.CodeFolderNotAFolder},
		{"relative", "code/web", koewire.RPCErrorCodeInvalidParams, texts.CodeProjectBadPath},
		{"no permission", closed, koewire.RPCErrorCodeUnavailable, texts.CodeFolderNoPermission},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.path == closed {
				if runtime.GOOS == "windows" || os.Geteuid() == 0 {
					t.Skip("this user reads every folder")
				}
				if err := os.Chmod(closed, 0); err != nil {
					t.Fatal(err)
				}
				defer func() { _ = os.Chmod(closed, 0o700) }() //nolint:gosec // a folder of the test's
			}
			res := f.listFolders(t, c.path)
			if res.Error == nil || res.Error.Code != c.code || res.Error.Detail == nil || res.Error.Detail.Code != c.text {
				t.Fatalf("%+v, want %s with %s", res.Error, c.code, c.text)
			}
		})
	}
}

// The user's clients list folders, as they create projects; a session's
// process does not.
func TestKoeWireFoldersListRoles(t *testing.T) {
	f, _ := foldersFixture(t)
	for role, allowed := range map[rpc.Role]bool{
		rpc.RoleDevice: true, rpc.RoleCLI: true, rpc.RoleDesktopApp: true, rpc.RoleMacApp: true, rpc.RoleSession: false,
	} {
		res := rpctest.Dispatch(t, f.srv.Registry(), rpctest.Principal(role), &koewire.RPC{ID: "r", Method: koewire.MethodFoldersList})
		if allowed && res.Error != nil {
			t.Errorf("%s: %+v", role, res.Error)
		}
		if !allowed && (res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized) {
			t.Errorf("%s: %+v, want unauthorized", role, res.Error)
		}
	}
	if list, create := koewire.Methods[koewire.MethodFoldersList], koewire.Methods[koewire.MethodProjectCreate]; !slices.Equal(list.Auth, create.Auth) {
		t.Errorf("folders.list is for %v, project.create for %v", list.Auth, create.Auth)
	}
}
