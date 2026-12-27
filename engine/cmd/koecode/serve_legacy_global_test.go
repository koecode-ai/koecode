// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/testutil/appfixture"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The fixture's global layers, in the engine's lower case.
const (
	fixtureDecisionWeb    = "4d5e6f7a-8b9c-4dae-bfc0-3b4c5d6e7f8a"
	fixtureDecisionAPI    = "5e6f7a8b-9cad-4ebf-c0d1-4c5d6e7f8a9b"
	fixtureDecisionBranch = "6f7a8b9c-adbe-4fc0-d1e2-5d6e7f8a9bac"
)

// globalLayers is what the engine shows of the global layers: the open
// decisions (id|title) and the global knowledge (id|slug|title).
type globalLayers struct {
	Decisions []string
	Knowledge []string
}

func globalLayersOf(t *testing.T, c *testclient.KoeWire) globalLayers {
	t.Helper()
	var g globalLayers
	for _, d := range rpctest.Decode[koewire.DecisionListResult](t, c.Call(koewire.MethodDecisionList, &koewire.DecisionListParams{})).Decisions {
		g.Decisions = append(g.Decisions, d.ID+"|"+d.Title)
	}
	slices.Sort(g.Decisions)
	for _, e := range rpctest.Decode[koewire.KnowledgeListResult](t, c.Call(koewire.MethodKnowledgeList, &koewire.KnowledgeListParams{Scope: koewire.KnowledgeScopeGlobal})).Entries {
		g.Knowledge = append(g.Knowledge, e.ID+"|"+e.Slug+"|"+e.Title)
	}
	slices.Sort(g.Knowledge)
	return g
}

func (g globalLayers) String() string {
	b, _ := json.Marshal(g)
	return string(b)
}

// The app's global layers seen from the engine: legacy.import {global} of
// the fixture brings the two open decisions (not the answered one) and
// leaves the engine’s knowledge intact; the app's wake
// settings, followed sessions and delegation policy are not brought (Koe's
// footprint replaced them), not even as counts in the result. Repeated after the app
// changed, the engine's copy is the app's new one, without leftovers or
// duplicates; the projects' data does not change and no orchestrator
// appears. A file that cannot be read keeps the engine's copy of its area
// and is named in the result. A headless start afterwards brings nothing
// again.
func TestLegacyImportGlobalReplacesTheGlobalLayers(t *testing.T) {
	fix := appfixture.Install(t)
	data := t.TempDir()
	r := startServeFlags(t, data, t.TempDir(), script.Script{}, nil, []string{"--embedded"})
	c := r.dialKoeWire(t)
	pID := strings.ToLower(appfixture.ProjectP)
	global := map[string]any{"global": true}

	// The engine's own state before: a project imported, a global entry
	// and an open decision of its own.
	if res := r.macAppImport(t, map[string]any{"project_id": pID}); res.Error != nil {
		t.Fatal(res.Error)
	}
	note := koewire.KnowledgeKindNote
	own := rpctest.Decode[koewire.KnowledgeSaveResult](t, c.Call(koewire.MethodKnowledgeSave, &koewire.KnowledgeSaveParams{
		Scope: koewire.KnowledgeScopeGlobal, Kind: &note, Title: koewire.OptString("Del motor"), Description: koewire.OptString("Cuándo usarla."), Body: koewire.OptString("x"),
	})).Entry
	ownDecision, _, err := r.engine.decisions.Post(autonomy.Decision{Kind: autonomy.DecisionAction, Title: "Del motor", Context: "x"})
	if err != nil {
		t.Fatal(err)
	}
	before := globalLayersOf(t, c)
	if len(before.Decisions) != 1 || len(before.Knowledge) != 1 {
		t.Fatalf("the embedded engine has the app's global layers before any import: %s", before)
	}
	projectBefore, sessionsBefore := areasOf(t, c, pID), sessionsOf(t, c, pID)
	projectsBefore := len(r.engine.mgr.Projects())
	appBefore := snapshotDir(t, fix.AppDir)

	// The import, its counts and the engine's layers equal to the
	// fixture's.
	res := rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, global))
	n := res.Imported
	if countOf(n.Decisions) != 2 || n.Projects != nil || n.Sessions != nil || countOf(n.Tasks) != 0 || len(res.Failed) != 0 {
		t.Errorf("result = %s", mustJSON(t, res))
	}
	// The client hears the decisions change (before any
	// call of its own, which skips the events before its result).
	testclient.ExpectKoeWire(t, c, func(m *koewire.DecisionRemoved) bool { return m.DecisionID == strings.ToLower(ownDecision.ID) })
	testclient.ExpectKoeWire(t, c, func(m *koewire.DecisionUpsert) bool { return m.Decision.ID == fixtureDecisionAPI })
	g := globalLayersOf(t, c)
	wantDecisions := []string{fixtureDecisionWeb + "|¿Publico la portada nueva?", fixtureDecisionAPI + "|Pon la clave de producción en el llavero"}
	if !slices.Equal(g.Decisions, wantDecisions) {
		t.Errorf("open decisions = %q\nwant %q", g.Decisions, wantDecisions)
	}
	if !slices.Equal(g.Knowledge, before.Knowledge) {
		t.Errorf("global knowledge = %q (the engine's own was %s)", g.Knowledge, own.ID)
	}
	// The projects, their sessions and areas are as they were, and there is
	// no orchestrator.
	checkProjectsUnchanged := func(when string) {
		t.Helper()
		if a := areasOf(t, c, pID); !slices.Equal(a.Tasks, projectBefore.Tasks) || !slices.Equal(a.Processes, projectBefore.Processes) || !slices.Equal(a.Knowledge, projectBefore.Knowledge) {
			t.Errorf("%s: P's areas changed: %+v", when, a)
		}
		if ss := sessionsOf(t, c, pID); len(ss) != len(sessionsBefore) {
			t.Errorf("%s: P's sessions = %s", when, mustJSON(t, ss))
		}
		if got := len(r.engine.mgr.Projects()); got != projectsBefore {
			t.Errorf("%s: %d projects, want %d", when, got, projectsBefore)
		}
		if koe, ok := r.engine.mgr.Orchestrator(); ok {
			t.Errorf("%s: an orchestrator appeared: %s", when, koe.ID)
		}
	}
	checkProjectsUnchanged("after the global import")
	if after := snapshotDir(t, fix.AppDir); !equalSnapshots(appBefore, after) {
		t.Error("legacy.import {global} wrote the app's data folder")
	}

	// The app changes every global layer and the import is repeated: the
	// engine's copy is the new one, without leftovers or duplicates, and
	// the same each time.
	auto := filepath.Join(fix.AppDir, appimport.AutonomyDirName)
	writeFile(t, filepath.Join(auto, autonomy.SettingsFile), []byte(`{"isEnabled": false, "kinds": ["waitingForUser"], "hourlyBudget": 3}`))
	writeFile(t, filepath.Join(auto, autonomy.FollowedFile), []byte(`{"entries": {"D2B3C4D5-E6F7-4081-92A3-B4C5D6E7F809": {"since": "2026-11-13T09:30:00Z", "lastActivity": "2026-11-13T11:00:00Z"}}}`))
	writeFile(t, filepath.Join(auto, autonomy.PolicyFile), []byte(`{"catalogue": ["continue_work", "relay_user_answer", "user_instruction"], "paused": false, "projects": {}, "rules": ["user_instruction"]}`))
	var book map[string][]map[string]any
	if err := json.Unmarshal(mustRead(t, filepath.Join(auto, autonomy.DecisionsFile)), &book); err != nil {
		t.Fatal(err)
	}
	book["items"][0]["status"] = "answered"
	book["items"][0]["answer"] = map[string]any{"at": "2026-11-13T12:00:00Z", "device": "Mac", "optionIndex": 0}
	book["items"] = append(book["items"], map[string]any{
		"id": "7A8B9CAD-BECF-4D01-92A3-6E7F8A9BACBD", "kind": "action", "title": "Firma el contrato", "context": "", "options": []any{},
		"status": "open", "urgency": "normal", "createdAt": "2026-11-13T13:00:00Z",
	})
	writeFile(t, filepath.Join(auto, autonomy.DecisionsFile), mustJSON(t, book))
	appBefore = snapshotDir(t, fix.AppDir)
	wantDecisions = []string{fixtureDecisionAPI + "|Pon la clave de producción en el llavero", "7a8b9cad-becf-4d01-92a3-6e7f8a9bacbd|Firma el contrato"}
	var first globalLayers
	for i := range 3 {
		res = rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, global))
		if countOf(res.Imported.Decisions) != 2 ||
			len(res.Failed) != 0 {
			t.Errorf("import %d: %s", i+1, mustJSON(t, res))
		}
		if i == 0 {
			testclient.ExpectKoeWire(t, c, func(m *koewire.DecisionRemoved) bool { return m.DecisionID == fixtureDecisionWeb })
		}
		g = globalLayersOf(t, c)
		if i == 0 {
			first = g
			continue
		}
		if g.String() != first.String() {
			t.Errorf("import %d gave another state:\n%s\n%s", i+1, g, first)
		}
	}
	if !slices.Equal(g.Decisions, wantDecisions) {
		t.Errorf("open decisions after the change = %q\nwant %q", g.Decisions, wantDecisions)
	}
	if !slices.Equal(g.Knowledge, before.Knowledge) {
		t.Errorf("global knowledge after the change = %q", g.Knowledge)
	}
	// The answered decision the engine never had open is not brought, and
	// the engine's closed history is not touched.
	closed := rpctest.Decode[koewire.DecisionListResult](t, c.Call(koewire.MethodDecisionList, &koewire.DecisionListParams{IncludeClosed: ptrTo(true)})).Decisions
	for _, d := range closed {
		if d.ID == fixtureDecisionBranch || d.ID == fixtureDecisionWeb {
			t.Errorf("a closed decision of the app came: %s", mustJSON(t, d))
		}
	}
	checkProjectsUnchanged("after the repeated imports")
	// The app's data was only read.
	if after := snapshotDir(t, fix.AppDir); !equalSnapshots(appBefore, after) {
		t.Error("legacy.import {global} wrote the app's data folder")
	}

	// A file that cannot be read: the result names it and the engine keeps
	// its copy of that area; the rest is imported. The app's wake settings
	// are not read, so a broken one fails nothing.
	writeFile(t, filepath.Join(auto, autonomy.SettingsFile), []byte(`{"isEnabled": `))
	writeFile(t, filepath.Join(auto, autonomy.DecisionsFile), []byte(`{"items": [`))
	res = rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, global))
	failed := map[string]koewire.LegacyImportArea{}
	for _, f := range res.Failed {
		failed[f.Source] = f.Area
	}
	if len(failed) != 1 || failed["autonomy/decisions.json"] != koewire.LegacyImportAreaDecisions {
		t.Errorf("failed = %s", mustJSON(t, res.Failed))
	}
	if res.Imported.Decisions != nil {
		t.Errorf("result with unreadable files = %s", mustJSON(t, res))
	}
	kept := globalLayersOf(t, c)
	if !slices.Equal(kept.Decisions, first.Decisions) {
		t.Errorf("after the unreadable files = %s", kept)
	}

	// The records stay coherent: a headless start on the same data, which
	// imports the app's data once, brings nothing global again.
	r.stopServe(t)
	r = startServeFlags(t, data, t.TempDir(), script.Script{}, nil, nil)
	c = r.dialKoeWire(t)
	if after := globalLayersOf(t, c); !slices.Equal(after.Decisions, kept.Decisions) || !slices.Equal(after.Knowledge, kept.Knowledge) {
		t.Errorf("the headless start changed the global layers:\n%s\n%s", after, kept)
	}
}
