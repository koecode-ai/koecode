// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// A project's own servers go to a private file of the engine's data named
// by the project's id, and come back as they were: the keys the editor
// does not edit and the values still to give (empty) included.
func TestStoreRoundTrip(t *testing.T) {
	data, project := t.TempDir(), t.TempDir()
	store := Store{Dir: StoreDir(filepath.Join(data, DirName))}
	own := Own{
		Servers: map[string]koewire.McpServerDefinition{
			"stripe": {Type: koewire.McpTransportHTTP, URL: ptr("https://mcp.stripe.com"), Headers: map[string]string{"Authorization": ""}, Extra: map[string]any{"timeout": int64(30000)}},
			"db":     {Type: koewire.McpTransportStdio, Command: ptr("db-mcp"), Args: []string{"--ro"}, Env: map[string]string{"DB_PASSWORD": "s3cr3t"}},
		},
		Disabled: []string{"tracker"},
	}
	if err := store.Save(projectID, own); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, own) {
		t.Errorf("loaded %+v\nwant %+v", got, own)
	}
	// By the upper-case id too.
	if again, _ := store.Load(strings.ToUpper(projectID)); !reflect.DeepEqual(again, own) {
		t.Errorf("upper-case id loaded %+v", again)
	}
	path := filepath.Join(data, DirName, "projects", projectID+".json")
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v; want 0600", fi.Mode().Perm())
	}
	if rel, err := filepath.Rel(project, path); err == nil && !strings.HasPrefix(rel, "..") {
		t.Errorf("the store is inside the project: %s", path)
	}
	if got := store.Projects(); !reflect.DeepEqual(got, []string{projectID}) {
		t.Errorf("Projects = %v", got)
	}

	// Nothing left: the file goes.
	if err := store.Save(projectID, Own{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("an empty project keeps its file: %v", err)
	}
}

// An id that is not a UUID names no file, so none can leave the store's
// folder; a project without a file, or a Store without a folder, has
// nothing.
func TestStoreIDs(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	for _, id := range []string{"../escape", "a/b", "not-a-uuid"} {
		if err := store.Save(id, Own{Disabled: []string{"x"}}); err == nil {
			t.Errorf("Save(%q) wrote", id)
		}
		if _, err := store.Load(id); err == nil {
			t.Errorf("Load(%q) read", id)
		}
	}
	if own, err := store.Load(projectID); err != nil || own.Servers != nil || own.Disabled != nil {
		t.Errorf("no file = %+v, %v", own, err)
	}
	if own, err := (Store{}).Load(projectID); err != nil || own.Servers != nil {
		t.Errorf("no store = %+v, %v", own, err)
	}
	if err := (Store{}).Save(projectID, Own{Disabled: []string{"x"}}); err == nil {
		t.Error("a Store without a folder wrote")
	}
	if err := store.Delete(projectID); err != nil {
		t.Errorf("deleting what is not there: %v", err)
	}
}

// A file that is not the store's JSON is an error, and a write through the
// service leaves it as it was.
func TestStoreUnreadable(t *testing.T) {
	e := newServiceEnv(t)
	path := filepath.Join(e.svc.Store.Dir, projectID+".json")
	writeFile(t, path, "not json")
	if _, err := e.svc.Store.Load(projectID); err == nil {
		t.Fatal("an unreadable file loaded")
	}
	err := e.svc.Save(t.Context(), koewire.McpConfigSaveParams{Scope: koewire.McpServerOriginEngine, ProjectID: ptr(projectID), Name: "x", Definition: koewire.McpServerDefinition{Type: koewire.McpTransportStdio, Command: ptr("x")}})
	wantCode(t, err, koewire.RPCErrorCodeUnavailable)
	wantCode(t, e.svc.SetEnabled(projectID, "x", false), koewire.RPCErrorCodeUnavailable)
	if got := read(t, path); got != "not json" {
		t.Errorf("the file was written over: %q", got)
	}
	// Read as empty, as a session gets it.
	if _, err := e.svc.State(projectID); err != nil {
		t.Errorf("State: %v", err)
	}
}
