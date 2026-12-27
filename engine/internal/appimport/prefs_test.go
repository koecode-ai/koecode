// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"koecode.ai/engine/internal/testutil/plistfixture"
)

// A fixture named by the environment (a file or a domain) wins;
// without one only a Mac engine with its default data folder reads the
// app's own domains. --data-dir never reads the user's preferences.
func TestConfigured(t *testing.T) {
	env := func(v string) func(string) string {
		return func(name string) string {
			if name == EnvVar {
				return v
			}
			return ""
		}
	}
	plist := filepath.Join(t.TempDir(), "prefs.plist")
	want := plistfixture.Encode(plistfixture.Entry{Key: ProjectsKey, Value: []byte("[]")})
	if err := os.WriteFile(plist, want, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, goos := range []string{"darwin", "linux"} {
		for _, override := range []string{"", "/tmp/data"} {
			src := configured(goos, override, env(plist))
			if src == nil {
				t.Fatalf("%s %q: the fixture is not read", goos, override)
			}
			if got, err := src(context.Background()); err != nil || !bytes.Equal(got, want) {
				t.Errorf("%s %q: read %q, %v", goos, override, got, err)
			}
		}
	}
	if configured("linux", "", env("")) != nil {
		t.Error("Linux has no app to read")
	}
	if configured("darwin", "/tmp/data", env("")) != nil {
		t.Error("--data-dir without a fixture reads the user's preferences")
	}
	if configured("darwin", "", env("")) == nil {
		t.Error("the Mac engine with its default folder does not read the app's preferences")
	}
	if configured("darwin", "/tmp/data", env("ai.koecode.tests")) == nil {
		t.Error("a domain in the environment is not read")
	}
}

// A file source reads XML as it is and converts a binary property list.
func TestFile(t *testing.T) {
	dir := t.TempDir()
	xmlPlist := plistfixture.Encode(plistfixture.Entry{Key: ProjectsKey, Value: []byte(`[{"id":"A"}]`)}, plistfixture.Entry{Key: SessionsKey, Value: []byte(`[]`)})
	path := filepath.Join(dir, "prefs.plist")
	if err := os.WriteFile(path, xmlPlist, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := File(path)(context.Background())
	if err != nil || !bytes.Equal(got, xmlPlist) {
		t.Fatalf("read %q, %v", got, err)
	}
	if _, err := File(filepath.Join(dir, "none.plist"))(context.Background()); !os.IsNotExist(err) {
		t.Errorf("a missing file: %v", err)
	}
	if runtime.GOOS != "darwin" {
		return
	}
	bin := filepath.Join(dir, "binary.plist")
	if out, err := exec.Command("/usr/bin/plutil", "-convert", "binary1", "-o", bin, path).CombinedOutput(); err != nil {
		t.Fatalf("plutil: %v %s", err, out)
	}
	got, err = File(bin)(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data, found, err := Data(got, ProjectsKey); err != nil || !found || string(data) != `[{"id":"A"}]` {
		t.Errorf("binary plist: %q %v %v", data, found, err)
	}
}

// Encode writes what Data reads back, each key's bytes as they were.
func TestEncodeData(t *testing.T) {
	projects := bytes.Repeat([]byte(`{"name":"Proyecto <ñ> & co"}`), 20)
	plist := plistfixture.Encode(plistfixture.Entry{Key: ProjectsKey, Value: projects}, plistfixture.Entry{Key: SessionsKey, Value: []byte("[]")})
	for key, want := range map[string][]byte{ProjectsKey: projects, SessionsKey: []byte("[]")} {
		got, found, err := Data(plist, key)
		if err != nil || !found || !bytes.Equal(got, want) {
			t.Errorf("%s: %q %v %v", key, got, found, err)
		}
	}
	if _, found, err := Data(plist, "other"); found || err != nil {
		t.Errorf("an absent key: %v %v", found, err)
	}
}

// The new app's domain is read first and the 2.1 one only while the new one
// has no projects: an empty export (a domain that does not exist) does not
// count.
func TestHasProjects(t *testing.T) {
	empty := []byte(`<plist version="1.0"><dict/></plist>`)
	withProjects := []byte(`<plist version="1.0"><dict><key>savedProjects</key><data>W10=</data></dict></plist>`)
	if hasProjects(empty) {
		t.Error("an empty domain has no projects")
	}
	if !hasProjects(withProjects) {
		t.Error("a domain with savedProjects has projects")
	}
	if Domains[0] != "ai.koecode.mac" {
		t.Errorf("the 2.2 app's domain goes first: %v", Domains)
	}
}

// Bool reads a @AppStorage Bool as `defaults export` writes it:
// <true/>, <false/>, absent, or another type (an error).
func TestBool(t *testing.T) {
	plist := func(body string) []byte {
		return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>savedProjects</key>
	<data>W10=</data>
	<key>nested</key>
	<dict><key>restoreSessions</key><false/></dict>
` + body + `
</dict>
</plist>`)
	}
	for _, c := range []struct {
		body      string
		v, found  bool
		wantError bool
	}{
		{"<key>restoreSessions</key>\n\t<true/>", true, true, false},
		{"<key>restoreSessions</key>\n\t<false/>", false, true, false},
		{"", false, false, false},
		{"<key>restoreSessions</key>\n\t<string>no</string>", false, false, true},
	} {
		v, found, err := Bool(plist(c.body), RestoreSessionsKey)
		if v != c.v || found != c.found || (err != nil) != c.wantError {
			t.Errorf("%q: %v %v %v, want %v %v error %v", c.body, v, found, err, c.v, c.found, c.wantError)
		}
	}
	// Data still finds its key after a boolean.
	if b, found, err := Data(plist("<key>restoreSessions</key><true/>"), ProjectsKey); err != nil || !found || string(b) != "[]" {
		t.Errorf("Data: %q %v %v", b, found, err)
	}
}
