// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil/appfixture"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// serve --embedded, the Mac app's engine, imports nothing of the app's
// when it starts, though the app's sources are configured: no import
// record is left and the areas are empty or at their defaults. The same
// data started without --embedded imports tasks once (the app's wake settings
// are not imported: Koe's footprint replaced them, and no import record of
// them is left). And with --data-dir and no fixture in the environment the
// engine has no source of the app's at all.
func TestServeEmbeddedImportsNothing(t *testing.T) {
	fix := appfixture.Install(t)
	writeSessionTasks(t, fix.Root)
	data, cwd := t.TempDir(), t.TempDir()
	sc := script.Script{}
	projectP := strings.ToLower(appfixture.ProjectP)
	records := []string{
		filepath.Join(tasks.DirName, "imported.json"),
	}
	autonomyRecord := filepath.Join(data, autonomy.DirName, appimport.LedgerName)

	r := startServeFlags(t, data, cwd, sc, nil, []string{"--embedded"})
	if r.engine.appDir != fix.AppDir || r.engine.appPrefs == nil || r.engine.importAtStart {
		t.Fatalf("embedded engine's sources: dir %q prefs %v import at start %v", r.engine.appDir, r.engine.appPrefs != nil, r.engine.importAtStart)
	}
	c := r.dialKoeWire(t)
	for _, rel := range records {
		if _, err := os.Stat(filepath.Join(data, rel)); !os.IsNotExist(err) {
			t.Errorf("serve --embedded left %s: %v", rel, err)
		}
	}
	listAreas := func(c *testclient.KoeWire) (taskCount, globalKnowledge, procs int) {
		t.Helper()
		taskCount = len(rpctest.Decode[koewire.TaskListResult](t, c.Call(koewire.MethodTaskList,
			&koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: projectP})).Tasks)
		globalKnowledge = len(rpctest.Decode[koewire.KnowledgeListResult](t, c.Call(koewire.MethodKnowledgeList,
			&koewire.KnowledgeListParams{Scope: koewire.KnowledgeScopeGlobal})).Entries)
		procs = len(rpctest.Decode[koewire.ProcessListResult](t, c.Call(koewire.MethodProcessList, &koewire.ProcessListParams{})).Processes)
		return
	}
	nt, nk, np := listAreas(c)
	if nt != 0 || nk != 0 || np != 0 {
		t.Errorf("serve --embedded imported: %d tasks of P, %d global entries, %d processes", nt, nk, np)
	}
	r.stopServe(t)

	// The same data, headless: it imports as it always did.
	r = startServeAt(t, data, cwd, sc, nil)
	if !r.engine.importAtStart {
		t.Fatal("a headless engine does not import at start")
	}
	for _, rel := range records {
		if _, err := os.Stat(filepath.Join(data, rel)); err != nil {
			t.Errorf("serve without --embedded: %v", err)
		}
	}
	c = r.dialKoeWire(t)
	nt, nk, np = listAreas(c)
	if nt != 1 || nk != 0 || np != 0 {
		t.Errorf("serve without --embedded imported %d tasks of P, %d global entries, %d processes; want 1, 0, 0", nt, nk, np)
	}
	if _, err := os.Stat(autonomyRecord); !os.IsNotExist(err) {
		t.Errorf("serve without --embedded left an import record of the wake settings: %v", err)
	}
	r.stopServe(t)

	// No fixture: with --data-dir, none of the user's sources.
	t.Setenv(platform.EnvAppDir, "")
	t.Setenv(appimport.EnvVar, "")
	r = startServeFlags(t, t.TempDir(), cwd, sc, nil, []string{"--embedded"})
	if r.engine.appDir != "" || r.engine.appPrefs != nil {
		t.Errorf("with --data-dir and no fixture the engine reads the app's data: dir %q, prefs %v", r.engine.appDir, r.engine.appPrefs != nil)
	}
}
