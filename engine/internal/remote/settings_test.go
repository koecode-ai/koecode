// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"koecode.ai/engine/internal/testutil/denied"
	"koecode.ai/engine/internal/wire/koewire"
)

// A settings file that cannot be read keeps remote access off (it may
// hold the user's «off»); a missing one is the default, on; turning it on
// rewrites the broken file.
func TestBrokenSettingsKeepRemoteAccessOff(t *testing.T) {
	dir := t.TempDir()
	if s := New(Config{ConfigDir: dir, StateDir: t.TempDir()}); !s.Status().Enabled {
		t.Fatal("no settings file: remote access is off")
	}
	if err := os.WriteFile(filepath.Join(dir, SettingsFile), []byte(`{"enabled": fal`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(Config{ConfigDir: dir, StateDir: t.TempDir()})
	if s.Status().Enabled {
		t.Fatal("a broken settings file turned remote access on")
	}
	if _, _, err := s.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if set, err := ReadSettings(dir); err != nil || !set.On() {
		t.Fatalf("turning it on did not rewrite the file: %+v, %v", set, err)
	}
}

// remote.set calls at once leave the setting in memory and in the file
// alike.
func TestSetEnabledKeepsFileAndMemoryTogether(t *testing.T) {
	dir := t.TempDir()
	s := New(Config{ConfigDir: dir, StateDir: t.TempDir()})
	for range 20 {
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Go(func() {
				if _, _, err := s.SetEnabled(i%2 == 0); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		set, err := ReadSettings(dir)
		if err != nil {
			t.Fatal(err)
		}
		if set.On() != s.Status().Enabled {
			t.Fatalf("file on=%v, memory on=%v", set.On(), s.Status().Enabled)
		}
	}
}

// Settings that could not be read at the start are read again before a
// change: it fails while they cannot be, and then keeps the relay.
func TestSetKeepsUnreadableSettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, SettingsFile)
	const saved = `{"enabled":false,"relay":{"kind":"none"}}`
	if err := os.WriteFile(path, []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	undo := denied.Reads(t, path)
	s := New(Config{ConfigDir: dir, StateDir: t.TempDir()})
	if _, _, err := s.SetEnabled(true); err == nil {
		t.Error("the change was saved over settings it could not read")
	}
	undo()
	if b, err := os.ReadFile(path); err != nil || string(b) != saved {
		t.Fatalf("the file: %q, %v", b, err)
	}
	st, _, err := s.SetEnabled(true)
	if err != nil || !st.Enabled || st.Relay == nil || st.Relay.Kind != koewire.RelayKindNone {
		t.Fatalf("status %+v, %v", st, err)
	}
	if set, err := ReadSettings(dir); err != nil || !set.On() || set.relay().Kind != koewire.RelayKindNone {
		t.Errorf("saved %+v, %v", set, err)
	}
}
