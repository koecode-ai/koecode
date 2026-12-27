// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package git

// The watcher's tests run it on a file watcher and a clock the test drives
// by hand (watchtest): what is checked is the watcher's own work (what is
// relevant, the grouping, the counts, one git.changed per scope and
// repo_root). The system's backend is fswatch's (its tests), and one test
// here goes through it end to end (TestWatchSystemBackend).

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/watchtest"
	"koecode.ai/engine/internal/testutil/workspacetest"
	"koecode.ai/engine/internal/watch"
	"koecode.ai/engine/internal/wire/koewire"
)

// fakeBus collects what the area publishes; nothing reaches its
// subscription (the removals are tested with the engine's bus in
// internal/server).
type fakeBus struct {
	session.Bus
	events chan session.Event
}

func newFakeBus() *fakeBus { return &fakeBus{events: make(chan session.Event, 4096)} }

func (b *fakeBus) Publish(ev session.Event) { b.events <- ev }

// rootOf is the working tree; gitDirOf the repository's git folder.
func rootOf(o *watchtest.Observer) string   { return o.Spec.Roots[len(o.Spec.Roots)-1] }
func gitDirOf(o *watchtest.Observer) string { return o.Spec.Roots[0] }

// watchTest is the area over a repository, on a fake file watcher and a
// fake clock.
type watchTest struct {
	s     *service
	bus   *fakeBus
	clock *watchtest.Clock
	fs    *watchtest.FS
	dir   string // the session's folder and the repository
	start time.Time
	// released gets one value each time a connection's release ran (it
	// closed).
	released chan struct{}
}

func newWatchTest(t *testing.T) *watchTest {
	t.Helper()
	hermetic(t)
	dir := newRepo(t, filepath.Join(t.TempDir(), "repo"))
	bus := newFakeBus()
	w := &watchTest{bus: bus, clock: watchtest.NewClock(), fs: &watchtest.FS{}, dir: dir, released: make(chan struct{}, 16)}
	w.start = w.clock.Now()
	w.s = newService(Deps{Events: bus, Resolver: workspacetest.Resolver{
		Sessions: map[string]koewire.Session{sid: {ID: sid, FullPath: dir, ProjectID: ptr(pid)}},
		Projects: map[string]koewire.Project{pid: {ID: pid, Name: "p", RootDirectory: &dir}},
	}}, watch.Options{
		Clock: w.clock,
		NewFS: func() watch.FileWatcher { return w.fs },
		AfterFunc: func(ctx context.Context, f func()) func() bool {
			return context.AfterFunc(ctx, func() {
				f()
				w.released <- struct{}{}
			})
		},
	})
	t.Cleanup(w.s.watches.Close)
	return w
}

// conn is a connection: its call and the cancel that closes it.
func conn(id string) (rpc.Call, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	return rpc.Call{Ctx: ctx, Principal: &rpc.Principal{Role: rpc.RoleDevice, ClientID: id}}, cancel
}

// watch is git.watch of the session's repository on c (params nil).
func (w *watchTest) watch(t *testing.T, c rpc.Call, params *koewire.GitWatchParams) {
	t.Helper()
	if params == nil {
		params = &koewire.GitWatchParams{SessionID: ptr(sid), RepoRoot: w.dir}
	}
	if _, err := w.s.gitWatch(c, params); err != nil {
		t.Fatalf("git.watch: %v", err)
	}
}

// change hands o's loop a relevant change and waits until it took it.
func (w *watchTest) change(t *testing.T, o *watchtest.Observer, path string) {
	t.Helper()
	o.Send(t, path)
	<-w.clock.Resets
}

// sync returns once o's loop is done with everything handed to it (and
// with publishing): it hands it a change it ignores.
func (w *watchTest) sync(t *testing.T, o *watchtest.Observer) {
	t.Helper()
	o.Send(t, filepath.Join(gitDirOf(o), "objects", "sync"))
}

// flush lets QuietDelay pass and returns what o's loop published.
func (w *watchTest) flush(t *testing.T, o *watchtest.Observer) []session.Event {
	t.Helper()
	w.clock.Advance(watch.QuietDelay)
	w.sync(t, o)
	var got []session.Event
	for {
		select {
		case ev := <-w.bus.events:
			if _, ok := ev.Frame.(*koewire.GitChanged); !ok {
				t.Fatalf("published %T", ev.Frame)
			}
			got = append(got, ev)
		default:
			return got
		}
	}
}

// none checks that o's loop took no relevant change from what it was
// handed, and published nothing.
func (w *watchTest) none(t *testing.T, o *watchtest.Observer, what string) {
	t.Helper()
	w.sync(t, o)
	if w.clock.Armed() {
		t.Fatalf("%s: taken as a change", what)
	}
	select {
	case ev := <-w.bus.events:
		t.Fatalf("%s: published %T %+v", what, ev.Frame, ev.Frame)
	default:
	}
}

// scopeOf is the scope of a git.changed: "session" or "project".
func scopeOf(gc *koewire.GitChanged) string {
	switch {
	case gc.SessionID != nil && *gc.SessionID == sid && gc.ProjectID == nil:
		return "session"
	case gc.ProjectID != nil && *gc.ProjectID == pid && gc.SessionID == nil:
		return "project"
	}
	return "?"
}
