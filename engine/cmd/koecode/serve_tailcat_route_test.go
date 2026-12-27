// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tskey "tailscale.com/types/key"

	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// devicesByName is device.list on c, by device name.
func devicesByName(t *testing.T, c *testclient.KoeWire) map[string]koewire.PairedDevice {
	t.Helper()
	res := c.Call(koewire.MethodDeviceList, nil)
	if res.Error != nil {
		t.Fatalf("device.list: %+v", res.Error)
	}
	out := map[string]koewire.PairedDevice{}
	for _, d := range rpctest.Decode[koewire.DeviceListResult](t, res).Devices {
		out[d.Name] = d
	}
	return out
}

func routeOf(d koewire.PairedDevice) string {
	if d.Route == nil {
		return "<none>"
	}
	return string(*d.Route)
}

// device.list says how each connected device reaches the engine: tcp; through the tunnel, tailcat_direct or
// tailcat_relay as Tailcat's status has it now; the latest connection of a
// device counts. The log
// marks the tunnel's connections transport=tailcat and never holds the
// address, the pre-shared key nor a private key; through the tunnel a
// device has exactly the device role's permissions.
func TestRemoteDeviceRoute(t *testing.T) {
	region := derptest.Start(t, nil)
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	tc := *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address

	tcpDev, _ := r.pairTCP(t, "Phone TCP")
	tunnelDev, _ := r.pairOverTailcat(t, "Phone Tailcat")
	local := r.dialKoeWire(t)

	// Over TCP, tcp.
	list := devicesByName(t, local)
	if d := list["Phone TCP"]; !d.Connected || routeOf(d) != string(koewire.DeviceRouteTcp) {
		t.Fatalf("device over TCP: connected %v, route %s", d.Connected, routeOf(d))
	}

	// Through the tunnel, its path now. On one machine WireGuard
	// usually finds the direct path within a few seconds; whichever it
	// is, device.list says what Tailcat's status says.
	dev, ok := r.engine.devices.Get(list["Phone Tailcat"].DeviceID)
	if !ok || dev.NodeKey == "" {
		t.Fatalf("the device paired through the tunnel has no node key: %+v", dev)
	}
	var k tskey.NodePublic
	if err := k.UnmarshalText([]byte(dev.NodeKey)); err != nil {
		t.Fatal(err)
	}
	var route string
	for deadline := time.Now().Add(10 * time.Second); ; {
		d := devicesByName(t, local)["Phone Tailcat"]
		route = routeOf(d)
		if route != string(koewire.DeviceRouteTailcatDirect) && route != string(koewire.DeviceRouteTailcatRelay) {
			t.Fatalf("device through the tunnel: connected %v, route %s", d.Connected, route)
		}
		if route == string(koewire.DeviceRouteTailcatDirect) || time.Now().After(deadline) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if direct, ok := r.engine.remote.Node().Direct(k); !ok || direct != (route == string(koewire.DeviceRouteTailcatDirect)) {
		t.Errorf("route %s, Tailcat's status: direct %v (known %v)", route, direct, ok)
	}
	t.Logf("route of the device through the tunnel: %s", route)

	// By relay: a client whose UDP is off (relayDevice, in a process
	// of its own) goes through the DERP relay. The device connects over TCP
	// first and then through the tunnel: its latest connection is the one
	// that counts. Through the relay it makes the permission calls
	// checked below.
	methods := []string{
		koewire.MethodEnginePing, koewire.MethodEngineInfo, koewire.MethodEngineUpdateStatus, koewire.MethodRemoteStatus,
		koewire.MethodDeviceList, koewire.MethodDeviceRevoke, koewire.MethodPairingOpen, koewire.MethodEngineTcpStatus,
		koewire.MethodEngineShutdown, koewire.MethodIdentityImport, koewire.MethodAlertStatus,
		koewire.MethodRemoteForward, koewire.MethodRemoteForwardClose, koewire.MethodMcpCall,
	}
	relayed := newTunnelKey()
	cert, err := testclient.NewCertificate("Phone relay")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.engine.devices.AddWithNodeKey("Phone relay", cert.Certificate[0], "ios", relayed.public()); err != nil {
		t.Fatal(err)
	}
	raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), testclient.Options{
		Addr: r.engine.tcpAddr, Certificate: &cert, FP: r.engine.id.FingerprintHex()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	testclient.ConnectKoeWire(t, raw, true)
	if d := devicesByName(t, local)["Phone relay"]; routeOf(d) != string(koewire.DeviceRouteTcp) {
		t.Fatalf("device over TCP: route %s", routeOf(d))
	}
	relayRes, _ := relayDevice(t, relayDeviceJob{TC: tc, FP: r.engine.id.FingerprintHex(), Calls: methods}, cert, relayed)
	if !relayRes.Authenticated {
		t.Fatal("the device through the relay is not authenticated")
	}
	if d := devicesByName(t, local)["Phone relay"]; routeOf(d) != string(koewire.DeviceRouteTailcatRelay) {
		t.Fatalf("device with UDP off, latest through the tunnel: route %s, want tailcat_relay", routeOf(d))
	}

	// The device's permissions through the tunnel are the device
	// role's over TCP, method by method.
	for _, m := range methods {
		overTCP, through := tcpDev.Call(m, nil), tunnelDev.Call(m, nil)
		if errCode(overTCP) != errCode(through) {
			t.Errorf("%s: over TCP %q, through the tunnel %q", m, errCode(overTCP), errCode(through))
		}
		if got := relayRes.Codes[m]; string(errCode(overTCP)) != got {
			t.Errorf("%s: over TCP %q, through the relay %q", m, errCode(overTCP), got)
		}
	}

	// The log says transport tailcat, and holds no secret.
	logData, err := os.ReadFile(filepath.Join(r.data, LogsDir, EngineLogName))
	if err != nil {
		t.Fatal(err)
	}
	logText := string(logData)
	if !strings.Contains(logText, `"transport":"tailcat"`) {
		t.Error(`the log has no connection with "transport":"tailcat"`)
	}
	b, err := os.ReadFile(filepath.Join(r.engine.dirs.State, tailcatnet.KeyFile))
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]any
	if err := json.Unmarshal(b, &keys); err != nil {
		t.Fatal(err)
	}
	priv, err := relayed.priv.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	secrets := map[string]string{"address": tc, "client private key": string(priv)}
	for _, f := range []string{"node_key", "psk"} {
		v, _ := keys[f].(string)
		if v == "" {
			t.Fatalf("%s without %s", tailcatnet.KeyFile, f)
		}
		secrets[f] = v
	}
	for what, s := range secrets {
		if strings.Contains(logText, s) {
			t.Errorf("the log holds the %s", what)
		}
		// The bare hexadecimal digits too, without their prefix.
		if _, hex, ok := strings.Cut(s, ":"); ok && len(hex) >= 32 && strings.Contains(logText, hex) {
			t.Errorf("the log holds the %s's digits", what)
		}
	}
}
