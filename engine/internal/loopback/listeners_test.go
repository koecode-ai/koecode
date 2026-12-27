// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package loopback

import (
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
)

// fakeTable is a reader that counts its reads and serves a table the test
// changes.
type fakeTable struct {
	mu    sync.Mutex
	rows  []platform.ListenSocket
	reads atomic.Int64
}

func (f *fakeTable) read() ([]platform.ListenSocket, bool) {
	f.reads.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]platform.ListenSocket(nil), f.rows...), true
}

func (f *fakeTable) set(rows ...platform.ListenSocket) {
	f.mu.Lock()
	f.rows = rows
	f.mu.Unlock()
}

// TestListenersCache: every question within the TTL shares one read.
func TestListenersCache(t *testing.T) {
	f := &fakeTable{}
	f.set(sock(v6, lo, 5173, self))
	now := time.Unix(1000, 0)
	l := NewListeners(ListenersConfig{Read: f.read, Reserved: &Reserved{}, Now: func() time.Time { return now }})
	for range 5 {
		if p := l.Ports(); !reflect.DeepEqual(p, []int{5173}) {
			t.Fatalf("Ports = %v", p)
		}
		l.AdmitPort(5173)
	}
	if n := f.reads.Load(); n != 1 {
		t.Fatalf("%d reads within the TTL", n)
	}
	f.set()
	now = now.Add(CacheTTL - time.Millisecond)
	if fams, _ := l.AdmitPort(5173); len(fams) != 1 {
		t.Fatal("cache not used")
	}
	now = now.Add(time.Millisecond)
	if fams, why := l.AdmitPort(5173); fams != nil || why != ReasonNotListening {
		t.Fatalf("after the TTL: %v %s", fams, why)
	}
	if n := f.reads.Load(); n != 2 {
		t.Fatalf("%d reads", n)
	}
}

// TestListenersPollOnlyWhileWatching: no one watching, no read at all;
// while watching, each change of the list is told once, whole.
func TestListenersPollOnlyWhileWatching(t *testing.T) {
	f := &fakeTable{}
	f.set(sock(v6, lo, 5173, self))
	changes := make(chan []int, 16)
	const ttl = 5 * time.Millisecond
	l := NewListeners(ListenersConfig{Read: f.read, Reserved: &Reserved{}, TTL: ttl,
		OnChange: func(p []int) { changes <- p }})
	defer l.Close()

	time.Sleep(20 * ttl)
	if n := f.reads.Load(); n != 0 {
		t.Fatalf("%d reads with no one watching", n)
	}

	l.SetWatching(true)
	l.SetWatching(true) // idempotent
	if !l.Watching() {
		t.Fatal("not watching")
	}
	time.Sleep(10 * ttl)
	select {
	case p := <-changes:
		t.Fatalf("baseline told as a change: %v", p)
	default:
	}

	f.set(sock(v6, lo, 5173, self), sock(v4, lo, 8080, self))
	select {
	case p := <-changes:
		if !reflect.DeepEqual(p, []int{5173, 8080}) {
			t.Fatalf("change = %v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no change told")
	}
	f.set(sock(v4, lo, 8080, self))
	if p := <-changes; !reflect.DeepEqual(p, []int{8080}) {
		t.Fatalf("change = %v", p)
	}
	time.Sleep(10 * ttl)
	if len(changes) != 0 {
		t.Fatalf("same list told again: %v", <-changes)
	}

	l.SetWatching(false)
	if l.Watching() {
		t.Fatal("still watching")
	}
	n := f.reads.Load()
	time.Sleep(20 * ttl)
	if m := f.reads.Load(); m != n {
		t.Fatalf("%d reads after the poll stopped", m-n)
	}
}

// TestListenersRealSystem reads this system's table through the rule: a
// server of this test process is the engine's own, so never admitted.
func TestListenersRealSystem(t *testing.T) {
	l := NewListeners(ListenersConfig{Reserved: &Reserved{}})
	tbl := l.Table()
	if !tbl.OK {
		t.Skip("no reader on this system")
	}
	for _, s := range tbl.Sockets {
		if s.Engine {
			if fams, why := l.AdmitPort(s.Port); fams != nil || (why != ReasonEngine && why != ReasonBelowMin) {
				t.Errorf("engine's port %d: %v %s", s.Port, fams, why)
			}
		}
	}
}
