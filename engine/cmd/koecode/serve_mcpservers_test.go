// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/mcpconfig"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// A project's own MCP servers live in a private file of the engine's data,
// outside the project's folder, which outlives a restart and goes when the
// project is deleted; the file of a project deleted while the engine did
// not hear of it goes when the engine starts. So does the file of those
// servers a Claude Code session got and an engine that stopped without
// closing it left, with the temporary files of cut writes; a deleted
// session's goes with it.
func TestServeProjectMCPServersGoWithTheProject(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	store := mcpconfig.Store{Dir: mcpconfig.StoreDir(filepath.Join(data, mcpconfig.DirName))}
	const gone = "0e6b9d4a-2c1f-4b7e-8a3d-5f6e7a8b9c0d"
	if err := store.Save(gone, mcpconfig.Own{Disabled: []string{"tracker"}}); err != nil {
		t.Fatal(err)
	}
	const stale = "5e550000-0000-4000-8000-0000000000ee"
	staleFiles := []string{claudecode.MCPConfigPath(data, stale), filepath.Join(filepath.Dir(claudecode.MCPConfigPath(data, stale)), "."+stale+".mcp.json.tmp-cut"),
		filepath.Join(store.Dir, "."+gone+".json.tmp-cut")}
	for _, f := range staleFiles {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(`{"mcpServers":{"stripe":{"headers":{"Authorization":"Bearer rk_test"}}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := startServeAt(t, data, cwd, script.Script{}, nil)
	testutil.Eventually(t, "the file of a project that does not exist removed at the start", 10*time.Second, func() bool {
		return len(store.Projects()) == 0
	})
	for _, f := range staleFiles {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s stayed at the start: %v", filepath.Base(f), err)
		}
	}

	proj := rpctest.Decode[koewire.ProjectCreateResult](t, r.macCall(t, koewire.MethodProjectCreate, map[string]any{"name": "Tienda", "root_directory": cwd})).Project
	save := r.callAs(t, rpctest.Principal(rpc.RoleMacApp), koewire.MethodMcpConfigSave, map[string]any{
		"project_id": proj.ID, "scope": "engine", "name": "stripe",
		"definition": map[string]any{"type": "http", "url": "https://mcp.stripe.com", "headers": map[string]any{"Authorization": "Bearer rk_test"}},
	})
	if save.Error != nil {
		t.Fatalf("save: %+v", save.Error)
	}
	path := filepath.Join(data, mcpconfig.DirName, "projects", proj.ID+".json")
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v; want 0600", fi.Mode().Perm())
	}
	if entries, _ := os.ReadDir(cwd); len(entries) != 0 {
		t.Errorf("the project's folder got files: %v", entries)
	}
	servers := r.engine.mcpConfig.ForSession(proj.ID, cwd)
	found := false
	for _, s := range servers {
		if s.Name == "stripe" && s.Origin == koewire.McpServerOriginEngine && s.Enabled {
			found = true
		}
	}
	if !found {
		t.Errorf("a session of the project does not get stripe: %+v", servers)
	}

	// A deleted session's file goes with it.
	ses, err := r.engine.mgr.Create(t.Context(), session.CreateRequest{Cwd: cwd, ProjectID: proj.ID, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	sesFile := claudecode.MCPConfigPath(data, ses.ID())
	if err := os.WriteFile(sesFile, []byte(`{"mcpServers":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.engine.mgr.Delete(t.Context(), ses.ID()); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the deleted session's file removed", 10*time.Second, func() bool {
		_, err := os.Stat(sesFile)
		return os.IsNotExist(err)
	})

	// The file of a project that exists outlives a restart.
	r.stopServe(t)
	r = startServeAt(t, data, cwd, script.Script{}, nil)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the project's file after a restart: %v", err)
	}

	if res := r.callAs(t, rpctest.Principal(rpc.RoleMacApp), koewire.MethodProjectDelete, map[string]any{"project_id": proj.ID}); res.Error != nil {
		t.Fatalf("project.delete: %+v", res.Error)
	}
	testutil.Eventually(t, "the deleted project's MCP servers removed", 10*time.Second, func() bool {
		_, err := os.Stat(path)
		return os.IsNotExist(err)
	})
}
