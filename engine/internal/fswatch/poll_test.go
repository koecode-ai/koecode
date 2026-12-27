// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package fswatch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// newPollingWatcher has no system backend: every Watch polls.
func newPollingWatcher(t *testing.T) *Watcher {
	t.Helper()
	w := newWatcher(Options{PollInterval: 20 * time.Millisecond})
	t.Cleanup(w.Close)
	return w
}

func TestPollSeesChanges(t *testing.T) {
	dir := t.TempDir()
	head := filepath.Join(dir, "HEAD")
	refs := filepath.Join(dir, "refs")
	mkdirs(t, filepath.Join(refs, "heads"))
	writeFile(t, head, "ref: refs/heads/main\n")

	w := newPollingWatcher(t)
	wt, err := w.Watch(Spec{Roots: []string{dir}, Poll: []string{head, refs}})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if wt.Mode() != ModePolling {
		t.Fatalf("mode = %v, want polling", wt.Mode())
	}
	noEvent(t, wt, func(Event) bool { return true })

	// Content and size.
	writeFile(t, head, "ref: refs/heads/feature\n")
	waitEvent(t, wt, pathIs(head))

	// Same size and mtime, other inode: a rename over the file.
	fi, _ := os.Stat(head)
	tmp := filepath.Join(dir, "HEAD.lock")
	writeFile(t, tmp, "ref: refs/heads/featurx\n")
	if err := os.Chtimes(tmp, fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
	drain(wt)
	if err := os.Rename(tmp, head); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, wt, pathIs(head))

	// A ref file added in a sub-folder changes that folder.
	writeFile(t, filepath.Join(refs, "heads", "main"), "0000\n")
	waitEvent(t, wt, pathIs(filepath.Join(refs, "heads")))

	// A path that disappears.
	if err := os.Remove(head); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, wt, pathIs(head))
}

func TestPollSkipsSubFolders(t *testing.T) {
	dir := t.TempDir()
	mkdirs(t, filepath.Join(dir, "keep"), filepath.Join(dir, "objects"))
	w := newPollingWatcher(t)
	wt, err := w.Watch(Spec{Roots: []string{dir}, Poll: []string{dir}, Skip: skipNamed("objects")})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	writeFile(t, filepath.Join(dir, "objects", "x"), "x")
	noEvent(t, wt, func(Event) bool { return true })
	writeFile(t, filepath.Join(dir, "keep", "x"), "x")
	waitEvent(t, wt, pathIs(filepath.Join(dir, "keep")))
}

// TestPollStopsOnClose: a closed Watch is no longer polled.
func TestPollStopsOnClose(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "index")
	writeFile(t, f, "a")
	w := newPollingWatcher(t)
	wt, err := w.Watch(Spec{Roots: []string{dir}, Poll: []string{f}})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	wt.Close()
	w.poll.mu.Lock()
	n := len(w.poll.watches)
	w.poll.mu.Unlock()
	if n != 0 {
		t.Fatalf("poller still holds %d watches", n)
	}
}
