// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package transport

import (
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// No more than its slots are open at once; closing one lets the next in.
func TestLimitListener(t *testing.T) {
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := newLimitListener(inner, 2, 10)
	defer l.Close()
	accepted := make(chan net.Conn, 3)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accepted <- c
		}
	}()
	for i := 0; i < 3; i++ {
		c, err := net.Dial("tcp", inner.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
	}
	first := <-accepted
	<-accepted
	select {
	case <-accepted:
		t.Fatal("a third connection was accepted with two slots")
	case <-time.After(200 * time.Millisecond):
	}
	first.Close()
	first.Close() // the slot is given back once
	select {
	case <-accepted:
	case <-time.After(2 * time.Second):
		t.Fatal("the third connection was not accepted after one closed")
	}
	if n := len(l.slots); n != 2 {
		t.Errorf("slots in use %d, want 2", n)
	}
}

// fakeListener hands out the connections sent to it.
type fakeListener struct {
	conns chan net.Conn
}

func (l *fakeListener) Accept() (net.Conn, error) {
	c, ok := <-l.conns
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}
func (l *fakeListener) Close() error   { return nil }
func (l *fakeListener) Addr() net.Addr { return &net.TCPAddr{} }

// fromConn is one end of a pipe that says it comes from addr; closed
// reports whether it was closed.
type fromConn struct {
	net.Conn
	addr   net.Addr
	closed chan struct{}
}

func (c *fromConn) RemoteAddr() net.Addr { return c.addr }
func (c *fromConn) Close() error {
	select {
	case <-c.closed:
	default:
		close(c.closed)
	}
	return c.Conn.Close()
}

func connFrom(t *testing.T, ip string) *fromConn {
	t.Helper()
	a, b := net.Pipe()
	t.Cleanup(func() { _ = b.Close() })
	return &fromConn{Conn: a, addr: &net.TCPAddr{IP: net.ParseIP(ip), Port: 40000}, closed: make(chan struct{})}
}

// One address may have only perIP connections pending (not admitted as a
// trusted device): the next ones are closed at once, and the other
// addresses still get in. A connection admitted, or closed, frees its
// address's place.
func TestLimitListenerPerAddress(t *testing.T) {
	fake := &fakeListener{conns: make(chan net.Conn, 16)}
	l := newLimitListener(fake, 10, 2)
	accept := func(t *testing.T, want *fromConn) *limitConn {
		t.Helper()
		got := make(chan net.Conn, 1)
		go func() {
			c, err := l.Accept()
			if err == nil {
				got <- c
			}
		}()
		select {
		case c := <-got:
			lc := c.(*limitConn)
			if lc.Conn != want {
				t.Fatalf("accepted the connection from %v, want the one from %v", lc.RemoteAddr(), want.addr)
			}
			return lc
		case <-time.After(2 * time.Second):
			t.Fatal("nothing accepted")
			return nil
		}
	}
	a1, a2, a3, b1 := connFrom(t, "192.0.2.1"), connFrom(t, "192.0.2.1"), connFrom(t, "192.0.2.1"), connFrom(t, "192.0.2.2")
	for _, c := range []net.Conn{a1, a2, a3, b1} {
		fake.conns <- c
	}
	first := accept(t, a1)
	accept(t, a2)
	accept(t, b1) // a3 is skipped
	select {
	case <-a3.closed:
	default:
		t.Fatal("a third pending connection of one address was not closed")
	}
	if n := len(l.slots); n != 3 {
		t.Errorf("places in use %d, want 3 (the refused one gave its back)", n)
	}

	first.admitted()
	a4 := connFrom(t, "192.0.2.1")
	fake.conns <- a4
	accept(t, a4)
	first.Close() // admitted already: it frees its place, not its address's again
	a5 := connFrom(t, "192.0.2.1")
	fake.conns <- a5
	b2 := connFrom(t, "192.0.2.2")
	fake.conns <- b2
	accept(t, b2)
	select {
	case <-a5.closed:
	default:
		t.Fatal("an address over its pending connections got in after an admitted one closed")
	}
}

// The tunnel's caps (WrapTunnel): the cap per address is per node key, and
// the keys that are no paired device's have maxPending places pending in
// all; a paired device's key is not counted there, so a flood of new keys
// does not keep it out. Each connection carries its kind and key.
func TestLimitListenerTunnel(t *testing.T) {
	fake := &fakeListener{conns: make(chan net.Conn, 16)}
	l := newLimitListener(fake, 10, 2)
	keys := map[string]string{"fd7a::1": "nodekey:a", "fd7a::2": "nodekey:b", "fd7a::3": "nodekey:c", "fd7a::4": "nodekey:dev"}
	l.kind, l.maxPending = KindTailcat, 3
	l.keyOf = func(a net.Addr) string { return keys[a.(*net.TCPAddr).IP.String()] }
	l.bound = func(k string) bool { return k == "nodekey:dev" }
	accept := func(t *testing.T) *limitConn {
		t.Helper()
		got := make(chan net.Conn, 1)
		go func() {
			if c, err := l.Accept(); err == nil {
				got <- c
			}
		}()
		select {
		case c := <-got:
			return c.(*limitConn)
		case <-time.After(2 * time.Second):
			t.Fatal("nothing accepted")
			return nil
		}
	}
	refused := func(t *testing.T, c *fromConn, what string) {
		t.Helper()
		select {
		case <-c.closed:
		default:
			t.Fatalf("%s was not closed", what)
		}
	}

	a1, a2, a3 := connFrom(t, "fd7a::1"), connFrom(t, "fd7a::1"), connFrom(t, "fd7a::1")
	b1, c1 := connFrom(t, "fd7a::2"), connFrom(t, "fd7a::3")
	d1, d2 := connFrom(t, "fd7a::4"), connFrom(t, "fd7a::4")
	for _, c := range []net.Conn{a1, a2, a3, b1, c1, d1} {
		fake.conns <- c
	}
	first := accept(t)
	if first.kind != KindTailcat || first.nodeKey != "nodekey:a" {
		t.Fatalf("kind %q, key %q", first.kind, first.nodeKey)
	}
	accept(t) // a2
	accept(t) // b1; a3 is over its key's cap
	refused(t, a3, "a third pending connection of one key")
	// c1 would be a fourth pending connection of unbound keys: refused;
	// the paired device's key still gets in.
	if dev := accept(t); dev.Conn != d1 || dev.nodeKey != "nodekey:dev" {
		t.Fatalf("accepted %v, want the paired device's", dev.RemoteAddr())
	}
	refused(t, c1, "a connection over the tunnel's pending cap")

	// One pending connection admitted frees a place for every key.
	first.admitted()
	c2 := connFrom(t, "fd7a::3")
	fake.conns <- c2
	if got := accept(t); got.Conn != c2 {
		t.Fatalf("accepted %v, want the one from fd7a::3", got.RemoteAddr())
	}
	// The paired device keeps its own per-key cap.
	fake.conns <- d2
	accept(t)
	d3, none := connFrom(t, "fd7a::4"), connFrom(t, "fd7a::9")
	fake.conns <- d3
	fake.conns <- none // no key: refused
	done := make(chan error, 1)
	go func() {
		_, err := l.Accept()
		done <- err
	}()
	close(fake.conns)
	if err := <-done; err == nil {
		t.Fatal("a connection over the caps was accepted")
	}
	refused(t, d3, "a third pending connection of the paired device's key")
	refused(t, none, "a tunnel connection without a node key")
	if l.pendingAll != 3 {
		t.Errorf("pending of unbound keys %d, want 3", l.pendingAll)
	}
}

// A tunnel connection whose node key cannot be read is refused even with
// room, and the next one with a key is accepted: without its key the
// engine could not tell it came through the tunnel (pairing by PIN,
// remote.tailcat).
func TestLimitListenerTunnelWithoutKey(t *testing.T) {
	fake := &fakeListener{conns: make(chan net.Conn, 4)}
	l := newLimitListener(fake, 10, 2)
	l.kind = KindTailcat
	l.keyOf = func(a net.Addr) string {
		if a.(*net.TCPAddr).IP.String() == "fd7a::1" {
			return "nodekey:a"
		}
		return ""
	}
	none, keyed := connFrom(t, "fd7a::9"), connFrom(t, "fd7a::1")
	fake.conns <- none
	fake.conns <- keyed
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	if lc := c.(*limitConn); lc.Conn != keyed || lc.nodeKey != "nodekey:a" {
		t.Fatalf("accepted %v", c.RemoteAddr())
	}
	select {
	case <-none.closed:
	default:
		t.Fatal("the connection without a node key was not closed")
	}
	if len(l.slots) != 1 {
		t.Errorf("%d places taken, want 1", len(l.slots))
	}
}

// The tunnel's pending connections are fewer than its places and than the
// transport's unauthenticated places, so a flood through it leaves room
// for the TCP clients.
func TestTunnelCaps(t *testing.T) {
	if MaxTunnelPending >= MaxTunnelConns || MaxTunnelPending >= DefaultMaxUnauthenticated {
		t.Fatalf("tunnel pending %d, places %d, unauthenticated %d", MaxTunnelPending, MaxTunnelConns, DefaultMaxUnauthenticated)
	}
}

// resetConn is a tunnel connection whose peer reset it: like gVisor's
// gonet, it reports no addresses once gone.
type resetConn struct {
	*fromConn
	gone atomic.Bool
}

func (c *resetConn) RemoteAddr() net.Addr {
	if c.gone.Load() {
		return nil
	}
	return c.fromConn.RemoteAddr()
}

func (c *resetConn) LocalAddr() net.Addr {
	if c.gone.Load() {
		return nil
	}
	return &net.TCPAddr{IP: net.ParseIP("fd7a::99"), Port: 443}
}

// A tunnel connection reset before it is accepted has no address: the
// listener drops it and gives its place back, instead of panicking on
// RemoteAddr().String() and taking the engine down. One reset after it is
// accepted keeps the address it had, which net/http reads later.
func TestLimitListenerResetConnections(t *testing.T) {
	fake := &fakeListener{conns: make(chan net.Conn, 4)}
	l := newLimitListener(fake, 1, 2)
	l.kind = KindTailcat
	l.keyOf = func(a net.Addr) string { return "nodekey:" + a.(*net.TCPAddr).IP.String() }

	early := &resetConn{fromConn: connFrom(t, "fd7a::1")}
	early.gone.Store(true)
	late := &resetConn{fromConn: connFrom(t, "fd7a::2")}
	fake.conns <- early
	fake.conns <- late

	got := make(chan net.Conn, 1)
	go func() {
		if c, err := l.Accept(); err == nil {
			got <- c
		}
	}()
	var c net.Conn
	select {
	case c = <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("the connection after a reset one was not accepted: its place was not given back")
	}
	select {
	case <-early.closed:
	default:
		t.Fatal("the reset connection was not closed")
	}
	if lc := c.(*limitConn); lc.nodeKey != "nodekey:fd7a::2" {
		t.Fatalf("accepted %q, want the live connection's key", lc.nodeKey)
	}
	late.gone.Store(true)
	if a := c.RemoteAddr(); a == nil || a.String() != "[fd7a::2]:40000" {
		t.Fatalf("RemoteAddr after the reset = %v, want the accepted address", a)
	}
	if c.LocalAddr() == nil {
		t.Fatal("LocalAddr after the reset is nil")
	}
	_ = c.Close()
}

// A connection already accepted can still be in the TLS handshake, the
// upgrade, or a CONNECT stream when the listener is detached.
func TestTCPRetirePending(t *testing.T) {
	fake := &fakeListener{conns: make(chan net.Conn, 2)}
	listener := new(Server).WrapTLS(fake)
	first := connFrom(t, "192.0.2.1")
	fake.conns <- first
	accepted, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer accepted.Close()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	after := RetireTCP(listener, nil, func() { t.Fatal("unrelated caller") })
	if limitConnOf(accepted).attach(&Conn{}) {
		t.Fatal("upgrade after retirement")
	}
	select {
	case <-first.closed:
		t.Fatal("closed before answer")
	default:
	}
	// Simulate an underlying Accept returning after Close.
	late := connFrom(t, "192.0.2.2")
	fake.conns <- late
	if _, err := listener.Accept(); err != net.ErrClosed {
		t.Fatalf("late accept: %v", err)
	}
	select {
	case <-late.closed:
	default:
		t.Fatal("late connection alive")
	}
	after()
	select {
	case <-first.closed:
	default:
		t.Fatal("pending connection alive")
	}
}
