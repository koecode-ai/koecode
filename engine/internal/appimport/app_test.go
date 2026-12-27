// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/testutil/appfixture"
)

// The app's projects and sessions as SessionStore writes them: the
// fixture's P with its three sessions, Q, and Koe of no project, which is
// never among a project's sessions.
func TestLoadTheAppsProjectsAndSessions(t *testing.T) {
	f := appfixture.Install(t)
	a, err := appimport.Load(context.Background(), appimport.File(f.Prefs))
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Projects) != 2 || len(a.Sessions) != 5 {
		t.Fatalf("%d projects and %d sessions, want 2 and 5", len(a.Projects), len(a.Sessions))
	}
	p, ok := a.Project(appfixture.ProjectP) // the app's upper case
	if !ok {
		t.Fatal("P not found")
	}
	if p.Name != "Web" || *p.RootDirectory != filepath.Join(f.Root, "web") || *p.MainSessionID != appfixture.SessionPMain ||
		*p.Color != "blue" || *p.Icon != "globe" || p.Context == nil {
		t.Errorf("P = %+v", p)
	}
	if c := p.ContextChange; c == nil || c.Source != "user" || !c.Date.Time().Equal(time.Date(2025, 11, 5, 1, 46, 40, 0, time.UTC)) {
		t.Errorf("P's context change = %+v", c)
	}
	if _, ok := a.Project("5e0b7c2a-1d3f-4a6b-8c9d-0e1f2a3b4c5d"); !ok {
		t.Error("P not found by its lower-case id")
	}
	if _, ok := a.Project("00000000-0000-4000-8000-000000000000"); ok {
		t.Error("an unknown project found")
	}

	ps := a.SessionsOf(appfixture.ProjectP)
	if len(ps) != 3 || ps[0].ID != appfixture.SessionPMain || ps[1].ID != appfixture.SessionPRole || ps[2].ID != appfixture.SessionPOpenCode {
		t.Fatalf("P's sessions = %+v", ps)
	}
	main, role, oc := ps[0], ps[1], ps[2]
	if dir, err := main.Dir(); err != nil || dir != filepath.Join(f.Root, "web") {
		t.Errorf("main's folder = %q, %v", dir, err)
	}
	if dir, err := role.Dir(); err != nil || dir != filepath.Join(f.Root, "web", "frontend") {
		t.Errorf("role's folder = %q, %v", dir, err)
	}
	if main.Kind() != appimport.SessionTypeAgent || main.Provider() != "claude_code" || *main.ProviderSessionID != "3f6c1a2e-9b4d-4e7f-8a1c-2d3e4f5a6b7c" {
		t.Errorf("main = %+v", main)
	}
	if *role.Role != "standard" || role.IsOrchestrator() {
		t.Errorf("role = %+v", role)
	}
	if oc.Provider() != "open_code" {
		t.Errorf("OpenCode's provider = %q", oc.Provider())
	}
	for _, s := range a.SessionsOf(appfixture.ProjectQ) {
		if s.ID != appfixture.SessionQMain {
			t.Errorf("Q has %s", s.ID)
		}
	}
	koe := a.Sessions[4]
	if koe.ID != appfixture.SessionKoe || !koe.IsOrchestrator() || koe.ProjectID != nil {
		t.Errorf("Koe = %+v", koe)
	}
}

// What the app itself could not load fails the read: an unreadable list,
// a session without a folder, a type it does not know. Absent keys are an
// app with nothing saved.
func TestLoadUnreadable(t *testing.T) {
	f := appfixture.Install(t)
	src := appimport.File(f.Prefs)
	for name, tc := range map[string]struct{ projects, sessions string }{
		"projects not JSON":      {`[{"id":`, `[]`},
		"projects not a list":    {`{"id":"x"}`, `[]`},
		"project without name":   {`[{"id":"5E0B7C2A-1D3F-4A6B-8C9D-0E1F2A3B4C5D","createdAt":1}]`, `[]`},
		"sessions not JSON":      {`[]`, `nope`},
		"session without folder": {`[]`, `[{"id":"C1A2B3C4-D5E6-4F70-8192-A3B4C5D6E7F8","name":"Web","type":"agent","createdAt":1}]`},
		"session of a new type":  {`[]`, `[{"id":"C1A2B3C4-D5E6-4F70-8192-A3B4C5D6E7F8","name":"Web","workingDirectory":"file:///tmp/","type":"robot","createdAt":1}]`},
	} {
		t.Run(name, func(t *testing.T) {
			f.WritePrefs(t, []byte(tc.projects), []byte(tc.sessions))
			if _, err := appimport.Load(context.Background(), src); !errors.Is(err, appimport.ErrUnreadable) {
				t.Errorf("err = %v, want ErrUnreadable", err)
			}
		})
	}

	f.WritePrefs(t, nil, nil)
	a, err := appimport.Load(context.Background(), src)
	if err != nil || len(a.Projects) != 0 || len(a.Sessions) != 0 {
		t.Errorf("no keys: %+v, %v", a, err)
	}
	// An old build's "claude" is an agent of Claude Code; a context change
	// the app cannot read is none (try?).
	f.WritePrefs(t, []byte(`[{"id":"P","name":"P","createdAt":1,"contextChange":{"date":"soon"}}]`),
		[]byte(`[{"id":"S","name":"S","workingDirectory":"file:///tmp/a%20b/","type":"claude","createdAt":1,"projectId":"p"}]`))
	if a, err = appimport.Load(context.Background(), src); err != nil {
		t.Fatal(err)
	}
	if a.Projects[0].ContextChange != nil {
		t.Errorf("context change = %+v", a.Projects[0].ContextChange)
	}
	s := a.SessionsOf("P")
	if len(s) != 1 || s[0].Kind() != appimport.SessionTypeAgent || s[0].Provider() != "claude_code" {
		t.Fatalf("sessions of P = %+v", s)
	}
	if dir, err := s[0].Dir(); err != nil || dir != "/tmp/a b" {
		t.Errorf("folder = %q, %v", dir, err)
	}

	missing := appimport.File(filepath.Join(t.TempDir(), "none.plist"))
	if _, err := appimport.Load(context.Background(), missing); err == nil || errors.Is(err, appimport.ErrUnreadable) {
		t.Errorf("a missing source: %v", err)
	}
}
