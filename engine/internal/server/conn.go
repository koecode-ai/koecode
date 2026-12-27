// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/transport"
	"koecode.ai/engine/internal/wire/koewire"
)

// ConnState is where a connection is in its life:
// pending → pairing | authenticated → closed.
type ConnState int

const (
	// StatePending: admitted, not answered yet (or rejected, waiting for
	// its close).
	StatePending ConnState = iota
	// StatePairing: a TLS client with an unknown certificate, which may
	// only pair.
	StatePairing
	// StateAuthenticated: a trusted device or an accepted local client.
	StateAuthenticated
	// StateClosed: gone.
	StateClosed
)

func (s ConnState) String() string {
	switch s {
	case StatePending:
		return "pending"
	case StatePairing:
		return "pairing"
	case StateAuthenticated:
		return "authenticated"
	default:
		return "closed"
	}
}

// Transport is the listener a connection came through.
type Transport = transport.Kind

const (
	TransportLocal   = transport.KindLocal
	TransportTCP     = transport.KindTCP
	TransportTailcat = transport.KindTailcat
)

// Errors of Send, from the connection.
var (
	ErrQueueFull  = transport.ErrQueueFull
	ErrConnClosed = transport.ErrConnClosed
)

// Conn is one client connection as the protocol sees it: the transport's
// connection, the state of its protocol and what its client said.
type Conn struct {
	srv *Server
	tc  *transport.Conn
	// principal is who the connection is: the admission's until the hello
	// is welcomed, then the one built from the admission and the hello
	// (welcomed), which does not change and every call gets.
	principal atomic.Pointer[rpc.Principal]
	// versions are the hello's protocol versions, nil before it.
	versions atomic.Pointer[helloVersions]
	// opened is set by the client's first frame, which must be a hello.
	opened atomic.Bool
	// koewireside is the KoeWire state, once the hello was welcomed.
	koewireside atomic.Pointer[koewireSide]
	// connectedAt is when the server registered the connection (set under
	// the server's mu, distinct for every connection).
	connectedAt time.Time
	// unpairCall is the id of the device.unpair call of the connection's
	// device while it runs: its successful answer goes, followed by close
	// {revoked}, ahead of what is queued (koewireSide.Answer). EndTunnel waits
	// for such a connection and never closes it, which would cut that
	// answer.
	unpairCall atomic.Pointer[string]
	// tunnelCounted: the connection is on the server's count of live KoeWire
	// connections with localhost_tunnel (loopback.go), under its
	// tunnelMu.
	tunnelCounted bool

	mu    sync.Mutex
	state ConnState
	// pin is the PIN exchange pending on this connection
	// (pairing.pin_exchange, until pairing.pin_confirm): at most one, used
	// once, abandoned as a failed attempt when the connection closes.
	pin *pairing.PINAttempt
}

func newConn(s *Server, tc *transport.Conn) *Conn {
	c := &Conn{srv: s, tc: tc}
	admitted := tc.Peer().Principal
	c.principal.Store(&admitted)
	return c
}

// ID is the id the engine gives this connection for its lifetime
// (auth_status.client_id).
func (c *Conn) ID() string { return c.tc.ID() }

// Transport says whether the client came by the local socket or by TCP.
func (c *Conn) Transport() Transport { return c.tc.Peer().Kind }

// RemoteAddr is the client's address.
func (c *Conn) RemoteAddr() string { return c.tc.Peer().Remote }

// Peer is the local client's credentials and code-signing role (local
// connections only).
func (c *Conn) Peer() (platform.PeerCred, platform.PeerRole) {
	p := c.tc.Peer()
	return p.Cred, p.Signing
}

// Principal is who the connection is: as admission decided, and once its
// hello is welcomed, with what the hello said. It must not be changed.
func (c *Conn) Principal() *rpc.Principal { return c.principal.Load() }

// CertificateDER is the client certificate a TLS client presented, if any.
func (c *Conn) CertificateDER() []byte { return c.tc.Peer().CertificateDER }

// ServedCertificateDER is the certificate the engine served in this TLS
// connection's handshake, nil on the local socket.
func (c *Conn) ServedCertificateDER() []byte { return c.tc.Peer().ServedCertificateDER }

// setPINAttempt keeps a as the connection's pending PIN exchange; false
// (and a is abandoned) when the connection is already closed or one is
// pending already, which is abandoned too.
func (c *Conn) setPINAttempt(a *pairing.PINAttempt) bool {
	c.mu.Lock()
	prev := c.pin
	ok := c.state != StateClosed && prev == nil
	if ok {
		c.pin = a
	} else {
		c.pin = nil
	}
	c.mu.Unlock()
	if !ok {
		a.Abandon()
		if prev != nil {
			prev.Abandon()
		}
	}
	return ok
}

// takePINAttempt removes the connection's pending PIN exchange and returns
// it, nil when there is none.
func (c *Conn) takePINAttempt() *pairing.PINAttempt {
	c.mu.Lock()
	defer c.mu.Unlock()
	a := c.pin
	c.pin = nil
	return a
}

// Context is cancelled when the connection closes.
func (c *Conn) Context() context.Context { return c.tc.Context() }

// Closing reports whether the connection is being closed: it gets no more
// broadcasts.
func (c *Conn) Closing() bool { return c.tc.Closing() }

// State is the connection's state.
func (c *Conn) State() ConnState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Device is the trusted device behind a TLS connection, once authenticated.
func (c *Conn) Device() (identity.Device, bool) {
	if c.State() != StateAuthenticated {
		return identity.Device{}, false
	}
	if d := c.tc.Peer().Device; d != nil {
		return *d, true
	}
	return identity.Device{}, false
}

// open queues the connection's opening frame (auth_status, welcome) and
// moves it to st in one step, under c.mu: whoever sees st finds the frame
// queued ahead of its own, and a client that reads the frame finds the
// connection in st (counted in Conns). false when c is closed or the frame
// was not queued.
func (c *Conn) open(st ConnState, data []byte, binary bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == StateClosed {
		return false
	}
	if c.tc.Send(data, binary) != nil {
		return false
	}
	// Enable the envelope only after queueing welcome and before exposing the new state.
	if st == StateAuthenticated && binary && c.Transport() != transport.KindLocal &&
		c.Principal().HasCapability(koewire.CapabilityDeflate) {
		c.tc.SetBinaryEncoder(koewire.CompressFrame)
	}
	c.state = st
	return true
}

// setState moves the connection forward; it reports false when the
// connection is already closed.
func (c *Conn) setState(st ConnState) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == StateClosed {
		return false
	}
	c.state = st
	return true
}

// Close closes the connection after the frames already queued.
func (c *Conn) Close() { c.tc.Close() }

// slowConsumerNotice is close {slow_consumer}, written before a connection
// that went past its event limit is closed.
func slowConsumerNotice(binary bool) []byte {
	data, _ := koewireEncode(koewire.NewFrame(&koewire.Close{Code: koewire.CloseCodeSlowConsumer, Message: "the client did not read its frames fast enough"}), binary)
	return data
}

// Frame reads one frame of the client (transport.ConnHandler): the first
// must be its hello (first).
func (c *Conn) Frame(data []byte, binary bool) {
	if c.opened.Swap(true) {
		c.frameKoeWire(data, binary)
		return
	}
	c.first(data, binary)
}

// Closed is the end of the connection (transport.ConnHandler).
func (c *Conn) Closed() {
	c.mu.Lock()
	wasAuthenticated := c.state == StateAuthenticated
	c.state = StateClosed
	pin := c.pin
	c.pin = nil
	c.mu.Unlock()
	if pin != nil {
		// Cut in the middle of a PIN exchange: a failed attempt.
		pin.Abandon()
	}
	c.srv.unregister(c)
	if wasAuthenticated {
		c.srv.cfg.Handler.Closed(c)
	}
}
