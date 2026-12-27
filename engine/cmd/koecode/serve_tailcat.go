// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"fmt"
	"net"
	"strconv"

	"tailscale.com/tailcfg"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/remote"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/wire/koewire"
)

// tailcatRelay is the relay of `serve --tailcat-derp host[:port]`, a DERP
// server of our own; insecure skips its
// certificate check (a local derper in tests only).
func tailcatRelay(hostPort string, insecure bool) (*tailcfg.DERPRegion, error) {
	if hostPort == "" {
		return nil, nil
	}
	host, port := hostPort, 0
	if h, p, err := net.SplitHostPort(hostPort); err == nil {
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 || n > 65535 {
			return nil, fmt.Errorf("--tailcat-derp is not valid: %q", hostPort)
		}
		host, port = h, n
	}
	region := tailcatnet.RelayRegion(host, port)
	region.Nodes[0].InsecureForTests = insecure
	return region, nil
}

// awaitsIdentity reports whether the engine serves nothing through Tailcat
// until it holds the Mac app's identity: the Mac app's own engine
// (--embedded without --listen, on macOS) before identity.import.
func (o serveOptions) awaitsIdentity() bool {
	return o.embedded && !o.listenSet && o.system == handoverSystem
}

// newRemote makes the engine's remote access service (remote.*): on unless
// the user turned it off, serving the TLS port inside the tunnel with the
// engine's own TLS and admission; on by default, only while a device is
// paired or pairing.
func (e *engine) newRemote(o serveOptions, hooks serveHooks) error {
	region := hooks.tailcatRegion
	if region == nil {
		var err error
		if region, err = tailcatRelay(o.tailcatDERP, o.tailcatInsecure); err != nil {
			return err
		}
	}
	// The relay map is what the command was given (o.relays: KoeCode's
	// from main, none in a test, which brings its own relay or map).
	e.remote = remote.New(remote.Config{
		ConfigDir:     e.dirs.Config,
		StateDir:      e.dirs.State,
		Port:          pairlink.DefaultPort,
		Region:        region,
		DERPMapURL:    o.tailcatDERPMap,
		Relays:        o.relays,
		AwaitIdentity: o.awaitsIdentity(),
		HasIdentity:   e.handover.Imported(),
		// Its end, with why, is the remote service's: it logs it and, when
		// it did not take the tunnel down itself, starts a new one.
		Serve: func(l net.Listener, keyOf func(net.Addr) string, admits func(string) bool) error {
			if hooks.tunnelListener != nil {
				l = hooks.tunnelListener(l, keyOf)
			}
			return e.srv.Serve(e.srv.WrapTunnel(l, keyOf, e.remote.Bound, admits))
		},
		// The tunnel of a revoked key goes once the connections inside have ended.
		EndTunnel: e.srv.EndTunnel,
		// remote.set and remote.rotate through the tunnel they take down
		// close it once their caller's connection has ended.
		EndCaller: e.srv.EndCaller,
		Devices:   e.devices,
		WindowOpen: func() bool {
			_, open := e.pairing.Current()
			return open
		},
		Pairing:  func() bool { return e.pairing.Active() },
		Publish:  enginePublisher(e.mgr),
		Logger:   e.log,
		RetryMin: hooks.remoteRetry,

		ForwardDialTimeout: hooks.forwardDial,
		ForwardDial:        hooks.forwardRemote,
	})
	remote.Register(e.srv.Registry(), e.remote)
	return nil
}

// tailcatAddress is the engine's Tailcat address for the pairing link,
// empty while it has none; while the tunnel is starting it waits for it,
// up to ctx (pairing.Config.Tailcat).
func (e *engine) tailcatAddress(ctx context.Context, wait bool) (string, string) {
	if wait {
		e.remote.AwaitAddress(ctx)
	}
	st := e.remote.Status()
	if !st.Enabled {
		return "", "off"
	}
	if st.Address != nil {
		return *st.Address, "running"
	}
	if st.State == koewire.RemoteStateStarting {
		return "", "starting"
	}
	return "", "failed"
}

// identityPort is the TCP port as the Mac app's hand-over tells it
// (appimport.IdentityPort), which also brings the Tailcat tunnel up with
// the app's identity.
type identityPort struct{ e *engine }

func (p identityPort) Status() koewire.TcpStatus { return p.e.tcp.Status() }

func (p identityPort) IdentityImported() {
	p.e.tcp.IdentityImported()
	p.e.srv.RefreshDirect()
	p.e.remote.IdentityImported()
}
