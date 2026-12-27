// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package files

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/fswatch"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/watchtest"
	"koecode.ai/engine/internal/watch"
	"koecode.ai/engine/internal/wire/koewire"
)

// watchConn is a connection that keeps what it is sent.
type watchConn struct {
	ctx    context.Context
	cancel context.CancelFunc
	id     string
	sent   chan koewire.Message
}

func newWatchConn(t *testing.T, id string) *watchConn {
	c := &watchConn{id: id, sent: make(chan koewire.Message, 64)}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	t.Cleanup(c.cancel)
	return c
}

func (c *watchConn) Send(_ context.Context, m koewire.Message) error { c.sent <- m; return nil }
func (c *watchConn) Close()                                          { c.cancel() }
func (c *watchConn) Context() context.Context                        { return c.ctx }

func (c *watchConn) call() rpc.Call {
	return rpc.Call{Ctx: c.ctx, Conn: c, Principal: &rpc.Principal{Role: rpc.RoleDevice, ClientID: c.id}, ResultBudget: koewireBudget}
}

// changed waits for the files.changed of path. The wait only stops a test
// that would hang: how long the system takes is not checked.
func (c *watchConn) changed(t *testing.T, path string) {
	t.Helper()
	select {
	case m := <-c.sent:
		ev, ok := m.(*koewire.FilesChanged)
		if !ok || ev.Path != path || ev.Ended != nil || ev.SessionID == nil || *ev.SessionID != sid || ev.ProjectID != nil {
			t.Fatalf("sent %T %+v, want files.changed of %s", m, m, path)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("no files.changed of %s", path)
	}
}

func (f openedTest) watchFile(t *testing.T, c *watchConn, path string) {
	t.Helper()
	if _, err := f.watch(c.call(), &koewire.FilesWatchParams{SessionID: ptr(sid), Path: path}); err != nil {
		t.Fatalf("files.watch %s: %v", path, err)
	}
}

func replace(t *testing.T, path, text string) {
	t.Helper()
	tmp := filepath.Join(filepath.Dir(path), ".tmp-save")
	write(t, tmp, text)
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

// fakeWatches gives f a file watcher and a clock moved by hand.
func (f *openedTest) fakeWatches(t *testing.T) (*watchtest.FS, *watchtest.Clock) {
	fs, clock := &watchtest.FS{}, watchtest.NewClock()
	f.service = newService(f.deps, watch.Options{Clock: clock, NewFS: func() watch.FileWatcher { return fs }})
	t.Cleanup(f.watches.Close)
	return fs, clock
}

// change is a burst of one change of path, told.
func change(t *testing.T, o *watchtest.Observer, clock *watchtest.Clock, path string) {
	t.Helper()
	o.Send(t, path)
	<-clock.Resets
	clock.Advance(watch.QuietDelay)
}

// markedFS is the system's file watcher with marks: files of the watched
// one's folder, observed with it. A mark written after a change comes after it
// in the same observer, so what came before the mark is all there was.
type markedFS struct {
	w     *fswatch.Watcher
	marks []string
	// changes counts what goes on to the loop under test, and marked is
	// what each mark's event says.
	changes atomic.Int64
	marked  chan string
}

func (f *markedFS) Close() { f.w.Close() }

func (f *markedFS) Watch(spec fswatch.Spec) (watch.Observer, error) {
	marks := slices.Clone(f.marks)
	spec.Files = slices.Concat(marks, spec.Files)
	w, err := f.w.Watch(spec)
	if err != nil {
		return nil, err
	}
	o := &markedObserver{Watch: w, events: make(chan fswatch.Event)}
	go func() {
		defer close(o.events)
		for ev := range w.Events() {
			if slices.Contains(marks, ev.Path) {
				f.marked <- ev.Path
				continue
			}
			f.changes.Add(1)
			o.events <- ev
		}
	}()
	return o, nil
}

type markedObserver struct {
	*fswatch.Watch
	events chan fswatch.Event
}

func (o *markedObserver) Events() <-chan fswatch.Event { return o.events }

// mark writes the next mark and waits for it: it is how many changes came
// since the last one. The wait only stops a test that would hang.
func (f *markedFS) mark(t *testing.T) int {
	t.Helper()
	next := f.marks[0]
	f.marks = f.marks[1:]
	write(t, next, "mark")
	for {
		select {
		case m := <-f.marked:
			if m == next {
				return int(f.changes.Swap(0))
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the mark never came")
		}
	}
}

// A watched file of a folder with no repository, and one outside it that
// the agent opened, are told when they are written, replaced by a rename,
// removed and made again, through the system's own watcher: each time by a
// change of that step.
func TestWatchTellsEveryChange(t *testing.T) {
	for _, where := range []string{"inside", "opened"} {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			f := newOpenedTest(t)
			path := filepath.Join(f.root, "in.md")
			if where == "opened" {
				path = f.open(t, f.doc)
			}
			fs, clock := &markedFS{w: fswatch.New(fswatch.Options{}), marked: make(chan string, 64)}, watchtest.NewClock()
			for i := range 6 {
				fs.marks = append(fs.marks, filepath.Join(filepath.Dir(path), "mark-"+strconv.Itoa(i)))
			}
			f.service = newService(f.deps, watch.Options{Clock: clock, NewFS: func() watch.FileWatcher { return fs }})
			t.Cleanup(f.watches.Close)
			c := newWatchConn(t, "c")
			f.watchFile(t, c, path)
			// tell ends the burst of what came until the mark, and is
			// whether there was any.
			tell := func() bool {
				n := fs.mark(t)
				for range n {
					<-clock.Resets
				}
				if n == 0 {
					return false
				}
				clock.Advance(watch.QuietDelay)
				c.changed(t, path)
				return true
			}
			tell() // the system may still report the file just made
			for _, step := range []struct {
				name string
				do   func()
			}{
				{"written in place", func() { write(t, path, "one") }},
				{"replaced", func() { replace(t, path, "two") }},
				{"replaced again", func() { replace(t, path, "three") }},
				{"removed", func() { remove(t, path) }},
				{"made again", func() { write(t, path, "four") }},
			} {
				step.do()
				if !tell() {
					t.Fatalf("%s: no change came", step.name)
				}
			}
			if got := f.text(t, path); got != "four" {
				t.Fatalf("read %q", got)
			}
		})
	}
}

func remove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

// files.watch reaches what files.read reaches and no more: no path outside,
// no link that leads there, no neighbour of an opened file, no other scope;
// and it refuses a folder. Nothing is observed for a refused path.
func TestWatchReachesWhatReadReaches(t *testing.T) {
	f := newOpenedTest(t)
	f.fakeWatches(t)
	f.open(t, f.doc)
	symlink(t, f.neighbour, filepath.Join(f.root, "link.md"))
	symlink(t, f.out, filepath.Join(f.root, "linked"))
	c := newWatchConn(t, "c")
	for _, tc := range []struct {
		session, project *string
		path             string
	}{
		{ptr(sid), nil, f.neighbour},
		{ptr(sid), nil, f.out},
		{ptr(sid), nil, filepath.Join(f.root, "link.md")},
		{ptr(sid), nil, filepath.Join(f.root, "linked", "neighbour.md")},
		{ptr(sid), nil, filepath.Join(f.root, "..", "out", "neighbour.md")},
		{ptr(sid), nil, "in.md"},
		{ptr(otherSid), nil, f.doc},
		{nil, ptr(pid), f.doc},
	} {
		_, err := f.watch(c.call(), &koewire.FilesWatchParams{SessionID: tc.session, ProjectID: tc.project, Path: tc.path})
		wantPathErr(t, "watch", tc.path, err)
	}
	for _, path := range []string{f.root, filepath.Join(f.root, "none", "x.md")} {
		_, err := f.watch(c.call(), &koewire.FilesWatchParams{SessionID: ptr(sid), Path: path})
		wantCode(t, err, ErrNotFound, koewire.RPCErrorCodeNotFound)
	}
	if n := f.watches.Observers(); n != 0 {
		t.Fatalf("%d observers after refused watches", n)
	}
}

// Only the connections that watch the file are told; an unwatch, the close
// of the connection and the removal of the session end it.
func TestWatchTellsItsConnections(t *testing.T) { synctest.Test(t, watchTellsItsConnections) }

func watchTellsItsConnections(t *testing.T) {
	f := newOpenedTest(t)
	fs, clock := f.fakeWatches(t)
	in, other := filepath.Join(f.root, "in.md"), filepath.Join(f.root, "other.md")
	write(t, other, "other")
	a, b, c := newWatchConn(t, "a"), newWatchConn(t, "b"), newWatchConn(t, "c")
	f.watchFile(t, a, in)
	f.watchFile(t, b, in)
	f.watchFile(t, c, other)
	o := fs.Observer(t, in)
	change(t, o, clock, in)
	a.changed(t, in)
	b.changed(t, in)

	if _, err := f.unwatch(a.call(), &koewire.FilesUnwatchParams{SessionID: ptr(sid), Path: in}); err != nil {
		t.Fatal(err)
	}
	change(t, o, clock, in)
	b.changed(t, in)

	b.Close()
	synctest.Wait()
	if !o.IsClosed() {
		t.Fatal("the observer was not closed")
	}
	if n := f.watches.Observers(); n != 1 {
		t.Fatalf("%d observers, want the other file's", n)
	}
	f.watches.ReleaseScope(workspace.Scope{SessionID: sid})
	if n := f.watches.Observers(); n != 0 {
		t.Fatalf("%d observers for a removed session", n)
	}
	time.Sleep(time.Hour) // of the bubble: whatever was still to be sent has been
	synctest.Wait()
	for _, conn := range []*watchConn{a, b, c} {
		if len(conn.sent) != 0 {
			t.Fatalf("%s was told %+v", conn.id, <-conn.sent)
		}
	}
}

func waitClosed(t *testing.T, o *watchtest.Observer) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !o.IsClosed(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the observer was not closed")
		}
	}
}

// A connection has maxWatches; the next is unavailable until one goes, and
// another connection has its own.
func TestWatchLimit(t *testing.T) {
	f := newOpenedTest(t)
	f.fakeWatches(t)
	in := filepath.Join(f.root, "in.md")
	a := newWatchConn(t, "a")
	for range maxWatches {
		f.watchFile(t, a, in)
	}
	_, err := f.watch(a.call(), &koewire.FilesWatchParams{SessionID: ptr(sid), Path: in})
	wantCode(t, err, watch.ErrTooMany, koewire.RPCErrorCodeUnavailable)
	f.watchFile(t, newWatchConn(t, "b"), in)
	if _, err := f.unwatch(a.call(), &koewire.FilesUnwatchParams{SessionID: ptr(sid), Path: in}); err != nil {
		t.Fatal(err)
	}
	f.watchFile(t, a, in)
}

// A link inside the folder: its target is watched too, the new one when it
// is pointed elsewhere inside, and nothing once it leads outside. The
// client is told that last change, and no more.
func TestWatchFollowsLinksOnlyInside(t *testing.T) {
	f := newOpenedTest(t)
	fs, clock := f.fakeWatches(t)
	in, second, link := filepath.Join(f.root, "in.md"), filepath.Join(f.root, "second.md"), filepath.Join(f.root, "link.md")
	write(t, second, "second")
	symlink(t, in, link)
	point := func(to string) {
		t.Helper()
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		symlink(t, to, link)
	}
	c := newWatchConn(t, "c")
	f.watchFile(t, c, link)
	first := fs.Observer(t, in)
	change(t, first, clock, in)
	c.changed(t, link)

	point(second)
	change(t, first, clock, link)
	c.changed(t, link)
	next := fs.Observer(t, second)
	if !first.IsClosed() || next.IsClosed() {
		t.Fatal("the link's new target did not take the place of the old one")
	}
	change(t, next, clock, second)
	c.changed(t, link)

	point(f.neighbour)
	change(t, next, clock, link)
	select {
	case m := <-c.sent:
		if ev, ok := m.(*koewire.FilesChanged); !ok || ev.Path != link || ev.Ended == nil || !*ev.Ended {
			t.Fatalf("sent %T %+v, want the last files.changed of %s", m, m, link)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the end was not told")
	}
	waitClosed(t, next)
	if n := f.watches.Observers(); n != 0 {
		t.Fatalf("%d observers of a link that leads outside", n)
	}
	// Its release has nothing left to do.
	if _, err := f.unwatch(c.call(), &koewire.FilesUnwatchParams{SessionID: ptr(sid), Path: link}); err != nil {
		t.Fatal(err)
	}
}

// The links on the way are followed one by one, files or folders, and each is
// watched: pointing any of them elsewhere is told, and so is what they lead to
// when it goes and comes back, or was not there yet.
func TestWatchFollowsEveryLink(t *testing.T) {
	for _, abs := range []bool{false, true} {
		t.Run(map[bool]string{false: "relative", true: "absolute"}[abs], func(t *testing.T) {
			f := newOpenedTest(t)
			fs, clock := f.fakeWatches(t)
			at := func(names ...string) string { return filepath.Join(append([]string{f.root}, names...)...) }
			to := func(name string) string {
				if abs {
					return at(name)
				}
				return name
			}
			point := func(link, name string) {
				t.Helper()
				if err := os.Remove(link); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
				symlink(t, to(name), link)
			}
			watched := func(last string, want ...string) *watchtest.Observer {
				t.Helper()
				o := fs.Observer(t, last)
				if o.IsClosed() || !slices.Equal(o.Spec.Files, want) {
					t.Fatalf("closed %v, watching %v, want %v", o.IsClosed(), o.Spec.Files, want)
				}
				return o
			}
			for _, dir := range []string{"one", "two"} {
				if err := os.Mkdir(at(dir), 0o755); err != nil {
					t.Fatal(err)
				}
				write(t, at(dir, "x.md"), dir)
			}
			point(at("mid.md"), "in.md")
			point(at("link.md"), "mid.md")
			point(at("dir"), "one")
			point(at("top"), "dir")
			c := newWatchConn(t, "c")

			f.watchFile(t, c, at("link.md"))
			o := watched(at("in.md"), at("link.md"), at("mid.md"), at("in.md"))
			write(t, at("second.md"), "second")
			point(at("mid.md"), "second.md")
			change(t, o, clock, at("mid.md"))
			c.changed(t, at("link.md"))
			o = watched(at("second.md"), at("link.md"), at("mid.md"), at("second.md"))
			remove(t, at("second.md"))
			change(t, o, clock, at("second.md"))
			c.changed(t, at("link.md"))
			watched(at("second.md"), at("link.md"), at("mid.md"), at("second.md"))

			f.watchFile(t, c, at("top", "x.md"))
			o = watched(at("one", "x.md"), at("top"), at("dir"), at("one", "x.md"))
			point(at("dir"), "two")
			change(t, o, clock, at("dir"))
			c.changed(t, at("top", "x.md"))
			o = watched(at("two", "x.md"), at("top"), at("dir"), at("two", "x.md"))
			if err := os.RemoveAll(at("two")); err != nil {
				t.Fatal(err)
			}
			change(t, o, clock, at("two", "x.md"))
			c.changed(t, at("top", "x.md"))
			watched(at("two", "x.md"), at("top"), at("dir"), at("two", "x.md"))

			// A folder behind the links for a while.
			if err := os.Mkdir(at("two"), 0o755); err != nil {
				t.Fatal(err)
			}
			point(at("link.md"), "dir")
			change(t, fs.Observer(t, at("second.md")), clock, at("link.md"))
			c.changed(t, at("link.md"))
			o = watched(at("two"), at("link.md"), at("dir"), at("two"))
			point(at("dir"), "in.md")
			change(t, o, clock, at("dir"))
			c.changed(t, at("link.md"))
			watched(at("in.md"), at("link.md"), at("dir"), at("in.md"))

			point(at("hanging.md"), "later.md")
			f.watchFile(t, c, at("hanging.md"))
			watched(at("later.md"), at("hanging.md"), at("later.md"))

			// One that hangs outside is out of reach, as one that leads there.
			symlink(t, filepath.Join(f.out, "none.md"), at("away.md"))
			symlink(t, filepath.Join("..", filepath.Base(f.out), "none.md"), at("away-too.md"))
			for _, name := range []string{"away.md", "away-too.md"} {
				_, err := f.watch(c.call(), &koewire.FilesWatchParams{SessionID: ptr(sid), Path: at(name)})
				wantPathErr(t, "watch", name, err)
			}
			symlink(t, "round.md", at("round.md"))
			if _, err := f.watch(c.call(), &koewire.FilesWatchParams{SessionID: ptr(sid), Path: at("round.md")}); err == nil {
				t.Fatal("a link to itself is watched")
			}
		})
	}
}

// The same with the system's own watcher: what a link leads to is gone for
// longer than a burst, and comes back.
func TestWatchLinkTargetComesBack(t *testing.T) {
	f := newOpenedTest(t)
	t.Cleanup(f.watches.Close)
	in, link := filepath.Join(f.root, "in.md"), filepath.Join(f.root, "link.md")
	symlink(t, "in.md", link)
	c := newWatchConn(t, "c")
	f.watchFile(t, c, link)
	remove(t, in)
	c.changed(t, link)
	for len(c.sent) > 0 {
		<-c.sent
	}
	write(t, in, "back")
	c.changed(t, link)
	if got := f.text(t, link); got != "back" {
		t.Fatalf("read %q", got)
	}
}
