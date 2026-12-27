// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package fswatch

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"
)

// fakeKernel stands in for inotify: it records the watches and answers
// ENOSPC once limit folders are watched.
type fakeKernel struct {
	mu      sync.Mutex
	limit   int // folders it accepts; 0 is no limit
	order   []string
	watched map[string]bool
	removed []string

	// deny refuses these folders (ENOSPC), whatever the limit.
	deny map[string]bool
	// refuse fails these folders with their own error.
	refuse map[string]error

	events    chan kevent
	errs      chan error
	closeOnce sync.Once
}

func newFakeKernel(limit int) *fakeKernel {
	return &fakeKernel{limit: limit, watched: map[string]bool{}, events: make(chan kevent, 64), errs: make(chan error, 4)}
}

func (k *fakeKernel) Add(p string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.watched[p] {
		return nil
	}
	if err := k.refuse[p]; err != nil {
		return err
	}
	if k.limit > 0 && len(k.watched) >= k.limit || k.deny[p] {
		return syscall.ENOSPC
	}
	k.watched[p] = true
	k.order = append(k.order, p)
	return nil
}

func (k *fakeKernel) Remove(p string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.watched[p] {
		return errors.New("not watched")
	}
	delete(k.watched, p)
	k.removed = append(k.removed, p)
	return nil
}

func (k *fakeKernel) Events() <-chan kevent { return k.events }
func (k *fakeKernel) Errors() <-chan error  { return k.errs }
func (k *fakeKernel) Close() error {
	k.closeOnce.Do(func() { close(k.events); close(k.errs) })
	return nil
}

func (k *fakeKernel) has(p string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.watched[p]
}

func (k *fakeKernel) count() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.watched)
}

func (k *fakeKernel) added() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.order)
}

// newTreeWatcher is a Watcher with the tree backend over k.
func newTreeWatcher(t *testing.T, k *fakeKernel, log *warnings) *Watcher {
	t.Helper()
	opts := Options{PollInterval: 20 * time.Millisecond}
	if log != nil {
		opts.Log = slog.New(log)
	}
	w := newWatcher(opts)
	w.be = newTree(w, func() (kernel, error) { return k, nil })
	t.Cleanup(w.Close)
	return w
}

// repo is a folder laid out like a repo: .git first, then the tree.
type repo struct {
	root, git string
}

func newRepo(t *testing.T) repo {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := repo{root: root, git: filepath.Join(root, ".git")}
	mkdirs(t,
		filepath.Join(r.git, "refs", "heads"),
		filepath.Join(r.git, "refs", "tags"),
		filepath.Join(r.git, "info"),
		filepath.Join(r.git, "objects", "ab"),
		filepath.Join(root, "src", "a"),
		filepath.Join(root, "src", "b"),
		filepath.Join(root, "docs"),
		filepath.Join(root, "node_modules", "dep"),
	)
	writeFile(t, filepath.Join(r.git, "HEAD"), "ref: refs/heads/main\n")
	writeFile(t, filepath.Join(r.git, "index"), "i")
	return r
}

// spec watches .git (essential) and then the tree, skipping
// node_modules and .git/objects.
func (r repo) spec() Spec {
	return Spec{
		Roots:     []string{r.git, r.root},
		Essential: 1,
		Skip:      skipNamed("node_modules", "objects"),
		Poll:      []string{filepath.Join(r.git, "HEAD"), filepath.Join(r.git, "index"), filepath.Join(r.git, "refs")},
	}
}

func TestTreeRegistersGitFirstAndSkips(t *testing.T) {
	r := newRepo(t)
	k := newFakeKernel(0)
	w := newTreeWatcher(t, k, nil)
	wt, err := w.Watch(r.spec())
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if wt.Mode() != ModeNative {
		t.Fatalf("mode = %v, want native", wt.Mode())
	}
	got := k.added()
	want := []string{
		r.git,
		filepath.Join(r.git, "info"),
		filepath.Join(r.git, "refs"),
		filepath.Join(r.git, "refs", "heads"),
		filepath.Join(r.git, "refs", "tags"),
		r.root,
		filepath.Join(r.root, "docs"),
		filepath.Join(r.root, "src"),
		filepath.Join(r.root, "src", "a"),
		filepath.Join(r.root, "src", "b"),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("registered\n%v\nwant\n%v", got, want)
	}
}

func TestTreeEventsAndSkip(t *testing.T) {
	r := newRepo(t)
	k := newFakeKernel(0)
	w := newTreeWatcher(t, k, nil)
	wt, err := w.Watch(r.spec())
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)

	k.events <- kevent{Path: filepath.Join(r.root, "node_modules"), Op: kChange}
	k.events <- kevent{Path: filepath.Join(r.git, "objects"), Op: kChange}
	k.events <- kevent{Path: "/elsewhere/file", Op: kChange}
	noEvent(t, wt, func(Event) bool { return true })

	f := filepath.Join(r.root, "src", "a", "main.go")
	k.events <- kevent{Path: f, Op: kChange}
	waitEvent(t, wt, pathIs(f))
}

// TestTreeGivenSpelling: events come under the root as given, also when
// it goes through a symlink.
func TestTreeGivenSpelling(t *testing.T) {
	r := newRepo(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(r.root, link); err != nil {
		t.Fatal(err)
	}
	k := newFakeKernel(0)
	w := newTreeWatcher(t, k, nil)
	wt, err := w.Watch(Spec{Roots: []string{link}})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if !k.has(r.root) {
		t.Fatal("the canonical root must be registered")
	}
	k.events <- kevent{Path: filepath.Join(r.root, "docs", "x"), Op: kChange}
	waitEvent(t, wt, pathIs(filepath.Join(link, "docs", "x")))
}

// TestTreeENOSPC: the limit runs out in the tree. .git stays watched, the
// Watch is degraded and the warning is logged once.
func TestTreeENOSPC(t *testing.T) {
	r := newRepo(t)
	k := newFakeKernel(7) // .git takes 5
	log := &warnings{}
	w := newTreeWatcher(t, k, log)
	wt, err := w.Watch(r.spec())
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if wt.Mode() != ModeDegraded {
		t.Fatalf("mode = %v, want degraded", wt.Mode())
	}
	for _, p := range []string{r.git, filepath.Join(r.git, "refs", "heads"), filepath.Join(r.git, "info")} {
		if !k.has(p) {
			t.Errorf("%s not watched", p)
		}
	}
	if k.count() != 7 {
		t.Errorf("%d watched, want the 7 before the limit", k.count())
	}
	// .git still reports.
	head := filepath.Join(r.git, "HEAD")
	k.events <- kevent{Path: head, Op: kChange}
	waitEvent(t, wt, pathIs(head))

	// A new folder does not retry nor warn again.
	nd := filepath.Join(r.root, "new")
	mkdirs(t, nd)
	k.events <- kevent{Path: nd, Op: kCreate}
	waitEvent(t, wt, pathIs(nd))
	time.Sleep(50 * time.Millisecond)
	if k.has(nd) {
		t.Error("a degraded watch must not register new folders")
	}
	if n := log.count("inotify watch limit"); n != 1 {
		t.Fatalf("%d limit warnings, want 1", n)
	}
}

// TestTreeENOSPCInGit: not even .git fits, so the Watch polls and frees
// what it had registered.
func TestTreeENOSPCInGit(t *testing.T) {
	r := newRepo(t)
	k := newFakeKernel(2)
	w := newTreeWatcher(t, k, nil)
	wt, err := w.Watch(r.spec())
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if wt.Mode() != ModePolling {
		t.Fatalf("mode = %v, want polling", wt.Mode())
	}
	if k.count() != 0 {
		t.Fatalf("%d folders still watched", k.count())
	}
	writeFile(t, filepath.Join(r.git, "index"), "changed")
	waitEvent(t, wt, pathIs(filepath.Join(r.git, "index")))
}

// TestTreeOverflow: a lost queue is a change in every Watch.
func TestTreeOverflow(t *testing.T) {
	a, b := newRepo(t), newRepo(t)
	k := newFakeKernel(0)
	w := newTreeWatcher(t, k, nil)
	wa, err := w.Watch(a.spec())
	if err != nil {
		t.Fatal(err)
	}
	wb, err := w.Watch(b.spec())
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wa)
	waitReady(t, wb)
	k.errs <- errOverflow
	overflow := func(ev Event) bool { return ev.Overflow }
	waitEvent(t, wa, overflow)
	waitEvent(t, wb, overflow)
}

// TestTreeSharedFolders: a nested repo shares folders with its parent;
// closing one Watch keeps the folders the other uses.
func TestTreeSharedFolders(t *testing.T) {
	r := newRepo(t)
	k := newFakeKernel(0)
	w := newTreeWatcher(t, k, nil)
	outer, err := w.Watch(Spec{Roots: []string{r.root}, Skip: skipNamed("node_modules")})
	if err != nil {
		t.Fatal(err)
	}
	inner, err := w.Watch(Spec{Roots: []string{filepath.Join(r.root, "src")}})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, outer)
	waitReady(t, inner)
	src := filepath.Join(r.root, "src", "a")
	inner.Close()
	if !k.has(src) {
		t.Fatal("closing the inner watch removed a folder the outer one uses")
	}
	ev := filepath.Join(src, "f")
	k.events <- kevent{Path: ev, Op: kChange}
	waitEvent(t, outer, pathIs(ev))
	outer.Close()
	if n := k.count(); n != 0 {
		t.Fatalf("%d folders still watched after closing both", n)
	}
}

// TestTreeNewAndRemovedFolders: a new folder is registered; a removed
// one is forgotten with its sub-folders.
func TestTreeNewAndRemovedFolders(t *testing.T) {
	r := newRepo(t)
	k := newFakeKernel(0)
	w := newTreeWatcher(t, k, nil)
	wt, err := w.Watch(r.spec())
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)

	nd := filepath.Join(r.root, "pkg")
	mkdirs(t, filepath.Join(nd, "inner"), filepath.Join(nd, "node_modules"))
	k.events <- kevent{Path: nd, Op: kCreate}
	waitEvent(t, wt, pathIs(nd))
	deadline := time.Now().Add(waitTimeout)
	for !k.has(filepath.Join(nd, "inner")) {
		if time.Now().After(deadline) {
			t.Fatal("new folder not registered")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if k.has(filepath.Join(nd, "node_modules")) {
		t.Fatal("a skipped folder inside a new one was registered")
	}

	src := filepath.Join(r.root, "src")
	k.events <- kevent{Path: src, Op: kRemove}
	waitEvent(t, wt, pathIs(src))
	for _, p := range []string{src, filepath.Join(src, "a")} {
		if k.has(p) {
			t.Errorf("%s still watched after its removal", p)
		}
	}
	w.be.(*tree).mu.Lock()
	_, held := w.be.(*tree).refs[filepath.Join(src, "b")]
	w.be.(*tree).mu.Unlock()
	if held {
		t.Error("a removed sub-folder is still counted")
	}
}

// TestTreeInstanceFails: without an inotify instance every Watch polls.
func TestTreeInstanceFails(t *testing.T) {
	r := newRepo(t)
	w := newWatcher(Options{PollInterval: 20 * time.Millisecond})
	opens := 0
	w.be = newTree(w, func() (kernel, error) { opens++; return nil, syscall.EMFILE })
	t.Cleanup(w.Close)
	for range 2 {
		wt, err := w.Watch(r.spec())
		if err != nil {
			t.Fatal(err)
		}
		waitReady(t, wt)
		if wt.Mode() != ModePolling {
			t.Fatalf("mode = %v, want polling", wt.Mode())
		}
	}
	if opens != 1 {
		t.Fatalf("instance opened %d times, want 1", opens)
	}
}

// waitFor polls cond until it holds or the wait ends.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within %v", what, waitTimeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestTreeRootReplaced: the repo is removed and cloned again at the same
// path (rm -rf and git clone). Its folders are forgotten, the folder above
// it is watched for its return, and when it is back it is registered again
// and reported; the folder above is released.
func TestTreeRootReplaced(t *testing.T) {
	r := newRepo(t)
	parent := filepath.Dir(r.root)
	k := newFakeKernel(0)
	w := newTreeWatcher(t, k, nil)
	wt, err := w.Watch(r.spec())
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)

	if err := os.RemoveAll(r.root); err != nil {
		t.Fatal(err)
	}
	k.events <- kevent{Path: r.root, Op: kRemove}
	waitEvent(t, wt, pathIs(r.root))
	waitFor(t, "the folder above watched", func() bool { return k.has(parent) })
	for _, p := range []string{r.git, r.root, filepath.Join(r.root, "src")} {
		if k.has(p) {
			t.Errorf("%s still watched after its removal", p)
		}
	}

	// Something else in the folder above is not an event of the Watch.
	k.events <- kevent{Path: filepath.Join(parent, "other"), Op: kCreate}
	noEvent(t, wt, func(Event) bool { return true })

	mkdirs(t, filepath.Join(r.git, "refs", "heads"), filepath.Join(r.root, "src"))
	k.events <- kevent{Path: r.root, Op: kCreate}
	waitFor(t, "the new clone registered", func() bool {
		return k.has(r.git) && k.has(filepath.Join(r.git, "refs", "heads")) && k.has(filepath.Join(r.root, "src"))
	})
	waitFor(t, "the folder above released", func() bool { return !k.has(parent) })
	waitEvent(t, wt, pathIs(r.root))
	f := filepath.Join(r.root, "src", "main.go")
	k.events <- kevent{Path: f, Op: kChange}
	waitEvent(t, wt, pathIs(f))
	if wt.Mode() != ModeNative {
		t.Fatalf("mode = %v, want native", wt.Mode())
	}
	wt.Close()
	if n := k.count(); n != 0 {
		t.Fatalf("%d folders still watched after close", n)
	}
}

// TestTreeRootGitReplaced: rm -rf .git and git init. The .git root comes
// back through the tree's own Create, and the folder watched for it (the
// tree's root, already watched) stays watched.
func TestTreeRootGitReplaced(t *testing.T) {
	r := newRepo(t)
	k := newFakeKernel(0)
	w := newTreeWatcher(t, k, nil)
	wt, err := w.Watch(r.spec())
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if err := os.RemoveAll(r.git); err != nil {
		t.Fatal(err)
	}
	k.events <- kevent{Path: r.git, Op: kRemove}
	waitEvent(t, wt, pathIs(r.git))
	mkdirs(t, filepath.Join(r.git, "refs", "heads"))
	k.events <- kevent{Path: r.git, Op: kCreate}
	waitFor(t, ".git registered again", func() bool { return k.has(filepath.Join(r.git, "refs", "heads")) })
	head := filepath.Join(r.git, "HEAD")
	k.events <- kevent{Path: head, Op: kChange}
	waitEvent(t, wt, pathIs(head))
	if !k.has(r.root) {
		t.Fatal("the tree's root is no longer watched")
	}
	// Only the tree holds its root again: the hold for .git's return went.
	tr := w.be.(*tree)
	waitFor(t, "the hold for .git's return released", func() bool {
		tr.mu.Lock()
		defer tr.mu.Unlock()
		return tr.refs[r.root] == 1
	})
}

func (k *fakeKernel) wasRemoved(p string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Contains(k.removed, p)
}

// TestTreeRootReplacedUnreported: rm -rf of the repo reports .git's
// removal but not the root's (inotify drops the removal of a watched
// folder when its parent is watched by then: the folder above, watched
// for .git). The Create of the new root replaces the stale one: it is
// watched again, so a file directly in it is seen.
func TestTreeRootReplacedUnreported(t *testing.T) {
	r := newRepo(t)
	parent := filepath.Dir(r.root)
	k := newFakeKernel(0)
	w := newTreeWatcher(t, k, nil)
	wt, err := w.Watch(r.spec())
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if err := os.RemoveAll(r.root); err != nil {
		t.Fatal(err)
	}
	k.events <- kevent{Path: r.git, Op: kRemove}
	waitFor(t, "the folder above watched for .git", func() bool { return k.has(parent) })

	mkdirs(t, filepath.Join(r.git, "refs"))
	k.events <- kevent{Path: r.root, Op: kCreate}
	waitFor(t, "the root watched again", func() bool { return k.wasRemoved(r.root) && k.has(r.root) })
	waitFor(t, ".git registered again", func() bool { return k.has(filepath.Join(r.git, "refs")) })
	waitFor(t, "the folder above released", func() bool { return !k.has(parent) })
}

// TestTreeRootAncestorsGone: the root and the folders above it go; the
// nearest folder that exists is watched, and the watch moves down as they
// come back, also when the folder watched for it goes in turn.
func TestTreeRootAncestorsGone(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := filepath.Join(base, "a")
	root := filepath.Join(a, "b", "repo")
	mkdirs(t, filepath.Join(root, "src"))
	k := newFakeKernel(0)
	w := newTreeWatcher(t, k, nil)
	wt, err := w.Watch(Spec{Roots: []string{root}, Essential: 1})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)

	if err := os.RemoveAll(a); err != nil {
		t.Fatal(err)
	}
	k.events <- kevent{Path: root, Op: kRemove}
	waitFor(t, "the nearest folder watched", func() bool { return k.has(base) })

	mkdirs(t, a)
	k.events <- kevent{Path: a, Op: kCreate}
	waitFor(t, "the watch moved down", func() bool { return k.has(a) && !k.has(base) })

	// The folder watched for the root goes too: the watch moves up again.
	if err := os.RemoveAll(a); err != nil {
		t.Fatal(err)
	}
	k.events <- kevent{Path: a, Op: kRemove}
	waitFor(t, "the watch moved up", func() bool { return k.has(base) })

	mkdirs(t, filepath.Join(root, "src"))
	k.events <- kevent{Path: a, Op: kCreate}
	waitFor(t, "the root registered again", func() bool {
		return k.has(root) && k.has(filepath.Join(root, "src")) && !k.has(base) && !k.has(a)
	})
	waitEvent(t, wt, pathIs(root))
}

// TestTreeRootLostPolls: when the folder above a removed root cannot be
// watched, the Watch polls instead of going silent.
func TestTreeRootLostPolls(t *testing.T) {
	r := newRepo(t)
	k := newFakeKernel(0)
	k.deny = map[string]bool{filepath.Dir(r.root): true}
	w := newTreeWatcher(t, k, nil)
	wt, err := w.Watch(r.spec())
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, wt)
	if err := os.RemoveAll(r.root); err != nil {
		t.Fatal(err)
	}
	k.events <- kevent{Path: r.root, Op: kRemove}
	waitFor(t, "polling", func() bool { return wt.Mode() == ModePolling })
	if n := k.count(); n != 0 {
		t.Fatalf("%d folders still watched", n)
	}
	mkdirs(t, filepath.Join(r.git, "refs"))
	writeFile(t, filepath.Join(r.git, "HEAD"), "ref: refs/heads/main\n")
	waitEvent(t, wt, pathIs(filepath.Join(r.git, "HEAD")))
}
