// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// A project removed while one of its writes is in flight loses its file all
// the same: the removal waits for the write, which would otherwise create the
// file again after it went.
func TestForgetProjectWaitsForAWrite(t *testing.T) {
	e := newServiceEnv(t)
	projects := e.svc.Projects.(*fakeProjects)
	forgotten := make(chan struct{})
	projects.looked = func(id string) {
		// The project goes as the write has seen it, and the engine hears
		// of it at once.
		projects.looked = nil
		delete(projects.projects, id)
		go func() {
			defer close(forgotten)
			e.svc.ForgetProject(id)
		}()
	}
	def := koewire.McpServerDefinition{Type: koewire.McpTransportStdio, Command: ptr("own-mcp")}
	if err := e.svc.Save(t.Context(), koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: "own", Definition: def}); err != nil {
		t.Fatal(err)
	}
	<-forgotten
	if ids := e.svc.Store.Projects(); len(ids) != 0 {
		t.Errorf("the removed project's file stayed: %v", ids)
	}
	// A write after it finds no project, and writes nothing.
	wantCode(t, e.svc.Save(t.Context(), koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: "own", Definition: def}), koewire.RPCErrorCodeNotFound)
	if ids := e.svc.Store.Projects(); len(ids) != 0 {
		t.Errorf("a write recreated the file: %v", ids)
	}
}

// FollowRemovals first sweeps what the engine did not hear of: the file of
// a project that no longer exists and what a write cut off left; the file
// of a project that exists stays.
func TestFollowRemovalsSweeps(t *testing.T) {
	e := newServiceEnv(t)
	const gone = "0e6b9d4a-2c1f-4b7e-8a3d-5f6e7a8b9c0d"
	for _, id := range []string{projectID, gone} {
		if err := e.svc.Store.Save(id, Own{Disabled: []string{"tracker"}}); err != nil {
			t.Fatal(err)
		}
	}
	temp := filepath.Join(e.svc.Store.Dir, "."+projectID+".json.tmp-cut")
	writeFile(t, temp, `{"servers":{"own":{"type":"http","url":"https://x","headers":{"Authorization":"secret"}}}}`)
	e.svc.FollowRemovals()
	t.Cleanup(e.svc.Close)
	if ids := e.svc.Store.Projects(); !slices.Equal(ids, []string{projectID}) {
		t.Errorf("files left: %v, want the existing project's", ids)
	}
	if _, err := os.Stat(temp); !os.IsNotExist(err) {
		t.Errorf("the temporary file stayed: %v", err)
	}
}
