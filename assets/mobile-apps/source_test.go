// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mobileapps

import (
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

// TestSourceFollowsTheRules checks the published listings and badges.
func TestSourceFollowsTheRules(t *testing.T) {
	src, err := Load(os.DirFS("."))
	if err != nil {
		t.Fatalf("the source breaks its rules:\n%v", err)
	}
	if len(src.Stores.Stores) != len(StoreOrder) {
		t.Fatalf("loaded %d stores", len(src.Stores.Stores))
	}
}

// source is a copy of the real source in memory, for a test to break one thing in it.
func source(t *testing.T) fstest.MapFS {
	t.Helper()
	copy := fstest.MapFS{}
	err := fs.WalkDir(os.DirFS("."), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if path == "stores.json" || strings.HasPrefix(path, "badges/") {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			copy[path] = &fstest.MapFile{Data: data}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return copy
}

// edit replaces old by new, once, in a file of fsys.
func edit(t *testing.T, fsys fstest.MapFS, file, old, new string) {
	t.Helper()
	data := string(fsys[file].Data)
	if strings.Count(data, old) != 1 {
		t.Fatalf("%s: %q is not there exactly once", file, old)
	}
	fsys[file] = &fstest.MapFile{Data: []byte(strings.Replace(data, old, new, 1))}
}

func TestSourceRefusesWhatBreaksARule(t *testing.T) {
	cases := []struct {
		name string
		// change breaks one rule in a copy of the source.
		change func(t *testing.T, fsys fstest.MapFS)
		// want is in the error.
		want string
	}{
		{"a modified badge", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "badges/google-play-es.svg", "#4285f4", "#4285f5")
		}, "badges/google-play-es.svg: its SHA-256 is"},
		{"Google Play's badge first", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "stores.json", `"id": "app_store"`, `"id": "tmp"`)
			edit(t, fsys, "stores.json", `"id": "google_play"`, `"id": "app_store"`)
			edit(t, fsys, "stores.json", `"id": "tmp"`, `"id": "google_play"`)
		}, "the App Store's badge goes first"},
		{"a listing in another language", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "stores.json", "ai.koecode.android&hl=es", "ai.koecode.android&hl=en")
		}, `has hl="en", not "es"`},
		{"an App Store listing in another storefront", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "stores.json", "https://apps.apple.com/es/", "https://apps.apple.com/mx/")
		}, `is the storefront "mx", not "es"`},
		{"two apps", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "stores.json", "/es/app/id6758522991", "/es/app/id1")
		}, "names the app"},
		{"a listing over http", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "stores.json", "https://apps.apple.com/us/", "http://apps.apple.com/us/")
		}, "is not an https URL"},
		{"a translated store name", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "stores.json", "Consíguelo en el App Store", "Consíguelo en la tienda")
		}, "a store's name is never translated"},
		{"a badge's size that is not its viewBox", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "stores.json", `"width": 238.96,
          "height": 70.87,
          "sha256": "56c4`, `"width": 238.96,
          "height": 70,
          "sha256": "56c4`)
		}, "is not its viewBox's"},
		{"a badge in no store", func(t *testing.T, fsys fstest.MapFS) {
			fsys["badges/other.svg"] = &fstest.MapFile{Data: []byte(`<svg viewBox="0 0 1 1"/>`)}
		}, "badges/other.svg: is no store's badge"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fsys := source(t)
			if _, err := Load(fsys); err != nil {
				t.Fatalf("the copy of the source fails before the change: %v", err)
			}
			c.change(t, fsys)
			_, err := Load(fsys)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error with %q", err, c.want)
			}
		})
	}
}
