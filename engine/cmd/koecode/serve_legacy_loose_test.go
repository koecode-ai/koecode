// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/appfixture"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/plistfixture"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The sessions the app kept outside every project, in preferences as the
// last app without the engine wrote them: its projects have neither a root
// nor a main session. legacy.import {loose_sessions} puts each one in the
// project with the nearest folder, or in a new one per folder, with its
// conversation and the tasks an earlier import had left in the session's own
// list. Repeated, it changes nothing; it creates no folder.
func TestLegacyImportLooseSessions(t *testing.T) {
	fix := appfixture.Install(t)
	id := func(n int) string { return fmt.Sprintf("C1A2B3C4-D5E6-4F70-8192-%012X", n) }
	conversation := func(n int) string { return strings.ToLower(id(n + 100)) }
	const (
		shop = "5E0B7C2A-1D3F-4A6B-8C9D-0E1F2A3B4C5D"
		api  = "9A8B7C6D-5E4F-4321-8765-0FEDCBA98765"
	)
	var sessions []string
	add := func(n int, name, folder, kind, more string) {
		sessions = append(sessions, fmt.Sprintf(`{"id":%q,"name":%q,"workingDirectory":"file://%s/work/%s/","type":%q,"createdAt":784000000,`+
			`"sortOrder":%d,"agentProvider":"claude_code","providerSessionId":%q,"primaryTab":"agent"%s}`,
			id(n), name, appfixture.RootToken, folder, kind, n, conversation(n), more))
	}
	add(1, "Backend", "shop/backend", "agent", `,"projectId":"`+shop+`"`)
	add(2, "API", "shop/backend/api", "agent", `,"projectId":"`+api+`"`)
	add(3, "Same folder", "shop/backend", "agent", "")
	add(4, "Nearest", "shop/backend/api/v2", "agent", "")
	add(5, "Of a deleted project", "shop/backend/docs", "agent", `,"projectId":"00000000-0000-4000-8000-000000000001"`)
	add(6, "Only alike", "shop/backend-old", "agent", "")
	add(7, "Terminal", "alone", "shell", "")
	// The list is not in the sidebar's order.
	add(9, "Third", "alone", "agent", "")
	add(8, "Notes", "alone", "agent", "")
	// Inside another session's folder, not the one the project takes as its root.
	add(11, "Web", "shop/web", "agent", `,"projectId":"`+shop+`"`)
	add(12, "In web", "shop/web/site", "agent", "")
	add(10, "Koe", "shop/backend", "agent", `,"role":"orchestrator"`)
	fix.WritePrefs(t, []byte(`[{"id":"`+shop+`","name":"Shop","createdAt":700000000,"sortOrder":0,"color":"blue","icon":"globe"},
		{"id":"`+api+`","name":"API","createdAt":700000001,"sortOrder":1,"color":"red","icon":"server.rack"}]`),
		[]byte("["+strings.Join(sessions, ",")+"]"))
	work := filepath.Join(fix.Root, "work")
	// shop/backend-old is gone from the disk.
	for _, dir := range []string{"shop/backend/api/v2", "shop/backend/docs", "shop/web/site", "alone"} {
		if err := os.MkdirAll(filepath.Join(work, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	task := func(n int, folder string) {
		dir := filepath.Join(work, folder, ".koecode", "tasks")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, id(n)+".json"), fmt.Appendf(nil, `[{"id":%q,"title":"T%d","status":0,"priority":1,"createdAt":784000000}]`, id(n+200), n))
	}
	task(3, "shop/backend")
	task(5, "shop/backend/docs")
	task(8, "alone")

	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, nil, []string{"--embedded"})
	c := r.dialKoeWire(t)
	for _, params := range []map[string]any{{"project_id": strings.ToLower(shop)}, {"project_id": strings.ToLower(api)}, {"global": true}} {
		if res := r.macAppImport(t, params); res.Error != nil {
			t.Fatal(res.Error)
		}
	}
	before := snapshotDir(t, fix.Root)

	res := rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, map[string]any{"loose_sessions": true}))
	if n := res.Imported; countOf(n.Sessions) != 8 || countOf(n.Projects) != 2 || countOf(n.Tasks) != 3 ||
		len(res.Failed) != 1 || res.Failed[0].Source != filepath.Join(work, "shop/backend-old") {
		t.Errorf("result = %s", mustJSON(t, res))
	}

	// state is each project by name: its sessions, the main one marked, and
	// its tasks with their area.
	state := func(c *testclient.KoeWire) map[string]string {
		out := map[string]string{}
		for _, p := range rpctest.Decode[koewire.ProjectListResult](t, c.Call(koewire.MethodProjectList, &koewire.ProjectListParams{})).Projects {
			var lines []string
			for sid, s := range sessionsOf(t, c, p.ID) {
				line := s.Name
				if p.MainSessionID != nil && *p.MainSessionID == sid {
					line = "*" + line
				}
				lines = append(lines, line)
			}
			for _, x := range rpctest.Decode[koewire.TaskListResult](t, c.Call(koewire.MethodTaskList, &koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: p.ID})).Tasks {
				lines = append(lines, x.Title+"@"+deref(x.Area))
			}
			slices.Sort(lines)
			root, err := filepath.Rel(work, deref(p.RootDirectory))
			if err != nil {
				t.Fatal(err)
			}
			out[p.Name+" "+filepath.ToSlash(root)] = strings.Join(lines, ", ")
		}
		return out
	}
	want := map[string]string{
		"Shop shop/backend":           "*Shop, Backend, In web, Of a deleted project, Same folder, T3@Same folder, T5@Of a deleted project, Web",
		"API shop/backend/api":        "*API, Nearest",
		"Only alike shop/backend-old": "*Only alike",
		"Notes alone":                 "*Notes, T8@Notes, Terminal, Third",
	}
	check := func(when string, c *testclient.KoeWire) {
		t.Helper()
		got := state(c)
		if string(mustJSON(t, got)) != string(mustJSON(t, want)) {
			t.Errorf("%s:\n got %s\nwant %s", when, mustJSON(t, got), mustJSON(t, want))
		}
		for _, s := range rpctest.Decode[koewire.SessionListResult](t, c.Call(koewire.MethodSessionList, &koewire.SessionListParams{})).Sessions {
			if s.ProjectID == nil {
				t.Errorf("%s: %s has no project", when, s.Name)
			}
		}
	}
	check("imported", c)
	for _, n := range []int{3, 4, 5, 6, 8, 9, 12} {
		s, ok := r.engine.mgr.Session(id(n))
		if !ok || s.AgentSessionID == nil || *s.AgentSessionID != conversation(n) || s.Status != koewire.SessionStatusStopped {
			t.Errorf("session %d = %s", n, mustJSON(t, s))
		}
	}
	if after := snapshotDir(t, fix.Root); !equalSnapshots(before, after) {
		t.Error("the import wrote in the user's folders")
	}

	// Again, once the user moved one: it stays where it is.
	if err := r.engine.mgr.MoveSession(id(4), strings.ToLower(shop)); err != nil {
		t.Fatal(err)
	}
	want["Shop shop/backend"] = strings.Replace(want["Shop shop/backend"], "In web, ", "In web, Nearest, ", 1)
	want["API shop/backend/api"] = "*API"
	res = rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, map[string]any{"loose_sessions": true}))
	if n := res.Imported; countOf(n.Sessions) != 0 || countOf(n.Projects) != 0 || countOf(n.Tasks) != 0 {
		t.Errorf("repeated = %s", mustJSON(t, res))
	}
	check("repeated", c)
}

// Two loose sessions, one's folder inside the other's, make a project each.
// The registry stops taking writes as soon as it holds the first one: cut
// there, a repeat must not find «Outer» and put «Inner» in it.
func TestLooseSessionsCutShortEndTheSame(t *testing.T) {
	dir, work := t.TempDir(), t.TempDir()
	registry := filepath.Join(dir, "sessions.json")
	cut := false
	m, err := session.NewManager(session.Config{StateDir: dir, Providers: []provider.Provider{noAgentProvider{}}, Now: func() time.Time {
		if b, _ := os.ReadFile(registry); !cut && bytes.Contains(b, []byte("Outer")) {
			cut = true
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Error(err)
			}
		}
		return time.Now()
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(dir, 0o700)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = m.Shutdown(ctx)
	})
	stored := func(id, name, folder string) string {
		return fmt.Sprintf(`{"id":"C1A2B3C4-D5E6-4F70-8192-00000000000%s","name":%q,"workingDirectory":"file://%s/","type":"agent","createdAt":784000000}`,
			id, name, filepath.ToSlash(filepath.Join(work, folder)))
	}
	prefs := plistfixture.Encode(
		plistfixture.Entry{Key: appimport.ProjectsKey, Value: []byte("[]")},
		plistfixture.Entry{Key: appimport.SessionsKey, Value: []byte("[" + stored("1", "Outer", "") + "," + stored("2", "Inner", "foo") + "]")})
	li := &appimport.Legacy{AppDir: t.TempDir(), Prefs: func(context.Context) ([]byte, error) { return prefs, nil }, Sessions: m}

	_, first := li.ImportLooseSessions(t.Context())
	if !cut {
		t.Fatal("the registry was never saved")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := li.ImportLooseSessions(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := m.Projects(); len(got) != 2 || got[0].Name != "Outer" || got[1].Name != "Inner" {
		t.Errorf("projects after a first try that gave %v: %+v", first, got)
	}
}
