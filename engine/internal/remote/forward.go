// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/types/key"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/wire/koewire"
)

// DefaultForwardDialTimeout bounds how long a connection to a forward's
// port waits for the remote engine to answer inside the tunnel before it
// is closed.
const DefaultForwardDialTimeout = 30 * time.Second

const (
	// MaxForwardsPerConn bounds the forwards one local connection holds
	// open, and MaxForwards those of all of them: each is a port on
	// 127.0.0.1, and a client that opens forwards without closing them
	// gets rate_limited instead of more ports.
	MaxForwardsPerConn = 8
	MaxForwards        = 32
	// MaxForwardConns bounds the connections to one forward's port
	// carried at once: any process of the machine may connect to it (each
	// still needs a device's certificate to reach the remote engine's
	// KoeWire), and those over the cap are closed at once.
	MaxForwardConns = 16
	// MaxForwardTunnelConns is MaxForwardConns for a forward of tunnels
	// (remote.forward's tunnels): each of its connections carries one
	// loopback tunnel, and a page opens many at once.
	MaxForwardTunnelConns = 64
)

// forwards are the engine's local forwards (remote.forward): a port on
// 127.0.0.1 each, whose connections go untouched to a remote engine's TLS
// port inside the tunnel, so that a desktop app with no Tailcat of its own
// reaches it with its usual mTLS. Each forward dials with the key of the
// local client that opened it (its identity),
// or the engine's legacy client key; the forwards to one address with one
// key share a Tailcat client, which a new KoeWire connection replaces (use).
type forwards struct {
	s *Service

	mu   sync.Mutex
	next int
	byID map[string]*forward
	// clients are the shared Tailcat clients by clientRef.
	clients map[string]*sharedClient
	closed  bool

	keyMu sync.Mutex
	key   key.NodePrivate
}

// sharedClient is the Tailcat client of the forwards to one address with
// one key, and how many of them are open.
type sharedClient struct {
	cl   *tailcat.Client
	refs int
	// next makes the client that replaces cl.
	next func() *tailcat.Client
	// used says cl was given to a connection.
	used bool
	// ready is closed once the client cl replaces is closed: the two have
	// the same node key, and a relay delivers to only one.
	ready chan struct{}
	// ctx ends with cl.
	ctx  context.Context
	stop context.CancelFunc
}

func newSharedClient(next func() *tailcat.Client) *sharedClient {
	ctx, stop := context.WithCancel(context.Background())
	return &sharedClient{cl: next(), next: next, ready: make(chan struct{}), ctx: ctx, stop: stop}
}

func (sc *sharedClient) close() {
	sc.stop()
	sc.cl.Close()
}

// forward is one forward: its listener, the connection that opened it
// (owner) and the connections it carries.
type forward struct {
	id   string
	addr string
	// ref is its shared client's key in forwards.clients.
	ref   string
	owner rpc.Conn
	l     net.Listener
	// server is the remote engine's node key.
	server key.NodePublic
	// tunnels says it carries loopback tunnels, not KoeWire connections.
	tunnels bool
	// uses counts the connections being dialled or carried, under
	// forwards.mu.
	uses int
	ctx  context.Context
	stop context.CancelFunc
	// unwatch stops watching the owner's connection.
	unwatch func() bool

	streams int // established Tailcat streams, under mu
	// carrier is the client of the latest stream, and direct reads its path;
	// both under mu.
	carrier *sharedClient
	direct  func() (bool, bool)
	mu      sync.Mutex
	conns   map[net.Conn]struct{}
	// maxConns is the connections to the port carried at once:
	// MaxForwardConns, or MaxForwardTunnelConns for a forward of tunnels.
	maxConns int
	// locals counts the connections to the port being carried (maxConns);
	// full says the refusal was logged.
	locals int
	full   bool
}

func newForwards(s *Service) *forwards {
	return &forwards{s: s, byID: map[string]*forward{}, clients: map[string]*sharedClient{}}
}

// clientKey is the engine's client node key, loaded (or made) once.
func (f *forwards) clientKey() (key.NodePrivate, error) {
	f.keyMu.Lock()
	defer f.keyMu.Unlock()
	if !f.key.IsZero() {
		return f.key, nil
	}
	k, err := tailcatnet.ClientKey(f.s.cfg.StateDir)
	if err != nil {
		return key.NodePrivate{}, err
	}
	f.key = k
	return k, nil
}

// admitLocked refuses a new forward while the engine stops or over the
// caps. Called with f.mu held.
func (f *forwards) admitLocked(owner rpc.Conn) error {
	if f.closed {
		return rpc.New(koewire.RPCErrorCodeUnavailable, "the engine is stopping")
	}
	return f.capLocked(owner)
}

// keyFor is the client node key of a local client identity, made on first
// use (tailcatnet.ClientKeyFor), as KoeWire's error when it cannot be had.
func (f *forwards) keyFor(identity string) (key.NodePrivate, error) {
	log := f.s.log
	k, err := tailcatnet.ClientKeyFor(f.s.cfg.StateDir, identity, time.Now(), func(format string, args ...any) {
		log.Warn(fmt.Sprintf(format, args...))
	})
	switch {
	case err == nil:
		return k, nil
	case errors.Is(err, tailcatnet.ErrBadIdentity):
		return key.NodePrivate{}, rpc.New(koewire.RPCErrorCodeInvalidParams, "identity is not the SHA-256 of a certificate in lower-case hex")
	case errors.Is(err, tailcatnet.ErrTooManyClients):
		return key.NodePrivate{}, rpc.Errorf(koewire.RPCErrorCodeRateLimited, "at most %d local clients have a key of their own", tailcatnet.MaxClientIdentities)
	}
	f.s.log.Error("a local client's Tailcat key cannot be read", "err", err)
	return key.NodePrivate{}, rpc.New(koewire.RPCErrorCodeInternal, "the engine's Tailcat client keys cannot be read")
}

// forwardKey is remote.forward_key: a local client's public key, for it
// to register with remote engines.
func (f *forwards) forwardKey(c rpc.Call, p *koewire.RemoteForwardKeyParams) (*koewire.RemoteForwardKeyResult, error) {
	if c.Principal == nil || !c.Principal.Local {
		return nil, rpc.Errorf(koewire.RPCErrorCodeUnauthorized, "%s is only accepted over the engine's local socket", koewire.RPCRemoteForwardKey)
	}
	k, err := f.keyFor(p.Identity)
	if err != nil {
		return nil, err
	}
	return &koewire.RemoteForwardKeyResult{NodeKey: k.Public().String()}, nil
}

// publicKey is the client key's public half as KoeWire carries it
// (RemoteStatus.forward_node_key), "" when the key cannot be read: the
// legacy client key. Removal condition: it is removed when no in-repo client
// sends remote.forward without identity or reads forward_node_key, that is,
// when the Mac app's EngineForwardTunnel.open and
// EngineRemoteForward.forwardNodeKey and the desktop app's
// RemoteForwards.params always send identity. Then the engine answers
// invalid_params to a forward without identity, and forward_node_key leaves
// the schema.
func (f *forwards) publicKey() string {
	k, err := f.clientKey()
	if err != nil {
		f.s.log.Warn("the engine's Tailcat client key cannot be read", "err", err)
		return ""
	}
	return k.Public().String()
}

// ownKey is the public key of the engine's own address: the running
// tunnel's, or the saved one's.
func (f *forwards) ownKey() (key.NodePublic, bool) {
	if n := f.s.Node(); n != nil {
		return n.PublicKey(), true
	}
	return tailcatnet.ServerKey(f.s.cfg.StateDir)
}

// open is remote.forward.
func (f *forwards) open(c rpc.Call, p *koewire.RemoteForwardParams) (*koewire.RemoteForwardResult, error) {
	if c.Principal == nil || !c.Principal.Local {
		return nil, rpc.Errorf(koewire.RPCErrorCodeUnauthorized, "%s is only accepted over the engine's local socket", koewire.RPCRemoteForward)
	}
	ci, err := tailcatnet.ParseAddress(p.Address)
	if err != nil {
		return nil, rpc.New(koewire.RPCErrorCodeInvalidParams, "address is not a Tailcat address")
	}
	if own, ok := f.ownKey(); ok && ci.ServerPublic.NodePublic == own {
		return nil, rpc.New(koewire.RPCErrorCodeInvalidParams, "address is this engine's own")
	}
	// Refused before an identity's key is made, so that a forward refused
	// takes none of MaxClientIdentities' places; checked again below.
	f.mu.Lock()
	err = f.admitLocked(c.Conn)
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	// A forward without identity dials with the legacy client key. Removal
	// condition: it is removed when no in-repo client sends remote.forward
	// without identity or reads forward_node_key, that is, when the Mac app's
	// EngineForwardTunnel.open and EngineRemoteForward.forwardNodeKey and the
	// desktop app's RemoteForwards.params always send identity. Then the engine
	// answers invalid_params to a forward without identity, and forward_node_key
	// leaves the schema.
	var k key.NodePrivate
	if p.Identity != nil && *p.Identity != "" {
		if k, err = f.keyFor(*p.Identity); err != nil {
			return nil, err
		}
	} else if k, err = f.clientKey(); err != nil {
		f.s.log.Error("cannot open a forward: the engine's Tailcat client key cannot be read", "err", err)
		return nil, rpc.New(koewire.RPCErrorCodeInternal, "the engine's Tailcat client key cannot be read")
	}
	ref := clientRef(p.Address, k)
	// The caps are checked and the port opened under f.mu, so that two
	// requests at once cannot both take the last place.
	f.mu.Lock()
	if err := f.admitLocked(c.Conn); err != nil {
		f.mu.Unlock()
		return nil, err
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		f.mu.Unlock()
		f.s.log.Error("cannot open a forward", "err", err)
		return nil, rpc.New(koewire.RPCErrorCodeInternal, "cannot listen on 127.0.0.1")
	}
	f.next++
	ctx, stop := context.WithCancel(context.Background())
	fw := &forward{
		id:       "fwd-" + strconv.Itoa(f.next),
		addr:     p.Address,
		ref:      ref,
		owner:    c.Conn,
		l:        l,
		server:   ci.ServerPublic.NodePublic,
		ctx:      ctx,
		stop:     stop,
		maxConns: MaxForwardConns,
		conns:    map[net.Conn]struct{}{},
	}
	f.acquireLocked(ref, p.Address, k)
	if p.Tunnels != nil && *p.Tunnels {
		fw.tunnels = true
		fw.maxConns = MaxForwardTunnelConns
	}
	// The forward lives as long as the connection that opened it (at once
	// if that one is gone already). unwatch is set before fw is published
	// under f.mu: the close it runs takes f.mu, and shut reads unwatch
	// after that.
	fw.unwatch = context.AfterFunc(c.Conn.Context(), func() { f.close(fw.id, nil) })
	f.byID[fw.id] = fw
	f.mu.Unlock()
	port := l.Addr().(*net.TCPAddr).Port
	f.s.log.Info("remote forward opened", "forward", fw.id, "port", port, "max_conns", fw.maxConns)
	go f.serve(fw)
	return &koewire.RemoteForwardResult{ForwardID: fw.id, Port: int64(port)}, nil
}

// capLocked refuses a new forward of owner over MaxForwardsPerConn or
// MaxForwards. Called with f.mu held.
func (f *forwards) capLocked(owner rpc.Conn) error {
	if len(f.byID) >= MaxForwards {
		return rpc.Errorf(koewire.RPCErrorCodeRateLimited, "too many forwards open: at most %d in all; close one first", MaxForwards)
	}
	mine := 0
	for _, fw := range f.byID {
		if fw.owner == owner {
			mine++
		}
	}
	if mine >= MaxForwardsPerConn {
		return rpc.Errorf(koewire.RPCErrorCodeRateLimited, "too many forwards open: at most %d per connection; close one first", MaxForwardsPerConn)
	}
	return nil
}

// clientRef is the shared client of the forwards to addr with key k.
func clientRef(addr string, k key.NodePrivate) string {
	return addr + " " + k.Public().String()
}

// acquireLocked counts one more forward on the shared client ref, to addr
// with k, made when there is none yet. Called with f.mu held.
func (f *forwards) acquireLocked(ref, addr string, k key.NodePrivate) {
	sc := f.clients[ref]
	if sc == nil {
		log := f.s.log
		sc = newSharedClient(func() *tailcat.Client {
			return tailcatnet.NewClient(addr, k, f.s.cfg.DERPMapURL, func(format string, args ...any) {
				log.Debug("tailcat client: " + fmt.Sprintf(format, args...))
			})
		})
		close(sc.ready)
		f.clients[ref] = sc
	}
	sc.refs++
}

// use is the client for a new connection of fw, and done, which says that
// connection is over; ok is false when fw is closed.
//
// A Tailcat client announces itself to the engine once in its life, and an
// engine that restarted knows only the clients that announced themselves to
// it. A new KoeWire connection when no other is left is the app coming back,
// maybe to another run of the engine, so it gets a new client, as in the
// phones' apps. The loopback tunnels belong to the KoeWire connection: they
// use its client, and end with it.
func (f *forwards) use(fw *forward) (sc *sharedClient, done func(), ok bool) {
	f.mu.Lock()
	sc = f.clients[fw.ref]
	if sc == nil || f.byID[fw.id] != fw {
		f.mu.Unlock()
		return nil, nil, false
	}
	var old *sharedClient
	if sc.used && !f.inUseLocked(fw.ref, !fw.tunnels) {
		old = sc
		sc = newSharedClient(old.next)
		sc.refs = old.refs
		f.clients[fw.ref] = sc
	}
	sc.used = true
	fw.uses++
	f.mu.Unlock()
	if old != nil {
		old.close()
		close(sc.ready)
	}
	<-sc.ready
	return sc, sync.OnceFunc(func() {
		f.mu.Lock()
		fw.uses--
		f.mu.Unlock()
	}), true
}

// inUseLocked says whether an open forward on ref has a connection; with
// koewire, one that is not a loopback tunnel. Called with f.mu held.
func (f *forwards) inUseLocked(ref string, koewire bool) bool {
	for _, fw := range f.byID {
		if fw.ref == ref && fw.uses > 0 && !(koewire && fw.tunnels) {
			return true
		}
	}
	return false
}

// route samples only an established stream of the caller's forward.
// Keep the shared client alive until Status returns.
func (f *forwards) route(c rpc.Call, p *koewire.RemoteForwardRouteParams) (*koewire.RemoteForwardRouteResult, error) {
	if c.Principal == nil || !c.Principal.Local {
		return nil, rpc.Errorf(koewire.RPCErrorCodeUnauthorized, "%s is only accepted over the engine's local socket", koewire.RPCRemoteForwardRoute)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	fw := f.byID[p.ForwardID]
	if fw == nil || fw.owner != c.Conn {
		return nil, rpc.New(koewire.RPCErrorCodeNotFound, "no such forward of this connection")
	}
	fw.mu.Lock()
	defer fw.mu.Unlock()
	route := koewire.ForwardRouteUndetermined
	// A replaced client is closed, or about to be.
	if fw.streams > 0 && fw.carrier == f.clients[fw.ref] {
		if direct, ok := fw.direct(); ok {
			if direct {
				route = koewire.ForwardRouteDirect
			} else {
				route = koewire.ForwardRouteRelay
			}
		}
	}
	return &koewire.RemoteForwardRouteResult{Route: route}, nil
}

// closeRequest is remote.forward_close: only the connection that opened a
// forward closes it.
func (f *forwards) closeRequest(c rpc.Call, p *koewire.RemoteForwardCloseParams) (*koewire.RemoteForwardCloseResult, error) {
	if c.Principal == nil || !c.Principal.Local {
		return nil, rpc.Errorf(koewire.RPCErrorCodeUnauthorized, "%s is only accepted over the engine's local socket", koewire.RPCRemoteForwardClose)
	}
	if !f.close(p.ForwardID, c.Conn) {
		return nil, rpc.New(koewire.RPCErrorCodeNotFound, "no such forward of this connection")
	}
	return &koewire.RemoteForwardCloseResult{}, nil
}

// close closes forward id when owner opened it (any owner when nil): its
// port stops listening and its connections close. It reports whether
// there was such a forward.
func (f *forwards) close(id string, owner rpc.Conn) bool {
	f.mu.Lock()
	fw := f.byID[id]
	if fw == nil || (owner != nil && fw.owner != owner) {
		f.mu.Unlock()
		return false
	}
	delete(f.byID, id)
	var drop *sharedClient
	if sc := f.clients[fw.ref]; sc != nil {
		if sc.refs--; sc.refs <= 0 {
			delete(f.clients, fw.ref)
			drop = sc
		}
	}
	f.mu.Unlock()
	fw.shut()
	if drop != nil {
		drop.close()
	}
	f.s.log.Info("remote forward closed", "forward", id)
	return true
}

// closeAll closes every forward for good (the engine stops).
func (f *forwards) closeAll() {
	f.mu.Lock()
	f.closed = true
	ids := make([]string, 0, len(f.byID))
	for id := range f.byID {
		ids = append(ids, id)
	}
	f.mu.Unlock()
	for _, id := range ids {
		f.close(id, nil)
	}
}

// shut stops the listener and the connections of fw.
func (fw *forward) shut() {
	if fw.unwatch != nil {
		fw.unwatch()
	}
	fw.stop()
	fw.l.Close()
	fw.mu.Lock()
	for c := range fw.conns {
		c.Close()
	}
	fw.conns = nil
	fw.mu.Unlock()
}

// track adds c to fw's connections; false once fw is shut (c is closed).
func (fw *forward) track(c net.Conn) bool {
	fw.mu.Lock()
	defer fw.mu.Unlock()
	if fw.conns == nil {
		c.Close()
		return false
	}
	fw.conns[c] = struct{}{}
	return true
}

// take counts one more connection to the port being carried; not ok when
// fw.maxConns are already, with first on the first refusal until
// there is room again (it is logged once).
func (fw *forward) take() (ok, first bool) {
	fw.mu.Lock()
	defer fw.mu.Unlock()
	if fw.locals >= fw.maxConns {
		first = !fw.full
		fw.full = true
		return false, first
	}
	fw.locals++
	return true, false
}

// release is take's undo, when a carried connection ends.
func (fw *forward) release() {
	fw.mu.Lock()
	defer fw.mu.Unlock()
	fw.locals--
	fw.full = false
}

func (fw *forward) untrack(c net.Conn) {
	fw.mu.Lock()
	defer fw.mu.Unlock()
	delete(fw.conns, c)
}

// serve carries each connection to fw's port to the remote engine. When
// its port stops taking connections, fw closes: also when nobody closed it
// (Accept failed), so that its port refuses rather than holds connections
// nobody carries, and the client that asked for it asks for another.
func (f *forwards) serve(fw *forward) {
	for {
		local, err := fw.l.Accept()
		if err != nil {
			if f.close(fw.id, nil) {
				f.s.log.Warn("remote forward: its port stopped taking connections; closed", "forward", fw.id, "err", err)
			}
			return
		}
		if !fw.track(local) {
			return
		}
		if ok, first := fw.take(); !ok {
			fw.untrack(local)
			local.Close()
			if first {
				f.s.log.Warn("remote forward: too many connections to its port at once; the new ones are closed", "forward", fw.id, "max", fw.maxConns)
			}
			continue
		}
		go f.carry(fw, local)
	}
}

// carry opens a stream to the remote engine's TLS port inside the tunnel
// (always pairlink.DefaultPort) and copies bytes both ways; the TLS inside
// is the app's with the remote engine, untouched. A remote that does not
// answer closes local, and so does the end of the client that carries it.
func (f *forwards) carry(fw *forward, local net.Conn) {
	defer fw.release()
	defer fw.untrack(local)
	sc, done, ok := f.use(fw)
	if !ok {
		local.Close()
		return
	}
	defer done()
	ctx, cancel := context.WithTimeout(fw.ctx, f.s.cfg.ForwardDialTimeout)
	unwatch := context.AfterFunc(sc.ctx, cancel)
	var remote net.Conn
	var err error
	if dial := f.s.cfg.ForwardDial; dial != nil {
		remote, err = dial(ctx)
	} else {
		remote, err = sc.cl.DialTCPPort(ctx, pairlink.DefaultPort)
	}
	unwatch()
	cancel()
	if err != nil {
		local.Close()
		if fw.ctx.Err() == nil && sc.ctx.Err() == nil {
			f.s.log.Warn("remote forward: the remote engine does not answer", "forward", fw.id, "err", err)
		}
		return
	}
	if !fw.track(remote) {
		local.Close()
		return
	}
	defer fw.untrack(remote)
	defer context.AfterFunc(sc.ctx, func() {
		local.Close()
		remote.Close()
	})()
	if f.s.cfg.ForwardDial == nil {
		fw.mu.Lock()
		fw.streams++
		fw.carrier = sc
		fw.direct = func() (bool, bool) { return tailcatnet.ClientDirect(sc.cl, fw.server) }
		fw.mu.Unlock()
		defer func() { fw.mu.Lock(); fw.streams--; fw.mu.Unlock() }()
	}
	if tcp, ok := local.(*net.TCPConn); ok && !fw.tunnels {
		local = &koewireConn{TCPConn: tcp, ended: done}
	}
	tailcat.ProxyConns(local, remote)
}

// koewireConn is the app's side of a KoeWire connection. The connection is
// over once the app closes it: an engine that is gone would never close its
// own side.
type koewireConn struct {
	*net.TCPConn
	ended func()
}

// WriteTo is what io.Copy reads the connection with.
func (c *koewireConn) WriteTo(w io.Writer) (int64, error) {
	defer c.ended()
	return c.TCPConn.WriteTo(w)
}
