// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package fswatch

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// waitTimeout bounds every wait for an event or for Ready.
const waitTimeout = 5 * time.Second

// quiet is how long a test waits to be sure that no event comes.
const quiet = 400 * time.Millisecond

func mkdirs(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func writeFile(t *testing.T, p, data string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func waitReady(t *testing.T, wt *Watch) {
	t.Helper()
	select {
	case <-wt.Ready():
	case <-time.After(waitTimeout):
		t.Fatal("watch not ready")
	}
}

// waitEvent waits for an event that match accepts, discarding the rest.
func waitEvent(t *testing.T, wt *Watch, match func(Event) bool) Event {
	t.Helper()
	deadline := time.After(waitTimeout)
	for {
		select {
		case ev, ok := <-wt.Events():
			if !ok {
				t.Fatal("events closed")
			}
			if match(ev) {
				return ev
			}
		case <-deadline:
			t.Fatal("no matching event")
		}
	}
}

// noEvent fails when an event that match accepts comes within quiet.
func noEvent(t *testing.T, wt *Watch, match func(Event) bool) {
	t.Helper()
	deadline := time.After(quiet)
	for {
		select {
		case ev, ok := <-wt.Events():
			if !ok {
				return
			}
			if match(ev) {
				t.Fatalf("unexpected event %+v", ev)
			}
		case <-deadline:
			return
		}
	}
}

func drain(wt *Watch) {
	for {
		select {
		case <-wt.Events():
		default:
			return
		}
	}
}

func pathIs(p string) func(Event) bool { return func(ev Event) bool { return ev.Path == p } }

func inside(base string) func(Event) bool {
	return func(ev Event) bool { _, ok := under(ev.Path, base); return ok }
}

// skipNamed skips any path with a component in names.
func skipNamed(names ...string) func(string) bool {
	return func(p string) bool {
		for _, c := range strings.Split(p, string(filepath.Separator)) {
			for _, n := range names {
				if c == n {
					return true
				}
			}
		}
		return false
	}
}

// warnings counts the Warn records whose message contains a text.
type warnings struct {
	mu   sync.Mutex
	msgs []string
}

func (w *warnings) Enabled(context.Context, slog.Level) bool { return true }
func (w *warnings) Handle(_ context.Context, r slog.Record) error {
	if r.Level >= slog.LevelWarn {
		w.mu.Lock()
		w.msgs = append(w.msgs, r.Message)
		w.mu.Unlock()
	}
	return nil
}
func (w *warnings) WithAttrs([]slog.Attr) slog.Handler { return w }
func (w *warnings) WithGroup(string) slog.Handler      { return w }

func (w *warnings) count(text string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, m := range w.msgs {
		if strings.Contains(m, text) {
			n++
		}
	}
	return n
}

func TestWatchNeedsRoots(t *testing.T) {
	w := New(Options{})
	defer w.Close()
	if _, err := w.Watch(Spec{}); err == nil {
		t.Fatal("a Watch without roots must fail")
	}
}

func TestWatchAfterClose(t *testing.T) {
	w := New(Options{})
	w.Close()
	if _, err := w.Watch(Spec{Roots: []string{t.TempDir()}}); err != ErrClosed {
		t.Fatalf("err = %v, want ErrClosed", err)
	}
}

// TestCloseClosesEvents: Close ends Events, and Watcher.Close every Watch.
func TestCloseClosesEvents(t *testing.T) {
	w := New(Options{})
	a, err := w.Watch(Spec{Roots: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := w.Watch(Spec{Roots: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, a)
	a.Close()
	a.Close()
	waitClosed(t, a)
	w.Close()
	waitClosed(t, b)
}

// waitClosed drains what was queued before Close and fails unless Events
// ends closed.
func waitClosed(t *testing.T, wt *Watch) {
	t.Helper()
	deadline := time.After(waitTimeout)
	for {
		select {
		case _, ok := <-wt.Events():
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("events of a closed watch must be closed")
		}
	}
}

func TestUnder(t *testing.T) {
	cases := []struct {
		p, base, rest string
		ok            bool
	}{
		{"/a/b", "/a/b", "", true},
		{"/a/b/c", "/a/b", "/c", true},
		{"/a/bc", "/a/b", "", false},
		{"/a", "/a/b", "", false},
		{"/a", "/", "/a", true},
	}
	for _, c := range cases {
		c.p, c.base, c.rest = filepath.FromSlash(c.p), filepath.FromSlash(c.base), filepath.FromSlash(c.rest)
		rest, ok := under(c.p, c.base)
		if ok != c.ok || rest != c.rest {
			t.Errorf("under(%q, %q) = %q, %v; want %q, %v", c.p, c.base, rest, ok, c.rest, c.ok)
		}
	}
}
