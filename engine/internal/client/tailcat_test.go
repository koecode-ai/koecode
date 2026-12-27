// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/private"
)

// fakeConn is a connection of the race tests.
type fakeConn struct {
	via    string
	closed atomic.Bool
}

// way is one way of connecting in a race test: it succeeds or fails after
// after, or waits for its context when hang; started says whether and when
// it ran.
type way struct {
	after   time.Duration
	fail    bool
	hang    bool
	via     string
	started atomic.Int64 // unix nanos, 0 when it never ran
	conn    atomic.Pointer[fakeConn]
}

func (w *way) dial(ctx context.Context) (*fakeConn, error) {
	w.started.Store(time.Now().UnixNano())
	if w.hang {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	select {
	case <-time.After(w.after):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if w.fail {
		return nil, errors.New(w.via + " failed")
	}
	c := &fakeConn{via: w.via}
	w.conn.Store(c)
	return c, nil
}

func drop(c *fakeConn) { c.closed.Store(true) }

func runRace(t *testing.T, lan, tunnel *way, delay, tie time.Duration) (*fakeConn, bool, time.Time, error) {
	t.Helper()
	var l, tu func(context.Context) (*fakeConn, error)
	if lan != nil {
		l = lan.dial
	}
	if tunnel != nil {
		tu = tunnel.dial
	}
	start := time.Now()
	c, viaTunnel, err := race(context.Background(), l, tu, drop, delay, tie)
	return c, viaTunnel, start, err
}

// The times are the ones docs/protocol.md gives (Which way first), which
// the apps use too.
func TestRaceTimes(t *testing.T) {
	if TailcatDelay != 400*time.Millisecond || LANTie != 150*time.Millisecond {
		t.Fatalf("TailcatDelay %v, LANTie %v; docs/protocol.md says 400 ms and 150 ms", TailcatDelay, LANTie)
	}
}

// The connection order: the addresses first; Tailcat only after
// the delay, or at once when the addresses fail sooner; the first to reach
// welcome is kept, and the addresses win a near tie.
func TestRaceOrder(t *testing.T) {
	const delay, tie = 300 * time.Millisecond, 150 * time.Millisecond

	t.Run("LAN answers first, Tailcat never starts", func(t *testing.T) {
		lan, tunnel := &way{after: 20 * time.Millisecond, via: "lan"}, &way{via: "tc"}
		c, viaTunnel, _, err := runRace(t, lan, tunnel, delay, tie)
		if err != nil || viaTunnel || c.via != "lan" {
			t.Fatalf("got %+v %v %v, want lan", c, viaTunnel, err)
		}
		time.Sleep(delay + 50*time.Millisecond)
		if tunnel.started.Load() != 0 {
			t.Fatal("Tailcat was tried although the LAN answered within the delay")
		}
	})

	t.Run("LAN silent, Tailcat after the delay", func(t *testing.T) {
		lan, tunnel := &way{hang: true, via: "lan"}, &way{after: 10 * time.Millisecond, via: "tc"}
		c, viaTunnel, start, err := runRace(t, lan, tunnel, delay, tie)
		if err != nil || !viaTunnel || c.via != "tc" {
			t.Fatalf("got %+v %v %v, want tailcat", c, viaTunnel, err)
		}
		if waited := time.Duration(tunnel.started.Load() - start.UnixNano()); waited < delay {
			t.Fatalf("Tailcat started after %v, want at least %v", waited, delay)
		}
	})

	t.Run("LAN fails, Tailcat at once", func(t *testing.T) {
		lan, tunnel := &way{after: 10 * time.Millisecond, fail: true, via: "lan"}, &way{after: 10 * time.Millisecond, via: "tc"}
		c, viaTunnel, start, err := runRace(t, lan, tunnel, delay, tie)
		if err != nil || !viaTunnel || c.via != "tc" {
			t.Fatalf("got %+v %v %v, want tailcat", c, viaTunnel, err)
		}
		if waited := time.Duration(tunnel.started.Load() - start.UnixNano()); waited >= delay {
			t.Fatalf("Tailcat started after %v, want it right after the LAN failed", waited)
		}
	})

	t.Run("near tie goes to the LAN", func(t *testing.T) {
		lan := &way{after: delay + 60*time.Millisecond, via: "lan"}
		tunnel := &way{after: 10 * time.Millisecond, via: "tc"}
		c, viaTunnel, _, err := runRace(t, lan, tunnel, delay, tie)
		if err != nil || viaTunnel || c.via != "lan" {
			t.Fatalf("got %+v %v %v, want lan on a near tie", c, viaTunnel, err)
		}
		if tc := tunnel.conn.Load(); tc == nil || !tc.closed.Load() {
			t.Fatal("the Tailcat connection that lost the tie was not closed")
		}
	})

	t.Run("Tailcat well ahead wins and the late LAN is closed", func(t *testing.T) {
		lan := &way{after: delay + tie + 300*time.Millisecond, via: "lan"}
		tunnel := &way{after: 10 * time.Millisecond, via: "tc"}
		c, viaTunnel, _, err := runRace(t, lan, tunnel, delay, tie)
		if err != nil || !viaTunnel || c.via != "tc" {
			t.Fatalf("got %+v %v %v, want tailcat", c, viaTunnel, err)
		}
		// The LAN attempt is cancelled; if it got through anyway, it is
		// closed.
		time.Sleep(tie + 400*time.Millisecond)
		if lc := lan.conn.Load(); lc != nil && !lc.closed.Load() {
			t.Fatal("the late LAN connection was left open")
		}
	})

	t.Run("Tailcat only", func(t *testing.T) {
		tunnel := &way{after: 10 * time.Millisecond, via: "tc"}
		c, viaTunnel, start, err := runRace(t, nil, tunnel, delay, tie)
		if err != nil || !viaTunnel || c.via != "tc" {
			t.Fatalf("got %+v %v %v, want tailcat", c, viaTunnel, err)
		}
		if waited := time.Duration(tunnel.started.Load() - start.UnixNano()); waited >= delay {
			t.Fatalf("Tailcat waited %v with no address to try", waited)
		}
	})

	t.Run("both fail", func(t *testing.T) {
		lan := &way{after: 5 * time.Millisecond, fail: true, via: "lan"}
		tunnel := &way{after: 5 * time.Millisecond, fail: true, via: "tc"}
		_, _, _, err := runRace(t, lan, tunnel, delay, tie)
		if err == nil || !strings.Contains(err.Error(), "lan failed") || !strings.Contains(err.Error(), "tc failed") {
			t.Fatalf("error %v, want both causes", err)
		}
	})
}

// The client's node key is made once, 0600, in its configuration folder,
// and stays the same.
func TestConfigNodeKey(t *testing.T) {
	cfg, err := OpenConfig(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	k1, err := cfg.NodeKey()
	if err != nil || k1.IsZero() {
		t.Fatalf("NodeKey: %v", err)
	}
	k2, err := cfg.NodeKey()
	if err != nil || !k2.Equal(k1) {
		t.Fatalf("node key changed: %v", err)
	}
	matches, _ := filepath.Glob(filepath.Join(cfg.Dir, "tailcat*.json"))
	if len(matches) != 1 {
		t.Fatalf("key files %v", matches)
	}
	private.Check(t, matches[0])
}

// A saved engine whose tc is not a Tailcat address is not dialled through
// Tailcat: the error says so, without a panic.
func TestDialBadTailcat(t *testing.T) {
	cfg, err := OpenConfig(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	k, err := cfg.NodeKey()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []string{"tc", "tcAAAA", "tc" + string(make([]byte, 2000))} {
		_, err := Dial(context.Background(), Options{Engine: &Engine{FP: "ab", Tailcat: tc}, NodeKey: k})
		if err == nil || !strings.Contains(err.Error(), "not a Tailcat address") {
			t.Errorf("tc %.10q: %v, want a bad Tailcat address", tc, err)
		}
	}
}
