// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package fswatch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestSystemBackend runs the backend of this system (FSEvents on macOS
// with cgo, inotify on Linux) over a real folder.
func TestSystemBackend(t *testing.T) {
	// The root as the test gives it: on macOS it goes through the
	// /var → /private/var symlink, and the events must keep it.
	root := t.TempDir()
	mkdirs(t, filepath.Join(root, "src", "deep"), filepath.Join(root, "node_modules", "dep"))
	w := New(Options{})
	t.Cleanup(w.Close)
	wt, err := w.Watch(Spec{Roots: []string{root}, Essential: 1, Skip: skipNamed("node_modules")})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if wt.Mode() == ModePolling {
		t.Skip("no system watcher here")
	}
	if wt.Mode() != ModeNative {
		t.Fatalf("mode = %v, want native", wt.Mode())
	}

	// A skipped folder sends nothing.
	writeFile(t, filepath.Join(root, "node_modules", "dep", "index.js"), "x")
	noEvent(t, wt, inside(filepath.Join(root, "node_modules", "dep")))

	// A file changing inside a sub-folder.
	f := filepath.Join(root, "src", "deep", "main.go")
	writeFile(t, f, "package main\n")
	waitEvent(t, wt, pathIs(f))

	// A folder created after the watch, and a file in it.
	nd := filepath.Join(root, "new")
	mkdirs(t, nd)
	waitEvent(t, wt, pathIs(nd))
	if wt.Mode() != ModeNative {
		t.Fatalf("mode = %v after a new folder", wt.Mode())
	}
	g := filepath.Join(nd, "file")
	// The new folder may still be registering on Linux: write until seen.
	if !writeUntilSeen(t, wt, g) {
		t.Fatal("no event for a file in a new folder")
	}
	if err := os.Remove(f); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, wt, pathIs(f))

	wt.Close()
	waitClosed(t, wt)
}

// writeUntilSeen rewrites p until its event comes or the wait ends.
func writeUntilSeen(t *testing.T, wt *Watch, p string) bool {
	t.Helper()
	deadline := time.After(waitTimeout)
	for {
		writeFile(t, p, "x")
		select {
		case ev := <-wt.Events():
			if ev.Path == p {
				return true
			}
		case <-deadline:
			return false
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// TestSystemBackendRootReplaced: the root is removed and made again at the
// same path (rm -rf and a new clone). The Watch reports the removal, and
// the changes in the new folder, also in a sub-folder that came with it.
func TestSystemBackendRootReplaced(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	mkdirs(t, filepath.Join(root, "src"))
	w := New(Options{})
	t.Cleanup(w.Close)
	wt, err := w.Watch(Spec{Roots: []string{root}, Essential: 1})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if wt.Mode() == ModePolling {
		t.Skip("no system watcher here")
	}
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, wt, inside(root))

	mkdirs(t, filepath.Join(root, "src", "deep"))
	// The new folders may still be registering on Linux: write until seen.
	for _, f := range []string{filepath.Join(root, "f.txt"), filepath.Join(root, "src", "deep", "main.go")} {
		if !writeUntilSeen(t, wt, f) {
			t.Fatalf("no event for %s after the root came back", f)
		}
	}
	if wt.Mode() == ModePolling {
		t.Fatalf("mode = %v after the root came back", wt.Mode())
	}
}
