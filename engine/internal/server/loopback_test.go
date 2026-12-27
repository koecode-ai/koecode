// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"crypto/tls"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// fakeSockets is a table of listening sockets a test changes, counting
// its reads.
type fakeSockets struct {
	mu      sync.Mutex
	sockets []platform.ListenSocket
	reads   atomic.Int64
}

func (f *fakeSockets) read() ([]platform.ListenSocket, bool) {
	f.reads.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sockets), true
}

func (f *fakeSockets) add(s ...platform.ListenSocket) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sockets = append(f.sockets, s...)
}

// mine is a socket of the engine's user on loopback (or the wildcard).
func mine(fam platform.SocketFamily, addr platform.ListenAddr, port int) platform.ListenSocket {
	return platform.ListenSocket{Family: fam, Addr: addr, Port: port, Owner: platform.OwnerSelf}
}

// newLoopbackFixture is a pairing fixture whose server reads socks, with
// keep as the engine's kept ports.
func newLoopbackFixture(t *testing.T, socks *fakeSockets, keep *loopback.Reserved) *pairingFixture {
	t.Helper()
	return newPairingFixtureServer(t, nil, func(cfg *server.Config) {
		cfg.Loopback = loopback.ListenersConfig{Read: socks.read, Reserved: keep}
	})
}

// connectTunnelDevice opens an authenticated KoeWire connection of the device
// of cert that announces localhost_tunnel.
func (f *pairingFixture) connectTunnelDevice(t *testing.T, cert *tls.Certificate) *testclient.KoeWire {
	t.Helper()
	c := testclient.ConnectKoeWireWith(t, f.dialTLS(t, cert), true, koewire.CapabilityLocalhostTunnel)
	if !c.Welcome.Authenticated || c.Welcome.DeviceID == nil {
		t.Fatalf("welcome %+v, want an authenticated device", c.Welcome)
	}
	return c
}

func portsOf(ps []koewire.LoopbackPort) []int {
	out := make([]int, 0, len(ps))
	for _, p := range ps {
		out = append(out, int(p.Port))
	}
	return out
}

// waitWatching waits until the server's poll is on or off.
func waitWatching(t *testing.T, srv *server.Server, on bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for srv.Loopback().Watching() != on {
		if time.Now().After(deadline) {
			t.Fatalf("listening sockets poll on = %v, want %v", !on, on)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The loopback tunnel's protocol: every welcome announces
// localhost_tunnel; loopback.ports gives a device with the capability the
// ports the rule admits, and loopback.ports_changed the new list within
// 3 s of a server starting, to it only; a local client and a device that
// did not announce the capability are refused; nothing is read while no
// such device is connected.
func TestLoopbackPorts(t *testing.T) {
	socks := &fakeSockets{}
	keep := &loopback.Reserved{}
	socks.add(
		mine(platform.FamilyV6, platform.AddrLoopback, 5173), // Vite: ::1 only
		mine(platform.FamilyV4, platform.AddrWildcard, 3000), // every interface
		mine(platform.FamilyV4, platform.AddrLoopback, 80),   // below 1024
		mine(platform.FamilyV4, platform.AddrWildcard, 8765), // the engine's port
		mine(platform.FamilyV4, platform.AddrLoopback, 4100), // kept: an agent's server
		platform.ListenSocket{Family: platform.FamilyV4, Addr: platform.AddrLoopback, Port: 6000, Owner: platform.OwnerOther},
		platform.ListenSocket{Family: platform.FamilyV6, Addr: platform.AddrLoopback, Port: 7000, Owner: platform.OwnerSelf, Engine: true},
		mine(platform.FamilyV4, platform.AddrOther, 9000), // the LAN only
	)
	defer keep.Keep(4100)()
	f := newLoopbackFixture(t, socks, keep)

	// Every connection's welcome announces localhost_tunnel. A
	// local client may announce it: it is no device, so nothing polls.
	local := testclient.ConnectKoeWireWith(t, f.dialLocal(t), true, koewire.CapabilityLocalhostTunnel)
	if !slices.Contains(local.Welcome.Capabilities, koewire.CapabilityLocalhostTunnel) {
		t.Fatalf("welcome capabilities %v, want localhost_tunnel", local.Welcome.Capabilities)
	}
	// A local client is refused by its role.
	if res := local.Call(koewire.MethodLoopbackPorts, nil); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("loopback.ports from a local client: %+v, want unauthorized", res)
	}

	// A device that did not announce the capability is refused as
	// for any addition it did not announce.
	oldCert, _ := f.pairDevice(t, "old phone")
	old := f.expectAuthenticated(t, &oldCert, "old phone")
	if !slices.Contains(old.Welcome.Capabilities, koewire.CapabilityLocalhostTunnel) {
		t.Fatalf("device welcome capabilities %v, want localhost_tunnel", old.Welcome.Capabilities)
	}
	if res := old.Call(koewire.MethodLoopbackPorts, nil); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnknownMethod {
		t.Fatalf("loopback.ports without localhost_tunnel: %+v, want unknown_method", res)
	}

	// No device with the capability, nothing read.
	if f.srv.Loopback().Watching() || socks.reads.Load() != 0 {
		t.Fatalf("poll on %v, %d reads, with no device with localhost_tunnel", f.srv.Loopback().Watching(), socks.reads.Load())
	}

	// The device with the capability gets the admitted ports.
	cert, id := f.pairDevice(t, "phone")
	phone := f.connectTunnelDevice(t, &cert)
	waitWatching(t, f.srv, true)
	if !f.srv.TunnelDevice(id) {
		t.Fatal("the device with a live KoeWire connection with localhost_tunnel is not a tunnel device")
	}
	res, err := koewire.RPCLoopbackPorts.ParseResult(phone.Call(koewire.MethodLoopbackPorts, nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := portsOf(res.Ports); !slices.Equal(got, []int{3000, 5173}) {
		t.Fatalf("loopback.ports %v, want [3000 5173]", got)
	}

	// A server that starts listening is in
	// loopback.ports_changed within 3 s; only to the clients with the
	// capability.
	start := time.Now()
	socks.add(mine(platform.FamilyV6, platform.AddrWildcard, 8080))
	ev, _ := testclient.ExpectKoeWire[koewire.LoopbackPortsChanged](t, phone, nil)
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("loopback.ports_changed after %v, want 3 s or less", took)
	}
	if got := portsOf(ev.Ports); !slices.Equal(got, []int{3000, 5173, 8080}) {
		t.Fatalf("loopback.ports_changed %v, want [3000 5173 8080]", got)
	}
	_, frames := old.CallKeep(koewire.MethodEnginePing, nil)
	for _, fr := range frames {
		if _, is := fr.Msg.(*koewire.LoopbackPortsChanged); is {
			t.Fatal("a device without localhost_tunnel got loopback.ports_changed")
		}
	}

	// The last device with the capability gone, the poll stops.
	phone.Close()
	waitWatching(t, f.srv, false)
	if f.srv.TunnelDevice(id) {
		t.Fatal("the device is still a tunnel device with no connection")
	}
	reads := socks.reads.Load()
	time.Sleep(loopback.CacheTTL + 500*time.Millisecond)
	if n := socks.reads.Load(); n != reads {
		t.Fatalf("%d reads with no device with localhost_tunnel", n-reads)
	}
}

// The count of live connections with localhost_tunnel is by device: a
// device with two keeps its tunnels while one is open, and the poll runs
// while any device has one.
func TestLoopbackTunnelDevicesCount(t *testing.T) {
	socks := &fakeSockets{}
	f := newLoopbackFixture(t, socks, &loopback.Reserved{})
	certA, idA := f.pairDevice(t, "phone")
	certB, idB := f.pairDevice(t, "tablet")

	a1 := f.connectTunnelDevice(t, &certA)
	a2 := f.connectTunnelDevice(t, &certA)
	b := f.connectTunnelDevice(t, &certB)
	waitWatching(t, f.srv, true)
	if !f.srv.TunnelDevice(idA) || !f.srv.TunnelDevice(idB) {
		t.Fatal("both devices should be tunnel devices")
	}

	// One of A's two connections closes: A is still live.
	a1.Close()
	b.Close()
	deadline := time.Now().Add(5 * time.Second)
	for f.srv.TunnelDevice(idB) {
		if time.Now().After(deadline) {
			t.Fatal("B is still a tunnel device after its connection closed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !f.srv.TunnelDevice(idA) || !f.srv.Loopback().Watching() {
		t.Fatalf("A with one connection left: tunnel device %v, poll %v; want both", f.srv.TunnelDevice(idA), f.srv.Loopback().Watching())
	}

	a2.Close()
	waitWatching(t, f.srv, false)
	if f.srv.TunnelDevice(idA) {
		t.Fatal("A is still a tunnel device with no connection")
	}

	// It comes back: the poll runs again.
	f.connectTunnelDevice(t, &certA)
	waitWatching(t, f.srv, true)
}
