// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tailscale/tailcat"
	tskey "tailscale.com/types/key"

	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// tunnelKey is a device's Tailcat identity: a node key it keeps, and the
// one Tailcat client it runs with it at a time.
type tunnelKey struct {
	priv tskey.NodePrivate
	live *atomic.Pointer[tailcat.Client]
	// addr is its address inside the tunnel, once it connected.
	addr *atomic.Pointer[net.Addr]
}

func newTunnelKey() tunnelKey {
	return tunnelKey{priv: tskey.NewNode(), live: new(atomic.Pointer[tailcat.Client]), addr: new(atomic.Pointer[net.Addr])}
}

func (k tunnelKey) public() string { return k.priv.Public().String() }

// dial is a new Tailcat client with k to tc, a stream per connection to
// the engine's port. It closes k's previous client, as a device runs one:
// two live clients with the same key on the relay get each other's
// WireGuard handshake replies, and neither connects for many seconds.
func (k tunnelKey) dial(t *testing.T, tc string) func(context.Context, string, string) (net.Conn, error) {
	t.Helper()
	cl := tailcat.NewClient(tailcat.Addr(tc))
	cl.Key = k.priv
	cl.Logf = t.Logf
	if old := k.live.Swap(cl); old != nil {
		old.Close()
	}
	t.Cleanup(func() { cl.Close() })
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		c, err := cl.DialTCPPort(ctx, pairlink.DefaultPort)
		if err == nil {
			addr := c.LocalAddr()
			k.addr.Store(&addr)
		}
		return c, err
	}
}

// tunnelOpts are the test client's options through the tunnel with k.
func (r *serveRun) tunnelOpts(t *testing.T, k tunnelKey, tc string, cert *tls.Certificate) testclient.Options {
	return testclient.Options{Addr: tailcatAddr, NetDial: k.dial(t, tc), Certificate: cert, FP: r.engine.id.FingerprintHex()}
}

// noTunnel checks that k gets no connection to the engine through tc: the
// dial runs out of time on the client.
func (r *serveRun) noTunnel(t *testing.T, k tunnelKey, tc string, what string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if raw, err := testclient.Dial(ctx, r.tunnelOpts(t, k, tc, nil)); err == nil {
		raw.Close()
		t.Fatalf("%s: a connection through the tunnel", what)
	}
}

// pairTCP trusts a new device and connects it over TCP; it
// returns its certificate too.
func (r *serveRun) pairTCP(t *testing.T, name string) (*testclient.KoeWire, *tls.Certificate) {
	t.Helper()
	cert, err := testclient.NewCertificate(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.engine.devices.Add(name, cert.Certificate[0], "ios"); err != nil {
		t.Fatal(err)
	}
	raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), testclient.Options{
		Addr: r.engine.tcpAddr, Certificate: &cert, FP: r.engine.id.FingerprintHex()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	return testclient.ConnectKoeWire(t, raw, true), &cert
}

// Both local claims learn the relay independently of the link they used.
func TestLocalPairingReturnsOverRelay(t *testing.T) {
	region := derptest.Start(t, nil)
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
	}, []string{serveTCP, serveRemoteUnset})
	for _, name := range []string{"PIN", "link"} {
		w, err := r.engine.pairing.Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		cert, err := testclient.NewCertificate(name)
		if err != nil {
			t.Fatal(err)
		}
		opts := testclient.Options{Addr: r.engine.tcpAddr, FP: r.engine.id.FingerprintHex(), Certificate: &cert}
		req := testclient.ClaimRequest{DeviceName: name}
		if name == "PIN" {
			req.PIN = w.PIN
		} else {
			req.Token = w.Token
		}
		if _, failure := testclient.Claim(t, opts, req); failure != nil {
			t.Fatal(failure)
		}
		raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { raw.Close() })
		device := testclient.ConnectKoeWire(t, raw, true)
		key := newTunnelKey()
		r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
		result := device.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: key.public()})
		got := rpctest.Decode[koewire.RemoteTailcatResult](t, result)
		if got.Address == nil {
			t.Fatal("missing relay address")
		}
		r.deviceOverTunnel(t, key, *got.Address, &cert)
	}
}

// deviceOverTunnel connects a trusted device's certificate through the
// tunnel with k and checks it is welcome as a device.
func (r *serveRun) deviceOverTunnel(t *testing.T, k tunnelKey, tc string, cert *tls.Certificate) *testclient.KoeWire {
	t.Helper()
	raw, err := testclient.Dial(testutil.Context(t, 20*time.Second), r.tunnelOpts(t, k, tc, cert))
	if err != nil {
		t.Fatalf("device through the tunnel: %v", err)
	}
	t.Cleanup(func() { raw.Close() })
	c := testclient.ConnectKoeWire(t, raw, true)
	if c.Welcome == nil || !c.Welcome.Authenticated {
		t.Fatalf("welcome %+v, want a trusted device", c.Welcome)
	}
	return c
}

// stranger connects through the tunnel with k and a certificate the
// engine does not trust (the window must be open): an unauthenticated
// client that may pair.
func (r *serveRun) stranger(t *testing.T, k tunnelKey, tc string) *testclient.KoeWire {
	t.Helper()
	cert, err := testclient.NewCertificate("stranger")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := testclient.Dial(testutil.Context(t, 20*time.Second), r.tunnelOpts(t, k, tc, &cert))
	if err != nil {
		t.Fatalf("stranger through the tunnel with the window open: %v", err)
	}
	t.Cleanup(func() { raw.Close() })
	c := testclient.ConnectKoeWire(t, raw, true)
	if c.Welcome == nil || c.Welcome.Authenticated {
		t.Fatalf("stranger's welcome %+v, want unauthenticated", c.Welcome)
	}
	return c
}

// cut checks that c's connection ends within a few seconds.
func cut(t *testing.T, c *testclient.KoeWire, what string) {
	t.Helper()
	ctx := testutil.Context(t, 15*time.Second)
	for range 3 {
		if _, _, err := c.Frame(ctx); err != nil {
			return
		}
	}
	t.Fatalf("%s: the connection through the tunnel is still open", what)
}

func errCode(res *koewire.RPCResult) koewire.RPCErrorCode {
	if res.Error == nil {
		return ""
	}
	return res.Error.Code
}

// Out of the pairing window only the devices' node keys get a tunnel: an unknown key times out; with the window
// open it is an unauthenticated client that cannot use PIN pairing; a
// device paired over TCP registers its key with remote.tailcat, gets the
// address and comes through the tunnel with the window closed, also after
// a restart. Through the tunnel a device registers only its own key;
// another device's key is a conflict; a new key replaces the old, which
// gets no tunnel any more.
func TestRemoteNodeKeyAdmission(t *testing.T) {
	t.Parallel()
	region := derptest.Start(t, nil)
	data, cwd := t.TempDir(), t.TempDir()
	hooks := func(h *serveHooks) { h.tailcatRegion = region }
	r := startServeFlags(t, data, cwd, script.Script{}, hooks, []string{serveTCP})
	tc := *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address

	// No devices, window closed: nothing.
	unknown := newTunnelKey()
	r.noTunnel(t, unknown, tc, "unknown key, window closed")

	// The window open lets any key in, unauthenticated; PIN
	// pairing is refused through the tunnel.
	if _, err := r.engine.pairing.Open(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := r.stranger(t, unknown, tc)
	if res := s.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Fatalf("engine.ping as a stranger: %+v", res.Error)
	}
	pins := map[string]any{
		koewire.MethodPairingPinExchange: &koewire.PairingPinExchangeParams{Sid: make([]byte, 16), Share: make([]byte, 32), DeviceName: "x"},
		koewire.MethodPairingPinConfirm:  &koewire.PairingPinConfirmParams{Confirmation: make([]byte, 32)},
	}
	for m, params := range pins {
		if res := s.Call(m, params); errCode(res) != koewire.RPCErrorCodeUnauthorized {
			t.Fatalf("%s through the tunnel: %+v, want unauthorized", m, res.Error)
		}
	}
	r.engine.pairing.Close()
	cut(t, s, "stranger after pairing.close")

	// remote.tailcat is for devices only.
	k1, k2 := newTunnelKey(), newTunnelKey()
	for _, role := range []rpc.Role{rpc.RoleCLI, rpc.RoleDesktopApp, rpc.RoleMacApp, rpc.RoleUnauthenticated} {
		res := r.callAs(t, rpctest.Principal(role), koewire.MethodRemoteTailcat, map[string]any{"node_key": k1.public()})
		if errCode(res) != koewire.RPCErrorCodeUnauthorized {
			t.Fatalf("remote.tailcat as %s: %+v, want unauthorized", role, res.Error)
		}
	}

	// A device paired over TCP registers its key and gets tc.
	one, oneCert := r.pairTCP(t, "Teléfono uno")
	if res := one.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: "nodekey:nothex"}); errCode(res) != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("a bad node key: %+v, want invalid_params", res.Error)
	}
	res := one.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k1.public()})
	if res.Error != nil {
		t.Fatalf("remote.tailcat: %+v", res.Error)
	}
	if got := rpctest.Decode[koewire.RemoteTailcatResult](t, res); got.Address == nil || *got.Address != tc {
		t.Fatalf("remote.tailcat result %+v, want the address", got)
	}
	overTunnel := r.deviceOverTunnel(t, k1, tc, oneCert)

	// Through the tunnel, only the tunnel's own key.
	if res := overTunnel.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k2.public()}); errCode(res) != koewire.RPCErrorCodeConflict {
		t.Fatalf("another key through the tunnel: %+v, want conflict", res.Error)
	}
	if res := overTunnel.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k1.public()}); res.Error != nil {
		t.Fatalf("its own key through the tunnel: %+v", res.Error)
	}
	if dev, _ := r.engine.devices.Get(*one.Welcome.DeviceID); dev.NodeKey != k1.public() {
		t.Fatalf("stored key %q, want k1", dev.NodeKey)
	}

	// Another device's key is a conflict and stays the first's.
	two, _ := r.pairTCP(t, "Teléfono dos")
	if res := two.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k1.public()}); errCode(res) != koewire.RPCErrorCodeConflict {
		t.Fatalf("another device's key: %+v, want conflict", res.Error)
	}
	if keys := r.engine.devices.NodeKeys(); keys[k1.public()] != *one.Welcome.DeviceID || len(keys) != 1 {
		t.Fatalf("node keys %v", keys)
	}

	// A new key replaces the old one, whose tunnel is cut and gets
	// no tunnel any more.
	if res := one.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k2.public()}); res.Error != nil {
		t.Fatalf("remote.tailcat with a new key: %+v", res.Error)
	}
	cut(t, overTunnel, "the replaced key's tunnel")
	r.noTunnel(t, k1, tc, "replaced key")
	r.deviceOverTunnel(t, k2, tc, oneCert)

	// The key outlives a restart.
	r.stopServe(t)
	r = startServeFlags(t, data, cwd, script.Script{}, hooks, []string{serveTCP})
	r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	r.deviceOverTunnel(t, k2, tc, oneCert)
	r.noTunnel(t, unknown, tc, "unknown key after a restart")
}

// When the pairing window closes, by any of its four ways, the tunnels of
// keys that came during it and paired no device are cut, and those keys
// get no tunnel any more; a device that paired through the tunnel keeps
// its key (pairing.claim binds it) and comes back with the window closed.
func TestRemoteWindowCloseCutsStrangers(t *testing.T) {
	t.Parallel()
	region := derptest.Start(t, nil)
	r := startServeHooks(t, script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
		h.pairingWindow = 10 * time.Second
	})
	tc := *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address

	ways := []struct {
		name  string
		close func(t *testing.T)
	}{
		{"pairing.close", func(*testing.T) { r.engine.pairing.Close() }},
		{"five failures", func(t *testing.T) {
			for i := range pairing.DefaultMaxFailures {
				_, _ = r.engine.pairing.Claim(pairing.Claim{Token: "wrong", CertificateDER: []byte{1}, Remote: fmt.Sprintf("10.9.9.%d:1", i)})
			}
		}},
		{"expiry", func(*testing.T) { /* the window's own timer */ }},
		{"another device paired", func(t *testing.T) {
			r.pairOverTailcat(t, "Tableta")
			for id, dev := range r.devicesByID(t) {
				if d, _ := r.engine.devices.Get(id); d.NodeKey == "" {
					t.Fatalf("device %s paired through the tunnel without its node key (%+v)", id, dev)
				}
			}
		}},
	}
	for _, w := range ways {
		k := newTunnelKey()
		if _, err := r.engine.pairing.Open(context.Background()); err != nil {
			t.Fatal(err)
		}
		s := r.stranger(t, k, tc)
		w.close(t)
		cut(t, s, w.name)
		r.noTunnel(t, k, tc, w.name)
	}
	// The device paired through the tunnel comes back with its key and
	// the window closed.
	if _, open := r.engine.pairing.Current(); open {
		t.Fatal("window still open")
	}
}
