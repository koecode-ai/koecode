// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// localNetwork is local_network.status as c reads it.
func localNetwork(t *testing.T, c *testclient.KoeWire) koewire.LocalNetworkStatus {
	t.Helper()
	return rpctest.Decode[koewire.LocalNetworkStatusResult](t, c.Call(koewire.MethodLocalNetworkStatus, nil)).Status
}

// dialDeviceAt pairs a device named name with r's engine and connects it
// through the TCP port at addr.
func (r *serveRun) dialDeviceAt(t *testing.T, addr, name string) (*testclient.KoeWire, error) {
	t.Helper()
	cert, err := testclient.NewCertificate(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.engine.devices.Add(name, cert.Certificate[0], "ios"); err != nil {
		t.Fatal(err)
	}
	raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), testclient.Options{
		Addr: addr, Certificate: &cert, FP: r.engine.id.FingerprintHex()})
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { raw.Close() })
	return testclient.ConnectKoeWire(t, raw, true), nil
}

// The user's setting of connections from the local network, on an engine
// with a TCP address: off by default, so the port does not listen; turned
// on, it listens and a device connects through it, and the device may read
// and set the switch; turned off, the port stops listening at
// once and the device that came through it is closed; the engine starts
// again with it off and no port; turned on, the port listens again and a
// device connects.
func TestLocalNetworkSettingOpensAndClosesThePort(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	flags := []string{serveTCP, serveLocalNetworkUnset}
	r := startServeFlags(t, data, cwd, script.Script{}, nil, flags)
	cli := r.dialKoeWire(t)
	if st := localNetwork(t, cli); st.Enabled || st.Tcp.State != koewire.TcpStateOff {
		t.Fatalf("by default: %+v", st)
	}
	if st := r.tcpStatus(t); st.State != koewire.TcpStateOff {
		t.Fatalf("engine.tcp_status by default: %+v", st)
	}

	res := cli.Call(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{Enabled: new(true)})
	st := rpctest.Decode[koewire.LocalNetworkSetResult](t, res).Status
	if !st.Enabled || st.Tcp.State != koewire.TcpStateListening || st.Tcp.Address == nil {
		t.Fatalf("turned on: %+v", st)
	}
	addr := *st.Tcp.Address
	phone, err := r.dialDeviceAt(t, addr, "iPhone")
	if err != nil {
		t.Fatalf("a device through the port: %v", err)
	}
	if st := localNetwork(t, phone); !st.Enabled {
		t.Fatalf("the device reads %+v", st)
	}
	if res := phone.Call(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{Enabled: new(true)}); res.Error != nil {
		t.Fatalf("device setting: %v", res.Error)
	}

	res = cli.Call(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{Enabled: new(false)})
	if st := rpctest.Decode[koewire.LocalNetworkSetResult](t, res).Status; st.Enabled || st.Tcp.State != koewire.TcpStateOff {
		t.Fatalf("turned off: %+v", st)
	}
	wantRefused(t, "turned off", addr)
	code, err := phone.WaitClosed(testutil.Context(t, 10*time.Second))
	if err != nil || code != websocket.StatusGoingAway {
		t.Fatalf("the device that came through the port: closed with %v, %v; want going away", code, err)
	}
	if st := r.tcpStatus(t); st.State != koewire.TcpStateOff {
		t.Fatalf("engine.tcp_status: %+v", st)
	}

	r.stopServe(t)
	r = startServeFlags(t, data, cwd, script.Script{}, nil, flags)
	cli = r.dialKoeWire(t)
	if st := localNetwork(t, cli); st.Enabled || st.Tcp.State != koewire.TcpStateOff {
		t.Fatalf("after a restart: %+v", st)
	}

	res = cli.Call(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{Enabled: new(true)})
	st = rpctest.Decode[koewire.LocalNetworkSetResult](t, res).Status
	if !st.Enabled || st.Tcp.State != koewire.TcpStateListening || st.Tcp.Address == nil {
		t.Fatalf("turned on: %+v", st)
	}
	ipad, err := r.dialDeviceAt(t, *st.Tcp.Address, "iPad")
	if err != nil {
		t.Fatalf("a device through the port opened again: %v", err)
	}
	if st := localNetwork(t, ipad); !st.Enabled || st.Tcp.State != koewire.TcpStateListening {
		t.Fatalf("a device through the port opened again reads %+v", st)
	}
}

// `koecode local-network status|on|off` reads and changes the setting: off
// by default, with the port closed; on, the port listens; any other use
// prints the usage.
func TestLocalNetworkCommand(t *testing.T) {
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, nil, []string{serveTCP, serveLocalNetworkUnset})
	code, out, errOut := r.cli(t, "local-network", "status")
	if code != 0 || !strings.Contains(out, "Connections from the local network: off") || !strings.Contains(out, "TCP port: off") {
		t.Fatalf("status = %d:\n%s%s", code, out, errOut)
	}
	code, out, errOut = r.cli(t, "local-network", "on")
	if code != 0 || !strings.Contains(out, "Connections from the local network: on") || !strings.Contains(out, "TCP port: listening (127.0.0.1:") {
		t.Fatalf("on = %d:\n%s%s", code, out, errOut)
	}
	code, out, errOut = r.cli(t, "local-network", "off")
	if code != 0 || !strings.Contains(out, "Connections from the local network: off") || !strings.Contains(out, "TCP port: off") {
		t.Fatalf("off = %d:\n%s%s", code, out, errOut)
	}
	for _, args := range [][]string{{"local-network"}, {"local-network", "flip"}, {"local-network", "on", "off"}} {
		if code, _, errOut := r.cli(t, args...); code != 2 || !strings.Contains(errOut, "usage: koecode local-network") {
			t.Errorf("%v = %d: %s", args, code, errOut)
		}
	}
}
