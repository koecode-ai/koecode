// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package transport is the engine's connections, without a protocol: the
// local Unix socket, where the peer is checked
// by its credentials, and TCP with TLS 1.3 and client certificates, where
// a device is trusted by its certificate. It
// admits the peer (and decides its rpc.Principal), bounds what may arrive
// before authentication, reads frames up to a maximum size, queues what goes
// out (event limit and slow consumer, senders that wait for room, terminal
// frames, written reports), keeps the connection alive and closes it with a
// code.
//
// It does not know the protocol: it hands the raw frames of each connection to a
// Handler (internal/server), which speaks the protocol.
package transport

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/pairing"
)

// Handler is the protocol side of the connections.
type Handler interface {
	// Open is called once a connection was admitted, on its read
	// goroutine, before any of its frames is read. It returns what gets
	// the connection's frames, or nil when it closed the connection (the
	// frames that still arrive are dropped).
	Open(c *Conn) ConnHandler
}

// ConnHandler receives one connection's frames, in order, on its read
// goroutine: a slow handler holds that connection only.
type ConnHandler interface {
	// Frame is one frame of the client; binary says whether it came as a
	// binary (MessagePack) frame or as text (JSON).
	Frame(data []byte, binary bool)
	// Closed is called once when the connection is gone.
	Closed()
}

// KeepAlive are the WebSocket ping timings: every CheckInterval, a connection
// the server heard nothing from for InactivityTimeout gets a ping, and one
// that stays silent for PongTimeout after the ping is closed.
type KeepAlive struct {
	CheckInterval     time.Duration
	InactivityTimeout time.Duration
	PongTimeout       time.Duration
}

// DefaultKeepAlive are the timings the engine uses.
var DefaultKeepAlive = KeepAlive{
	CheckInterval:     20 * time.Second,
	InactivityTimeout: 30 * time.Second,
	PongTimeout:       30 * time.Second,
}

const (
	// EventLimit is how many pushed frames (events, broadcasts: Conn.Send)
	// may wait to be written to one authenticated connection; one more
	// closes it as a slow consumer. A memory cap: the frames of senders
	// that wait and terminal frames do not count against it.
	EventLimit = 1000
	// PreAuthQueueSize is the event limit of a TCP connection whose
	// certificate is not trusted (it may only pair): a few frames.
	PreAuthQueueSize = 16
	// WaitWindow is how many frames of senders that wait for room
	// (Conn.SendWait: rpc answers and calls, resync replays) may be queued
	// on one connection; past it they wait for the writer. A memory cap.
	WaitWindow = 32
	// PreAuthReadLimit bounds a frame read before the connection is
	// authenticated (pairing messages are small).
	PreAuthReadLimit = 64 << 10
	// DefaultMaxUnauthenticated is how many TCP connections with an
	// untrusted certificate (or none) may be open at once, and
	// DefaultMaxUnauthenticatedPerIP how many of them from one address;
	// beyond them a connection is refused before the WebSocket opens.
	DefaultMaxUnauthenticated      = 32
	DefaultMaxUnauthenticatedPerIP = 4
	// DefaultUnauthenticatedLimit is how long a connection may stay
	// unauthenticated (pairing) before it is closed.
	DefaultUnauthenticatedLimit = 10 * time.Minute
	// DefaultReadHeaderTimeout is how long a TCP client has for its TLS
	// handshake and its request's headers, on every listener.
	DefaultReadHeaderTimeout = 30 * time.Second
	// MaxHeaderBytes bounds a request's line and headers on every
	// listener: a WebSocket upgrade of the engine's clients, or a CONNECT,
	// is well under 1 KiB. net/http reads up to 4 KiB more before it
	// answers 431 itself; the CONNECT's handler answers 431 past it.
	MaxHeaderBytes = 4 << 10
	writeTimeout   = 30 * time.Second
)

// Config is what a Server needs.
type Config struct {
	// Identity is the engine's key and certificate (TLS).
	Identity *identity.Identity
	// Devices is the trusted-devices store: a TLS client whose certificate
	// is in it is a device.
	Devices *identity.Devices
	// SessionOf finds the session a local process belongs to, by its
	// ancestry (nil: none does). Such a process is admitted with the
	// session role.
	SessionOf func(pid int) (session string, ok bool)
	// JobOf finds the live plan agent's job a local process belongs to, by
	// its ancestry (nil: none does).
	// It is asked after SessionOf and before ProcessOf: such a process is
	// admitted with the session role and rpc.Principal.Job, with no
	// session, and reaches only mcp.call, which checks the job is still
	// alive on every call. A run's process whose job is not alive is left
	// to ProcessOf.
	JobOf func(pid int) (job string, ok bool)
	// ProcessOf finds whether a local process is one the engine runs for a
	// project (or a one-off run), by its ancestry (nil: none is), and
	// names its owner. Such a client is refused (CloseProjectProcess): the
	// process keeps the user's system permissions, not the engine's.
	ProcessOf func(pid int) (owner string, ok bool)
	// DelegatedCgroups is whether the engine runs with delegated cgroups
	// (platform.DetectCgroups found them when it started): SessionOf, JobOf
	// and ProcessOf then see a process that left its group's ancestry with
	// setsid too, and a desktop_app client is judged outside them all, so
	// what it sends is the user's word (rpc.Principal.UserOrigin).
	DelegatedCgroups bool
	// Handler speaks the protocol of the connections.
	Handler Handler
	// KeepAlive timings (DefaultKeepAlive when zero).
	KeepAlive KeepAlive
	// UnauthenticatedLimit (DefaultUnauthenticatedLimit when zero).
	UnauthenticatedLimit time.Duration
	// MaxFrameSize bounds a frame read from an authenticated client, from
	// its first one: the protocol's largest frame (PreAuthReadLimit when
	// zero).
	MaxFrameSize int64
	// MaxUnauthenticated and MaxUnauthenticatedPerIP cap the TCP
	// connections that are not authenticated (the defaults when zero).
	MaxUnauthenticated      int
	MaxUnauthenticatedPerIP int
	// AllowTLS12 lowers the TLS floor to 1.2 with ECDHE-ECDSA-AES-GCM, kept
	// ready in case a client cannot negotiate TLS 1.3.
	AllowTLS12 bool
	// ReadHeaderTimeout (DefaultReadHeaderTimeout when zero).
	ReadHeaderTimeout time.Duration
	// Connect serves a CONNECT request (the loopback tunnel,
	// ../protocol/schema/koewire/README.md) of a trusted device on a TLS listener, the
	// connection's first request; nil: none is served. It runs on the
	// request's goroutine and owns the connection, which no longer counts
	// for the HTTP server (Close does not close it). A CONNECT anywhere
	// else, on the local socket, without a trusted certificate, from a
	// connection served with an identity replaced since, or after another
	// request, is closed without an answer.
	Connect func(ConnectRequest)
	// Logger (discarded when nil). It never receives PINs or keys.
	Logger *slog.Logger
}

// ConnectRequest is a CONNECT of a trusted device, its connection taken
// over from the HTTP server.
type ConnectRequest struct {
	// Device is the trusted device whose certificate the connection
	// presented.
	Device identity.Device
	// Conn is the TLS connection, with no deadline; Reader reads it, with
	// what was read past the request.
	Conn   net.Conn
	Reader *bufio.Reader
	// Request is the request as read.
	Request *http.Request
	// Kind is the listener's (KindTCP or KindTailcat).
	Kind Kind
	// Current reports whether the connection was served with the engine's
	// identity as it is now: an identity.import after the CONNECT came
	// leaves its tunnel with nothing to stand on (CloseTLS).
	Current func() bool
}

// Server serves WebSocket connections on any number of listeners.
type Server struct {
	cfg  Config
	log  *slog.Logger
	http *http.Server

	mu        sync.Mutex
	conns     map[*Conn]struct{}
	listeners []net.Listener
	closed    bool
	// tunnelsClosed is set by CloseTunnels: no connection comes in through
	// remote access any more.
	tunnelsClosed bool
	// unauth counts the open TCP connections that are not authenticated,
	// in all and by remote address.
	unauth     int
	unauthByIP map[string]int

	// authTimers counts the pending unauthenticated-limit timers.
	authTimers atomic.Int64

	// tlsMu guards tlsCert and tlsCfg, the TLS of the identity last
	// presented (identityConfig).
	tlsMu   sync.Mutex
	tlsCert *tls.Certificate
	tlsCfg  *tls.Config

	wg sync.WaitGroup
}

// ErrServerClosed is returned by Serve after Close.
var ErrServerClosed = errors.New("transport: server closed")

// New makes a Server.
func New(cfg Config) (*Server, error) {
	if cfg.Identity == nil {
		return nil, errors.New("transport: no identity")
	}
	if cfg.Devices == nil {
		return nil, errors.New("transport: no trusted-devices store")
	}
	if cfg.Handler == nil {
		return nil, errors.New("transport: no handler")
	}
	if cfg.KeepAlive == (KeepAlive{}) {
		cfg.KeepAlive = DefaultKeepAlive
	}
	if cfg.UnauthenticatedLimit <= 0 {
		cfg.UnauthenticatedLimit = DefaultUnauthenticatedLimit
	}
	if cfg.MaxUnauthenticated <= 0 {
		cfg.MaxUnauthenticated = DefaultMaxUnauthenticated
	}
	if cfg.MaxUnauthenticatedPerIP <= 0 {
		cfg.MaxUnauthenticatedPerIP = DefaultMaxUnauthenticatedPerIP
	}
	if cfg.MaxFrameSize <= 0 {
		cfg.MaxFrameSize = PreAuthReadLimit
	}
	if cfg.ReadHeaderTimeout <= 0 {
		cfg.ReadHeaderTimeout = DefaultReadHeaderTimeout
	}
	log := cfg.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	s := &Server{
		cfg:        cfg,
		log:        log,
		conns:      map[*Conn]struct{}{},
		unauthByIP: map[string]int{},
	}
	s.http = &http.Server{
		Handler:           http.HandlerFunc(s.serveHTTP),
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		MaxHeaderBytes:    MaxHeaderBytes,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, netConnKey{}, c)
		},
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelDebug),
	}
	return s, nil
}

type netConnKey struct{}

// Config returns the server's configuration, with its defaults filled in.
func (s *Server) Config() Config { return s.cfg }

// PendingAuthTimers is how many unauthenticated-limit timers are pending
// (each unauthenticated connection has one until it ends).
func (s *Server) PendingAuthTimers() int64 { return s.authTimers.Load() }

// UnauthenticatedPlaces is how many unauthenticated places are taken (one
// per untrusted TCP connection until it ends).
func (s *Server) UnauthenticatedPlaces() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unauth
}

// Serve accepts connections on l (from ListenUnix or ListenTLS) until Close.
func (s *Server) Serve(l net.Listener) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		l.Close()
		return ErrServerClosed
	}
	s.listeners = append(s.listeners, l)
	s.mu.Unlock()
	err := s.http.Serve(l)
	if errors.Is(err, http.ErrServerClosed) {
		return ErrServerClosed
	}
	return err
}

// Close stops the listeners, closes every connection (going away) and waits
// for their goroutines.
func (s *Server) Close() error { return s.Shutdown("") }

// Shutdown is Close telling the clients why: reason goes in the close frame
// (going away, 1001) of every connection, so a client knows the engine is
// stopping and not a network failure. It is cut to the 123 bytes a close
// reason may have.
func (s *Server) Shutdown(reason string) error {
	reason = closeReason(reason)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	conns := make([]*Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	err := s.http.Close()
	for _, c := range conns {
		c.closeWith(websocket.StatusGoingAway, reason)
	}
	s.wg.Wait()
	return err
}

// CloseTunnels is Shutdown for the connections through remote access: the
// tunnel runs inside this process, so once it is closed nothing tells its
// clients. It returns when each one answered the close, or ctx ended.
func (s *Server) CloseTunnels(ctx context.Context, reason string) {
	reason = closeReason(reason)
	s.mu.Lock()
	s.tunnelsClosed = true
	var conns []*Conn
	for c := range s.conns {
		if c.peer.Principal.NodeKey != "" {
			conns = append(conns, c)
		}
	}
	s.mu.Unlock()
	for _, c := range conns {
		c.closeWith(websocket.StatusGoingAway, reason)
	}
	for _, c := range conns {
		select {
		case <-c.ended:
		case <-ctx.Done():
			return
		}
	}
}

// closeReason cuts r to 123 bytes without splitting a UTF-8 character.
func closeReason(r string) string {
	const max = 123
	if len(r) <= max {
		return r
	}
	r = r[:max]
	for len(r) > 0 && !utf8.ValidString(r) {
		r = r[:len(r)-1]
	}
	return r
}

// Conns returns the open connections that are not being closed.
func (s *Server) Conns() []*Conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Conn, 0, len(s.conns))
	for c := range s.conns {
		if !c.Closing() {
			out = append(out, c)
		}
	}
	return out
}

func (s *Server) register(c *Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.tunnelsClosed && c.peer.Principal.NodeKey != "" {
		return false
	}
	s.conns[c] = struct{}{}
	s.wg.Add(1)
	return true
}

func (s *Server) unregister(c *Conn) {
	s.mu.Lock()
	delete(s.conns, c)
	s.mu.Unlock()
}

// acquireUnauth takes a place for an unauthenticated TCP connection from
// ip; it reports false when the global or the per-address cap is reached.
func (s *Server) acquireUnauth(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unauth >= s.cfg.MaxUnauthenticated || s.unauthByIP[ip] >= s.cfg.MaxUnauthenticatedPerIP {
		return false
	}
	s.unauth++
	s.unauthByIP[ip]++
	return true
}

func (s *Server) releaseUnauth(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unauth--
	if s.unauthByIP[ip]--; s.unauthByIP[ip] <= 0 {
		delete(s.unauthByIP, ip)
	}
}

// serveHTTP upgrades a request on any listener to a WebSocket connection,
// admits it and runs it until it closes. A TCP client whose certificate is
// not trusted takes one of the unauthenticated places (or is refused when
// none is left), gets a small event limit and small frames, and is closed when it
// stays past the unauthenticated limit.
func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	nc, _ := r.Context().Value(netConnKey{}).(net.Conn)
	first := true
	if lc := limitConnOf(nc); lc != nil {
		first = lc.requests.Add(1) == 1
		// Accepted before its key lost the tunnel: closed without an answer.
		if !lc.keyAdmitted() {
			s.log.Info("tunnel connection refused: its node key is no longer admitted", "remote", r.RemoteAddr)
			panic(http.ErrAbortHandler)
		}
	}
	if r.Method == http.MethodConnect {
		s.serveConnect(w, r, nc, first)
		return
	}
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	lc, local := nc.(*localConn)
	var dev *identity.Device
	queue := EventLimit
	if !local {
		if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
			if d, ok := s.cfg.Devices.Lookup(r.TLS.PeerCertificates[0].Raw); ok {
				dev = &d
				if lc := limitConnOf(nc); lc != nil {
					lc.admitted()
				}
			}
		}
		if dev == nil {
			ip := pairing.RemoteIP(r.RemoteAddr)
			if !s.acquireUnauth(ip) {
				s.log.Warn("too many unauthenticated connections, refused", "remote", r.RemoteAddr)
				http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
				return
			}
			defer s.releaseUnauth(ip)
			queue = PreAuthQueueSize
		}
	}
	c := newConn(s, r.RemoteAddr, queue)
	ws, err := c.upgrade(w, r)
	if err != nil {
		c.cancel()
		s.log.Debug("websocket upgrade failed", "remote", r.RemoteAddr, "err", err)
		return
	}
	ws.SetReadLimit(PreAuthReadLimit)

	c.ws = ws
	if !local {
		c.served = servedWith(nc)
		if lc := limitConnOf(nc); lc != nil && lc.kind != "" {
			c.peer.Kind, c.peer.Principal.NodeKey = lc.kind, lc.nodeKey
			c.keyAdmitted = lc.keyAdmitted
		}
		if c.served != nil && len(c.served.Certificate) > 0 {
			c.peer.ServedCertificateDER = c.served.Certificate[0]
		}
	}
	if stream := limitConnOf(nc); stream != nil && !stream.attach(c) {
		_ = ws.CloseNow()
		return
	}
	if !s.register(c) {
		ws.Close(websocket.StatusGoingAway, "")
		return
	}
	defer s.wg.Done()
	go c.writeLoop()

	// Served with an identity replaced since the handshake: CloseTLS
	// ran before this connection was registered and could not see it.
	if s.staleIdentity(c) {
		s.log.Info("connection of the old identity, closed", "client", c.id, "remote", r.RemoteAddr)
		_ = ws.Close(websocket.StatusGoingAway, CloseIdentityChanged)
		c.finish()
		return
	}

	if local {
		// Koe-Client is only read on the local socket: on TCP the role is
		// the certificate's (admitTLS).
		declared := r.Header.Get(HeaderClient) == ClientDesktopApp
		if ok, reason := s.admitLocal(c, lc, declared); !ok {
			// Dropped like a peer of another user: no frame for it, only
			// the close's reason when there is one.
			if reason != "" {
				_ = ws.Close(websocket.StatusPolicyViolation, reason)
			}
			c.finish()
			return
		}
	} else {
		s.admitTLS(c, r, dev)
	}
	if c.Authenticated() {
		ws.SetReadLimit(s.cfg.MaxFrameSize)
	}
	c.handler = s.cfg.Handler.Open(c)
	if c.Authenticated() {
		c.startKeepAlive()
	} else {
		s.closeUnauthenticatedAfter(c, s.cfg.UnauthenticatedLimit)
	}
	c.readLoop()
	c.finish()
}

// closeUnauthenticatedAfter closes c (unauthenticated) after limit. The
// timer is stopped when the connection ends, so that it does not keep the
// connection in memory until it fires.
func (s *Server) closeUnauthenticatedAfter(c *Conn, limit time.Duration) {
	s.authTimers.Add(1)
	t := time.AfterFunc(limit, func() {
		s.authTimers.Add(-1)
		s.log.Info("unauthenticated connection timed out", "client", c.id, "remote", c.peer.Remote)
		c.Close()
	})
	context.AfterFunc(c.ctx, func() {
		if t.Stop() {
			s.authTimers.Add(-1)
		}
	})
}

// Observe the decrypted socket before WebSocket framing. Even a message
// reader can wait for a full buffer while bytes are still arriving.
type trafficUpgrade struct {
	http.ResponseWriter
	client *Conn
}

func (u trafficUpgrade) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	socket, rw, err := http.NewResponseController(u.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, err
	}
	return trafficSocket{socket, u.client}, rw, nil
}

type trafficSocket struct {
	net.Conn
	client *Conn
}

func (s trafficSocket) Read(p []byte) (int, error) {
	n, err := s.Conn.Read(p)
	if n > 0 {
		s.client.received()
	}
	return n, err
}

func (c *Conn) upgrade(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	return websocket.Accept(trafficUpgrade{w, c}, r, &websocket.AcceptOptions{
		// Browsers cannot reach the Unix socket, and on TCP only a client
		// with a trusted certificate (or one that pairs) gets anywhere.
		InsecureSkipVerify: true,
	})
}
