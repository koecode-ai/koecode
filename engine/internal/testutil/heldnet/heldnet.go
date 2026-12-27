// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package heldnet wraps a listener so that a test can hold the writes of the
// connections it accepts. A writer then blocks deterministically, as on a
// client that reads nothing, without filling the socket's buffers first.
// Wrap the raw listener, below TLS, and hold once the handshakes are done.
package heldnet

import (
	"net"
	"sync"
)

// Listener is a net.Listener whose accepted connections write only while
// the listener is not held.
type Listener struct {
	net.Listener

	mu sync.Mutex
	// accepted counts the connections, and holding is how many of them the
	// last Hold found.
	accepted, holding int
	// gate is nil when writes go through, and is closed by Release.
	gate chan struct{}
	// blocked gets a value each time a write finds the writes held.
	blocked chan struct{}
	// closed is closed by the listener's Close.
	closeOnce sync.Once
	closed    chan struct{}
}

// Wrap is l with writes that Hold can stop.
func Wrap(l net.Listener) *Listener {
	return &Listener{Listener: l, blocked: make(chan struct{}, 1), closed: make(chan struct{})}
}

// Close closes the wrapped listener and tells Closed.
func (l *Listener) Close() error {
	l.closeOnce.Do(func() { close(l.closed) })
	return l.Listener.Close()
}

// Closed is closed once the listener is closed: a server serving on it
// closes it when its Accept fails, so a test learns that what was below
// (a tunnel) went away.
func (l *Listener) Closed() <-chan struct{} { return l.closed }

// Accept is the wrapped listener's next connection, with held writes.
func (l *Listener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.accepted++
	return &conn{Conn: c, l: l, n: l.accepted, closed: make(chan struct{})}, nil
}

// Hold makes every write of the connections accepted so far wait until
// Release (a write already under way is not stopped). A later connection
// writes, so a test can tell whether the server still takes one.
func (l *Listener) Hold() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.gate == nil {
		l.gate = make(chan struct{})
	}
	l.holding = l.accepted
	l.blocked = make(chan struct{}, 1)
}

// Release lets the held writes through, and the next ones.
func (l *Listener) Release() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.gate != nil {
		close(l.gate)
		l.gate = nil
	}
}

// Blocked gets a value once a write found the writes held since the last
// Hold.
func (l *Listener) Blocked() <-chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.blocked
}

func (l *Listener) held(c *conn) (gate, blocked chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if c.n > l.holding {
		return nil, nil
	}
	return l.gate, l.blocked
}

// conn is an accepted connection whose writes wait on its listener's gate.
type conn struct {
	net.Conn
	l         *Listener
	n         int // its place among those accepted, from 1
	closeOnce sync.Once
	closed    chan struct{}
}

func (c *conn) Write(b []byte) (int, error) {
	if gate, blocked := c.l.held(c); gate != nil {
		select {
		case blocked <- struct{}{}:
		default:
		}
		select {
		case <-gate:
		case <-c.closed:
			return 0, net.ErrClosed
		}
	}
	return c.Conn.Write(b)
}

func (c *conn) Close() error {
	c.closeOnce.Do(func() { close(c.closed) })
	return c.Conn.Close()
}
