// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package fswatch

import (
	"os"
	"path/filepath"
	"testing"
)

// A root moved away is reported, and watched again when it is moved back,
// still with the system watcher.
func TestSystemBackendRootMovedAway(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	mkdirs(t, filepath.Join(root, "src"))
	w := New(Options{})
	t.Cleanup(w.Close)
	wt, err := w.Watch(Spec{Roots: []string{root}, Essential: 1})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if wt.Mode() != ModeNative {
		t.Fatalf("mode = %v, want native", wt.Mode())
	}
	away := filepath.Join(base, "moved")
	if err := os.Rename(root, away); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, wt, pathIs(root))
	// What happens in the folder moved away is not the root's.
	writeFile(t, filepath.Join(away, "src", "elsewhere"), "x")
	noEvent(t, wt, inside(root))

	if err := os.Rename(away, root); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, wt, pathIs(root))
	if !writeUntilSeen(t, wt, filepath.Join(root, "src", "back.go")) {
		t.Fatal("no event for a file in the root moved back")
	}
	if wt.Mode() != ModeNative {
		t.Fatalf("mode = %v after the root came back", wt.Mode())
	}
}

// A root that is a file is watched from its folder: its changes are
// reported, its siblings' are not.
func TestSystemBackendFileRoot(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "HEAD")
	writeFile(t, f, "ref: refs/heads/main\n")
	w := New(Options{})
	t.Cleanup(w.Close)
	wt, err := w.Watch(Spec{Roots: []string{f}, Essential: 1})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if wt.Mode() != ModeNative {
		t.Fatalf("mode = %v, want native", wt.Mode())
	}
	writeFile(t, filepath.Join(dir, "sibling"), "x")
	noEvent(t, wt, func(Event) bool { return true })
	writeFile(t, f, "ref: refs/heads/other\n")
	waitEvent(t, wt, pathIs(f))
	// Replaced by a rename, as git does.
	tmp := filepath.Join(dir, "HEAD.lock")
	writeFile(t, tmp, "ref: refs/heads/main\n")
	if err := os.Rename(tmp, f); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, wt, pathIs(f))
}

// A Watch closes its folders: the folder above a root can be renamed again
// once it is closed, which Windows refuses while a folder below is open.
func TestSystemBackendCloseReleasesTheFolders(t *testing.T) {
	base := t.TempDir()
	parent := filepath.Join(base, "projects")
	root := filepath.Join(parent, "repo")
	mkdirs(t, root)
	w := New(Options{})
	t.Cleanup(w.Close)
	wt, err := w.Watch(Spec{Roots: []string{root}, Essential: 1})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if err := os.Rename(parent, parent+"-renamed"); err == nil {
		t.Fatal("the folder above a watched root was renamed: the root is not open")
	}
	wt.Close()
	waitClosed(t, wt)
	if err := os.Rename(parent, parent+"-renamed"); err != nil {
		t.Fatalf("the folders are still open after Close: %v", err)
	}
}

// With git's roots, .git inside the repository, the repository can still
// be renamed: the inner root opens no handle inside the outer one, whose
// handle brings its changes.
func TestSystemBackendNestedRootsLetTheOuterMove(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	git := filepath.Join(repo, ".git")
	mkdirs(t, filepath.Join(git, "refs"), filepath.Join(repo, "src"))
	writeFile(t, filepath.Join(git, "HEAD"), "ref: refs/heads/main\n")
	w := New(Options{})
	t.Cleanup(w.Close)
	wt, err := w.Watch(Spec{Roots: []string{git, repo}, Essential: 1})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if wt.Mode() != ModeNative {
		t.Fatalf("mode = %v, want native", wt.Mode())
	}
	if !writeUntilSeen(t, wt, filepath.Join(git, "HEAD")) {
		t.Fatal("no event for .git/HEAD")
	}
	if !writeUntilSeen(t, wt, filepath.Join(repo, "src", "a.go")) {
		t.Fatal("no event for a file of the repository")
	}
	moved := filepath.Join(base, "moved")
	if err := os.Rename(repo, moved); err != nil {
		t.Fatalf("the repository cannot be renamed while watched: %v", err)
	}
	waitEvent(t, wt, pathIs(repo))
	if err := os.Rename(moved, repo); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, wt, pathIs(repo))
	if !writeUntilSeen(t, wt, filepath.Join(git, "index")) {
		t.Fatal("no event for .git once the repository is back")
	}
}
