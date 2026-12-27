// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/private"
)

// slashPath is a test path spelled with slashes, in this system's spelling.
func slashPath(slashed string) string { return filepath.FromSlash(slashed) }

// absSlashPath is slashPath made absolute as filepath.Abs makes it here
// (with the drive on Windows).
func absSlashPath(t *testing.T, slashed string) string {
	t.Helper()
	a, err := filepath.Abs(slashPath(slashed))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestResolveDirs(t *testing.T) {
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	cases := []struct {
		name     string
		goos     string
		override string
		env      map[string]string
		want     Dirs
	}{
		{"darwin", "darwin", "", nil, Dirs{
			Config: slashPath("/home/u/Library/Application Support/KoeCode/engine"),
			State:  slashPath("/home/u/Library/Application Support/KoeCode/engine"),
		}},
		{"linux defaults", "linux", "", nil, Dirs{
			Config: slashPath("/home/u/.config/koecode"),
			State:  slashPath("/home/u/.local/state/koecode"),
		}},
		{"linux xdg", "linux", "", map[string]string{"XDG_CONFIG_HOME": absSlashPath(t, "/c"), "XDG_STATE_HOME": absSlashPath(t, "/s")}, Dirs{
			Config: filepath.Join(absSlashPath(t, "/c"), "koecode"),
			State:  filepath.Join(absSlashPath(t, "/s"), "koecode"),
		}},
		{"linux relative xdg ignored", "linux", "", map[string]string{"XDG_STATE_HOME": "rel"}, Dirs{
			Config: slashPath("/home/u/.config/koecode"),
			State:  slashPath("/home/u/.local/state/koecode"),
		}},
		{"override", "linux", "/tmp/data", nil, Dirs{Config: absSlashPath(t, "/tmp/data"), State: absSlashPath(t, "/tmp/data")}},
		{"windows", "windows", "", map[string]string{"LOCALAPPDATA": "/elsewhere"}, Dirs{
			Config: slashPath("/local/KoeCode/engine"),
			State:  slashPath("/local/KoeCode/engine"),
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := resolveDirs(c.goos, c.override, slashPath("/home/u"), slashPath("/local"), env(c.env))
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
	if _, err := resolveDirs("plan9", "", "/home/u", "", env(nil)); err == nil {
		t.Error("unsupported system must fail")
	}
	if _, err := resolveDirs("windows", "", "/home/u", "", env(nil)); err == nil {
		t.Error("Windows without its local application data folder must fail")
	}
}

func TestResolveAppDir(t *testing.T) {
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	for _, c := range []struct {
		name, goos, override string
		env                  map[string]string
		want                 string
	}{
		{"darwin", "darwin", "", nil, slashPath("/home/u/Library/Application Support/KoeCode")},
		{"darwin with --data-dir", "darwin", "/tmp/data", nil, ""},
		{"linux", "linux", "", nil, ""},
		{"windows", "windows", "", nil, ""},
		{"variable", "linux", "/tmp/data", map[string]string{EnvAppDir: absSlashPath(t, "/apps/koe")}, absSlashPath(t, "/apps/koe")},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := resolveAppDir(c.goos, c.override, slashPath("/home/u"), env(c.env)); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestEnsureTightensPermissions(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "state")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	d := Dirs{Config: filepath.Join(base, "config", "nested"), State: dir}
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{d.Config, d.State} {
		if err := private.OwnErr(p); err != nil {
			t.Error(err)
		}
	}
}

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f.json")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(p, []byte("new")); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil || string(b) != "new" {
		t.Fatalf("content %q, err %v", b, err)
	}
	if err := private.OwnErr(p); err != nil {
		t.Error(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("temporary files left behind: %v", entries)
	}
	if err := WriteFileAtomic(filepath.Join(dir, "missing", "f"), nil); err == nil {
		t.Error("write into a missing directory must fail")
	}
}

// A name close to the longest the file system takes (255) leaves no room
// for a temporary with the whole of it.
func TestWriteFileAtomicLongName(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{strings.Repeat("n", 250), strings.Repeat("ñ", 125)} {
		p := filepath.Join(dir, name)
		for _, data := range []string{"new", "again"} {
			if err := WriteFileAtomic(p, []byte(data)); err != nil {
				t.Fatal(err)
			}
			if b, err := os.ReadFile(p); err != nil || string(b) != data {
				t.Fatalf("content %q, err %v", b, err)
			}
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("temporary files left behind: %v", entries)
	}
}
