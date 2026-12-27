// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/devserver/devservertest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The loopback tunnel through Tailcat: a tunnel is one more stream inside the device's
// Tailcat tunnel to the engine's TLS port, served like one over TCP.

// startTailcatLoopback is an engine with its TCP port, remote access
// running on the test DERP and the system's reader of the listening
// sockets; it returns the engine's Tailcat address too.
func startTailcatLoopback(t *testing.T) (*serveRun, string) {
	t.Helper()
	needListenersReader(t)
	region := derptest.Start(t, nil)
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	return r, *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address
}

// tailcatLoopbackDevice pairs a device, registers a Tailcat node key of
// its own with remote.tailcat over TCP and then connects its KoeWire with
// localhost_tunnel through Tailcat to tc with that key, waiting until the
// engine counts it; its tunnels go the same way, each a stream of that
// one Tailcat client.
func (r *serveRun) tailcatLoopbackDevice(t *testing.T, name, tc string) (*loopbackDevice, *testclient.KoeWire) {
	t.Helper()
	d := r.pairLoopbackDevice(t, name)
	k := newTunnelKey()
	overTCP := d.connectKoeWire(t)
	if res := overTCP.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k.public()}); res.Error != nil {
		t.Fatalf("remote.tailcat: %+v", res.Error)
	}
	overTCP.Client.Close()
	d.via, d.addr = k.dial(t, tc), tailcatAddr
	raw, err := testclient.Dial(testutil.Context(t, 20*time.Second), testclient.Options{
		Addr: tailcatAddr, NetDial: d.via, Certificate: d.cert, FP: r.engine.id.FingerprintHex()})
	if err != nil {
		t.Fatalf("%s through Tailcat: %v", name, err)
	}
	t.Cleanup(func() { raw.Close() })
	c := testclient.ConnectKoeWireWith(t, raw, true, koewire.CapabilityLocalhostTunnel)
	if c.Welcome == nil || !c.Welcome.Authenticated || c.Welcome.DeviceID == nil || *c.Welcome.DeviceID != d.id {
		t.Fatalf("welcome through Tailcat %+v, want the device %s", c.Welcome, d.id)
	}
	testutil.Eventually(t, name+" may open tunnels", 5*time.Second, func() bool { return r.engine.srv.TunnelDevice(d.id) })
	return d, c
}

// A device that reaches its engine only through Tailcat previews the
// devserver, which listens only on ::1, as it does over TCP: the page with
// its Host, the WebSocket echo and the API on the second port.
func TestLoopbackTunnelOverTailcat(t *testing.T) {
	r, tc := startTailcatLoopback(t)
	s := devservertest.Start(t)
	d, _ := r.tailcatLoopbackDevice(t, "iPhone fuera", tc)
	origin := "http://" + s.Page()

	start := time.Now()
	pageTunnel := d.open(t, s.Page())
	t.Logf("first tunnel through Tailcat in %v", time.Since(start))
	pageTunnel.page(t, s.Page())
	d.echoThrough(t, s.Page(), "hello", "{\"type\":\"update\"}", strings.Repeat("x", 64<<10))

	res, body := d.open(t, s.API()).get(t, s.API(), "/api", http.Header{"Origin": {origin}})
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"ok":true`) || res.Header.Get("Access-Control-Allow-Origin") != origin {
		t.Fatalf("API through its tunnel over Tailcat: %d %q, CORS %q", res.StatusCode, body, res.Header.Get("Access-Control-Allow-Origin"))
	}
	pageTunnel.page(t, s.Page())

	// The closed tunnel's line in the log, as over TCP.
	pageTunnel.Close()
	testutil.Eventually(t, "the tunnel's line in the log", 5*time.Second, func() bool {
		lines, _ := r.tunnelsClosedLog(t)
		for _, l := range lines {
			if l.Device == d.id && l.Port == s.PagePort && l.Family == "v6" && l.BytesToDevice > 0 {
				return true
			}
		}
		return false
	})
}

// With the engine's MaxTunnels open through Tailcat (two devices of
// MaxTunnelsPerDevice each), the next is 503, the devices' KoeWire connections
// through the same Tailcat tunnels still answer engine.ping at once, and
// an open tunnel still carries the page.
func TestLoopbackTunnelsOverTailcatLeaveRoomForKoeWire(t *testing.T) {
	r, tc := startTailcatLoopback(t)
	s := devservertest.Start(t)
	type device struct {
		d       *loopbackDevice
		koewire *testclient.KoeWire
	}
	var devs []device
	for _, name := range []string{"iPhone fuera", "iPad fuera"} {
		d, c := r.tailcatLoopbackDevice(t, name, tc)
		devs = append(devs, device{d, c})
	}
	start := time.Now()
	var tunnels []*tunnel
	for i := range loopback.MaxTunnels {
		tunnels = append(tunnels, devs[i/loopback.MaxTunnelsPerDevice].d.open(t, s.Page()))
	}
	t.Logf("%d tunnels through Tailcat in %v", len(tunnels), time.Since(start))
	if code, _ := devs[1].d.connect(t, s.Page()); code != http.StatusServiceUnavailable {
		t.Fatalf("tunnel %d over Tailcat answered %d, want 503", loopback.MaxTunnels+1, code)
	}
	for _, dev := range devs {
		start := time.Now()
		if res := dev.koewire.Call(koewire.MethodEnginePing, nil); res.Error != nil {
			t.Fatalf("engine.ping of %s with %d tunnels open: %+v", dev.d.name, loopback.MaxTunnels, res.Error)
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Fatalf("engine.ping of %s took %v with the tunnels open", dev.d.name, took)
		}
		if n := r.engine.srv.Tunnels().Open(dev.d.id); n != loopback.MaxTunnelsPerDevice {
			t.Fatalf("%d tunnels of %s open, want %d", n, dev.d.name, loopback.MaxTunnelsPerDevice)
		}
	}
	tunnels[0].page(t, s.Page())
	tunnels[len(tunnels)-1].page(t, s.Page())
}
