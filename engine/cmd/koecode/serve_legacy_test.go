// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/appfixture"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// macAppImport calls legacy.import on the engine as the Mac app (the
// principal a signed app gets on the socket).
func (r *serveRun) macAppImport(t *testing.T, params map[string]any) *koewire.RPCResult {
	t.Helper()
	return rpctest.Dispatch(t, r.engine.srv.Registry(), rpctest.Principal(rpc.RoleMacApp),
		&koewire.RPC{ID: "import", Method: koewire.MethodLegacyImport, Params: params})
}

// wantCode fails the test unless res is an error with code.
func wantCode(t *testing.T, what string, res *koewire.RPCResult, code koewire.RPCErrorCode) {
	t.Helper()
	if res.Error == nil || res.Error.Code != code {
		t.Errorf("%s: %+v, want %s", what, res.Error, code)
	}
}

// sessionsOf is session.list's sessions of the project, by id.
func sessionsOf(t *testing.T, c *testclient.KoeWire, projectID string) map[string]koewire.Session {
	t.Helper()
	out := map[string]koewire.Session{}
	for _, s := range rpctest.Decode[koewire.SessionListResult](t, c.Call(koewire.MethodSessionList, &koewire.SessionListParams{})).Sessions {
		if s.ProjectID != nil && *s.ProjectID == projectID {
			out[s.ID] = s
		}
	}
	return out
}

// legacy.import of a project copies it and its sessions from the app's
// preferences into the engine (serve --embedded, which imported nothing
// at start), replacing the engine's copy each time; a subscribed client
// sees it on the bus. Only the Mac app may call it; a running session, an
// active plan or another import of the project is a conflict; an unknown
// project is not_found; unreadable preferences change nothing.
func TestLegacyImportProjectAndSessions(t *testing.T) {
	fix := appfixture.Install(t)
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, nil, []string{"--embedded"})
	c := r.dialKoeWire(t)
	pID, qID := strings.ToLower(appfixture.ProjectP), strings.ToLower(appfixture.ProjectQ)
	mainID, roleID, ocID := strings.ToLower(appfixture.SessionPMain), strings.ToLower(appfixture.SessionPRole), strings.ToLower(appfixture.SessionPOpenCode)
	params := map[string]any{"project_id": pID}

	wantCode(t, "from the CLI", c.Call(koewire.MethodLegacyImport, &koewire.LegacyImportParams{ProjectID: &pID}), koewire.RPCErrorCodeUnauthorized)
	wantCode(t, "an unknown project", r.macAppImport(t, map[string]any{"project_id": "00000000-0000-4000-8000-000000000000"}), koewire.RPCErrorCodeNotFound)
	wantCode(t, "both", r.macAppImport(t, map[string]any{"project_id": pID, "global": true}), koewire.RPCErrorCodeInvalidParams)
	if len(rpctest.Decode[koewire.ProjectListResult](t, c.Call(koewire.MethodProjectList, &koewire.ProjectListParams{})).Projects) != 0 {
		t.Fatal("the embedded engine has projects before any import")
	}

	res := rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, params))
	if n := res.Imported; n.Projects == nil || *n.Projects != 1 || n.Sessions == nil || *n.Sessions != 3 || res.MainSessionMissing != nil {
		t.Errorf("result = %s", mustJSON(t, res))
	}
	// The client sees the project and its three sessions.
	testclient.ExpectKoeWire(t, c, func(u *koewire.ProjectUpsert) bool { return u.Project.ID == pID })
	seen := map[string]bool{}
	for len(seen) < 3 {
		u, _ := testclient.ExpectKoeWire(t, c, func(u *koewire.SessionUpsert) bool { return u.Session.ProjectID != nil && *u.Session.ProjectID == pID })
		seen[u.Session.ID] = true
	}

	projects := rpctest.Decode[koewire.ProjectListResult](t, c.Call(koewire.MethodProjectList, &koewire.ProjectListParams{})).Projects
	if len(projects) != 1 {
		t.Fatalf("projects = %s, want P alone", mustJSON(t, projects))
	}
	p := projects[0]
	if p.ID != pID || p.Name != "Web" || p.Color != "blue" || p.Icon != "globe" || p.RootDirectory == nil || *p.RootDirectory != filepath.Join(fix.Root, "web") ||
		p.MainSessionID == nil || *p.MainSessionID != mainID || p.Context == nil || p.ContextUpdatedBy == nil || *p.ContextUpdatedBy != "user" {
		t.Errorf("P = %s", mustJSON(t, p))
	}
	ss := sessionsOf(t, c, pID)
	want := map[string]struct {
		dir, agent string
		provider   koewire.AgentProvider
	}{
		mainID: {filepath.Join(fix.Root, "web"), "3f6c1a2e-9b4d-4e7f-8a1c-2d3e4f5a6b7c", koewire.AgentProviderClaudeCode},
		roleID: {filepath.Join(fix.Root, "web", "frontend"), "7a8b9c0d-1e2f-4a3b-8c4d-5e6f7a8b9c0d", koewire.AgentProviderClaudeCode},
		ocID:   {filepath.Join(fix.Root, "web"), "ses_7f2a9c1e4b3d5a6f", koewire.AgentProviderOpencode},
	}
	if len(ss) != len(want) {
		t.Fatalf("P's sessions = %s", mustJSON(t, ss))
	}
	for id, w := range want {
		s := ss[id]
		if s.FullPath != w.dir || s.Status != koewire.SessionStatusStopped || s.AgentSessionID == nil || *s.AgentSessionID != w.agent ||
			s.Provider == nil || *s.Provider != w.provider || s.Kind != koewire.SessionKindAgent || s.IsOrchestrator || (s.Role != nil && *s.Role != koewire.SessionRoleStandard) {
			t.Errorf("session %s = %s", id, mustJSON(t, s))
		}
	}
	if s := ss[roleID]; s.TaskArea == nil || *s.TaskArea != "Frontend" || s.Name != "Frontend" {
		t.Errorf("Frontend = %s", mustJSON(t, s))
	}
	all := rpctest.Decode[koewire.SessionListResult](t, c.Call(koewire.MethodSessionList, &koewire.SessionListParams{})).Sessions
	for _, s := range all {
		if s.IsOrchestrator || s.ID == strings.ToLower(appfixture.SessionKoe) || (s.ProjectID != nil && *s.ProjectID == qID) {
			t.Errorf("imported with P: %s", mustJSON(t, s))
		}
	}

	// The app changes: P renamed, the OpenCode session gone, a new one,
	// and a main session that is not among P's. Importing again replaces
	// the engine's copy, and the client hears of the session gone.
	var sessions []map[string]any
	if err := json.Unmarshal(appfixture.ReadJSON(t, appimport.SessionsKey), &sessions); err != nil {
		t.Fatal(err)
	}
	var kept []map[string]any
	for _, s := range sessions {
		if s["id"] != appfixture.SessionPOpenCode {
			kept = append(kept, s)
		}
	}
	newID := "1A2B3C4D-5E6F-4A7B-8C9D-0E1F2A3B4C5D"
	kept = append(kept, map[string]any{"id": newID, "name": "Docs", "workingDirectory": "file://" + appfixture.RootToken + "/web/", "type": "shell",
		"createdAt": 784000700, "projectId": appfixture.ProjectP})
	projectsJSON := strings.Replace(string(appfixture.ReadJSON(t, appimport.ProjectsKey)), `"name" : "Web"`, `"name" : "Web 2"`, 1)
	projectsJSON = strings.Replace(projectsJSON, appfixture.SessionPMain, "ABCDEF01-2345-4678-9ABC-DEF012345678", 1)
	fix.WritePrefs(t, []byte(projectsJSON), mustJSON(t, kept))
	for range 3 {
		res = rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, params))
		if *res.Imported.Sessions != 3 || res.MainSessionMissing == nil || !*res.MainSessionMissing {
			t.Errorf("again: %s", mustJSON(t, res))
		}
	}
	testclient.ExpectKoeWire(t, c, func(m *koewire.SessionRemoved) bool { return m.SessionID == ocID })
	ss = sessionsOf(t, c, pID)
	if _, ok := ss[ocID]; ok || len(ss) != 4 {
		t.Errorf("after the second import: %s", mustJSON(t, ss))
	}
	if s, ok := ss[strings.ToLower(newID)]; !ok || s.Kind != koewire.SessionKindShell || s.Provider != nil || s.AgentSessionID != nil {
		t.Errorf("the new shell session = %s", mustJSON(t, s))
	}
	projects = rpctest.Decode[koewire.ProjectListResult](t, c.Call(koewire.MethodProjectList, &koewire.ProjectListParams{})).Projects
	if len(projects) != 1 || projects[0].Name != "Web 2" || projects[0].MainSessionID == nil {
		t.Fatalf("P after the second import = %s", mustJSON(t, projects))
	}

	// The importer reports the three source sessions and the broken pointer.
	// The engine keeps both surviving conversations and restores a stopped main.
	for _, id := range []string{mainID, roleID} {
		if s := ss[id]; s.AgentSessionID == nil || *s.AgentSessionID != want[id].agent {
			t.Errorf("lost imported conversation %s: %s", id, mustJSON(t, s))
		}
	}
	restored := ss[*projects[0].MainSessionID]
	if restored.Name != "Web 2" || restored.FullPath != filepath.Join(fix.Root, "web") ||
		restored.Kind != koewire.SessionKindAgent || restored.Status != koewire.SessionStatusStopped || restored.AgentSessionID != nil {
		t.Errorf("restored main session: %s", mustJSON(t, restored))
	}

	// Q too: P is not touched.
	if res := rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, map[string]any{"project_id": strings.ToUpper(qID)})); *res.Imported.Sessions != 1 {
		t.Errorf("Q: %s", mustJSON(t, res))
	}
	if after := sessionsOf(t, c, pID); len(after) != 4 || after[restored.ID].ID != restored.ID || len(sessionsOf(t, c, qID)) != 1 {
		t.Error("importing Q changed P")
	}

	// Unreadable sessions: an error, and nothing changes. The sessions are
	// compared without their rev nor their voice vocabulary: its follower
	// patches the sessions just imported whenever it gets to them.
	listed := func() []byte {
		ss := rpctest.Decode[koewire.SessionListResult](t, c.Call(koewire.MethodSessionList, &koewire.SessionListParams{})).Sessions
		for i := range ss {
			ss[i].Rev, ss[i].VoiceVocabulary = 0, nil
		}
		return mustJSON(t, ss)
	}
	before := listed()
	fix.WritePrefs(t, appfixture.ReadJSON(t, appimport.ProjectsKey), []byte(`[{"id": "nope"}]`))
	wantCode(t, "unreadable sessions", r.macAppImport(t, params), koewire.RPCErrorCodeUnavailable)
	fix.WritePrefs(t, []byte(`{`), appfixture.ReadJSON(t, appimport.SessionsKey))
	wantCode(t, "unreadable projects", r.macAppImport(t, params), koewire.RPCErrorCodeUnavailable)
	after := listed()
	if after == nil || string(after) != string(before) {
		t.Errorf("an unreadable import changed the sessions:\n%s\n%s", before, after)
	}
	fix.WritePrefs(t, appfixture.ReadJSON(t, appimport.ProjectsKey), appfixture.ReadJSON(t, appimport.SessionsKey))

	// Conflicts: an active plan of P, a running session of P (another
	// import in progress: appimport's TestLegacyImportInProgress).

	plan, err := r.engine.planSvc.Store().Create(pID, func(rec *plans.Record) error { rec.Plan.Title = "Plan"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.engine.planSvc.Store().Update(plan.Plan.ID, func(rec *plans.Record) error { rec.Plan.Status = koewire.PlanStatusRunning; return nil }); err != nil {
		t.Fatal(err)
	}
	wantCode(t, "an active plan", r.macAppImport(t, params), koewire.RPCErrorCodeConflict)
	if _, err := r.engine.planSvc.Store().Update(plan.Plan.ID, func(rec *plans.Record) error { rec.Plan.Status = koewire.PlanStatusCompleted; return nil }); err != nil {
		t.Fatal(err)
	}

	created := rpctest.Decode[koewire.SessionCreateResult](t, c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: pID, Cwd: ptrTo(fix.Root)}))
	wantCode(t, "a running session", r.macAppImport(t, params), koewire.RPCErrorCodeConflict)
	if _, ok := sessionsOf(t, c, pID)[created.Session.ID]; !ok {
		t.Error("the conflict changed P's sessions")
	}
	if res := c.Call(koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: created.Session.ID}); res.Error != nil {
		t.Fatal(res.Error)
	}
	// Stopped, the engine's own session is replaced away with the rest.
	rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, params))
	ss = sessionsOf(t, c, pID)
	if _, ok := ss[created.Session.ID]; ok || len(ss) != 3 {
		t.Errorf("after the import: %s", mustJSON(t, ss))
	}
}

// An engine with --data-dir and no fixture in the environment has no
// source of the app's: legacy.import reads nothing and answers
// unavailable.
func TestLegacyImportWithoutSources(t *testing.T) {
	t.Setenv(platform.EnvAppDir, "")
	t.Setenv(appimport.EnvVar, "")
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, nil, []string{"--embedded"})
	if r.engine.appDir != "" || r.engine.appPrefs != nil {
		t.Fatalf("sources: %q, %v", r.engine.appDir, r.engine.appPrefs != nil)
	}
	wantCode(t, "a project", r.macAppImport(t, map[string]any{"project_id": strings.ToLower(appfixture.ProjectP)}), koewire.RPCErrorCodeUnavailable)
	wantCode(t, "global", r.macAppImport(t, map[string]any{"global": true}), koewire.RPCErrorCodeUnavailable)
	if n := len(r.engine.mgr.Projects()); n != 0 {
		t.Errorf("%d projects", n)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
