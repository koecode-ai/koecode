// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package jsonfile

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/denied"
)

// An Update whose fn returns ErrUnchanged, even wrapped, saves nothing,
// leaves the value as it was and returns nil; any other error is returned.
func TestUpdateUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.json")
	f, _, err := Open[map[string]int](path, Options[map[string]int]{})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Update(func(v *map[string]int) error {
		*v = map[string]int{"a": 1}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := f.Update(func(v *map[string]int) error {
		(*v)["a"] = 2
		return fmt.Errorf("nothing to do: %w", ErrUnchanged)
	}); err != nil {
		t.Fatalf("Update with ErrUnchanged: %v", err)
	}
	if got := f.Snapshot()["a"]; got != 1 {
		t.Errorf("value after ErrUnchanged: %d, want 1", got)
	}
	if now, _ := os.ReadFile(path); string(now) != string(saved) {
		t.Errorf("file after ErrUnchanged: %s, want %s", now, saved)
	}

	boom := errors.New("boom")
	if err := f.Update(func(v *map[string]int) error {
		(*v)["a"] = 3
		return boom
	}); !errors.Is(err, boom) {
		t.Errorf("Update with an error: %v, want boom", err)
	}
	if got := f.Snapshot()["a"]; got != 1 {
		t.Errorf("value after a failed fn: %d, want 1", got)
	}
}

// A file two stores share that one of them cannot read is not taken as
// missing: that Update fails, and what the other saved stays.
func TestUpdateUnreadableFileKeepsIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.json")
	opts := Options[map[string]int]{LockPath: path + ".lock"}
	open := func() *File[map[string]int] {
		f, _, err := Open(path, opts)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	set := func(key string) func(*map[string]int) error {
		return func(v *map[string]int) error {
			if *v == nil {
				*v = map[string]int{}
			}
			(*v)[key] = 1
			return nil
		}
	}
	stale, other := open(), open()
	if err := other.Update(set("other")); err != nil {
		t.Fatal(err)
	}
	undo := denied.Reads(t, path)
	if err := stale.Update(set("stale")); err == nil {
		t.Error("an Update that cannot read the file did not fail")
	}
	if len(stale.Snapshot()) != 0 {
		t.Errorf("value after the failed Update: %v", stale.Snapshot())
	}
	undo()
	if err := stale.Update(set("stale")); err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{"other": 1, "stale": 1}; !maps.Equal(open().Snapshot(), want) {
		t.Errorf("saved %v, want %v", open().Snapshot(), want)
	}
}

// A file damaged while the store is open is kept aside, and the value in
// memory is saved in its place. An Update that saves nothing leaves it.
func TestUpdateDamagedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "v.json")
	f, _, err := Open(path, Options[[]string]{})
	if err != nil {
		t.Fatal(err)
	}
	add := func(s string) error {
		return f.Update(func(v *[]string) error { *v = append(*v, s); return nil })
	}
	if err := add("a"); err != nil {
		t.Fatal(err)
	}
	const damaged = `["a", "b"`
	if err := os.WriteFile(path, []byte(damaged), 0o600); err != nil {
		t.Fatal(err)
	}
	copies := func() []string {
		m, _ := filepath.Glob(filepath.Join(dir, "v.corrupt-*.json"))
		return m
	}
	if err := f.Update(func(*[]string) error { return ErrUnchanged }); err != nil || len(copies()) != 0 {
		t.Fatalf("an Update with nothing to save: %v, copies %v", err, copies())
	}
	if err := add("c"); err != nil {
		t.Fatal(err)
	}
	if got := f.Snapshot(); !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("value %v", got)
	}
	if v, err := Read[[]string](path); err != nil || !slices.Equal(*v, []string{"a", "c"}) {
		t.Errorf("saved %v, %v", v, err)
	}
	if m := copies(); len(m) != 1 {
		t.Fatalf("copies %v, want one", m)
	} else if b, _ := os.ReadFile(m[0]); string(b) != damaged {
		t.Errorf("copy %q, want %q", b, damaged)
	}
}

// A damaged file that cannot be moved aside fails the opening, and stays:
// here the name it would get is longer than the file system takes.
func TestOpenDamagedFileThatCannotMove(t *testing.T) {
	path := filepath.Join(t.TempDir(), strings.Repeat("n", 245)+".json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Open(path, Options[map[string]int]{}); err == nil {
		t.Fatal("opened")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "{" {
		t.Errorf("the file: %q, %v", b, err)
	}
}
