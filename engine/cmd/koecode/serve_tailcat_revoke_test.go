// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// tunnelDevice is a trusted device connected through the tunnel with k,
// keeping its Tailcat client: dial opens another stream in the same
// tunnel.
func (r *serveRun) tunnelDevice(t *testing.T, k tunnelKey, tc string, opts testclient.Options) (*testclient.KoeWire, func(context.Context, string, string) (net.Conn, error)) {
	t.Helper()
	dial := k.dial(t, tc)
	opts.Addr, opts.NetDial, opts.FP = tailcatAddr, dial, r.engine.id.FingerprintHex()
	raw, err := testclient.Dial(testutil.Context(t, 20*time.Second), opts)
	if err != nil {
		t.Fatalf("device through the tunnel: %v", err)
	}
	t.Cleanup(func() { raw.Close() })
	c := testclient.ConnectKoeWire(t, raw, true)
	if c.Welcome == nil || !c.Welcome.Authenticated {
		t.Fatalf("welcome %+v, want a trusted device", c.Welcome)
	}
	if !r.hasTunnel(k) {
		t.Fatal("the engine knows no tunnel of a connected device")
	}
	return c, dial
}

// hasTunnel reports whether the engine holds a tunnel of k, which connected
// before.
func (r *serveRun) hasTunnel(k tunnelKey) bool {
	n := r.engine.remote.Node()
	if n == nil {
		return false
	}
	_, ok := n.PeerKey(*k.addr.Load())
	return ok
}

// revokedClose checks that c gets close {revoked} and ends, within
// 5 seconds of start.
func revokedClose(t *testing.T, c *testclient.KoeWire, start time.Time, what string) {
	t.Helper()
	if cl, _ := testclient.ExpectKoeWire[koewire.Close](t, c, nil); cl.Code != koewire.CloseCodeRevoked {
		t.Fatalf("%s: close %+v, want revoked", what, cl)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.WaitClosed(ctx); err != nil {
		t.Fatalf("%s: the connection is still open: %v", what, err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("%s: took %v", what, took)
	}
}

// tunnelCut checks that the tunnel of dial, a client that was connected,
// opens no connection to the engine any more.
func (r *serveRun) tunnelCut(t *testing.T, dial func(context.Context, string, string) (net.Conn, error), what string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var dialled atomic.Bool // the transport dials in a goroutine of its own
	c, err := testclient.Dial(ctx, testclient.Options{Addr: tailcatAddr, FP: r.engine.id.FingerprintHex(),
		NetDial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			dialled.Store(true)
			return dial(ctx, network, addr)
		}})
	if err == nil {
		c.Close()
		t.Fatalf("%s: the tunnel still opens connections", what)
	}
	if !dialled.Load() {
		t.Fatalf("%s: nothing was dialled through the tunnel: %v", what, err)
	}
}

// tunnelGone waits until the engine holds no tunnel of k. A client that
// dials with k again before that greets a tunnel about to be cut, and its
// handshake is never answered.
func (r *serveRun) tunnelGone(t *testing.T, k tunnelKey, what string) {
	t.Helper()
	testutil.Eventually(t, what+": the tunnel cut", 5*time.Second, func() bool { return !r.hasTunnel(k) })
}

// Revoking a device connected through the tunnel, by any way, sends it
// close {revoked} and cuts its tunnel within 5 s; with its
// certificate, key and address it gets no tunnel with the window closed,
// and only an unauthenticated one with the window open. With the
// last device gone no key gets in out of the window.
func TestRemoteRevokeCutsTunnel(t *testing.T) {
	t.Parallel()
	region := derptest.Start(t, nil)
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	tc := *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address

	register := func(c *testclient.KoeWire, k tunnelKey) {
		t.Helper()
		if res := c.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k.public()}); res.Error != nil {
			t.Fatalf("remote.tailcat: %+v", res.Error)
		}
	}
	k1, k2, k3 := newTunnelKey(), newTunnelKey(), newTunnelKey()
	one, oneCert := r.pairTCP(t, "Teléfono uno")
	register(one, k1)
	two, twoCert := r.pairTCP(t, "Teléfono dos")
	register(two, k2)
	three, threeCert := r.pairTCP(t, "Teléfono tres")
	register(three, k3)

	// koecode devices revoke.
	dev1, dial1 := r.tunnelDevice(t, k1, tc, testclient.Options{Certificate: oneCert})
	start := time.Now()
	if code, out, errOut := r.cli(t, "devices", "revoke", *one.Welcome.DeviceID); code != 0 {
		t.Fatalf("koecode devices revoke: %d\n%s%s", code, out, errOut)
	}
	revokedClose(t, dev1, start, "koecode devices revoke")
	r.tunnelCut(t, dial1, "koecode devices revoke")
	if took := time.Since(start); took > 9*time.Second {
		t.Fatalf("revoke and cut took %v", took)
	}
	if _, ok := r.engine.devices.NodeKeys()[k1.public()]; ok {
		t.Fatal("the revoked device's key is still kept")
	}

	// The revoked device comes back with all it kept.
	r.noTunnel(t, k1, tc, "revoked device, window closed")
	r.tunnelGone(t, k1, "koecode devices revoke")
	if _, err := r.engine.pairing.Open(context.Background()); err != nil {
		t.Fatal(err)
	}
	raw, err := testclient.Dial(testutil.Context(t, 20*time.Second), r.tunnelOpts(t, k1, tc, oneCert))
	if err != nil {
		t.Fatalf("revoked device, window open: %v", err)
	}
	t.Cleanup(func() { raw.Close() })
	back := testclient.ConnectKoeWire(t, raw, true)
	if back.Welcome == nil || back.Welcome.Authenticated {
		t.Fatalf("revoked device's welcome %+v, want unauthenticated", back.Welcome)
	}
	r.engine.pairing.Close()
	cut(t, back, "revoked device after the window closed")

	// device.revoke from the Mac app.
	dev2, dial2 := r.tunnelDevice(t, k2, tc, testclient.Options{Certificate: twoCert})
	start = time.Now()
	if res := r.macCall(t, koewire.MethodDeviceRevoke, map[string]any{"device_id": *two.Welcome.DeviceID}); res.Error != nil {
		t.Fatalf("device.revoke: %+v", res.Error)
	}
	revokedClose(t, dev2, start, "device.revoke")
	r.tunnelCut(t, dial2, "device.revoke")
	r.tunnelGone(t, k2, "device.revoke")

	// device.unpair through the tunnel: the device gets its answer, then
	// close {revoked}; it was the last device.
	dev3, dial3 := r.tunnelDevice(t, k3, tc, testclient.Options{Certificate: threeCert})
	start = time.Now()
	if res := dev3.Call(koewire.MethodDeviceUnpair, nil); res.Error != nil {
		t.Fatalf("device.unpair through the tunnel: %+v", res.Error)
	}
	revokedClose(t, dev3, start, "device.unpair")
	r.tunnelCut(t, dial3, "device.unpair")
	if keys := r.engine.devices.NodeKeys(); len(keys) != 0 {
		t.Fatalf("node keys %v with no device", keys)
	}
	for _, k := range []tunnelKey{k3, newTunnelKey()} {
		r.noTunnel(t, k, tc, "no devices, window closed")
	}
	r.tunnelGone(t, k3, "device.unpair")
	r.checkNoTailcatSecrets(t, tailcatSecrets{}.addresses(tc).keyFile(t, r.readKeyFile(t)).devices(t, k1, k2, k3))
}

// Rotating the address (remote.rotate, koecode remote rotate) gives new
// keys, 0600: the old address leads nowhere, the new one does, links carry
// it and devices with a key keep getting in without pairing again; the
// clients hear starting then running, without the address, and a device
// gets it with remote.tailcat. A device that rotates through the tunnel
// gets its answer before the old tunnel goes. With remote
// access off it only makes the keys, used once it is on.
func TestRemoteRotate(t *testing.T) {
	t.Parallel()
	region := derptest.Start(t, nil)
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	tc0 := *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address
	keyFile := filepath.Join(r.engine.dirs.State, tailcatnet.KeyFile)
	keysBefore, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	local := r.dialKoeWire(t)

	k1 := newTunnelKey()
	one, oneCert := r.pairTCP(t, "Teléfono uno")
	if res := one.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k1.public()}); res.Error != nil {
		t.Fatalf("remote.tailcat: %+v", res.Error)
	}
	dev, _ := r.tunnelDevice(t, k1, tc0, testclient.Options{Certificate: oneCert})

	// A device rotates through the tunnel it is about to lose.
	res := dev.Call(koewire.MethodRemoteRotate, nil)
	if res.Error != nil {
		t.Fatalf("remote.rotate through the tunnel: %+v", res.Error)
	}
	st := rpctest.Decode[koewire.RemoteRotateResult](t, res).Status
	if st.State != koewire.RemoteStateRunning || st.Address == nil || *st.Address == tc0 {
		t.Fatalf("remote.rotate: %+v, want running with a new address", st)
	}
	tc1 := *st.Address
	cut(t, dev, "the old tunnel after the rotation")
	testclient.ExpectKoeWire[koewire.RemoteChanged](t, local, func(m *koewire.RemoteChanged) bool { return m.State == koewire.RemoteStateStarting })
	testclient.ExpectKoeWire[koewire.RemoteChanged](t, local, func(m *koewire.RemoteChanged) bool { return m.State == koewire.RemoteStateRunning })

	keysAfter, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(keysBefore, keysAfter) {
		t.Fatal("the keys file did not change")
	}
	private.Check(t, keyFile)
	r.noTunnel(t, k1, tc0, "the old address")
	r.tunnelDevice(t, k1, tc1, testclient.Options{Certificate: oneCert})
	res = one.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k1.public()})
	if got := rpctest.Decode[koewire.RemoteTailcatResult](t, res); got.Address == nil || *got.Address != tc1 {
		t.Fatalf("remote.tailcat after the rotation: %+v", got)
	}
	w, err := r.engine.pairing.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if link, err := pairlink.ParseLink(w.Link); err != nil || link.Tailcat != tc1 {
		t.Fatalf("link after the rotation: %v %s", err, w.Link)
	}
	r.engine.pairing.Close()

	// koecode remote rotate on the socket.
	code, out, errOut := r.cli(t, "remote", "rotate")
	if code != 0 || !strings.Contains(out, "Remote address changed") || !strings.Contains(out, "State: running") {
		t.Fatalf("koecode remote rotate: %d\n%s%s", code, out, errOut)
	}
	tc2 := r.engine.remote.Address()
	if tc2 == "" || tc2 == tc1 {
		t.Fatal("koecode remote rotate kept the address")
	}
	if strings.Contains(out, tc2) {
		t.Fatalf("koecode remote prints the address:\n%s", out)
	}

	// Off: rotating only makes the keys.
	if code, out, errOut := r.cli(t, "remote", "off"); code != 0 || !strings.Contains(out, "Remote access: off") || !strings.Contains(out, "State: off") {
		t.Fatalf("koecode remote off: %d\n%s%s", code, out, errOut)
	}
	keysOff, _ := os.ReadFile(keyFile)
	if code, out, errOut := r.cli(t, "remote", "rotate"); code != 0 || !strings.Contains(out, "State: off") {
		t.Fatalf("koecode remote rotate while off: %d\n%s%s", code, out, errOut)
	}
	if keysNow, _ := os.ReadFile(keyFile); bytes.Equal(keysNow, keysOff) {
		t.Fatal("rotating while off did not make new keys")
	}
	if st := r.remoteStatus(t); st.Enabled || st.State != koewire.RemoteStateOff {
		t.Fatalf("after rotating while off: %+v", st)
	}
	if code, out, errOut := r.cli(t, "remote", "on"); code != 0 || !strings.Contains(out, "Remote access: on") {
		t.Fatalf("koecode remote on: %d\n%s%s", code, out, errOut)
	}
	tc3 := *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address
	if tc3 == tc2 {
		t.Fatal("the keys made while off were not used")
	}
	if code, out, errOut := r.cli(t, "remote", "status"); code != 0 || !strings.Contains(out, "State: running") || !strings.Contains(out, "Address: ready") {
		t.Fatalf("koecode remote status: %d\n%s%s", code, out, errOut)
	}
	r.noTunnel(t, k1, tc2, "the address before rotating while off")
	r.tunnelDevice(t, k1, tc3, testclient.Options{Certificate: oneCert})

	// Four addresses and their keys later, none is in the engine's log.
	secrets := tailcatSecrets{}.addresses(tc0, tc1, tc2, tc3).devices(t, k1)
	for _, content := range [][]byte{keysBefore, keysAfter, keysOff, r.readKeyFile(t)} {
		secrets.keyFile(t, content)
	}
	r.checkNoTailcatSecrets(t, secrets)
}

// koecode remote checks its arguments before reaching the engine.
func TestRemoteCommandUsage(t *testing.T) {
	for _, args := range [][]string{{"remote"}, {"remote", "flip"}, {"remote", "on", "off"}} {
		var out, errb lockedBuffer
		env := &cliEnv{hooks: testHooks, stdin: strings.NewReader(""), stdout: &out, stderr: &errb}
		if code := dispatch(env, args); code != 2 || !strings.Contains(errb.String(), "usage: koecode remote status") {
			t.Fatalf("%v: %d\n%s%s", args, code, out.String(), errb.String())
		}
	}
}
