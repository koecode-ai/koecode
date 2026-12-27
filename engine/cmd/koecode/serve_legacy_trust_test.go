// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/foldertrust"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/appfixture"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// legacy.import trusts the folders of the project it brings, as an upgrade
// does with those the engine had: only undecided ones, never the home folder,
// one that holds it or a disk's root. The folders come from the app's data
// alone, only the Mac app may ask, and nothing else gains trust: another
// project's folder, a session's outside its project's root, a loose
// session's or a project made later.
func TestLegacyImportTrustsTheProjectsFolders(t *testing.T) {
	fix := appfixture.Install(t)
	home := filepath.Join(fix.Root, "home")
	dir := func(rel string) string {
		t.Helper()
		path := filepath.Join(fix.Root, filepath.FromSlash(rel))
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	testutil.SetHome(t, dir("home"))
	uuid := func(n int) string { return fmt.Sprintf("c1a2b3c4-d5e6-4f70-8192-%012x", n) }
	var projects, sessions []string
	project := func(n int, root string) string {
		more := ""
		if root != "" {
			more = fmt.Sprintf(`,"rootDirectory":%q`, root)
		}
		projects = append(projects, fmt.Sprintf(`{"id":%q,"name":"Project %d","createdAt":700000000,"sortOrder":%d,"color":"blue","icon":"globe"%s}`, uuid(n), n, n, more))
		return uuid(n)
	}
	session := func(n int, folder, projectID string) {
		more := ""
		if projectID != "" {
			more = fmt.Sprintf(`,"projectId":%q`, projectID)
		}
		sessions = append(sessions, fmt.Sprintf(`{"id":%q,"name":"Session %d","workingDirectory":"file://%s/","type":"agent","createdAt":784000000,"sortOrder":%d%s}`,
			uuid(100+n), n, folder, n, more))
	}
	rooted := project(1, dir("web"))
	session(1, dir("web/frontend"), rooted)
	session(2, dir("elsewhere"), rooted)
	rootless := project(2, "")
	session(3, dir("shop/backend"), rootless)
	session(4, dir("shop/site"), rootless)
	imported := []string{
		rooted, rootless, project(3, dir("declined")), project(4, dir("declined-above/nested")),
		project(5, home), project(6, fix.Root), project(7, string(filepath.Separator)),
	}
	project(8, dir("not-imported"))
	session(5, dir("loose"), "")
	fix.WritePrefs(t, []byte("["+strings.Join(projects, ",")+"]"), []byte("["+strings.Join(sessions, ",")+"]"))

	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, nil, []string{"--embedded"})
	call := func(role rpc.Role, method string, params map[string]any) *koewire.RPCResult {
		t.Helper()
		return rpctest.Dispatch(t, r.engine.srv.Registry(), rpctest.Principal(role), &koewire.RPC{ID: "call", Method: method, Params: params})
	}
	want := func(when string, decisions map[string]koewire.FolderTrustDecision) {
		t.Helper()
		for rel, decision := range decisions {
			path := rel
			if !filepath.IsAbs(rel) {
				path = filepath.Join(fix.Root, filepath.FromSlash(rel))
			}
			if got := r.engine.folderTrust.Store.Decision(path); got != decision {
				t.Errorf("%s: %s is %s, want %s", when, rel, got, decision)
			}
		}
	}
	for _, rel := range []string{"declined", "declined-above"} {
		if err := r.engine.folderTrust.Store.Set(filepath.Join(fix.Root, rel), false, foldertrust.ByUser); err != nil {
			t.Fatal(err)
		}
	}

	for _, role := range []rpc.Role{rpc.RoleDevice, rpc.RoleCLI, rpc.RoleDesktopApp, rpc.RoleSession} {
		wantCode(t, string(role), call(role, koewire.MethodLegacyImport, map[string]any{"project_id": rooted}), koewire.RPCErrorCodeUnauthorized)
	}
	want("refused", map[string]koewire.FolderTrustDecision{"web": koewire.FolderTrustDecisionUndecided})

	for _, id := range imported {
		if res := r.macAppImport(t, map[string]any{"project_id": id}); res.Error != nil {
			t.Fatal(res.Error)
		}
	}
	after := map[string]koewire.FolderTrustDecision{
		"web": koewire.FolderTrustDecisionTrusted, "web/frontend": koewire.FolderTrustDecisionTrusted,
		"shop/backend": koewire.FolderTrustDecisionTrusted, "shop/site": koewire.FolderTrustDecisionTrusted,
		"declined": koewire.FolderTrustDecisionDeclined, "declined-above/nested": koewire.FolderTrustDecisionDeclined,
		"elsewhere": koewire.FolderTrustDecisionUndecided, "shop": koewire.FolderTrustDecisionUndecided,
		"home": koewire.FolderTrustDecisionUndecided, ".": koewire.FolderTrustDecisionUndecided,
		string(filepath.Separator): koewire.FolderTrustDecisionUndecided,
		"not-imported":             koewire.FolderTrustDecisionUndecided, "loose": koewire.FolderTrustDecisionUndecided,
	}
	want("imported", after)

	// A folder the engine's copy was moved to is not the app's: importing
	// again, after the user declined the app's, trusts neither.
	if res := call(rpc.RoleDevice, koewire.MethodProjectUpdate, map[string]any{"project_id": rooted, "root_directory": dir("moved")}); res.Error != nil {
		t.Fatal(res.Error)
	}
	if err := r.engine.folderTrust.Store.Set(filepath.Join(fix.Root, "web"), false, foldertrust.ByUser); err != nil {
		t.Fatal(err)
	}
	for _, params := range []map[string]any{{"project_id": rooted}, {"global": true}, {"project_images": true}, {"loose_sessions": true}} {
		if res := r.macAppImport(t, params); res.Error != nil {
			t.Fatal(res.Error)
		}
	}
	after["web"], after["web/frontend"], after["moved"] = koewire.FolderTrustDecisionDeclined, koewire.FolderTrustDecisionDeclined, koewire.FolderTrustDecisionUndecided
	want("again", after)

	// Projects made later, from the phone or this computer.
	for rel, role := range map[string]rpc.Role{"phone": rpc.RoleDevice, "terminal": rpc.RoleCLI} {
		if res := call(role, koewire.MethodProjectCreate, map[string]any{"name": rel, "root_directory": dir(rel)}); res.Error != nil {
			t.Fatal(res.Error)
		}
		want("made later", map[string]koewire.FolderTrustDecision{rel: koewire.FolderTrustDecisionUndecided})
	}
}
