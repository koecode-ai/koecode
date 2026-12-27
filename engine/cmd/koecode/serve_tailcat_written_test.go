// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/heldnet"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// heldTunnels wraps every listener of the tunnel the engine serves on
// (serveHooks.tunnelListener) so that a test holds the writes of the
// connections through it, and learns when a tunnel went away (its
// listener closed).
type heldTunnels struct {
	mu sync.Mutex
	ls []*heldnet.Listener
}

// hook is serveHooks.tunnelListener.
func (h *heldTunnels) hook(l net.Listener, _ func(net.Addr) string) net.Listener {
	hl := heldnet.Wrap(l)
	h.mu.Lock()
	h.ls = append(h.ls, hl)
	h.mu.Unlock()
	return hl
}

// current is the listener of the tunnel running now (the last started).
func (h *heldTunnels) current(t *testing.T) *heldnet.Listener {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.ls) == 0 {
		t.Fatal("no tunnel listener")
	}
	return h.ls[len(h.ls)-1]
}

// heldWindow is how long a test keeps the writes held once the writer is
// blocked, to see that nothing that must wait for the write happens
// meanwhile.
const heldWindow = time.Second

// holdWriter holds l's writes and returns once a write is blocked: send
// is what makes the engine write.
func holdWriter(t *testing.T, l *heldnet.Listener, send func()) {
	t.Helper()
	l.Hold()
	send()
	select {
	case <-l.Blocked():
	case <-time.After(10 * time.Second):
		t.Fatal("the engine wrote nothing through the tunnel")
	}
}

// keepHeld keeps the writes held for heldWindow: what waits on them must
// not happen meanwhile.
func keepHeld(t *testing.T) {
	t.Helper()
	select {
	case <-time.After(heldWindow):
	case <-t.Context().Done():
	}
}

// stillUp checks that l's tunnel does not go away while its writes are
// held, for heldWindow.
func stillUp(t *testing.T, l *heldnet.Listener, what string) {
	t.Helper()
	select {
	case <-l.Closed():
		t.Fatalf("%s: the tunnel went away while the answer was not written", what)
	case <-time.After(heldWindow):
	}
}

// gone waits until l's tunnel went away.
func gone(t *testing.T, l *heldnet.Listener, what string) {
	t.Helper()
	select {
	case <-l.Closed():
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: the tunnel is still up", what)
	}
}

// answerOf reads c's frames until the rpc_result of id, which must be a
// success.
func answerOf(t *testing.T, c *testclient.KoeWire, id, what string) {
	t.Helper()
	res, _ := testclient.ExpectKoeWire[koewire.RPCResult](t, c, func(m *koewire.RPCResult) bool { return m.ID == id })
	if res.Error != nil {
		t.Fatalf("%s: %+v", what, res.Error)
	}
}

// deviceInTunnel pairs a device and connects it through the tunnel, as
// tunnelDevice does.
func (r *serveRun) deviceInTunnel(t *testing.T, name string) (*testclient.KoeWire, func(context.Context, string, string) (net.Conn, error)) {
	t.Helper()
	tc := *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address
	k := newTunnelKey()
	c, cert := r.pairTCP(t, name)
	if res := c.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k.public()}); res.Error != nil {
		t.Fatalf("remote.tailcat: %+v", res.Error)
	}
	return r.tunnelDevice(t, k, tc, testclient.Options{Certificate: cert})
}

// remote.set {enabled:false} through the tunnel it closes: while the
// connection's writer is held the answer is not written and the tunnel
// stays up, though it opens no new connection; once it is written the device reads it, its connection closes
// going away, and the tunnel goes.
func TestRemoteSetOffClosesAfterTheWrite(t *testing.T) {
	region := derptest.Start(t, nil)
	held := &heldTunnels{}
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
		h.tunnelListener = held.hook
	})
	dev, dial := r.deviceInTunnel(t, "iPhone de prueba")
	l := held.current(t)

	holdWriter(t, l, func() {
		dev.SendKoeWire(&koewire.RPC{ID: "off", Method: koewire.MethodRemoteSet, Params: map[string]any{"enabled": false}})
	})
	r.tunnelCut(t, dial, "remote.set off, the answer not written yet")
	stillUp(t, l, "remote.set off")
	l.Release()
	answerOf(t, dev, "off", "remote.set off through the tunnel")
	wantGoingAway(t, "the device's connection after remote.set off", dev.Client)
	gone(t, l, "remote.set off")
}

// remote.rotate through the tunnel it replaces: the old tunnel goes only
// once the answer is written and opens nothing new meanwhile, as with
// remote.set.
func TestRemoteRotateClosesAfterTheWrite(t *testing.T) {
	region := derptest.Start(t, nil)
	held := &heldTunnels{}
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
		h.tunnelListener = held.hook
	})
	dev, dial := r.deviceInTunnel(t, "iPhone de prueba")
	old := held.current(t)

	holdWriter(t, old, func() {
		dev.SendKoeWire(&koewire.RPC{ID: "rotate", Method: koewire.MethodRemoteRotate})
	})
	r.tunnelCut(t, dial, "remote.rotate, the answer not written yet")
	stillUp(t, old, "remote.rotate")
	old.Release()
	answerOf(t, dev, "rotate", "remote.rotate through the tunnel")
	wantGoingAway(t, "the device's connection after remote.rotate", dev.Client)
	gone(t, old, "the old tunnel after remote.rotate")
	if held.current(t) == old {
		t.Fatal("no new tunnel after remote.rotate")
	}
}

// Revoking a device (device.revoke, device.unpair) refuses its key at
// once, and cuts its tunnel only once each of its connections through it
// had its close {revoked} written or ended: with the writes held, a
// device's connection and a pairing-state one of the same key both read
// close {revoked} once the writes go, and only then the tunnel goes, which
// meanwhile opens no new connection; the
// device.unpair caller reads its answer first. A key replaced by its
// device's new one is cut too, its connections closed going away.
func TestRemoteRevokeCutsAfterTheCloseIsWritten(t *testing.T) {
	region := derptest.Start(t, nil)
	held := &heldTunnels{}
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
		h.tunnelListener = held.hook
	})
	tc := *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address
	l := held.current(t)

	k1, k2 := newTunnelKey(), newTunnelKey()
	one, oneCert := r.pairTCP(t, "Teléfono uno")
	if res := one.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k1.public()}); res.Error != nil {
		t.Fatalf("remote.tailcat: %+v", res.Error)
	}
	two, twoCert := r.pairTCP(t, "Teléfono dos")
	if res := two.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k2.public()}); res.Error != nil {
		t.Fatalf("remote.tailcat: %+v", res.Error)
	}

	// device.revoke: the device's connection, and one of the same key
	// that is pairing (a certificate the engine does not trust).
	dev1, dial1 := r.tunnelDevice(t, k1, tc, testclient.Options{Certificate: oneCert})
	stranger, err := testclient.NewCertificate("Otro")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := testclient.Dial(testutil.Context(t, 20*time.Second), testclient.Options{Addr: tailcatAddr, NetDial: dial1, Certificate: &stranger, FP: r.engine.id.FingerprintHex()})
	if err != nil {
		t.Fatalf("pairing connection through the tunnel: %v", err)
	}
	t.Cleanup(func() { raw.Close() })
	pairing := testclient.NewKoeWire(t, raw, false)
	if st, _ := testclient.ExpectKoeWire[koewire.AuthStatus](t, pairing, nil); st.Authenticated || st.Reason == nil || *st.Reason != koewire.AuthStatusReasonPairingRequired {
		t.Fatalf("auth_status %+v, want pairing required", st)
	}

	holdWriter(t, l, func() {
		if res := r.macCall(t, koewire.MethodDeviceRevoke, map[string]any{"device_id": *one.Welcome.DeviceID}); res.Error != nil {
			t.Fatalf("device.revoke: %+v", res.Error)
		}
	})
	if r.engine.remote.Bound(k1.public()) {
		t.Fatal("the revoked key is still admitted")
	}
	// Its tunnel is still up for those closes, but opens nothing new.
	r.tunnelCut(t, dial1, "device.revoke, the close not written yet")
	keepHeld(t)
	l.Release()
	start := time.Now()
	revokedClose(t, dev1, start, "device.revoke, the device")
	revokedClose(t, pairing, start, "device.revoke, the pairing connection")
	r.tunnelCut(t, dial1, "device.revoke")

	// A device that registers another key keeps its pairing: its
	// connection through the old key's tunnel goes away, not revoked.
	k3, k4 := newTunnelKey(), newTunnelKey()
	three, threeCert := r.pairTCP(t, "Teléfono tres")
	if res := three.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k3.public()}); res.Error != nil {
		t.Fatalf("remote.tailcat: %+v", res.Error)
	}
	dev3, dial3 := r.tunnelDevice(t, k3, tc, testclient.Options{Certificate: threeCert})
	if res := three.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k4.public()}); res.Error != nil {
		t.Fatalf("remote.tailcat with a new key: %+v", res.Error)
	}
	wantGoingAway(t, "the old key's connection of a device still paired", dev3.Client)
	r.tunnelCut(t, dial3, "the replaced key")

	// device.unpair through the tunnel: the answer, then close {revoked},
	// then the tunnel goes.
	dev2, dial2 := r.tunnelDevice(t, k2, tc, testclient.Options{Certificate: twoCert})
	holdWriter(t, l, func() {
		dev2.SendKoeWire(&koewire.RPC{ID: "unpair", Method: koewire.MethodDeviceUnpair})
	})
	r.tunnelCut(t, dial2, "device.unpair, the answer not written yet")
	keepHeld(t)
	l.Release()
	start = time.Now()
	answerOf(t, dev2, "unpair", "device.unpair through the tunnel")
	revokedClose(t, dev2, start, "device.unpair")
	r.tunnelCut(t, dial2, "device.unpair")
}
