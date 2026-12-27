// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/release"
	"koecode.ai/engine/packaging/keys"
)

func TestSettings(t *testing.T) {
	dir := t.TempDir()
	s, err := ReadSettings(dir)
	if err != nil || s.BaseFor(func(string) string { return "" }) != DefaultBase {
		t.Fatalf("defaults: %+v, %v", s, err)
	}
	if err := os.WriteFile(filepath.Join(dir, SettingsFile), []byte(`{"base":"http://127.0.0.1:1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err = ReadSettings(dir); err != nil {
		t.Fatal(err)
	}
	env := func(k string) string {
		if k == BaseEnv {
			return " http://127.0.0.1:2 "
		}
		return ""
	}
	if got := s.BaseFor(env); got != "http://127.0.0.1:2" {
		t.Errorf("BaseFor with %s = %q", BaseEnv, got)
	}
	if got := s.BaseFor(nil); got != "http://127.0.0.1:1" {
		t.Errorf("BaseFor = %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, SettingsFile), []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSettings(dir); err == nil {
		t.Error("a damaged file was read")
	}
}

func TestInsideApp(t *testing.T) {
	for path, want := range map[string]bool{
		"/Applications/KoeCode.app/Contents/MacOS/koecode":        true,
		"/Volumes/Apps/KoeCode Beta.app/Contents/Helpers/koecode": true,
		"/home/u/.local/bin/koecode":                              false,
		"/opt/.app/koecode":                                       false,
		"/home/u/my.application/koecode":                          false,
	} {
		if got := InsideApp(path); got != want {
			t.Errorf("InsideApp(%q) = %v, want %v", path, got, want)
		}
	}
}

// TestDisabled: the updater is off inside a desktop app, in a dev build
// and with no key to check against; a release build has its keys.
func TestDisabled(t *testing.T) {
	cases := []struct {
		exe      string
		embedded bool
		version  string
		want     Kind
	}{
		{"/Applications/KoeCode.app/Contents/MacOS/koecode", false, "1.0.0", ErrManagedByApp},
		{"/home/u/.local/bin/koecode", true, "dev", ErrManagedByApp},
		{"/home/u/.local/bin/koecode", false, "dev", ErrDevBuild},
	}
	for _, c := range cases {
		if got := KindOf(Disabled(c.exe, c.embedded, c.version)); got != c.want {
			t.Errorf("Disabled(%q, %v, %q) = %v, want %v", c.exe, c.embedded, c.version, got, c.want)
		}
	}
	const exe = "/home/u/.local/bin/koecode"
	if err := Disabled(exe, false, "1.0.0"); err != nil {
		t.Errorf("a release build: %v", err)
	}
	if testKeyBuild() {
		return
	}
	pub := keys.ReleasePub
	t.Cleanup(func() { keys.ReleasePub = pub })
	keys.ReleasePub = []byte(release.KeyUnset + "\n")
	if got := KindOf(Disabled(exe, false, "1.0.0")); got != ErrNotConfigured {
		t.Errorf("no key: %v, want %v", got, ErrNotConfigured)
	}
}

// TestDisabledNamesTheDesktopApp: the engine of a desktop app, the Mac
// app's (a .app) or the Linux one's (serve --embedded), is off because the
// desktop app updates it; the reason does not name the Mac app.
func TestDisabledNamesTheDesktopApp(t *testing.T) {
	for _, c := range []struct {
		exe      string
		embedded bool
	}{
		{"/Applications/KoeCode.app/Contents/MacOS/koecode", false},
		{"/Applications/KoeCode.app/Contents/MacOS/koecode", true},
		{"/home/u/.local/lib/koecode/koecode", true},
	} {
		err := Disabled(c.exe, c.embedded, "1.0.0")
		if KindOf(err) != ErrManagedByApp {
			t.Fatalf("Disabled(%q, %v) = %v, want managed_by_app", c.exe, c.embedded, err)
		}
		if msg := err.Error(); !strings.Contains(msg, "the desktop app updates this engine") || strings.Contains(msg, "Mac app") {
			t.Errorf("Disabled(%q, %v) = %q, want the desktop app updates this engine", c.exe, c.embedded, msg)
		}
	}
}

func TestPendingFor(t *testing.T) {
	state := t.TempDir()
	exe := "/home/u/.local/bin/koecode"
	started := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	if m := PendingFor(state, exe, "0.4.0", started); m != nil {
		t.Fatalf("no marker: %+v", m)
	}
	write := func(m Marker) {
		t.Helper()
		if err := WriteMarker(state, &m); err != nil {
			t.Fatal(err)
		}
	}
	write(Marker{From: "0.4.0", To: "0.5.0", Exe: exe, Started: started.Add(time.Minute)})
	if m := PendingFor(state, exe, "0.4.0", started); m == nil || m.To != "0.5.0" {
		t.Errorf("swapped after the process started: %+v", m)
	}
	if m := PendingFor(state, exe, "0.5.0", started); m != nil {
		t.Errorf("the process is the new version: %+v", m)
	}
	if m := PendingFor(state, "/other/koecode", "0.4.0", started); m != nil {
		t.Errorf("another binary's marker: %+v", m)
	}
	write(Marker{From: "0.4.0", To: "0.5.0", Exe: exe, Started: started.Add(-time.Minute)})
	if m := PendingFor(state, exe, "0.4.0", started); m != nil {
		t.Errorf("a marker older than the process (cut swap): %+v", m)
	}
}
