// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package git

// The watcher of the git viewer: git.watch, git.unwatch and git.changed.
// Its own work runs on the fake file watcher and clock of
// watch_fake_test.go; what git really writes is read from the disk
// (snapshot), so that the filter is checked against git itself; one test
// goes through the system's backend end to end.

import (
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/workspacetest"
	"koecode.ai/engine/internal/watch"
	"koecode.ai/engine/internal/wire/koewire"
)

// fileState is what a write changes in a file or a folder.
type fileState struct {
	mode  fs.FileMode
	size  int64
	mtime time.Time
	sum   [sha256.Size]byte
}

// snapshot is the state of every file and folder under dirs, by canonical
// path (as the watcher's observer spells them).
func snapshot(t *testing.T, dirs ...string) map[string]fileState {
	t.Helper()
	got := map[string]fileState{}
	for _, d := range dirs {
		err := filepath.WalkDir(canonical(d), func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			fi, err := e.Info()
			if err != nil {
				return err
			}
			st := fileState{mode: fi.Mode(), size: fi.Size(), mtime: fi.ModTime()}
			if fi.Mode().IsRegular() {
				b, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				st.sum = sha256.Sum256(b)
			}
			got[p] = st
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return got
}

// touched is what was added, removed or changed between two snapshots:
// what a file watcher can report.
func touched(before, after map[string]fileState) []string {
	var paths []string
	for p, a := range after {
		if b, ok := before[p]; !ok || b != a {
			paths = append(paths, p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	return paths
}

// relevantOf is the paths the watcher takes as a change.
func relevantOf(p repoPaths, paths []string) []string {
	var rel []string
	for _, x := range paths {
		if p.relevant(x) {
			rel = append(rel, x)
		}
	}
	return rel
}

// A change of a tracked file is one git.changed {session_id, repo_root}
// on the scope's topic, stamped when it is published; each burst is its
// own.
func TestWatchFileChange(t *testing.T) {
	w := newWatchTest(t)
	c, _ := conn("c1")
	w.watch(t, c, nil)
	o := w.fs.Observer(t, canonical(w.dir))
	for i := range 3 {
		w.change(t, o, filepath.Join(rootOf(o), "f.txt"))
		evs := w.flush(t, o)
		if len(evs) != 1 {
			t.Fatalf("change %d: %d git.changed, want 1", i, len(evs))
		}
		ev := evs[0]
		gc := ev.Frame.(*koewire.GitChanged)
		if gc.SessionID == nil || *gc.SessionID != sid || gc.ProjectID != nil || gc.RepoRoot != w.dir {
			t.Fatalf("git.changed = %+v, want session %s, repo %s", gc, sid, w.dir)
		}
		if ev.Topic != session.ProjectTopic(pid) {
			t.Fatalf("topic = %+v, want the session's project", ev.Topic)
		}
		if !ev.Time.Equal(w.clock.Now()) {
			t.Fatalf("time = %v, want when it was published (%v)", ev.Time, w.clock.Now())
		}
	}
}

// git add, git commit and git checkout -b write what the watcher takes as
// a change (the index, the branch's ref, HEAD), read from the disk.
func TestGitWritesWhatTheWatcherSees(t *testing.T) {
	hermetic(t)
	dir := newRepo(t, filepath.Join(t.TempDir(), "repo"))
	p := repoPathsOf(canonical(dir))
	write(t, filepath.Join(dir, "f.txt"), "two\n")
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"add", "f.txt"}, filepath.Join(p.gitDir, "index")},
		{[]string{"commit", "-q", "-m", "second"}, filepath.Join(p.common, "refs", "heads", "main")},
		{[]string{"checkout", "-q", "-b", "feature"}, filepath.Join(p.gitDir, "HEAD")},
	} {
		before := snapshot(t, dir)
		gitRun(t, dir, c.args...)
		rel := relevantOf(p, touched(before, snapshot(t, dir)))
		if !slices.Contains(rel, c.want) {
			t.Fatalf("git %s: the watcher takes %v as a change, want %s among them", c.args[0], rel, c.want)
		}
	}
}

// The engine's own reads (git.changes, git.fingerprint) write nothing the
// watcher takes as a change, so they never wake it.
func TestWatchOwnReadsAreNoChange(t *testing.T) {
	w := newWatchTest(t)
	write(t, filepath.Join(w.dir, "f.txt"), "dirty\n")
	write(t, filepath.Join(w.dir, "new.txt"), "untracked\n")
	p := repoPathsOf(canonical(w.dir))
	before := snapshot(t, w.dir)
	started := w.s.git.Started()
	read := rpc.Call{Ctx: context.Background()}
	for range 20 {
		if _, err := w.s.changes(read, &koewire.GitChangesParams{SessionID: ptr(sid), RepoRoot: w.dir}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.s.fingerprint(read, &koewire.GitFingerprintParams{SessionID: ptr(sid), RepoRoot: w.dir}); err != nil {
			t.Fatal(err)
		}
	}
	if w.s.git.Started() == started {
		t.Fatal("the reads ran no git")
	}
	if rel := relevantOf(p, touched(before, snapshot(t, w.dir))); len(rel) != 0 {
		t.Fatalf("the engine's reads changed %v, which the watcher takes as a change", rel)
	}
}

// What git leaves out of the git folder, and the skipped folders, are no
// change: the observer skips the folders (fswatch walks around them) and
// the loop drops the rest; the watch goes on.
func TestWatchIgnoresWhatGitDoesNotShow(t *testing.T) {
	w := newWatchTest(t)
	c, _ := conn("c1")
	w.watch(t, c, nil)
	o := w.fs.Observer(t, canonical(w.dir))
	root, gitDir := rootOf(o), gitDirOf(o)
	for path, skip := range map[string]bool{
		filepath.Join(root, "node_modules"):         true,
		filepath.Join(root, "src", "target"):        true,
		filepath.Join(gitDir, "objects"):            true,
		filepath.Join(gitDir, "logs"):               true,
		filepath.Join(root, "src"):                  false,
		filepath.Join(gitDir, "refs"):               false,
		filepath.Join(root, "node_modules", "dep"):  true,
		filepath.Join(root, "src", "target", "out"): true,
	} {
		if got := o.Spec.Skip(path); got != skip {
			t.Errorf("skip(%s) = %v, want %v", path, got, skip)
		}
	}
	for _, path := range []string{
		filepath.Join(root, "node_modules", "dep", "index.js"),
		filepath.Join(root, "src", "target", "out.o"),
		filepath.Join(gitDir, "objects", "ab", "cdef"),
		filepath.Join(gitDir, "index.lock"),
		filepath.Join(gitDir, "ORIG_HEAD"),
		filepath.Join(gitDir, "FETCH_HEAD"),
		filepath.Join(gitDir, "logs", "HEAD"),
		gitDir,
	} {
		o.Send(t, path)
	}
	w.none(t, o, "what git does not show")
	w.change(t, o, filepath.Join(root, "src", "main.go"))
	if n := len(w.flush(t, o)); n != 1 {
		t.Fatalf("%d git.changed for src/main.go, want 1", n)
	}
}

// Two watches of one repository, from two connections and two scopes,
// share one observer, and the first git.unwatch does not stop the other's
// events. A watch counts: two git.watch need two git.unwatch.
func TestWatchIsShared(t *testing.T) {
	w := newWatchTest(t)
	a, _ := conn("a")
	b, _ := conn("b")
	w.watch(t, a, nil)
	w.watch(t, b, &koewire.GitWatchParams{ProjectID: ptr(pid), RepoRoot: w.dir})
	w.watch(t, b, &koewire.GitWatchParams{ProjectID: ptr(pid), RepoRoot: w.dir})
	if n := w.s.watches.Observers(); n != 1 {
		t.Fatalf("%d observers for one repository, want 1", n)
	}
	o := w.fs.Observer(t, canonical(w.dir))
	f := filepath.Join(rootOf(o), "f.txt")

	w.change(t, o, f)
	got := map[string]int{}
	for _, ev := range w.flush(t, o) {
		got[scopeOf(ev.Frame.(*koewire.GitChanged))]++
	}
	if len(got) != 2 || got["session"] != 1 || got["project"] != 1 {
		t.Fatalf("git.changed per scope %v, want one for the session and one for the project", got)
	}

	// a's unwatch: b keeps its events.
	if _, err := w.s.gitUnwatch(a, &koewire.GitUnwatchParams{SessionID: ptr(sid), RepoRoot: w.dir}); err != nil {
		t.Fatal(err)
	}
	w.change(t, o, f)
	if evs := w.flush(t, o); len(evs) != 1 || scopeOf(evs[0].Frame.(*koewire.GitChanged)) != "project" {
		t.Fatalf("after a's unwatch: %d git.changed, want the project's only", len(evs))
	}

	// b watched twice: one unwatch keeps it.
	unwatchB := &koewire.GitUnwatchParams{ProjectID: ptr(pid), RepoRoot: w.dir}
	if _, err := w.s.gitUnwatch(b, unwatchB); err != nil {
		t.Fatal(err)
	}
	if n := w.s.watches.Observers(); n != 1 || o.IsClosed() {
		t.Fatalf("%d observers (closed %v) with one watch left, want 1 open", n, o.IsClosed())
	}
	if _, err := w.s.gitUnwatch(b, unwatchB); err != nil {
		t.Fatal(err)
	}
	if n := w.s.watches.Observers(); n != 0 || !o.IsClosed() {
		t.Fatalf("%d observers (closed %v) with no watch left, want none", n, o.IsClosed())
	}
	// Without a watch it is no error, and the count does not go below 0.
	if _, err := w.s.gitUnwatch(b, unwatchB); err != nil {
		t.Fatalf("git.unwatch without a watch: %v", err)
	}
}

// One scope with two repo_roots that are the same repository (a link to
// it among the scope's children): one observer, and a git.changed for each
// repo_root, so a client viewing either refreshes. Each repo_root keeps its
// own count.
func TestWatchSameRepoTwoRoots(t *testing.T) {
	w := newWatchTest(t)
	ws := filepath.Join(t.TempDir(), "ws")
	a := newRepo(t, filepath.Join(ws, "a"))
	b := filepath.Join(ws, "b")
	if err := os.Symlink(a, b); err != nil {
		t.Fatal(err)
	}
	w.s.deps.Resolver = workspacetest.Resolver{Sessions: map[string]koewire.Session{sid: {ID: sid, FullPath: ws}}}
	c, _ := conn("c")
	w.watch(t, c, &koewire.GitWatchParams{SessionID: ptr(sid), RepoRoot: a})
	w.watch(t, c, &koewire.GitWatchParams{SessionID: ptr(sid), RepoRoot: b})
	if n := w.s.watches.Observers(); n != 1 {
		t.Fatalf("%d observers for one repository, want 1", n)
	}
	o := w.fs.Observer(t, canonical(a))
	f := filepath.Join(rootOf(o), "f.txt")

	w.change(t, o, f)
	got := map[string]bool{}
	for _, ev := range w.flush(t, o) {
		got[ev.Frame.(*koewire.GitChanged).RepoRoot] = true
	}
	if len(got) != 2 || !got[a] || !got[b] {
		t.Fatalf("git.changed for %v, want %s and %s", got, a, b)
	}

	if _, err := w.s.gitUnwatch(c, &koewire.GitUnwatchParams{SessionID: ptr(sid), RepoRoot: b}); err != nil {
		t.Fatal(err)
	}
	w.change(t, o, f)
	if evs := w.flush(t, o); len(evs) != 1 || evs[0].Frame.(*koewire.GitChanged).RepoRoot != a {
		t.Fatalf("after b's unwatch: %d git.changed, want one for %s", len(evs), a)
	}
	if _, err := w.s.gitUnwatch(c, &koewire.GitUnwatchParams{SessionID: ptr(sid), RepoRoot: a}); err != nil {
		t.Fatal(err)
	}
	if n := w.s.watches.Observers(); n != 0 {
		t.Fatalf("%d observers with no watch left, want 0", n)
	}
}

// A connection that closes without git.unwatch loses its watches; with
// none left, the observer stops. A scope that goes (its session removed)
// loses its watches too.
func TestWatchReleasedOnClose(t *testing.T) {
	w := newWatchTest(t)
	a, closeA := conn("a")
	b, closeB := conn("b")
	w.watch(t, a, nil)
	w.watch(t, b, nil)
	o := w.fs.Observer(t, canonical(w.dir))
	closeA()
	<-w.released
	if n := w.s.watches.Observers(); n != 1 {
		t.Fatalf("%d observers with b still watching, want 1", n)
	}
	w.change(t, o, filepath.Join(rootOf(o), "f.txt"))
	if n := len(w.flush(t, o)); n != 1 {
		t.Fatalf("%d git.changed for b after a closed, want 1", n)
	}

	closeB()
	<-w.released
	if n := w.s.watches.Observers(); n != 0 || !o.IsClosed() {
		t.Fatalf("%d observers (closed %v) with every connection closed, want none", n, o.IsClosed())
	}

	// A connection already closed when it watches keeps nothing.
	gone, closeGone := conn("gone")
	closeGone()
	if _, err := w.s.gitWatch(gone, &koewire.GitWatchParams{SessionID: ptr(sid), RepoRoot: w.dir}); err != nil {
		t.Fatal(err)
	}
	<-w.released
	if n := w.s.watches.Observers(); n != 0 {
		t.Fatalf("%d observers for a connection already closed, want 0", n)
	}

	// The session is removed: its watches go, the project's stay.
	c, _ := conn("c")
	w.watch(t, c, nil)
	w.watch(t, c, &koewire.GitWatchParams{ProjectID: ptr(pid), RepoRoot: w.dir})
	w.s.watches.ReleaseScope(workspace.Scope{SessionID: sid})
	if n := w.s.watches.Observers(); n != 1 {
		t.Fatalf("%d observers with the project's watch left, want 1", n)
	}
	w.s.watches.ReleaseScope(workspace.Scope{ProjectID: pid})
	if n := w.s.watches.Observers(); n != 0 {
		t.Fatalf("%d observers with no scope left, want 0", n)
	}

	// Closing the area stops everything.
	w.watch(t, c, nil)
	w.s.watches.Close()
	if n := w.s.watches.Observers(); n != 0 {
		t.Fatalf("%d observers after close", n)
	}
	if _, err := w.s.gitWatch(c, &koewire.GitWatchParams{SessionID: ptr(sid), RepoRoot: w.dir}); err == nil {
		t.Fatal("git.watch after close succeeded")
	}
}

// A session removed between git.watch's lookup of its scope and the count
// (its session.removed already handled, nothing to release yet) is not
// counted: the count would never go, and the observer would publish for a
// session that no longer exists.
func TestWatchScopeRemovedMeanwhile(t *testing.T) {
	w := newWatchTest(t)
	sc, err := w.s.scope(ptr(sid), nil)
	if err != nil {
		t.Fatal(err)
	}
	root, err := checkRepoRoot(sc, w.dir)
	if err != nil {
		t.Fatal(err)
	}
	// The removal: the Manager forgets the session, then follow handles
	// session.removed.
	delete(w.s.deps.Resolver.(workspacetest.Resolver).Sessions, sid)
	w.s.watches.ReleaseScope(workspace.Scope{SessionID: sid})

	c, cancel := conn("c")
	defer cancel()
	add := func(sc workspace.Scope) error {
		_, err := w.s.watches.Watch(c, sc, root, canonical(root), func() (watch.Target, error) {
			return watch.Target{Spec: repoPathsOf(canonical(root)).spec()}, nil
		})
		return err
	}
	err = add(sc)
	if !errors.Is(err, workspace.ErrUnknownSession) || rpc.Code(err) != koewire.RPCErrorCodeNotFound {
		t.Fatalf("watch of a removed session: %v, want not_found", err)
	}
	if n := w.s.watches.Observers(); n != 0 {
		t.Fatalf("%d observers for a removed session, want 0", n)
	}
	// The project is still there: its watch counts.
	psc, err := w.s.scope(nil, ptr(pid))
	if err != nil {
		t.Fatal(err)
	}
	if err := add(psc); err != nil {
		t.Fatalf("watch of the project: %v", err)
	}
	if n := w.s.watches.Observers(); n != 1 {
		t.Fatalf("%d observers for the project, want 1", n)
	}
}

// git.watch checks its scope and repo_root as the other methods.
func TestWatchChecksItsParams(t *testing.T) {
	w := newWatchTest(t)
	c, _ := conn("c")
	for _, p := range []*koewire.GitWatchParams{
		{RepoRoot: w.dir},
		{SessionID: ptr(sid), ProjectID: ptr(pid), RepoRoot: w.dir},
		{SessionID: ptr(sid), RepoRoot: filepath.Dir(w.dir)},
		{SessionID: ptr(sid), RepoRoot: "relative"},
	} {
		_, err := w.s.gitWatch(c, p)
		if rpc.Code(err) != koewire.RPCErrorCodeInvalidParams {
			t.Errorf("git.watch %+v: %v, want invalid_params", p, err)
		}
	}
	if _, err := w.s.gitWatch(c, &koewire.GitWatchParams{SessionID: ptr("cccccccc-3333-4333-8333-333333333333"), RepoRoot: w.dir}); rpc.Code(err) != koewire.RPCErrorCodeNotFound {
		t.Errorf("unknown session: %v, want not_found", err)
	}
	if n := w.s.watches.Observers(); n != 0 {
		t.Fatalf("%d observers after refused watches", n)
	}
}

// Which changed paths are relevant, path by path.
func TestRepoPathsFilter(t *testing.T) {
	// The sample paths are of this system (testutil.Path).
	P := testutil.Path
	p := repoPaths{root: P("/r"), gitDir: P("/r/.git"), common: P("/r/.git")}
	for path, want := range map[string]bool{
		"/r":                         true,
		"/r/f.txt":                   true,
		"/r/src/a.go":                true,
		"/r/.git":                    false, // the git folder itself
		"/r/.git/HEAD":               true,
		"/r/.git/index":              true,
		"/r/.git/MERGE_HEAD":         true,
		"/r/.git/packed-refs":        true,
		"/r/.git/info/exclude":       true,
		"/r/.git/refs/heads/main":    true,
		"/r/.git/index.lock":         false,
		"/r/.git/ORIG_HEAD":          false,
		"/r/.git/FETCH_HEAD":         false,
		"/r/.git/objects/ab/cd":      false,
		"/r/.git/logs/HEAD":          false,
		"/r/node_modules/x/index.js": false,
		"/r/a/build/out":             false,
		"/r/sub/.git/HEAD":           false,
		"/elsewhere/f":               false,
	} {
		if got := p.relevant(P(path)); got != want {
			t.Errorf("relevant(%s) = %v, want %v", path, got, want)
		}
	}
	for path, want := range map[string]bool{
		"/r/.git/objects":      true,
		"/r/.git/logs":         true,
		"/r/.git/refs":         false,
		"/r/.git/refs/heads":   false,
		"/r/.git/info":         false,
		"/r/node_modules":      true,
		"/r/src":               false,
		"/r/src/.venv":         true,
		"/r/.git/hooks":        true,
		"/r/.git/worktrees/wt": true,
	} {
		if got := p.skip(P(path)); got != want {
			t.Errorf("skip(%s) = %v, want %v", path, got, want)
		}
	}

	// A worktree: its git folder has HEAD and index; the shared refs are in
	// the common folder, whose own HEAD is the main tree's.
	wt := repoPaths{root: P("/wt"), gitDir: P("/r/.git/worktrees/wt"), common: P("/r/.git"), gitFile: true}
	for path, want := range map[string]bool{
		"/r/.git/worktrees/wt/HEAD":  true,
		"/r/.git/worktrees/wt/index": true,
		"/r/.git/refs/heads/feature": true,
		"/r/.git/packed-refs":        true,
		"/r/.git/HEAD":               false,
		"/r/.git/index":              false,
		"/r/.git/objects/ab/cd":      false,
		"/wt/.git":                   true, // the worktree's .git file
		"/wt/g.txt":                  true,
	} {
		if got := wt.relevant(P(path)); got != want {
			t.Errorf("worktree relevant(%s) = %v, want %v", path, got, want)
		}
	}
}

// A worktree (its .git is a file) is observed through its git folder, the
// shared one and its working tree, and not the main working tree: what a
// change in it writes, read from the disk, is a change to the watcher, and
// a file of the main working tree is not.
func TestWatchWorktree(t *testing.T) {
	w := newWatchTest(t)
	wt := filepath.Join(filepath.Dir(w.dir), "wt")
	gitRun(t, w.dir, "worktree", "add", "-q", "-b", "feature", wt)
	w.s.deps.Resolver = workspacetest.Resolver{Sessions: map[string]koewire.Session{sid: {ID: sid, FullPath: wt}}}
	c, _ := conn("c")
	w.watch(t, c, &koewire.GitWatchParams{SessionID: ptr(sid), RepoRoot: wt})
	o := w.fs.Observer(t, canonical(wt))
	p := repoPathsOf(canonical(wt))
	if !p.shared() || !slices.Equal(o.Spec.Roots, []string{p.gitDir, p.common, canonical(wt)}) || o.Spec.Essential != 2 {
		t.Fatalf("observed %v (essential %d), want the worktree's git folder, the shared one and %s", o.Spec.Roots, o.Spec.Essential, wt)
	}

	step := func(what, want string, do func()) {
		t.Helper()
		before := snapshot(t, w.dir, wt)
		do()
		rel := relevantOf(p, touched(before, snapshot(t, w.dir, wt)))
		switch {
		case want == "" && len(rel) != 0:
			t.Fatalf("%s: the watcher takes %v as a change, want none", what, rel)
		case want != "" && !slices.Contains(rel, want):
			t.Fatalf("%s: the watcher takes %v as a change, want %s among them", what, rel, want)
		}
	}
	step("a file of the worktree", filepath.Join(canonical(wt), "g.txt"), func() { write(t, filepath.Join(wt, "g.txt"), "g\n") })
	step("add in the worktree", filepath.Join(p.gitDir, "index"), func() { gitRun(t, wt, "add", "g.txt") })
	step("commit in the worktree", filepath.Join(p.common, "refs", "heads", "feature"), func() { gitRun(t, wt, "commit", "-q", "-m", "in the worktree") })
	step("a branch in the main repository", filepath.Join(p.common, "refs", "heads", "other"), func() { gitRun(t, w.dir, "branch", "other") })
	step("a file of the main working tree", "", func() { write(t, filepath.Join(w.dir, "main-only.txt"), "x\n") })
}

// The repository removed (and cloned again): its removal is a change, and
// the observer goes on. Watching the folder for its return is fswatch's
// (TestSystemBackendRootReplaced, TestTreeRootReplaced).
func TestWatchRepoRemoved(t *testing.T) {
	w := newWatchTest(t)
	c, _ := conn("c")
	w.watch(t, c, nil)
	o := w.fs.Observer(t, canonical(w.dir))
	w.change(t, o, rootOf(o))
	if n := len(w.flush(t, o)); n != 1 {
		t.Fatalf("%d git.changed for the repository's removal, want 1", n)
	}
	w.change(t, o, filepath.Join(rootOf(o), "f.txt"))
	if n := len(w.flush(t, o)); n != 1 {
		t.Fatalf("%d git.changed after the removal, want 1", n)
	}
}

// git.watch answers without waiting for the observer to register (a large
// tree registers in the background), and the watcher never runs git: not
// to watch, nor to publish.
func TestWatchRunsNoGitAndDoesNotWait(t *testing.T) {
	w := newWatchTest(t)
	w.fs.Unready = true
	before := w.s.git.Started()
	c, _ := conn("c")
	w.watch(t, c, nil)
	o := w.fs.Observer(t, canonical(w.dir))
	select {
	case <-o.Ready():
		t.Fatal("the fake observer registered")
	default:
	}
	w.change(t, o, filepath.Join(rootOf(o), "f.txt"))
	if n := len(w.flush(t, o)); n != 1 {
		t.Fatalf("%d git.changed, want 1", n)
	}
	if n := w.s.git.Started() - before; n != 0 {
		t.Fatalf("the watcher started %d git, want 0", n)
	}
}

// newSystemTest is the area over a repository with the system's file
// watcher and clock.
func newSystemTest(t *testing.T) (*service, *fakeBus, string) {
	t.Helper()
	hermetic(t)
	dir := newRepo(t, filepath.Join(t.TempDir(), "repo"))
	bus := newFakeBus()
	s := newService(Deps{Events: bus, Resolver: workspacetest.Resolver{
		Sessions: map[string]koewire.Session{sid: {ID: sid, FullPath: dir, ProjectID: ptr(pid)}},
		Projects: map[string]koewire.Project{pid: {ID: pid, Name: "p", RootDirectory: &dir}},
	}}, watch.Options{})
	t.Cleanup(s.watches.Close)
	return s, bus, dir
}

// The whole path through the system's backend (FSEvents on macOS, inotify
// on Linux): a file written is a git.changed. How long it takes is the
// system's, not checked here: the waits only stop a test that would hang.
func TestWatchSystemBackend(t *testing.T) {
	s, bus, dir := newSystemTest(t)
	c, _ := conn("c")
	if _, err := s.gitWatch(c, &koewire.GitWatchParams{SessionID: ptr(sid), RepoRoot: dir}); err != nil {
		t.Fatal(err)
	}
	sc, err := s.scope(ptr(sid), nil)
	if err != nil {
		t.Fatal(err)
	}
	o, err := s.watches.Watch(c, sc, dir, canonical(dir), nil) // the observer it has
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-o.Ready():
	case <-time.After(20 * time.Second):
		t.Fatal("the observer did not register")
	}
	write(t, filepath.Join(dir, "f.txt"), "changed\n")
	select {
	case ev := <-bus.events:
		if gc, ok := ev.Frame.(*koewire.GitChanged); !ok || gc.RepoRoot != dir {
			t.Fatalf("published %T %+v, want git.changed for %s", ev.Frame, ev.Frame, dir)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no git.changed through the system's backend")
	}
}

// countingBus is the engine's bus that counts its subscriptions.
type countingBus struct {
	session.Bus
	mu   sync.Mutex
	subs int
}

func (b *countingBus) Subscribe(opts session.SubscribeOptions) *session.Subscription {
	b.mu.Lock()
	b.subs++
	b.mu.Unlock()
	return b.Bus.Subscribe(opts)
}

func (b *countingBus) subscriptions() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.subs
}

// Registering the area starts nothing: the bus is subscribed only by
// FollowRemovals, so an engine whose start fails after the area was built
// leaves no follow of the bus behind. A removal published once it follows
// drops the watches of the scope; Close ends the follow.
func TestRegisterFollowsTheBusOnlyWhenStarted(t *testing.T) {
	hermetic(t)
	dir := newRepo(t, filepath.Join(t.TempDir(), "repo"))
	bus := &countingBus{}
	area := Register(rpc.NewRegistry(nil), Deps{Events: bus, Resolver: workspacetest.Resolver{
		Sessions: map[string]koewire.Session{sid: {ID: sid, FullPath: dir, ProjectID: ptr(pid)}},
		Projects: map[string]koewire.Project{pid: {ID: pid, Name: "p", RootDirectory: &dir}},
	}})
	if n := bus.subscriptions(); n != 0 {
		t.Fatalf("Register subscribed %d times to the bus, want none before FollowRemovals", n)
	}
	area.FollowRemovals()
	if n := bus.subscriptions(); n != 1 {
		t.Fatalf("FollowRemovals subscribed %d times, want once", n)
	}
	c, cancel := conn("a")
	defer cancel()
	if _, err := area.s.gitWatch(c, &koewire.GitWatchParams{SessionID: ptr(sid), RepoRoot: dir}); err != nil {
		t.Fatalf("git.watch: %v", err)
	}
	bus.Publish(session.Event{Topic: session.Topic{Kind: session.TopicEngine}, Frame: &koewire.SessionRemoved{SessionID: sid}})
	deadline := time.Now().Add(5 * time.Second)
	for area.Observers() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the removed session's watch was not dropped")
		}
		time.Sleep(10 * time.Millisecond)
	}
	area.Close()
}
