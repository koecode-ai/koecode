// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package folderkey

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCanonicalPath(t *testing.T) {
	base := t.TempDir()
	real, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if got := Canonical(link); got != real {
		t.Errorf("symlink = %q, want %q", got, real)
	}
	if got := Canonical(filepath.Join(link, "gone", "Café")); got != filepath.Join(real, "gone", "Café") {
		t.Errorf("missing + NFC = %q", got)
	}
}

// TestClaudeProject: a folder's key in Claude Code's projects is the root
// of its git repository, or the folder, links resolved, with forward
// slashes: on Windows the CLI reads no other spelling (measured on CLI
// 2.1.346, where C:\work\web is not C:/work/web).
func TestClaudeProject(t *testing.T) {
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(real, "repo")
	app := filepath.Join(repo, "app")
	other := filepath.Join(real, "other")
	for _, dir := range []string{filepath.Join(repo, ".git"), app, other} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	slash := func(p string) string { return strings.ReplaceAll(p, `\`, "/") }
	for folder, want := range map[string]string{repo: slash(repo), app: slash(repo), other: slash(other)} {
		if got := ClaudeProject(folder); got != want {
			t.Errorf("ClaudeProject(%q) = %q, want %q", folder, got, want)
		}
	}
}
