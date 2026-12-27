// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package watch_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/fswatch"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/watchtest"
	"koecode.ai/engine/internal/watch"
)

// The end of a watch is told once it is dropped: a client that watches again
// as soon as it hears of it gets a watch of its own, not the one that goes.
func TestEndIsToldOnceDropped(t *testing.T) {
	fs, clock := &watchtest.FS{}, watchtest.NewClock()
	call := rpc.Call{Ctx: context.Background(), Principal: &rpc.Principal{ClientID: "c"}}
	sc := workspace.Scope{SessionID: "s"}
	var h *watch.Watches
	again := func(renew func() (fswatch.Spec, bool, error)) error {
		_, err := h.Watch(call, sc, "file", "key", func() (watch.Target, error) {
			return watch.Target{Spec: fswatch.Spec{Files: []string{"file"}}, Renew: renew}, nil
		})
		return err
	}
	type told struct {
		ended bool
		left  int
		err   error
	}
	heard := make(chan told, 1)
	// Limit 1: the count of the old watch must be gone too.
	h = watch.New(watch.Options{Clock: clock, NewFS: func() watch.FileWatcher { return fs }, Limit: 1,
		Changed: func(c watch.Change) { // on the loop: whatever it does next has not happened
			left := h.Observers()
			heard <- told{c.Ended, left, again(nil)}
		}})
	t.Cleanup(h.Close)
	if err := again(func() (fswatch.Spec, bool, error) { return fswatch.Spec{}, false, errors.New("out of reach") }); err != nil {
		t.Fatal(err)
	}
	old := fs.Observer(t, "file")
	old.Send(t, "file")
	<-clock.Resets
	clock.Advance(watch.QuietDelay)
	select {
	case got := <-heard:
		if !got.ended || got.left != 0 || got.err != nil {
			t.Fatalf("told %+v, want the end with no observer left and a new watch", got)
		}
	case <-time.After(20 * time.Second): // only stops a test that would hang
		t.Fatal("the end was not told")
	}
	if now := fs.Observer(t, "file"); now == old || !old.IsClosed() || now.IsClosed() || h.Observers() != 1 {
		t.Fatal("the new watch is not another one")
	}
}
