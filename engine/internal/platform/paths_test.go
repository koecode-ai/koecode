// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// onWindows is whether "\" and volumes are the system's (the cases of
// Windows also hold there, and the rest everywhere).
var onWindows = runtime.GOOS == "windows"

func TestHasDir(t *testing.T) {
	cases := map[string]bool{
		"claude":           false,
		"":                 false,
		"opencode-1.2":     false,
		"/usr/bin/claude":  true,
		"./claude":         true,
		"bin/claude":       true,
		`C:\bin\claude`:    onWindows,
		`bin\claude.exe`:   onWindows,
		"C:claude":         onWindows,
		"C:/bin/codex.exe": true,
	}
	for name, want := range cases {
		if got := HasDir(name); got != want {
			t.Errorf("HasDir(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestWithin(t *testing.T) {
	j := filepath.Join
	root := filepath.FromSlash("/r/proj")
	cases := []struct {
		folder, path string
		want         bool
	}{
		{root, root, true},
		{root, j(root, "a", "b"), true},
		{root + string(filepath.Separator), j(root, "a"), true},
		{root, j(root, "..", "proj-2"), false},
		{root, root + "-2", false},
		{root, j(root, "a", "..", "..", "x"), false},
		{filepath.FromSlash("/"), j(root, "a"), true},
		{"", root, false},
		{root, "", false},
	}
	if onWindows {
		cases = append(cases, struct {
			folder, path string
			want         bool
		}{`C:\`, `C:\x`, true}, struct {
			folder, path string
			want         bool
		}{`C:\proj`, `C:/proj/x`, true})
	}
	for _, c := range cases {
		if got := Within(c.folder, c.path); got != c.want {
			t.Errorf("Within(%q, %q) = %v, want %v", c.folder, c.path, got, c.want)
		}
	}
}

func TestSplitPath(t *testing.T) {
	want := []string{"a", "..", "b"}
	if got := SplitPath("a/../b/"); !slices.Equal(got, want) {
		t.Errorf("SplitPath = %q", got)
	}
	if got := SplitPath(`a\..\b`); slices.Equal(got, want) != onWindows {
		t.Errorf(`SplitPath("a\..\b") = %q`, got)
	}
}
