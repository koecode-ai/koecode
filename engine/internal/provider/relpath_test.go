// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package provider

import (
	"strings"
	"testing"
)

// A file inside the session's folder is published relative and clean; one
// outside, however the agent names it, absolute and clean; and no relative
// path leaves the folder.
func TestRelPath(t *testing.T) {
	const cwd = "/home/u/proj"
	for _, c := range []struct{ cwd, path, want string }{
		{cwd, "/home/u/proj/src/main.go", "src/main.go"},
		{cwd, "/home/u/proj/./src//main.go", "src/main.go"},
		{cwd, "/home/u/proj/a/../b.go", "b.go"},
		{cwd, "/home/u/proj", "."},
		{cwd + "/", "/home/u/proj/x", "x"},
		{cwd, "src/main.go", "src/main.go"},
		{cwd, "./src/../main.go", "main.go"},
		{cwd, "..foo/x", "..foo/x"},
		{cwd, "/home/u/proj/..foo", "..foo"},
		// Outside.
		{cwd, "/etc/passwd", "/etc/passwd"},
		{cwd, "/etc/../etc//passwd", "/etc/passwd"},
		{cwd, "../../x", "/home/x"},
		{cwd, "..", "/home/u"},
		{cwd, "a/../../x", "/home/u/x"},
		{cwd, "/home/u/proj/../other/x", "/home/u/other/x"},
		{cwd, "/home/u/project/x", "/home/u/project/x"},
		{cwd, "/home/u/pro", "/home/u/pro"},
		{cwd, "/", "/"},
		// No folder to read it from.
		{"", "/etc/passwd", "/etc/passwd"},
		{"", "src/./main.go", "src/main.go"},
		{"", "../x", ""},
		{"", "/a/../b", "/b"},
		{"relative", "a/../../x", ""},
		{cwd, "", ""},
	} {
		got := RelPath(c.cwd, c.path)
		if got != c.want {
			t.Errorf("RelPath(%q, %q) = %q, want %q", c.cwd, c.path, got, c.want)
		}
		if !strings.HasPrefix(got, "/") {
			for _, part := range strings.Split(got, "/") {
				if part == ".." {
					t.Errorf("RelPath(%q, %q) = %q leaves the folder", c.cwd, c.path, got)
				}
			}
		}
	}
}
