// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strconv"
	"sync"

	"koecode.ai/engine/internal/localnet"
	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/wire/koewire"
)

// tcpMode is how `koecode serve` opens its TCP port for devices.
type tcpMode int

const (
	// tcpNone: no TCP port, ever (--listen none).
	tcpNone tcpMode = iota
	// tcpImmediate: the port opens when the engine starts, and a start that
	// cannot listen fails (a headless engine, --embedded with an explicit
	// --listen, as the desktop app starts it, or --embedded anywhere but
	// macOS).
	tcpImmediate
	// tcpDeferred: the Mac app's own engine (--embedded without --listen,
	// on macOS) opens its port only while it holds the identity the app
	// handed over (identity.import): devices reach it with the app's
	// certificate.
	tcpDeferred
)

// tcpRetryHint is what makes a port that could not listen try again, for
// its warning: nothing else does.
const tcpRetryHint = "the next local_network.set, the Mac app's next identity.import or a restart of the engine"

// tcpPlan is how serve's flags open the TCP port, and on which address, on
// the system the flags were read on.
func (o serveOptions) tcpPlan() (tcpMode, string) {
	return o.tcpPlanOn(o.system)
}

// tcpPlanOn is tcpPlan on system (a runtime.GOOS). Only on macOS does
// --embedded without --listen wait for the Mac app's hand-over
// (tcpDeferred); elsewhere the engine of the desktop app listens from the
// start, on --listen or DefaultListen, as a headless engine does.
func (o serveOptions) tcpPlanOn(system string) (tcpMode, string) {
	switch {
	case o.listen == listenNone:
		return tcpNone, ""
	case o.embedded && !o.listenSet && system == handoverSystem:
		if o.handoverListen == listenNone {
			return tcpNone, ""
		}
		return tcpDeferred, o.handoverListen
	default:
		return tcpImmediate, o.listen
	}
}

// tcpPort is the engine's TCP port for devices: it opens
// it when the engine starts or, deferred, once the Mac app's identity is
// imported. The user's setting
// of connections from the local network (localnet, local_network.set)
// keeps it closed while it is off, and opens and closes it while the
// engine runs. An address is tried once at the start (deferred: with the
// identity already imported), once per identity.import and once per
// local_network.set that turns it on: one taken is held by another
// program, which no retry frees, so it stays reported (awaiting_port, and
// one warning per attempt) until the next of those. Only an immediate port
// that cannot listen at the start fails the start.
type tcpPort struct {
	mode tcpMode
	addr string
	// imported says whether the engine holds an identity handed over by the
	// Mac app (appimport.Handover.Imported).
	imported  func() bool
	configDir string
	srv       *server.Server
	log       *slog.Logger
	// listen opens a listener on an address: the server's ListenTLS,
	// through serveHooks.listenTCP in tests.
	listen func(addr string) (net.Listener, error)

	mu sync.Mutex
	// lanOn is the user's setting of connections from the local network
	// (localnet.Settings.On): while off, the port stays closed.
	lanOn      bool
	additional string
	hosts      pairlink.LinkHosts
	// wanted: deferred, the engine holds an imported identity and wants
	// the port (listening, or the address taken at its last attempt).
	wanted bool
	closed bool
	l      net.Listener
	bound  string
	// keptAddr and keptBound release the configured port and the port
	// listened on from the engine's kept ports (loopback.EngineReserved):
	// no loopback tunnel reaches the engine's own TCP port, even while it
	// waits for it.
	keptAddr, keptBound func()
}

func newTCPPort(mode tcpMode, addr string, imported func() bool, lanOn bool, configDir string, log *slog.Logger) *tcpPort {
	p := &tcpPort{mode: mode, addr: addr, imported: imported, lanOn: lanOn, configDir: configDir, log: log, keptAddr: func() {}, keptBound: func() {}}
	if mode != tcpNone {
		p.keptAddr = loopback.EngineReserved.Keep(portOfAddr(addr))
	}
	return p
}

// portOfAddr is the port of a host:port, 0 when it has none.
func portOfAddr(addr string) int {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(port)
	return n
}

// bind installs the listener after the server has been built.
func (p *tcpPort) bind(srv *server.Server, hook func(addr string, listen func(string) (net.Listener, error)) (net.Listener, error)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.srv = srv
	p.listen = srv.ListenTLS
	if hook != nil {
		p.listen = func(addr string) (net.Listener, error) { return hook(addr, srv.ListenTLS) }
	}
}

// start opens the port as the flags say: at once (an error ends the
// start), or, deferred, when the engine already holds an imported identity
// (one attempt: the address taken is no error, it is reported). With
// connections from the local network off it opens nothing.
func (p *tcpPort) start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mode != tcpNone && !p.lanOn {
		p.log.Info("TCP closed: connections from the local network are turned off (local_network.set)", "address", p.addr)
		if p.mode == tcpDeferred && p.imported() {
			p.wanted = true
		}
		return nil
	}
	switch p.mode {
	case tcpImmediate:
		l, err := p.listen(p.addr)
		if err != nil {
			return err
		}
		p.listening(l)
	case tcpDeferred:
		if p.imported() {
			p.wanted = true
			p.tryLocked("start")
		} else {
			p.log.Info("TCP waiting for the Mac app's identity", "address", p.addr)
		}
	}
	return nil
}

// Status is where the port stands (engine.tcp_status).
func (p *tcpPort) Status() koewire.TcpStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.statusLocked()
}

func (p *tcpPort) statusLocked() koewire.TcpStatus {
	switch {
	case p.mode == tcpNone:
		return koewire.TcpStatus{State: koewire.TcpStateNone}
	case p.l != nil:
		return koewire.TcpStatus{State: koewire.TcpStateListening, Address: new(p.bound)}
	case !p.lanOn:
		return koewire.TcpStatus{State: koewire.TcpStateOff, Address: new(p.addr)}
	case p.mode == tcpDeferred && !p.wanted:
		return koewire.TcpStatus{State: koewire.TcpStateAwaitingIdentity, Address: new(p.addr)}
	default:
		return koewire.TcpStatus{State: koewire.TcpStateAwaitingPort, Address: new(p.addr)}
	}
}

// address is where the port listens now, "" when it does not.
func (p *tcpPort) address() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.l == nil {
		return ""
	}
	return p.bound
}

// IdentityImported opens a deferred port, trying once before it returns.
// A port whose address was taken tries again. A port
// already open stays: each handshake presents the identity as it is then.
func (p *tcpPort) IdentityImported() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mode != tcpDeferred || p.closed || p.l != nil {
		return
	}
	p.wanted = true
	if p.lanOn {
		p.tryLocked("identity.import")
	}
}

func (p *tcpPort) read() server.DirectState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return server.DirectState{Enabled: p.lanOn, AdditionalAddress: p.additional, TCP: p.statusLocked(), Port: portOfAddr(p.bound), Hosts: p.hosts}
}

// apply persists the patch before touching the listener. Only an explicit
// switch change may retry a bind or retire a listener.
func (p *tcpPort) apply(patch localnet.Settings) (net.Listener, error) {
	p.mu.Lock()
	saved, err := localnet.Update(p.configDir, patch, p.log)
	if err != nil {
		p.mu.Unlock()
		return nil, err
	}
	if saved.AdditionalAddress != nil {
		p.additional = *saved.AdditionalAddress
	}
	if patch.Enabled == nil {
		p.mu.Unlock()
		return nil, nil
	}
	p.lanOn = *patch.Enabled
	if p.lanOn {
		defer p.mu.Unlock()
		wants := p.mode == tcpImmediate || (p.mode == tcpDeferred && p.wanted)
		if wants && !p.closed && p.l == nil {
			p.tryLocked("local_network.set")
		}
		return nil, nil
	}
	l := p.detachLocked()
	p.mu.Unlock()
	if p.closeListener(l) {
		p.log.Info("TCP closed: connections from the local network were turned off", "address", p.addr)
		return l, nil
	}
	return nil, nil
}

// detachLocked takes the listener out of the port, which no longer
// announces it, for closeListener once p.mu is released; nil when none.
func (p *tcpPort) detachLocked() net.Listener {
	l := p.l
	p.l, p.bound = nil, ""
	p.keptBound()
	p.keptBound = func() {}
	return l
}

// closeListener closes l, a listener detachLocked took out; whether there
// was one.
func (p *tcpPort) closeListener(l net.Listener) bool {
	if l == nil {
		return false
	}
	// A TCP listener's socket is closed by Close itself: the address is
	// free once it returns.
	if err := l.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		p.log.Warn("TCP listener not closed cleanly", "address", l.Addr().String(), "err", err)
	}
	return true
}

// close makes the port open nothing more (the engine stops); the server's
// shutdown closes the listener.
func (p *tcpPort) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.keptAddr()
	p.keptBound()
}

// tryLocked listens on the address once, at the event named by when; a failure is one warning naming the address, the error and what
// tries again.
func (p *tcpPort) tryLocked(when string) {
	l, err := p.listen(p.addr)
	if err != nil {
		p.log.Warn("TCP address not available: another program holds it; the port stays closed until "+tcpRetryHint,
			"address", p.addr, "err", err, "attempt", when)
		return
	}
	p.listening(l)
}

// listening serves l and announces its port in the pairing link.
func (p *tcpPort) listening(l net.Listener) {
	p.l, p.bound = l, l.Addr().String()
	p.keptBound()
	p.keptBound = loopback.EngineReserved.Keep(portOfAddr(p.bound))
	p.log.Info("TCP with mTLS listening", "address", p.bound)
	go func() {
		err := p.srv.Serve(l)
		p.mu.Lock()
		stopped := p.l == l && !p.closed
		if stopped {
			p.detachLocked()
		}
		p.mu.Unlock()
		if stopped {
			p.srv.RefreshDirect()
		}
		if err != nil && !errors.Is(err, server.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			p.log.Error("listener stopped", "addr", l.Addr().String(), "err", err)
		}
	}()
}

// watchDirect re-arms system notifications before reading addresses. Keep
// that reading across window and registration callbacks (on Darwin it
// includes a call to scutil).
func (e *engine) watchDirect(hosts func(context.Context) pairlink.LinkHosts) func() {
	if hosts == nil {
		hosts = pairlink.DiscoverHosts
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var change <-chan struct{}
	read := func() {
		if monitor, ok := e.network.(interface{ AddressChange() <-chan struct{} }); ok {
			change = monitor.AddressChange()
		}
		found := hosts(ctx)
		e.tcp.mu.Lock()
		e.tcp.hosts = found
		e.tcp.mu.Unlock()
	}
	read()
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-change:
				read()
				e.discovery.NetworkChanged()
			case <-e.discovery.Changed():
			}
			e.srv.RefreshDirect()
		}
	}()
	return func() { cancel(); <-done }
}
