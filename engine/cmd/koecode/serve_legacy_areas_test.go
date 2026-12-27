// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/appfixture"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// areasOf is what the engine shows of a project's areas: its tasks (id,
// title, status, priority, area), its processes (id, name, command, folder,
// url) and its knowledge entries (id, kind, slug, title), each a line.
type projectAreas struct {
	Tasks, Processes, Knowledge []string
}

func areasOf(t *testing.T, c *testclient.KoeWire, projectID string) projectAreas {
	t.Helper()
	var a projectAreas
	tl := rpctest.Decode[koewire.TaskListResult](t, c.Call(koewire.MethodTaskList, &koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: projectID}))
	for _, x := range tl.Tasks {
		a.Tasks = append(a.Tasks, strings.Join([]string{x.ID, x.Title, string(x.Status), string(x.Priority), deref(x.Area)}, "|"))
	}
	if res := c.Call(koewire.MethodProcessList, &koewire.ProcessListParams{ProjectID: &projectID}); res.Error == nil {
		for _, x := range rpctest.Decode[koewire.ProcessListResult](t, res).Processes {
			a.Processes = append(a.Processes, strings.Join([]string{x.ID, x.Name, x.Command, deref(x.Folder), deref(x.URL)}, "|"))
		}
	}
	if res := c.Call(koewire.MethodKnowledgeList, &koewire.KnowledgeListParams{Scope: koewire.KnowledgeScopeProject, ProjectID: &projectID}); res.Error == nil {
		for _, x := range rpctest.Decode[koewire.KnowledgeListResult](t, res).Entries {
			a.Knowledge = append(a.Knowledge, strings.Join([]string{x.ID, string(x.Kind), x.Slug, x.Title}, "|"))
		}
	}
	return a
}

func writeSessionTasks(t *testing.T, root string) {
	t.Helper()
	dir := filepath.Join(root, "web", ".koecode", "tasks")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, appfixture.SessionPMain+".json"), []byte(`[{"id":"6B1C2D3E-4F5A-4B6C-8D7E-9F0A1B2C3D4E","title":"Home","status":0,"priority":1,"createdAt":800000000}]`))
}

func TestLegacyImportProjectCopiesItsAreas(t *testing.T) {
	fix := appfixture.Install(t)
	data := t.TempDir()
	r := startServeFlags(t, data, t.TempDir(), script.Script{}, nil, []string{"--embedded"})
	c := r.dialKoeWire(t)
	pID := strings.ToLower(appfixture.ProjectP)
	params := map[string]any{"project_id": pID}
	reg := r.engine.srv.Registry()

	// Roles and params.
	for _, role := range []rpc.Role{rpc.RoleCLI, rpc.RoleDevice} {
		res := rpctest.Dispatch(t, reg, rpctest.Principal(role), &koewire.RPC{ID: "x", Method: koewire.MethodLegacyImport, Params: params})
		wantCode(t, "as "+string(role), res, koewire.RPCErrorCodeUnauthorized)
	}
	wantCode(t, "neither", r.macAppImport(t, map[string]any{}), koewire.RPCErrorCodeInvalidParams)
	wantCode(t, "both", r.macAppImport(t, map[string]any{"project_id": pID, "global": true}), koewire.RPCErrorCodeInvalidParams)
	wantCode(t, "not in the app", r.macAppImport(t, map[string]any{"project_id": "00000000-0000-4000-8000-000000000000"}), koewire.RPCErrorCodeNotFound)
	if a := areasOf(t, c, pID); len(a.Tasks)+len(a.Processes)+len(a.Knowledge) != 0 {
		t.Fatalf("the embedded engine has P's data before any import: %+v", a)
	}

	writeSessionTasks(t, fix.Root)
	for _, want := range []int64{1, 0} {
		res := rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, params))
		if len(res.Failed) != 0 || countOf(res.Imported.Tasks) != want {
			t.Fatal(res)
		}
		if want == 1 {
			testclient.ExpectKoeWire(t, c, func(m *koewire.TaskUpsert) bool { return m.ScopeID == pID })
		}
		if got := areasOf(t, c, pID).Tasks; !slices.Equal(got, []string{"6b1c2d3e-4f5a-4b6c-8d7e-9f0a1b2c3d4e|Home|pending|high|Web"}) {
			t.Fatal(got)
		}
	}

	// A running process of P is a conflict: nothing changes.
	sleeper := rpctest.Decode[koewire.ProcessDefineResult](t, c.Call(koewire.MethodProcessDefine, &koewire.ProcessDefineParams{ProjectID: pID, Name: "Sleeper", Command: "sleep 30"}))
	if res := c.Call(koewire.MethodProcessStart, &koewire.ProcessStartParams{ProjectID: pID, ProcessID: sleeper.Process.ID}); res.Error != nil {
		t.Fatal(res.Error)
	}
	before := areasOf(t, c, pID)
	wantCode(t, "a running process", r.macAppImport(t, params), koewire.RPCErrorCodeConflict)
	if after := areasOf(t, c, pID); !slices.Equal(after.Processes, before.Processes) {
		t.Errorf("the conflict changed P's processes: %q", after.Processes)
	}
	if res := c.Call(koewire.MethodProcessStop, &koewire.ProcessStopParams{ProjectID: pID, ProcessID: sleeper.Process.ID}); res.Error != nil {
		t.Fatal(res.Error)
	}
}

// snapshotDir is every regular file under dir with its content.
func snapshotDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	if err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		out[path] = string(mustRead(t, path))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func equalSnapshots(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func writeFile(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}
