// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package git

// The grouping of changes into git.changed, on the clock the test moves:
// how long the machine takes to write a burst does not change what is
// checked.

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/watchtest"
	"koecode.ai/engine/internal/watch"
)

// groupTest is a watched repository and its observer.
func groupTest(t *testing.T) (*watchTest, *watchtest.Observer) {
	t.Helper()
	w := newWatchTest(t)
	c, _ := conn("c1")
	w.watch(t, c, nil)
	return w, w.fs.Observer(t, canonical(w.dir))
}

// published is when the git.changed published so far were, from the
// test's start (one scope: one git.changed a burst).
func (w *watchTest) published(t *testing.T, o *watchtest.Observer) []time.Duration {
	t.Helper()
	w.sync(t, o)
	var at []time.Duration
	for {
		select {
		case ev := <-w.bus.events:
			at = append(at, ev.Time.Sub(w.start))
		default:
			return at
		}
	}
}

// A burst of 500 files, one a millisecond, is one git.changed, published
// QuietDelay after the last file.
func TestBurstIsOneChange(t *testing.T) {
	w, o := groupTest(t)
	for i := range 500 {
		w.change(t, o, filepath.Join(rootOf(o), "burst", fmt.Sprintf("f%03d.txt", i)))
		w.clock.Advance(time.Millisecond)
		if at := w.published(t, o); len(at) != 0 {
			t.Fatalf("published at %v, during the burst (file %d)", at, i)
		}
	}
	// The last file came at 499 ms; 1 ms has passed since.
	w.clock.Advance(watch.QuietDelay - 2*time.Millisecond)
	if at := w.published(t, o); len(at) != 0 {
		t.Fatalf("published at %v, before QuietDelay after the last file", at)
	}
	w.clock.Advance(time.Millisecond)
	want := 499*time.Millisecond + watch.QuietDelay
	if at := w.published(t, o); len(at) != 1 || at[0] != want {
		t.Fatalf("published at %v, want once at %v", at, want)
	}
	w.clock.Advance(time.Hour)
	if at := w.published(t, o); len(at) != 0 {
		t.Fatalf("published again at %v for the same burst", at)
	}
}

// A burst that never pauses for QuietDelay is published every MaxDelay
// from its first change, and once more after its last: a file every
// 200 ms from 0 to 2.4 s is three git.changed, at 1 s, 2 s and 2.65 s.
func TestLongBurstIsPublishedEveryMaxDelay(t *testing.T) {
	w, o := groupTest(t)
	var at []time.Duration
	f := filepath.Join(rootOf(o), "f.txt")
	for i := 0; i <= 12; i++ {
		w.change(t, o, f)
		w.clock.Advance(200 * time.Millisecond)
		at = append(at, w.published(t, o)...)
	}
	for w.clock.Armed() {
		w.clock.Advance(50 * time.Millisecond)
		at = append(at, w.published(t, o)...)
	}
	want := []time.Duration{watch.MaxDelay, 2 * watch.MaxDelay, 2400*time.Millisecond + watch.QuietDelay}
	if fmt.Sprint(at) != fmt.Sprint(want) {
		t.Fatalf("published at %v, want %v", at, want)
	}
}
