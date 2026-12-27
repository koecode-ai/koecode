// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pairing_test

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/pairing"
)

// windowPairing is a Pairing with a window of length window that counts
// how many times OnWindowClosed ran.
func windowPairing(t *testing.T, window time.Duration) (*pairing.Pairing, *identity.Devices, *atomic.Int32) {
	t.Helper()
	dir := t.TempDir()
	id, err := identity.LoadOrCreate(dir, "test-engine")
	if err != nil {
		t.Fatal(err)
	}
	devices, _, err := identity.OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	var closed atomic.Int32
	p, err := pairing.New(pairing.Config{
		Identity: id, Devices: devices, Window: window,
		Direct:         func() (int, []string) { return 1, nil },
		OnWindowClosed: func() { closed.Add(1) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return p, devices, &closed
}

func waitCount(t *testing.T, n *atomic.Int32, want int32, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for n.Load() != want {
		if time.Now().After(deadline) {
			t.Fatalf("OnWindowClosed ran %d times, want %d", n.Load(), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// OnWindowClosed runs once for each way the window closes: Close, a
// device paired (with the claim's node key), too many failures, and
// expiry on a timer without anyone looking. Replacing a window is no
// close.
func TestWindowClosedHook(t *testing.T) {
	t.Run("close", func(t *testing.T) {
		p, _, n := windowPairing(t, time.Minute)
		if _, err := p.Open(context.Background()); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Open(context.Background()); err != nil {
			t.Fatal(err)
		}
		waitCount(t, n, 0, 0)
		p.Close()
		p.Close()
		waitCount(t, n, 1, time.Second)
	})
	t.Run("paired", func(t *testing.T) {
		p, devices, n := windowPairing(t, time.Minute)
		w, err := p.Open(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		const k = "nodekey:0101010101010101010101010101010101010101010101010101010101010101"
		paired, err := p.Claim(pairing.Claim{Token: w.Token, CertificateDER: []byte{1, 2, 3}, Remote: "10.0.0.1:1", NodeKey: k})
		if err != nil {
			t.Fatal(err)
		}
		waitCount(t, n, 1, time.Second)
		if d, _ := devices.Get(paired.Device.ID); d.NodeKey != k {
			t.Fatalf("paired device's node key %q, want the tunnel's", d.NodeKey)
		}
	})
	t.Run("failures", func(t *testing.T) {
		p, _, n := windowPairing(t, time.Minute)
		if _, err := p.Open(context.Background()); err != nil {
			t.Fatal(err)
		}
		for i := range pairing.DefaultMaxFailures {
			_, _ = p.Claim(pairing.Claim{Token: "wrong", CertificateDER: []byte{1}, Remote: fmt.Sprintf("10.0.0.%d:1", i)})
		}
		waitCount(t, n, 1, time.Second)
		if _, open := p.Current(); open {
			t.Fatal("window still open after the failures")
		}
	})
	t.Run("expiry", func(t *testing.T) {
		p, _, n := windowPairing(t, 100*time.Millisecond)
		if _, err := p.Open(context.Background()); err != nil {
			t.Fatal(err)
		}
		waitCount(t, n, 1, 3*time.Second)
		p.Close()
		waitCount(t, n, 1, 0)
	})
}

// OnWindowReplaced runs each time Open replaces the open window (a new
// code), and not when Open opens the first one nor on a close.
func TestWindowReplacedHook(t *testing.T) {
	dir := t.TempDir()
	id, err := identity.LoadOrCreate(dir, "test-engine")
	if err != nil {
		t.Fatal(err)
	}
	devices, _, err := identity.OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	var replaced, closed atomic.Int32
	p, err := pairing.New(pairing.Config{
		Identity: id, Devices: devices, Window: time.Minute,
		Direct:           func() (int, []string) { return 1, nil },
		OnWindowClosed:   func() { closed.Add(1) },
		OnWindowReplaced: func() { replaced.Add(1) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Open(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitCount(t, &replaced, 0, 0)
	for range 2 {
		if _, err := p.Open(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	waitCount(t, &replaced, 2, 0)
	p.Close()
	waitCount(t, &closed, 1, 0)
	if _, err := p.Open(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitCount(t, &replaced, 2, 0)
}

// An opening attempt may start Tailcat, but only a committed window may
// start discovery. Both observers read back the current state without locks.
func TestWindowCommitNotifications(t *testing.T) {
	dir := t.TempDir()
	id, err := identity.LoadOrCreate(dir, "engine")
	if err != nil {
		t.Fatal(err)
	}
	devices, _, err := identity.OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	var p *pairing.Pairing
	var active []bool
	var generations []uint64
	var address string
	p, err = pairing.New(pairing.Config{
		Identity: id, Devices: devices,
		OnWindowChanged: func() { generations = append(generations, p.WindowGeneration()) },
		OnActiveChanged: func() { active = append(active, p.Active()) },
		Tailcat: func(context.Context, bool) (string, string) {
			if !p.Active() {
				t.Fatal("not active while waiting for Tailcat")
			}
			return address, "running"
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Open(t.Context()); err != pairing.ErrNoListener || len(generations) != 0 || p.WindowGeneration() != 0 {
		t.Fatalf("failed open: %v, generations %v", err, generations)
	}
	address = "tc-test"
	for range 2 {
		if _, err := p.Open(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	p.Close()
	p.Close()
	if !slices.Equal(active, []bool{true, false, true, false}) || !slices.Equal(generations, []uint64{1, 2, 0}) {
		t.Fatalf("active %v, committed generations %v", active, generations)
	}
}

// CloseLink closes the window of its link, and never the one that replaced
// it.
func TestCloseLink(t *testing.T) {
	p, _, closed := windowPairing(t, time.Minute)
	open := func() pairing.Window {
		t.Helper()
		w, err := p.Open(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	first, second := open(), open()
	p.CloseLink(first.Link)
	p.CloseLink("not a link")
	if w, ok := p.Current(); !ok || w.Token != second.Token {
		t.Fatalf("an old window's link closed the new one: %+v, %v", w, ok)
	}
	waitCount(t, closed, 0, 0)
	p.CloseLink(second.Link)
	if _, ok := p.Current(); ok {
		t.Fatal("its own link did not close the window")
	}
	waitCount(t, closed, 1, 0)
}
