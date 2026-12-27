// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openStore(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := OpenStore(StoreConfig{Dir: dir, Now: func() time.Time { return t0 }})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The inbox is kept in decisions.json, saved only when something
// changed; an unreadable file is moved aside and the inbox starts empty.
func TestStoreDecisions(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir)
	if len(s.Decisions().Items) != 0 {
		t.Fatal("not empty")
	}
	post := func(b *DecisionBook) (bool, error) {
		_, isNew, err := b.Post(Decision{ID: "D1", Kind: DecisionAction, Title: "Firma el contrato", CreatedAt: t0})
		return isNew, err
	}
	if err := s.UpdateDecisions(post); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateDecisions(func(*DecisionBook) (bool, error) { return false, nil }); err != nil {
		t.Fatal(err)
	}
	// A refusal of the book comes back as it is, and nothing is saved.
	err := s.UpdateDecisions(func(b *DecisionBook) (bool, error) {
		b.Items = nil
		_, _, err := b.Post(Decision{ID: "D2", Kind: DecisionChoice, Title: "x"})
		return true, err
	})
	var de *DecisionError
	if !errors.As(err, &de) {
		t.Fatalf("refusal %v", err)
	}
	s2 := openStore(t, dir)
	if items := s2.Decisions().Items; len(items) != 1 || items[0].Title != "Firma el contrato" || items[0].Status != StatusOpen {
		t.Fatalf("kept %+v", items)
	}
	b, _ := os.ReadFile(filepath.Join(dir, DecisionsFile))
	if !strings.Contains(string(b), `"created_at"`) {
		t.Fatalf("file %s", b)
	}
	os.WriteFile(filepath.Join(dir, DecisionsFile), []byte("[nope"), 0o600)
	s3 := openStore(t, dir)
	if len(s3.Decisions().Items) != 0 {
		t.Fatal("unreadable inbox not started empty")
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "decisions.corrupt-*.json")); len(m) != 1 {
		t.Fatalf("set aside %v", m)
	}
}

// «Pause Koe» starts off, is saved only when it changes, and an unreadable
// file is moved aside.
func TestStorePause(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir)
	if s.Paused() {
		t.Fatal("a new store is paused")
	}
	if changed, err := s.SetPaused(false); changed || err != nil {
		t.Fatal("unchanged saved")
	}
	if _, err := os.Stat(filepath.Join(dir, PolicyFile)); err == nil {
		t.Fatal("file written without a change")
	}
	if changed, err := s.SetPaused(true); err != nil || !changed {
		t.Fatalf("pause %v %v", changed, err)
	}
	if !openStore(t, dir).Paused() {
		t.Fatal("pause not kept")
	}
	os.WriteFile(filepath.Join(dir, PolicyFile), []byte("{nope"), 0o600)
	if openStore(t, dir).Paused() {
		t.Fatal("unreadable file not reset to the defaults")
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "delegation.corrupt-*.json")); len(m) != 1 {
		t.Fatalf("set aside %v", m)
	}
}

// A decisions.json of an earlier engine with the plans' own items: the
// store leaves them out and writes the file again without them, never
// moving it aside; Koe's escalations in it stay as they were, also the one
// whose cause is a plan and the one saved before causes existed.
func TestStoreDropsRetiredPlanItems(t *testing.T) {
	dir := t.TempDir()
	old := `{"version": 1, "items": [
  {"id": "P1", "kind": "action", "title": "Plan 1 «P»: task #3 «T» is blocked", "context": "Which port?", "urgency": "blocking", "status": "open", "created_at": "2026-11-30T10:00:00Z",
   "plan_id": "PLAN-1", "task_id": "TASK-3", "plan_event": "blocked"},
  {"id": "P2", "kind": "action", "title": "Plan 1 «P»: closing step «Review» is blocked", "context": "", "urgency": "blocking", "status": "open", "created_at": "2026-11-30T10:00:00Z",
   "plan_id": "PLAN-1", "closing_step_id": "STEP-1", "plan_event": "blocked"},
  {"id": "P3", "kind": "action", "title": "Plan 1 «P»: Codex is held", "context": "c", "urgency": "normal", "status": "resolved", "created_at": "2026-11-30T10:00:00Z",
   "plan_id": "PLAN-1", "plan_event": "held", "plan_until": "2026-11-30T12:00:00Z"},
  {"id": "K1", "kind": "action", "title": "Deploy the shop", "context": "c", "urgency": "normal", "status": "open", "created_at": "2026-11-30T10:00:00Z",
   "cause": {"plan_id": "PLAN-1", "task_id": "TASK-3"}},
  {"id": "K2", "kind": "action", "title": "Sign the contract", "context": "c", "urgency": "normal", "status": "open", "created_at": "2026-11-30T10:00:00Z",
   "session_id": "SESS-1"}
]}
`
	path := filepath.Join(dir, DecisionsFile)
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	check := func(s *Store) {
		t.Helper()
		items := s.Decisions().Items
		if len(items) != 2 || items[0].ID != "K1" || items[1].ID != "K2" {
			t.Fatalf("items %+v, want only K1 and K2", items)
		}
		if c := items[0].Cause; c.PlanID != "PLAN-1" {
			t.Fatalf("K1's cause %+v", c)
		}
		if c := items[1].Cause; c.SessionID != "SESS-1" {
			t.Fatalf("K2's cause from its session_id %+v", c)
		}
	}
	check(openStore(t, dir))
	if m, _ := filepath.Glob(filepath.Join(dir, "decisions.corrupt-*.json")); len(m) != 0 {
		t.Fatalf("the file was moved aside: %v", m)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{`"plan_event"`, `"closing_step_id"`, `"plan_until"`, `"P1"`, `"P2"`, `"P3"`} {
		if strings.Contains(string(b), gone) {
			t.Fatalf("the rewritten file still has %s:\n%s", gone, b)
		}
	}
	if !strings.Contains(string(b), `"K1"`) || !strings.Contains(string(b), `"K2"`) {
		t.Fatalf("the rewritten file lost Koe's escalations:\n%s", b)
	}
	check(openStore(t, dir))
}
