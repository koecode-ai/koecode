// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package fswatch

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// replaceFile saves p as many agents and editors do: a temporary next to it,
// renamed over it.
func replaceFile(t *testing.T, p, data string) {
	t.Helper()
	tmp := p + ".tmp-1"
	writeFile(t, tmp, data)
	if err := os.Rename(tmp, p); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, p string) {
	t.Helper()
	if err := os.RemoveAll(p); err != nil {
		t.Fatal(err)
	}
}

// watchFile watches one file with w and waits until it is registered.
func watchFile(t *testing.T, w *Watcher, f string) *Watch {
	t.Helper()
	wt, err := w.Watch(Spec{Files: []string{f}})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	return wt
}

// onlyFile takes the events until none comes for a while: at least one, and
// every one of f.
func onlyFile(t *testing.T, wt *Watch, f, what string) {
	t.Helper()
	select {
	case ev := <-wt.Events():
		if ev.Path != f {
			t.Fatalf("%s: event %+v, want %s", what, ev, f)
		}
	case <-time.After(waitTimeout):
		t.Fatalf("%s: no event", what)
	}
	noEvent(t, wt, func(ev Event) bool { return ev.Path != f })
}

// fileChanges are the ways a watched file changes: each is one of its events,
// and what happens beside it is none.
func fileChanges(t *testing.T, wt *Watch, f string) {
	t.Helper()
	dir := filepath.Dir(f)
	for _, c := range []struct {
		what string
		do   func()
	}{
		{"written in place", func() { writeFile(t, f, "in place") }},
		{"replaced by a rename", func() { replaceFile(t, f, "renamed over") }},
		{"written after the rename", func() { writeFile(t, f, "after the rename") }},
		{"removed", func() { remove(t, f) }},
		{"created again", func() { writeFile(t, f, "back") }},
		{"its folder removed", func() { remove(t, dir) }},
		{"back with its folder", func() {
			// Whole, as a checkout or a move leaves it.
			mkdirs(t, dir+"-new")
			writeFile(t, filepath.Join(dir+"-new", filepath.Base(f)), "all back")
			if err := os.Rename(dir+"-new", dir); err != nil {
				t.Fatal(err)
			}
		}},
		{"written in the folder that came back", func() { writeFile(t, f, "once more") }},
	} {
		c.do()
		onlyFile(t, wt, f, c.what)
	}
	// An open folder cannot have the ones above it renamed on Windows.
	if above := filepath.Dir(dir); runtime.GOOS != "windows" {
		old := filepath.Join(above+"-old", filepath.Base(dir), filepath.Base(f))
		next := filepath.Join(above+"-next", filepath.Base(dir), filepath.Base(f))
		mkdirs(t, filepath.Dir(next))
		writeFile(t, next, "another")
		for _, c := range []struct {
			what string
			do   func() error
		}{
			{"the folder above moved away", func() error { return os.Rename(above, above+"-old") }},
			{"another in its place", func() error { return os.Rename(above+"-next", above) }},
			{"written in the new place", func() error { return os.WriteFile(f, []byte("in the new place"), 0o600) }},
			{"both at once", func() error {
				if err := os.Rename(above, above+"-next"); err != nil {
					return err
				}
				return os.Rename(above+"-old", above)
			}},
			{"written after both", func() error { return os.WriteFile(f, []byte("after both"), 0o600) }},
		} {
			if err := c.do(); err != nil {
				t.Fatal(err)
			}
			onlyFile(t, wt, f, c.what)
		}
		writeFile(t, next, "moved away")
		if _, err := os.Stat(old); !os.IsNotExist(err) {
			t.Fatalf("the old folder is still aside: %v", err)
		}
	}
	writeFile(t, filepath.Join(dir, "sibling"), "x")
	mkdirs(t, filepath.Join(dir, "sub"))
	writeFile(t, filepath.Join(dir, "sub", filepath.Base(f)), "x")
	noEvent(t, wt, func(Event) bool { return true })
}

func TestSystemBackendFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "notes", "docs", "menu.md")
	mkdirs(t, filepath.Dir(f))
	writeFile(t, f, "one")
	w := New(Options{})
	t.Cleanup(w.Close)
	wt := watchFile(t, w, f)
	if wt.Mode() == ModePolling {
		t.Skip("no system watcher here")
	}
	fileChanges(t, wt, f)
	if wt.Mode() != ModeNative {
		t.Fatalf("mode = %v, want native", wt.Mode())
	}
}

// Without a system watcher the same changes are found by polling.
func TestPollingFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "notes", "docs", "menu.md")
	mkdirs(t, filepath.Dir(f))
	writeFile(t, f, "one")
	w := newWatcher(Options{PollInterval: 20 * time.Millisecond})
	t.Cleanup(w.Close)
	fileChanges(t, watchFile(t, w, f), f)
}

// A link is watched as what it is: changing what it leads to is none of its
// changes, and replacing it is.
func TestSystemBackendFileLink(t *testing.T) {
	dir := t.TempDir()
	target, link := filepath.Join(dir, "AGENTS.md"), filepath.Join(dir, "CLAUDE.md")
	writeFile(t, target, "one")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("no links here:", err)
	}
	w := New(Options{})
	t.Cleanup(w.Close)
	wt := watchFile(t, w, link)
	// FSEvents may still report the link just made.
	noEvent(t, wt, func(Event) bool { return false })
	writeFile(t, target, "two")
	noEvent(t, wt, func(Event) bool { return true })
	replaceFile(t, link, "a file now")
	onlyFile(t, wt, link, "the link replaced")
}

// macOS opens a file by another case than the disk's, and reports the disk's.
func TestSystemBackendFileOtherCase(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the names are compared as they are")
	}
	f := filepath.Join(t.TempDir(), "Menú.md")
	writeFile(t, f, "one")
	other := filepath.Join(filepath.Dir(f), strings.ToLower(filepath.Base(f)))
	if _, err := os.Stat(other); err != nil {
		t.Skip("this volume tells the case apart")
	}
	w := New(Options{})
	t.Cleanup(w.Close)
	wt := watchFile(t, w, other)
	writeFile(t, f, "two")
	onlyFile(t, wt, other, "written by the disk's name")
}

// The kernel refuses the file's folder (the limit): it is polled.
func TestTreeFileLimitPolls(t *testing.T) {
	f := filepath.Join(newRepo(t).root, "docs", "menu.md")
	k := newFakeKernel(0)
	k.deny = map[string]bool{filepath.Dir(f): true}
	w := newTreeWatcher(t, k, nil)
	wt := watchFile(t, w, f)
	if wt.Mode() != ModePolling || k.count() != 0 {
		t.Fatalf("mode = %v with %d folders watched, want polling with none", wt.Mode(), k.count())
	}
	writeFile(t, f, "one")
	onlyFile(t, wt, f, "created")
}

// Every folder above the file is watched, once, and all go with the Watch.
// One the kernel does not let watch is left out, but not the file's own.
func TestTreeFileFoldersAbove(t *testing.T) {
	r := newRepo(t)
	f := filepath.Join(r.root, "docs", "menu.md")
	mkdirs(t, filepath.Dir(f))
	k := newFakeKernel(0)
	above := filepath.Dir(r.root)
	k.refuse = map[string]error{above: syscall.EACCES}
	w := newTreeWatcher(t, k, nil)
	wt := watchFile(t, w, f)
	if wt.Mode() != ModeNative || !k.has(filepath.Dir(f)) || !k.has(r.root) || k.has(above) || !k.has(filepath.Dir(above)) {
		t.Fatalf("mode %v, watched %v", wt.Mode(), k.added())
	}
	wt.Close()
	if n := k.count(); n != 0 {
		t.Fatalf("%d folders still watched", n)
	}

	k.refuse = map[string]error{filepath.Dir(f): syscall.EACCES}
	if wt := watchFile(t, w, f); wt.Mode() != ModePolling || k.count() != 0 {
		t.Fatalf("mode = %v with %d folders watched, want polling with none", wt.Mode(), k.count())
	}
}

// A file given twice, by one path or by two that lead to it, is watched once:
// nothing is left when the Watch is closed.
func TestTreeFileTwice(t *testing.T) {
	r := newRepo(t)
	f := filepath.Join(r.root, "docs", "menu.md")
	mkdirs(t, filepath.Dir(f))
	link := filepath.Join(r.root, "current")
	if err := os.Symlink("docs", link); err != nil {
		t.Skip("no links here:", err)
	}
	k := newFakeKernel(0)
	w := newTreeWatcher(t, k, nil)
	wt, err := w.Watch(Spec{Files: []string{f, f, filepath.Join(link, "menu.md")}})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if !k.has(filepath.Dir(f)) {
		t.Fatalf("watched %v", k.added())
	}
	wt.Close()
	if n := k.count(); n != 0 {
		t.Fatalf("%d folders still watched", n)
	}
}
