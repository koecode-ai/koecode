// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package turngate

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

// enter runs g.Enter(ctx) in a goroutine and returns where its outcome
// arrives.
func enter(ctx context.Context, g *Gate) <-chan error {
	done := make(chan error, 1)
	go func() {
		release, err := g.Enter(ctx)
		if err == nil {
			release()
		}
		done <- err
	}()
	return done
}

// An open gate admits at once, and a nil one too.
func TestOpenGateAdmits(t *testing.T) {
	for _, g := range []*Gate{New(), nil} {
		release, err := g.Enter(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		release()
		release() // twice is once
	}
	if (*Gate)(nil).Draining() {
		t.Error("a nil gate drains")
	}
}

// While draining, Enter holds; Reopen lets it through.
func TestDrainHoldsUntilReopen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := New()
		if g.Drain() {
			t.Fatal("in flight with nothing entered")
		}
		if !g.Draining() {
			t.Fatal("not draining after Drain")
		}
		done := enter(t.Context(), g)
		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("Enter went through a draining gate (%v)", err)
		default:
		}
		if n := g.Held(); n != 1 {
			t.Fatalf("%d held, want 1", n)
		}
		g.Reopen()
		if err := <-done; err != nil {
			t.Fatalf("Enter after Reopen: %v", err)
		}
		if g.Draining() {
			t.Error("still draining after Reopen")
		}
		if n := g.Held(); n != 0 {
			t.Errorf("%d held after Reopen", n)
		}
	})
}

// A held Enter whose context ends returns its error and admits nothing.
func TestHeldEnterEndsWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := New()
		g.Drain()
		ctx, cancel := context.WithCancel(t.Context())
		done := enter(ctx, g)
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("Enter after its context ended: %v", err)
		}
		g.Reopen()
		if g.Drain() {
			t.Error("a cancelled Enter counts in flight")
		}
	})
}

// An admission not yet released when the drain begins is in flight; once
// released it no longer is. A second Drain keeps the gate closed.
func TestDrainReportsAdmissionsInFlight(t *testing.T) {
	g := New()
	release, err := g.Enter(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !g.Drain() {
		t.Fatal("an admission in flight not reported")
	}
	release()
	if g.Drain() {
		t.Fatal("a released admission still in flight")
	}
	release()
	if g.Drain() {
		t.Fatal("a second release counted twice")
	}
	g.Reopen()
	g.Reopen() // no drain: nothing to do
	if g.Draining() {
		t.Error("draining after Reopen")
	}
}

// Every Enter held by a drain goes on after one Reopen, and a drain after
// that holds the next ones again.
func TestReopenReleasesEveryHeldEnter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := New()
		g.Drain()
		var held []<-chan error
		for range 3 {
			held = append(held, enter(t.Context(), g))
		}
		synctest.Wait()
		g.Reopen()
		for _, done := range held {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		g.Drain()
		next := enter(t.Context(), g)
		synctest.Wait()
		select {
		case <-next:
			t.Fatal("Enter went through the second drain")
		default:
		}
		g.Reopen()
		if err := <-next; err != nil {
			t.Fatal(err)
		}
	})
}

// Close ends every held Enter with ErrClosed, and refuses the next ones.
func TestCloseEndsHeldEnters(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := New()
		g.Drain()
		held := enter(t.Context(), g)
		synctest.Wait()
		g.Close()
		if err := <-held; !errors.Is(err, ErrClosed) {
			t.Fatalf("held Enter after Close: %v", err)
		}
		if _, err := g.Enter(t.Context()); !errors.Is(err, ErrClosed) {
			t.Fatalf("Enter after Close: %v", err)
		}
		g.Close() // twice is once
		(*Gate)(nil).Close()
	})
}
