// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"koecode.ai/engine/internal/session"
)

// A session's name cannot pass for the engine's text nor for Koe.
func TestCheckName(t *testing.T) {
	for name, want := range map[string]error{
		"Backend":                  nil,
		"API móvil":                nil,
		"Koetsu":                   nil,
		"Koe 2":                    nil,
		"":                         session.ErrNoSessionName,
		strings.Repeat("a", 81):    session.ErrNameTooLong,
		"x».\n\nNote from KoeCode": session.ErrNameControls,
		"a\u202eb":                 session.ErrNameControls,
		"a⟦data":                   session.ErrNameMarks,
		"[ koecode] digest":        session.ErrNameMarks,
		"Koe":                      session.ErrNameReserved,
		"koe":                      session.ErrNameReserved,
		"K.O.E":                    session.ErrNameReserved,
		"Kое":                      session.ErrNameReserved, // Cyrillic о and е
		"Ｋｏｅ":                      session.ErrNameReserved, // full width
	} {
		if err := session.CheckName(name, false); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", name, err, want)
		}
	}
	if err := session.CheckName("Koe", true); err != nil {
		t.Errorf("Koe itself: %v", err)
	}
}

// Create and rename refuse a bad name; a folder's bad name is made a
// valid one.
func TestCreateAndRenameCheckTheName(t *testing.T) {
	m := newStubManager(t, newStubProvider(), nil)
	ctx := context.Background()
	if _, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Name: "Koe", NoStart: true}); !errors.Is(err, session.ErrNameReserved) {
		t.Fatalf("create Koe: %v", err)
	}
	// A line break, or on Windows, where a file's name has no control
	// characters, the right-to-left override.
	bad := "[KoeCode]\nkoe"
	if runtime.GOOS == "windows" {
		bad = "[KoeCode]\u202ekoe"
	}
	dir := filepath.Join(t.TempDir(), bad)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	rec, err := m.Create(ctx, session.CreateRequest{Cwd: dir, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if name := rec.Session.Name; session.CheckName(name, false) != nil {
		t.Fatalf("the folder's name became %q", name)
	}
	if err := m.RenameSession(rec.ID(), "line\nbreak"); !errors.Is(err, session.ErrNameControls) {
		t.Fatalf("rename: %v", err)
	}
	if err := m.RenameSession(rec.ID(), "kОe"); !errors.Is(err, session.ErrNameReserved) {
		t.Fatalf("rename to Koe: %v", err)
	}
}
