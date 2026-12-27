// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package processes

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

const (
	projA = "0b1c2d3e-4f50-6172-8394-a5b6c7d8e9f0"
	projB = "1b4e28ba-2fa1-11d2-883f-0016d3cca427"
	procX = "7d3f9a10-2b4c-4e5f-8a6b-1c2d3e4f5a6b"
)

func openTestStore(t *testing.T, dir string) *Store {
	t.Helper()
	at := time.Date(2026, 11, 11, 10, 0, 0, 123456789, time.UTC)
	s, err := OpenStore(dir, func() time.Time { return at })
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func wantCode(t *testing.T, err error, code koewire.RPCErrorCode) {
	t.Helper()
	if got := rpc.Code(err); got != code {
		t.Fatalf("error %v: code %q, want %q", err, got, code)
	}
}

func TestDefineCreatesAndKeepsAcrossOpens(t *testing.T) {
	dir := filepath.Join(t.TempDir(), DirName)
	s := openTestStore(t, dir)
	def, prev, err := s.Define(projA, Input{Name: "  Web ", Command: " npm run dev\n", Folder: " web ", URL: "  "})
	if err != nil || prev != nil {
		t.Fatalf("define: %v, prev %v", err, prev)
	}
	if !validID(def.ID) {
		t.Errorf("id %q is not a lower-case UUID", def.ID)
	}
	want := Definition{ID: def.ID, Name: "Web", Command: "npm run dev", Folder: "web",
		CreatedAt: time.Date(2026, 11, 11, 10, 0, 0, 123000000, time.UTC)}
	if def != want {
		t.Errorf("got %+v, want %+v", def, want)
	}
	if _, err := os.Stat(filepath.Join(dir, projA+".json")); err != nil {
		t.Errorf("project file: %v", err)
	}

	again := openTestStore(t, dir)
	if got := again.List(projA); !reflect.DeepEqual(got, []Definition{want}) {
		t.Errorf("after reopening: %+v", got)
	}
	if got := again.Projects(); !reflect.DeepEqual(got, []string{projA}) {
		t.Errorf("projects %v", got)
	}
	if got := again.List(projB); len(got) != 0 {
		t.Errorf("other project: %+v", got)
	}
}

func TestDefineByIDNameAndNewID(t *testing.T) {
	s := openTestStore(t, t.TempDir())
	// A new process with the id given, upper case accepted.
	def, prev, err := s.Define(projA, Input{ID: "7D3F9A10-2B4C-4E5F-8A6B-1C2D3E4F5A6B", Name: "Web", Command: "a"})
	if err != nil || prev != nil || def.ID != procX {
		t.Fatalf("define with new id: %+v %v %v", def, prev, err)
	}
	created := def.CreatedAt
	// By id: renamed, folder and url cleared; id and created_at kept.
	def, prev, err = s.Define(projA, Input{ID: procX, Name: "Front", Command: "b", Folder: "", URL: ""})
	if err != nil || prev == nil || prev.Name != "Web" || def.ID != procX || def.CreatedAt != created || def.Name != "Front" {
		t.Fatalf("define by id: %+v prev %+v %v", def, prev, err)
	}
	// By name, regardless of case, without id.
	def, prev, err = s.Define(projA, Input{Name: "front", Command: "c", Folder: "app"})
	if err != nil || prev == nil || def.ID != procX || def.Name != "front" || def.Command != "c" || def.Folder != "app" {
		t.Fatalf("define by name: %+v prev %+v %v", def, prev, err)
	}
	// Without id and a new name: a new process.
	other, prev, err := s.Define(projA, Input{Name: "Worker", Command: "d"})
	if err != nil || prev != nil || other.ID == procX {
		t.Fatalf("define new by name: %+v %v %v", other, prev, err)
	}
	if got := s.List(projA); len(got) != 2 || got[0].ID != procX || got[1].ID != other.ID {
		t.Errorf("list %+v", got)
	}
}

func TestDefineValidation(t *testing.T) {
	s := openTestStore(t, t.TempDir())
	_, _, err := s.Define(projA, Input{Name: "  ", Command: "x"})
	wantCode(t, err, koewire.RPCErrorCodeInvalidParams)
	_, _, err = s.Define(projA, Input{Name: "Web", Command: "\t"})
	wantCode(t, err, koewire.RPCErrorCodeInvalidParams)
	_, _, err = s.Define(projA, Input{ID: "not-a-uuid", Name: "Web", Command: "x"})
	wantCode(t, err, koewire.RPCErrorCodeInvalidParams)

	if _, _, err := s.Define(projA, Input{Name: "Web", Command: "x"}); err != nil {
		t.Fatal(err)
	}
	w, _, err := s.Define(projA, Input{Name: "Worker", Command: "x"})
	if err != nil {
		t.Fatal(err)
	}
	// Another process's name, in other case: conflict, by id or new.
	_, _, err = s.Define(projA, Input{ID: w.ID, Name: "web", Command: "x"})
	wantCode(t, err, koewire.RPCErrorCodeConflict)
	_, _, err = s.Define(projA, Input{ID: procX, Name: "WEB", Command: "x"})
	wantCode(t, err, koewire.RPCErrorCodeConflict)
	if !strings.Contains(err.Error(), "'WEB'") {
		t.Errorf("error %v does not name the process", err)
	}
	// The same name in another project is allowed.
	if _, _, err := s.Define(projB, Input{Name: "web", Command: "x"}); err != nil {
		t.Errorf("same name in another project: %v", err)
	}
	if got := s.List(projA); len(got) != 2 {
		t.Errorf("a failed define changed the store: %+v", got)
	}
}

func TestRemove(t *testing.T) {
	s := openTestStore(t, t.TempDir())
	wantCode(t, s.Remove(projA, procX), koewire.RPCErrorCodeNotFound)
	def, _, err := s.Define(projA, Input{ID: procX, Name: "Web", Command: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get(projA, def.ID); !ok {
		t.Fatal("Get after define")
	}
	if err := s.Remove(projA, def.ID); err != nil {
		t.Fatal(err)
	}
	wantCode(t, s.Remove(projA, def.ID), koewire.RPCErrorCodeNotFound)
	if _, ok := s.Get(projA, def.ID); ok {
		t.Error("Get after remove")
	}
	if got := s.Projects(); len(got) != 0 {
		t.Errorf("projects %v", got)
	}
}

func TestAddSkipsWhatExists(t *testing.T) {
	s := openTestStore(t, t.TempDir())
	if _, _, err := s.Define(projA, Input{Name: "Web", Command: "x"}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	defs := []Definition{
		{ID: procX, Name: "Worker", Command: "w", CreatedAt: at},
		{ID: "11111111-2222-4333-8444-555555555555", Name: "web", Command: "dup name"},
		{ID: procX, Name: "Again", Command: "dup id"},
		{ID: "BAD", Name: "Bad", Command: "bad id"},
	}
	n, err := s.Add(projA, defs)
	if err != nil || n != 1 {
		t.Fatalf("added %d, %v", n, err)
	}
	if d, ok := s.Get(projA, procX); !ok || d != defs[0] {
		t.Errorf("imported %+v", d)
	}
	if n, _ := s.Add(projA, defs); n != 0 {
		t.Errorf("second pass added %d", n)
	}
}

// A process id is unique among all projects: its terminal is named by the
// id alone. Another project's id is a conflict for Define and skipped by
// Add; the same id in its own project is a change.
func TestProcessIDsAreUniqueAcrossProjects(t *testing.T) {
	s := openTestStore(t, t.TempDir())
	if _, _, err := s.Define(projA, Input{ID: procX, Name: "Web", Command: "x"}); err != nil {
		t.Fatal(err)
	}
	_, _, err := s.Define(projB, Input{ID: procX, Name: "Web", Command: "y"})
	wantCode(t, err, koewire.RPCErrorCodeConflict)
	if pe, ok := errors.AsType[*rpc.Error](err); !ok || pe.Message != "process "+procX+" already exists in another project" {
		t.Errorf("error %v, want the id_taken text", err)
	}
	if got := s.List(projB); len(got) != 0 {
		t.Errorf("project B has %+v", got)
	}
	if _, prev, err := s.Define(projA, Input{ID: procX, Name: "Web", Command: "z"}); err != nil || prev == nil {
		t.Errorf("changing it in its own project: prev %v, %v", prev, err)
	}
	if n, err := s.Add(projB, []Definition{{ID: procX, Name: "Imported", Command: "i"}}); err != nil || n != 0 {
		t.Errorf("Add of another project's id added %d, %v", n, err)
	}
}

// RemoveProject forgets a removed project's definitions, file included:
// they do not come back on reopening, and the ids are free again.
func TestRemoveProject(t *testing.T) {
	dir := filepath.Join(t.TempDir(), DirName)
	s := openTestStore(t, dir)
	if _, _, err := s.Define(projA, Input{ID: procX, Name: "Web", Command: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Define(projB, Input{Name: "Other", Command: "y"}); err != nil {
		t.Fatal(err)
	}
	defs, err := s.RemoveProject(projA)
	if err != nil || len(defs) != 1 || defs[0].ID != procX {
		t.Fatalf("RemoveProject: %+v %v", defs, err)
	}
	if _, err := os.Stat(filepath.Join(dir, projA+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the project's file is still there: %v", err)
	}
	if got := s.List(projA); len(got) != 0 {
		t.Errorf("List after RemoveProject: %+v", got)
	}
	wantCode(t, s.Remove(projA, procX), koewire.RPCErrorCodeNotFound)
	if got := openTestStore(t, dir).Projects(); !reflect.DeepEqual(got, []string{projB}) {
		t.Errorf("projects after reopening: %v", got)
	}
	if _, _, err := s.Define(projB, Input{ID: procX, Name: "Web", Command: "x"}); err != nil {
		t.Errorf("the id of a removed project is free again: %v", err)
	}
	if defs, err := s.RemoveProject(projA); err != nil || defs != nil {
		t.Errorf("removing it again: %+v %v", defs, err)
	}
}

func TestStoreRejectsBadProjectIDs(t *testing.T) {
	s := openTestStore(t, t.TempDir())
	for _, id := range []string{"", "../x", "0B1C2D3E-4F50-6172-8394-A5B6C7D8E9F0"} {
		if _, _, err := s.Define(id, Input{Name: "a", Command: "b"}); err == nil {
			t.Errorf("project %q accepted", id)
		}
	}
}

func TestOpenStoreRecoversCorruptFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, projA+".json"), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := openTestStore(t, dir)
	if len(s.Recovered()) != 1 || len(s.List(projA)) != 0 {
		t.Errorf("recovered %v, list %+v", s.Recovered(), s.List(projA))
	}
}
