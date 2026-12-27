// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package transport

import (
	"crypto/tls"
	"net"
	"net/http"
	"sync"
	"sync/atomic"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/rpc"
)

// CloseIdentityChanged is the close reason of a TLS connection served with
// an identity that identity.import has since replaced: the client
// reconnects and meets the new certificate.
const CloseIdentityChanged = "identity_changed"

// tlsConfig is the TCP listener's TLS. Each handshake gets the
// configuration of the engine's identity as it is at that moment
// (identityConfig), so a new identity (identity.import) is presented without
// restarting; the connection remembers which one it was served with
// (limitConn.served).
func (s *Server) tlsConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		NextProtos: []string{"http/1.1"},
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			cert := s.cfg.Identity.ServingCertificate()
			if lc, ok := hello.Conn.(*limitConn); ok {
				lc.served.Store(cert)
			}
			return s.identityConfig(cert), nil
		},
	}
}

// identityConfig is the TLS of identity cert, made once per identity: 1.3,
// and a client certificate requested but not verified by crypto/tls. The
// server judges it itself (known, unknown or none) when the WebSocket opens,
// so the protocol can answer no_certificate instead of failing the handshake.
// TLS 1.3 makes the client prove it holds the certificate's key. Each
// identity's configuration has its own session ticket keys, so a session
// resumed from a ticket of the old identity falls back to a full handshake
// with the new certificate.
func (s *Server) identityConfig(cert *tls.Certificate) *tls.Config {
	s.tlsMu.Lock()
	defer s.tlsMu.Unlock()
	if s.tlsCert == cert {
		return s.tlsCfg
	}
	cfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{*cert},
		ClientAuth:   tls.RequestClientCert,
		NextProtos:   []string{"http/1.1"},
	}
	if s.cfg.AllowTLS12 {
		cfg.MinVersion = tls.VersionTLS12
		cfg.CipherSuites = []uint16{
			tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256,
			tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
		}
	}
	s.tlsCert, s.tlsCfg = cert, cfg
	return cfg
}

// servedWith is the identity the TLS connection nc was served with, nil
// when it is not one of ListenTLS's.
func servedWith(nc net.Conn) *tls.Certificate {
	lc := limitConnOf(nc)
	if lc == nil {
		return nil
	}
	return lc.served.Load()
}

// limitConnOf is the connection of ListenTLS under the TLS connection nc,
// nil when nc is not one.
func limitConnOf(nc net.Conn) *limitConn {
	tc, ok := nc.(*tls.Conn)
	if !ok {
		return nil
	}
	lc, _ := tc.NetConn().(*limitConn)
	return lc
}

// staleIdentity reports whether c was served with an identity the engine no
// longer has.
func (s *Server) staleIdentity(c *Conn) bool {
	return c.served != nil && c.served != s.cfg.Identity.ServingCertificate()
}

// CloseTLS closes (going away, CloseIdentityChanged) every TLS connection
// and returns how many: after identity.import the
// identity or the devices it trusts may be others, even with the same
// certificate, so no TLS connection keeps what it was admitted with. The
// local ones stay. A connection whose handshake raced a new identity is
// closed by its admission instead (staleIdentity).
func (s *Server) CloseTLS() int {
	n := 0
	for _, c := range s.Conns() {
		if c.served != nil {
			s.log.Info("closing a TLS connection: the identity was handed over or undone", "client", c.id, "transport", c.peer.Kind, "remote", c.peer.Remote)
			c.GoAway(CloseIdentityChanged)
			n++
		}
	}
	return n
}

// A directListener owns all accepted streams, including TLS handshakes
// and HTTP CONNECT streams. A new bind always has a distinct owner.
type directListener struct {
	net.Listener
	limits *limitListener
}

// RetireTCP freezes membership of a detached listener. Call the returned
// function after writing the answer. endCaller handles the initiating
// connection only if it belongs to this listener.
func RetireTCP(listener net.Listener, caller *Conn, endCaller func()) func() {
	direct, ok := listener.(*directListener)
	if !ok {
		return func() {}
	}
	l := direct.limits
	l.mu.Lock()
	clients := l.direct
	l.direct = nil
	l.retired = true
	l.mu.Unlock()
	return func() {
		var ownsCaller bool
		for stream, c := range clients {
			switch {
			case c == nil:
				_ = stream.Close()
			case c == caller:
				ownsCaller = true
			default:
				c.GoAway("")
			}
		}
		// EndCaller may wait for the caller to acknowledge the close.
		if ownsCaller {
			endCaller()
		}
	}
}

// attach associates an upgrade (nil for CONNECT) under the Accept lock. An upgrade
// after retirement must never reach the protocol handler.
func (c *limitConn) attach(ws *Conn) bool {
	l := c.owner
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, open := l.direct[c]; !open {
		return false
	}
	l.direct[c] = ws
	return true
}

// ListenTLS listens on addr (host:port) for TLS clients.
func (s *Server) ListenTLS(addr string) (net.Listener, error) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	return s.WrapTLS(l), nil
}

// WrapTLS serves TLS clients on a listener the engine did not open itself:
// the same TLS, client certificates and connection caps as ListenTLS. It is
// how a stream that is not the machine's TCP, such as Tailcat's tunnel, reaches the same admission as the TCP port.
func (s *Server) WrapTLS(l net.Listener) net.Listener {
	ll := newLimitListener(l, MaxTCPConns, MaxTCPPendingPerIP)
	ll.direct = make(map[*limitConn]*Conn)
	return &directListener{Listener: tls.NewListener(ll, s.tlsConfig()), limits: ll}
}

// WrapTunnel is WrapTLS for the Tailcat tunnel's listener: its clients are
// of KindTailcat, with the node key keyOf finds for their remote address
// (rpc.Principal.NodeKey), and the tunnel has caps of its own
// (MaxTunnelConns, MaxTunnelPending, MaxTunnelPendingPerKey). A node key is
// made for free, so the cap per address is per key, and all the keys
// together have fewer places pending than the transport's unauthenticated
// ones: a flood through the tunnel leaves room for the TCP clients. The
// keys bound reports as a paired device's (WireGuard has proved them) do
// not count for the global pending cap, so a flood of new keys does not
// keep the paired devices out either; they still have their per-key cap.
// admits is asked for each connection, and again for each request on it:
// once it says no to a key, nothing new opens in that key's tunnel, which
// may outlive its admission.
func (s *Server) WrapTunnel(l net.Listener, keyOf func(net.Addr) string, bound, admits func(key string) bool) net.Listener {
	ll := newLimitListener(l, MaxTunnelConns, MaxTunnelPendingPerKey)
	ll.kind, ll.keyOf, ll.bound, ll.admits = KindTailcat, keyOf, bound, admits
	ll.maxPending = max(1, min(MaxTunnelPending, s.cfg.MaxUnauthenticated/2))
	return tls.NewListener(ll, s.tlsConfig())
}

const (
	// MaxTCPConns bounds the TCP connections open at once, in whatever
	// phase (TLS handshake, HTTP headers, WebSocket): the caps on
	// unauthenticated clients only start at the upgrade, and a peer
	// holding thousands of slow handshakes would otherwise use up the
	// engine's file descriptors.
	MaxTCPConns = 256
	// MaxTCPPendingPerIP bounds the connections of one address that are
	// not admitted as a trusted device yet (handshake, headers, or
	// unauthenticated): one host holding slow handshakes cannot take every
	// place of MaxTCPConns and keep the paired devices out.
	MaxTCPPendingPerIP = 16

	// MaxTunnelConns bounds the connections open at once through the
	// Tailcat tunnel (WrapTunnel), on top of the tunnel's own caps.
	MaxTunnelConns = 128
	// MaxTunnelPending bounds the tunnel's connections of keys that are
	// no paired device's and not admitted yet, all keys together: below
	// DefaultMaxUnauthenticated (and at most half of the configured one),
	// so a flood through the tunnel never takes every unauthenticated
	// place of the TCP clients.
	MaxTunnelPending = 16
	// MaxTunnelPendingPerKey bounds the pending connections of one node
	// key.
	MaxTunnelPendingPerKey = 4
)

// limitListener stops accepting while its maximum of connections are open
// (the next ones wait in the kernel's backlog), and closes at once a
// connection from an address (a node key in the tunnel) that already has
// perIP connections pending (not admitted, see limitConn.admitted), or,
// with maxPending, one that would be over maxPending pending connections
// in all.
type limitListener struct {
	net.Listener
	slots chan struct{}
	perIP int
	// kind and keyOf mark the connections of the Tailcat tunnel
	// (WrapTunnel); kind is "" for TCP.
	kind  Kind
	keyOf func(net.Addr) string
	// maxPending caps the pending connections of all addresses (0: no
	// cap); those of the keys bound reports true for do not count.
	maxPending int
	bound      func(key string) bool
	// admits reports whether a node key may use the tunnel now (nil: any).
	admits func(key string) bool

	mu         sync.Mutex
	pending    map[string]int
	pendingAll int
	direct     map[*limitConn]*Conn
	retired    bool
}

func newLimitListener(l net.Listener, maximum, perIP int) *limitListener {
	return &limitListener{Listener: l, slots: make(chan struct{}, maximum), perIP: perIP, pending: map[string]int{}}
}

func (l *limitListener) Accept() (net.Conn, error) {
	for {
		l.slots <- struct{}{}
		c, err := l.Listener.Accept()
		if err != nil {
			<-l.slots
			return nil, err
		}
		// A tunnel connection the peer reset before it got here has no
		// addresses any more (gVisor's gonet returns nil), and net/http
		// calls RemoteAddr().String() on what it serves: drop it, and keep
		// the address read now for the connection's whole life.
		remote, local := c.RemoteAddr(), c.LocalAddr()
		if remote == nil || local == nil {
			_ = c.Close()
			<-l.slots
			continue
		}
		from := pairing.RemoteIP(remote.String())
		var key string
		if l.keyOf != nil {
			if key = l.keyOf(remote); key != "" {
				from = key
			}
		}
		// A tunnel connection whose node key cannot be read is refused:
		// without it the engine could not tell it came through the tunnel
		// (the PIN is for the local network, and a device registers only
		// its own tunnel's key). So is one whose key is no longer admitted.
		if l.kind == KindTailcat && (key == "" || l.admits != nil && !l.admits(key)) {
			_ = c.Close()
			<-l.slots
			continue
		}
		global := l.maxPending > 0 && (key == "" || l.bound == nil || !l.bound(key))
		l.mu.Lock()
		full := l.pending[from] >= l.perIP || global && l.pendingAll >= l.maxPending
		if !full {
			l.pending[from]++
			if global {
				l.pendingAll++
			}
		}
		l.mu.Unlock()
		if full {
			_ = c.Close()
			<-l.slots
			continue
		}
		lc := &limitConn{Conn: c, remote: remote, local: local, release: func() { <-l.slots }, kind: l.kind, nodeKey: key, admits: l.admits}
		lc.settle = func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.pending[from]--; l.pending[from] <= 0 {
				delete(l.pending, from)
			}
			if global {
				l.pendingAll--
			}
		}
		l.mu.Lock()
		if l.retired {
			l.mu.Unlock()
			_ = lc.Close()
			return nil, net.ErrClosed
		}
		if l.direct != nil {
			lc.owner = l
			l.direct[lc] = nil
		}
		l.mu.Unlock()
		return lc, nil
	}
}

// limitConn gives its place back once, when closed, and stops counting as
// pending for its address once, when admitted or closed. served is the
// identity its handshake presented.
type limitConn struct {
	owner *limitListener
	net.Conn
	// remote and local are the addresses when accepted: a reset tunnel
	// connection reports none afterwards.
	remote, local net.Addr
	once          sync.Once
	release       func()
	settled       sync.Once
	settle        func()
	served        atomic.Pointer[tls.Certificate]
	// kind and nodeKey are the listener's kind and the tunnel's node key
	// (WrapTunnel).
	kind    Kind
	nodeKey string
	// admits is the listener's.
	admits func(key string) bool
	// requests counts the HTTP requests read on the connection: a CONNECT
	// is served only as the first.
	requests atomic.Int32
}

// keyAdmitted reports whether the tunnel still admits c's node key; true
// for a connection that did not come through it.
func (c *limitConn) keyAdmitted() bool { return c.admits == nil || c.admits(c.nodeKey) }

func (c *limitConn) RemoteAddr() net.Addr { return c.remote }
func (c *limitConn) LocalAddr() net.Addr  { return c.local }

func (c *limitConn) Close() error {
	err := c.Conn.Close()
	c.settled.Do(c.settle)
	c.once.Do(func() {
		if l := c.owner; l != nil {
			l.mu.Lock()
			delete(l.direct, c)
			l.mu.Unlock()
		}
		c.release()
	})
	return err
}

// admitted stops counting c as pending for its address: it is a trusted
// device's.
func (c *limitConn) admitted() { c.settled.Do(c.settle) }

// admitTLS judges a TLS client by its certificate (dev is the trusted
// device looked up when the request came): a trusted device's is the device
// role; none or any other is unauthenticated, which may only pair (the
// protocol tells a client without a certificate that it needs one).
func (s *Server) admitTLS(c *Conn, r *http.Request, dev *identity.Device) {
	if c.peer.Kind == "" {
		c.peer.Kind = KindTCP
	}
	p := &c.peer.Principal
	p.Role = rpc.RoleUnauthenticated
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		s.log.Info("tls client without certificate", "client", c.id, "transport", c.peer.Kind, "remote", c.peer.Remote)
		return
	}
	c.peer.CertificateDER = r.TLS.PeerCertificates[0].Raw
	if dev == nil {
		s.log.Info("unknown certificate, pairing required", "client", c.id, "transport", c.peer.Kind, "remote", c.peer.Remote)
		return
	}
	c.peer.Device = dev
	p.Role, p.DeviceID = rpc.RoleDevice, dev.ID
	if err := s.cfg.Devices.Touch(dev.ID); err != nil {
		s.log.Warn("cannot record last_seen", "device", dev.ID, "err", err)
	}
	s.log.Info("device connected", "client", c.id, "device", dev.ID, "name", dev.Name, "transport", c.peer.Kind, "remote", c.peer.Remote)
}
