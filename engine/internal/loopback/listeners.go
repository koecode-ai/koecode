// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package loopback

import (
	"slices"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
)

// CacheTTL is how long one read of the listening sockets answers every
// question (a tunnel opening, the list of ports), and how often the list
// is read again while someone follows it.
const CacheTTL = 2 * time.Second

// ListenersConfig sets up a Listeners. The zero value reads the system's
// table into EngineReserved's rule.
type ListenersConfig struct {
	// Read reads the table (platform.ReadListeners when nil).
	Read func() ([]platform.ListenSocket, bool)
	// Reserved are the ports the engine keeps (EngineReserved when nil).
	Reserved *Reserved
	// TTL is the cache's life and the poll's period (CacheTTL when 0).
	TTL time.Duration
	// Now is the clock of the cache (time.Now when nil).
	Now func() time.Time
	// OnChange receives the whole new list of admitted ports each time it
	// changes while watching. It runs on the poll's goroutine and must not
	// call SetWatching.
	OnChange func(ports []int)
}

// Listeners is the engine's one read of the listening sockets: a cache of
// TTL that every question shares, and a poll that keeps the list of
// admitted ports while someone follows it.
//
// It polls because no system says when a socket starts listening: macOS,
// Linux and Windows have no notice for it. So the poll runs only while
// SetWatching says a client follows the list, and is otherwise silent.
type Listeners struct {
	read     func() ([]platform.ListenSocket, bool)
	keep     *Reserved
	ttl      time.Duration
	now      func() time.Time
	onChange func([]int)

	// mu guards the cache, and is held during a read so that concurrent
	// askers share it.
	mu    sync.Mutex
	table Table
	at    time.Time
	fresh bool

	// pollMu guards the poll.
	pollMu sync.Mutex
	stop   chan struct{}
	done   chan struct{}
	probe  chan chan struct{}
}

// NewListeners returns a Listeners that is not watching.
func NewListeners(cfg ListenersConfig) *Listeners {
	l := &Listeners{read: cfg.Read, keep: cfg.Reserved, ttl: cfg.TTL, now: cfg.Now, onChange: cfg.OnChange}
	if l.read == nil {
		l.read = platform.ReadListeners
	}
	if l.keep == nil {
		l.keep = EngineReserved
	}
	if l.ttl <= 0 {
		l.ttl = CacheTTL
	}
	if l.now == nil {
		l.now = time.Now
	}
	return l
}

// Table returns the listening sockets, read at most TTL ago.
func (l *Listeners) Table() Table {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.fresh || l.now().Sub(l.at) >= l.ttl {
		l.readLocked()
	}
	return l.table
}

// refresh reads the table now, whatever the cache's age.
func (l *Listeners) refresh() Table {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.readLocked()
	return l.table
}

func (l *Listeners) readLocked() {
	s, ok := l.read()
	l.table, l.at, l.fresh = Table{Sockets: s, OK: ok}, l.now(), true
}

// AdmitPort is the rule's AdmitPort on the cached table.
func (l *Listeners) AdmitPort(port int) ([]platform.SocketFamily, Reason) {
	return AdmitPort(l.Table(), l.keep, port)
}

// PreviewPort gives a newly started server a chance to reach a paired
// device before the next tick. Only an explicit preview with a missing
// listener can request a read. CONNECTs still share the normal cache.
func (l *Listeners) PreviewPort(port int) Reason {
	_, why := l.AdmitPort(port)
	if why != ReasonNotListening {
		return why
	}
	l.pollMu.Lock()
	probe, done := l.probe, l.done
	l.pollMu.Unlock()
	if probe == nil {
		_, why = AdmitPort(l.refresh(), l.keep, port)
		return why
	}
	// Serialize publication with the poll. A stopped poll may no longer
	// receive, but always completes an accepted request before exiting.
	ready := make(chan struct{})
	select {
	case probe <- ready:
		<-ready
	case <-done:
	}
	_, why = l.AdmitPort(port)
	return why
}

// Ports is the rule's list of admitted ports on the cached table.
func (l *Listeners) Ports() []int { return Ports(l.Table(), l.keep) }

// SetWatching starts the poll (on) or stops it (off). While on, the table
// is read every TTL and OnChange hears each new list; the list when it
// starts is its baseline, not a change.
func (l *Listeners) SetWatching(on bool) {
	l.pollMu.Lock()
	defer l.pollMu.Unlock()
	switch {
	case on && l.stop == nil:
		l.stop, l.done = make(chan struct{}), make(chan struct{})
		l.probe = make(chan chan struct{})
		go l.poll(l.stop, l.done, l.probe)
	case !on && l.stop != nil:
		close(l.stop)
		<-l.done
		l.stop, l.done, l.probe = nil, nil, nil
	}
}

// Watching reports whether the poll runs.
func (l *Listeners) Watching() bool {
	l.pollMu.Lock()
	defer l.pollMu.Unlock()
	return l.stop != nil
}

// Close stops the poll.
func (l *Listeners) Close() { l.SetWatching(false) }

func (l *Listeners) poll(stop <-chan struct{}, done chan<- struct{}, probe <-chan chan struct{}) {
	defer close(done)
	last := Ports(l.refresh(), l.keep)
	tick := time.NewTicker(l.ttl)
	defer tick.Stop()
	for {
		var ready chan struct{}
		select {
		case <-stop:
			return
		case ready = <-probe:
		case <-tick.C:
		}
		ports := Ports(l.refresh(), l.keep)
		if !slices.Equal(ports, last) {
			last = ports
			if l.onChange != nil {
				l.onChange(slices.Clone(ports))
			}
		}
		if ready != nil {
			close(ready)
		}
	}
}
