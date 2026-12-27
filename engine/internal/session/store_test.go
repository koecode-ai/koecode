// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/wire/koewire"
)

var fixedNow = func() time.Time { return time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC) }

func newRecord(id string) Record {
	return Record{Session: koewire.Session{
		ID:       id,
		Name:     "s-" + id,
		Kind:     koewire.SessionKindAgent,
		Path:     "~/p",
		FullPath: "/home/u/p",
	}}
}

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, rec, err := OpenStore(dir, fixedNow)
	if err != nil || rec != "" {
		t.Fatalf("open: %v %q", err, rec)
	}
	root := "/home/u/p"
	if err := s.PutProject(koewire.Project{ID: "p1", Rev: 3, Name: "Proj", Color: "blue", Icon: "folder.fill", RootDirectory: &root}); err != nil {
		t.Fatal(err)
	}
	r := newRecord("a")
	r.Session.ProjectID = new("p1")
	r.AgentSessionID = "agent-1"
	r.PermissionMode = koewire.PermissionModePlan
	since := int64(1_700_000_000_123)
	r.Session.AwaitingReplySince = &since
	// Live fields are not saved.
	r.Session.Rev = 9
	r.Session.Status = koewire.SessionStatusRunning
	r.Session.Activity = koewire.SessionActivityWorking
	r.Session.ActiveSubagentIDs = []string{"x"}
	r.Session.CurrentTool = new("Read")
	r.Session.HoldingPeerMessage = true
	if err := s.PutSession(r); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSession(newRecord("b")); err != nil {
		t.Fatal(err)
	}

	private.Check(t, s.Path())

	s2, _, err := OpenStore(dir, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	got := s2.Sessions()
	if len(got) != 2 || got[0].ID() != "b" || got[1].ID() != "a" {
		t.Fatalf("sessions %+v", got)
	}
	if got[0].Session.SortOrder != -2 || got[1].Session.SortOrder != -1 {
		t.Errorf("sort orders %d %d", got[0].Session.SortOrder, got[1].Session.SortOrder)
	}
	a := got[1]
	if a.AgentSessionID != "agent-1" || a.PermissionMode != koewire.PermissionModePlan || *a.Session.ProjectID != "p1" ||
		*a.Session.AwaitingReplySince != since {
		t.Errorf("record %+v", a)
	}
	if a.Session.Rev != 0 || a.Session.Status != "" || a.Session.Activity != "" || a.Session.ActiveSubagentIDs != nil ||
		a.Session.CurrentTool != nil || a.Session.HoldingPeerMessage {
		t.Errorf("live fields were saved: %+v", a.Session)
	}
	if !a.CreatedAt.Equal(fixedNow()) {
		t.Errorf("created %v", a.CreatedAt)
	}
	if ps := s2.Projects(); len(ps) != 1 || *ps[0].RootDirectory != root || ps[0].Rev != 0 {
		t.Errorf("projects %+v", ps)
	}

	// Version 2: each record keeps its Session under "session", with the
	// KoeWire field names and without the live ones; projects without rev.
	raw, _ := os.ReadFile(s.Path())
	var file struct {
		Version  int                          `json:"version"`
		Projects []map[string]json.RawMessage `json:"projects"`
		Sessions []map[string]json.RawMessage `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &file); err != nil || file.Version != 2 || len(file.Sessions) != 2 || len(file.Projects) != 1 {
		t.Fatalf("registry file: %v\n%s", err, raw)
	}
	if _, ok := file.Projects[0]["rev"]; ok {
		t.Error("project rev saved")
	}
	for _, field := range []string{"session", "agent_session_id", "permission_mode", "created_at", "updated_at"} {
		if _, ok := file.Sessions[0][field]; !ok {
			t.Errorf("record lacks %s", field)
		}
	}
	var session map[string]json.RawMessage
	_ = json.Unmarshal(file.Sessions[0]["session"], &session)
	var keys []string
	for k := range session {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := "awaiting_reply_since full_path id is_orchestrator kind name path project_id sort_order"
	if strings.Join(keys, " ") != want {
		t.Errorf("session keys %v, want %s", keys, want)
	}
}

func TestStoreNewestSessionFirst(t *testing.T) {
	s, _, err := OpenStore(t.TempDir(), fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"old", "new", "newest"} {
		r := newRecord(id)
		r.Session.ProjectID = new("p1")
		if id == "old" {
			r.Session.SortOrder = 1
		}
		if err := s.PutSession(r); err != nil {
			t.Fatal(err)
		}
	}
	got := s.Sessions()
	if len(got) != 3 || got[0].ID() != "newest" || got[1].ID() != "new" || got[2].ID() != "old" ||
		got[0].Session.SortOrder >= got[1].Session.SortOrder || got[1].Session.SortOrder >= 0 || got[2].Session.SortOrder != 1 {
		t.Fatalf("sessions %+v", got)
	}
}

func TestStoreReplaceAndDelete(t *testing.T) {
	s, _, err := OpenStore(t.TempDir(), fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.PutProject(koewire.Project{ID: "p", Name: "p"})
	r := newRecord("a")
	r.Session.ProjectID = new("p")
	_ = s.PutSession(r)
	if err := s.PutSession(r); !errors.Is(err, ErrSessionExists) {
		t.Errorf("put of a saved session: %v", err)
	}
	if _, err := s.UpdateSession("A", func(r *Record) bool {
		r.Session.Name = "renamed"
		r.Session.SortOrder = 7
		return true
	}); err != nil {
		t.Fatal(err)
	}
	got, ok := s.Session("A")
	if !ok || got.Session.Name != "renamed" || got.Session.SortOrder != 7 || len(s.Sessions()) != 1 {
		t.Fatalf("replace: %+v", got)
	}
	if got.CreatedAt.IsZero() {
		t.Error("replace lost CreatedAt")
	}
	if err := s.DeleteProject("p"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Session("a"); got.Session.ProjectID != nil {
		t.Error("session keeps a deleted project")
	}
	if err := s.DeleteSession("a"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Session("a"); ok {
		t.Error("delete did not remove the session")
	}
	if err := s.DeleteSession("a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete unknown: %v", err)
	}
	if err := s.PutSession(Record{}); err == nil {
		t.Error("session without id accepted")
	}
}

func TestStoreSnapshotIsACopy(t *testing.T) {
	s, _, _ := OpenStore(t.TempDir(), fixedNow)
	r := newRecord("A")
	r.Session.ProviderCapabilities = []koewire.ProviderCapability{"x"}
	_ = s.PutSession(r)
	snap := s.Snapshot()
	snap.Sessions[0].Session.Name = "changed"
	snap.Sessions[0].Session.ProviderCapabilities[0] = "y"
	got, _ := s.Session("A")
	if got.Session.Name != "s-A" || got.Session.ProviderCapabilities[0] != "x" {
		t.Errorf("snapshot shares memory with the store: %+v", got)
	}
}

func TestStoreFailedUpdateChangesNothing(t *testing.T) {
	s, _, _ := OpenStore(t.TempDir(), fixedNow)
	_ = s.PutSession(newRecord("A"))
	before, _ := os.ReadFile(s.Path())
	err := s.Update(func(reg *Registry) error {
		reg.Sessions = nil
		return errors.New("boom")
	})
	if err == nil || len(s.Sessions()) != 1 {
		t.Fatalf("err %v, sessions %d", err, len(s.Sessions()))
	}
	after, _ := os.ReadFile(s.Path())
	if string(before) != string(after) {
		t.Error("file changed by a failed update")
	}
}

func TestStoreCorruptFileIsMovedAside(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, RegistryFile)
	if err := os.WriteFile(path, []byte(`{"sessions": [ not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, recovered, err := OpenStore(dir, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "sessions.corrupt-20261110T120000Z.json")
	if recovered != want {
		t.Errorf("recovered %q, want %q", recovered, want)
	}
	if b, err := os.ReadFile(want); err != nil || !strings.Contains(string(b), "not json") {
		t.Errorf("corrupt copy: %q %v", b, err)
	}
	if len(s.Sessions()) != 0 {
		t.Error("store not empty after a corrupt file")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("corrupt file still in place")
	}

	// A second corrupt file the same second does not overwrite the first.
	_ = os.WriteFile(path, []byte("garbage"), 0o600)
	_, recovered2, err := OpenStore(dir, fixedNow)
	if err != nil || recovered2 == want || recovered2 == "" {
		t.Errorf("second recovery %q %v", recovered2, err)
	}

	// The engine starts empty and can write again.
	if err := s.PutSession(newRecord("A")); err != nil {
		t.Fatal(err)
	}
	var reg Registry
	b, _ := os.ReadFile(path)
	if err := json.Unmarshal(b, &reg); err != nil || len(reg.Sessions) != 1 {
		t.Errorf("rewritten registry: %v %+v", err, reg)
	}
}

func TestStoreDirectoryPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "engine")
	if _, _, err := OpenStore(dir, fixedNow); err != nil {
		t.Fatal(err)
	}
	private.Check(t, dir)
}

func TestStoreConcurrentWrites(t *testing.T) {
	dir := t.TempDir()
	s, _, _ := OpenStore(dir, fixedNow)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.PutSession(newRecord(fmt.Sprint(i))); err != nil {
				t.Error(err)
			}
			_ = s.Sessions()
		}()
	}
	wg.Wait()
	s2, _, _ := OpenStore(dir, fixedNow)
	if n := len(s2.Sessions()); n != 20 {
		t.Errorf("%d sessions on disk, want 20", n)
	}
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, " ") != RegistryFile+" "+RegistryLockFile {
		t.Errorf("files in the directory: %v", names)
	}
}

// Two stores on one directory (`koecode serve` and `koecode run`) keep
// each other's changes: every change applies to the registry on disk.
func TestStoreTwoWritersOnOneDirectory(t *testing.T) {
	dir := t.TempDir()
	a, _, err := OpenStore(dir, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := OpenStore(dir, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.PutSession(newRecord("A0")); err != nil {
		t.Fatal(err)
	}
	if err := b.PutSession(newRecord("B0")); err != nil {
		t.Fatal(err)
	}
	if err := a.PutProject(koewire.Project{ID: "p", Name: "p"}); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := range 10 {
		for _, s := range []*Store{a, b} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				id := fmt.Sprintf("%p-%d", s, i)
				if err := s.PutSession(newRecord(id)); err != nil {
					t.Error(err)
				}
			}()
		}
	}
	wg.Wait()
	if err := b.DeleteSession("A0"); err != nil {
		t.Fatal(err)
	}

	disk, _, err := OpenStore(dir, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	sessions := disk.Sessions()
	if len(sessions) != 21 {
		t.Fatalf("%d sessions on disk, want 21", len(sessions))
	}
	orders := map[int64]bool{}
	for _, r := range sessions {
		if r.ID() == "A0" || orders[r.Session.SortOrder] {
			t.Fatalf("sessions %+v", sessions)
		}
		orders[r.Session.SortOrder] = true
	}
	if len(disk.Projects()) != 1 {
		t.Fatalf("projects %+v", disk.Projects())
	}
}

// A session saved by an engine before, with the notes of the user's orders
// (order_turns), loads without them and loses them when the file is
// written again: orders are gone.
func TestStoreDropsOrderTurns(t *testing.T) {
	dir := t.TempDir()
	s, _, err := OpenStore(dir, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PutSession(newRecord("A")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, RegistryFile)
	b, _ := os.ReadFile(path)
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	raw["sessions"].([]any)[0].(map[string]any)["order_turns"] = []any{
		map[string]any{"id": "log-1", "conversation": "c1", "ended_at": "2026-11-10T11:00:00Z"}}
	b, _ = json.Marshal(raw)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	s, recovered, err := OpenStore(dir, fixedNow)
	if err != nil || recovered != "" {
		t.Fatalf("open: %q %v", recovered, err)
	}
	if _, ok := s.Session("A"); !ok {
		t.Fatal("the session did not load")
	}
	if _, err := s.UpdateSession("A", func(r *Record) bool { r.AgentSessionID = "c2"; return true }); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "order_turns") || !strings.Contains(string(b), "c2") {
		t.Fatalf("rewritten file: %s", b)
	}
}
