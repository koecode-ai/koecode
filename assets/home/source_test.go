// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package homeart

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

// source is the folder's drawings as a map file system, for the tests to break one rule at a time.
func source(t *testing.T) fstest.MapFS {
	t.Helper()
	fsys := fstest.MapFS{}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".svg") {
			data, err := os.ReadFile(entry.Name())
			if err != nil {
				t.Fatal(err)
			}
			fsys[entry.Name()] = &fstest.MapFile{Data: data}
		}
	}
	return fsys
}

// TestTheDrawingsFollowTheRules: the folder as it is passes every rule, with each way's drawing at both sizes.
func TestTheDrawingsFollowTheRules(t *testing.T) {
	s, err := Load(os.DirFS("."))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(s.Drawings), len(Ways)*2; got != want {
		t.Fatalf("%d drawings, want %d", got, want)
	}
	for _, d := range s.Drawings {
		want := FullSize
		if d.Compact {
			want = CompactSize
		}
		if d.Size != want {
			t.Errorf("%s: size %v, want %v", d.Name(), d.Size, want)
		}
	}
}

// edit replaces old with new in file, failing when old is not there (the break would test nothing).
func edit(t *testing.T, fsys fstest.MapFS, file, old, new string) {
	t.Helper()
	data := string(fsys[file].Data)
	if !strings.Contains(data, old) {
		t.Fatalf("%s has no %q to break", file, old)
	}
	fsys[file] = &fstest.MapFile{Data: []byte(strings.Replace(data, old, new, 1))}
}

// TestEachRuleRefusesWhatBreaksIt: every rule of the README, broken once, names the file and the rule.
func TestEachRuleRefusesWhatBreaksIt(t *testing.T) {
	cases := []struct {
		name    string
		breakIt func(t *testing.T, fsys fstest.MapFS)
		want    string
	}{
		{"a drawing missing", func(t *testing.T, fsys fstest.MapFS) { delete(fsys, "voice-compact-dark.svg") },
			"voice-compact-dark.svg is missing"},
		{"a file of no way", func(t *testing.T, fsys fstest.MapFS) {
			fsys["chat-light.svg"] = fsys["voice-light.svg"]
		}, "chat-light.svg: no way of the home"},
		{"the wrong size", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "phone-light.svg", `viewBox="0 0 240 128"`, `viewBox="0 0 480 256"`)
		}, "phone-light.svg: its size is"},
		{"a compact drawing at the full size", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "phone-compact-light.svg", `width="120" height="64" viewBox="0 0 120 64"`,
				`width="240" height="128" viewBox="0 0 240 128"`)
		}, "phone-compact-light.svg: its size is"},
		{"text", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "project-light.svg", "</svg>", `<text x="1" y="1">Hola</text></svg>`)
		}, "<text> is not one of the basic shapes"},
		{"a filter", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "project-light.svg", "</svg>", `<filter/></svg>`)
		}, "<filter> is not one of the basic shapes"},
		{"an attribute of no basic shape", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "project-light.svg", `<line `, `<line opacity="0.5" `)
		}, "has opacity, which a drawing may not use"},
		{"a colour that is not #RRGGBB", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "voice-light.svg", `stroke="#A1A1A6"`, `stroke="gray"`)
		}, `stroke="gray" is not none nor a colour`},
		{"a stroke of another width", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "phone-light.svg", `stroke-width="2"`, `stroke-width="1.5"`)
		}, "stroked 1.5 wide"},
		{"square caps", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "project-light.svg", `stroke-linecap="round"`, `stroke-linecap="square"`)
		}, "with square caps"},
		{"no blue", func(t *testing.T, fsys fstest.MapFS) {
			data := strings.ReplaceAll(string(fsys["phone-compact-light.svg"].Data), "#007AFF", "#A1A1A6")
			fsys["phone-compact-light.svg"] = &fstest.MapFile{Data: []byte(data)}
		}, "phone-compact-light.svg: no #007AFF"},
		{"a dark file with other shapes", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "voice-dark.svg", `rx="`, `rx="1`)
		}, "the shapes differ"},
		{"one colour swapped two ways", func(t *testing.T, fsys fstest.MapFS) {
			edit(t, fsys, "project-dark.svg", `stroke="#6E6E73"`, `stroke="#4A4A4E"`)
		}, "#A1A1A6 becomes #4A4A4E and #6E6E73 in the dark file"},
		{"the blue swapped for another colour", func(t *testing.T, fsys fstest.MapFS) {
			data := strings.ReplaceAll(string(fsys["phone-dark.svg"].Data), "#0A84FF", "#FFFFFF")
			fsys["phone-dark.svg"] = &fstest.MapFile{Data: []byte(data)}
		}, "the light blue #007AFF becomes"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fsys := source(t)
			c.breakIt(t, fsys)
			_, err := Load(fsys)
			if err == nil {
				t.Fatal("the broken source passed")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("the error does not say %q:\n%v", c.want, err)
			}
		})
	}
}
