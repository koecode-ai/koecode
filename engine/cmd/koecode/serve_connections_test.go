// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/localnet"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/remote"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/heldnet"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Each patch changes the initial settings. Disabling TCP must come last.
var connectionChanges = []struct {
	name, method string
	params       map[string]any
}{
	{"relay", koewire.MethodRemoteSet, map[string]any{"relay": map[string]any{"kind": "none"}}},
	{"address", koewire.MethodLocalNetworkSet, map[string]any{"additional_address": "office.example:4321"}},
	{"direct", koewire.MethodLocalNetworkSet, map[string]any{"enabled": false}},
}

// Keep the tunnel off even when a device is paired or the window opens.
func connectionEngine(t *testing.T) *serveRun {
	t.Helper()
	data := t.TempDir()
	if err := remote.SaveEnabled(data, false); err != nil {
		t.Fatal(err)
	}
	return startServeFlags(t, data, t.TempDir(), script.Script{}, func(h *serveHooks) {
		h.hosts = func(context.Context) pairlink.LinkHosts {
			return pairlink.LinkHosts{Hostname: "studio", IPs: []string{"192.0.2.1"}}
		}
	}, []string{serveTCP})
}

func connectionFiles(t *testing.T, r *serveRun) [2]string {
	t.Helper()
	var files [2]string
	for i, name := range []string{localnet.SettingsFile, remote.SettingsFile} {
		files[i] = string(mustReadFile(t, filepath.Join(r.data, name)))
	}
	return files
}

// The switch of each setting changes nothing else of it: the relay and the
// additional address stay as they were.
func TestConnectionSwitches(t *testing.T) {
	r := connectionEngine(t)
	current := r.dialKoeWire(t)
	const host = "office.example:4321"
	rpctest.Decode[koewire.LocalNetworkSetResult](t, current.Call(koewire.MethodLocalNetworkSet, map[string]any{"additional_address": host}))
	rpctest.Decode[koewire.RemoteSetResult](t, current.Call(koewire.MethodRemoteSet, map[string]any{"relay": koewire.Relay{Kind: koewire.RelayKindNone}}))

	for _, on := range []bool{true, false} {
		st := rpctest.Decode[koewire.RemoteSetResult](t, current.Call(koewire.MethodRemoteSet, map[string]any{"enabled": on})).Status
		if st.Enabled != on || st.Relay == nil || st.Relay.Kind != koewire.RelayKindNone {
			t.Fatalf("enabled=%t changed the relay or failed to update the switch", on)
		}
		if st.State != koewire.RemoteStateOff || st.Reason == nil || st.Reason.Code != texts.CodeRemoteNoRelay {
			t.Fatalf("enabled=%t: expected off because no relay was selected", on)
		}
	}
	rpctest.Decode[koewire.LocalNetworkSetResult](t, current.Call(koewire.MethodLocalNetworkSet, map[string]any{"enabled": false}))
	// Check both the existing connection and a fresh local admission.
	for _, c := range []*testclient.KoeWire{current, r.dialKoeWire(t)} {
		direct := localNetwork(t, c)
		tunnel := rpctest.Decode[koewire.RemoteStatusResult](t, c.Call(koewire.MethodRemoteStatus, nil)).Status
		if direct.Enabled || direct.Tcp.State != koewire.TcpStateOff || direct.Addresses == nil || len(direct.Addresses) != 0 {
			t.Fatal("direct listener or routes still active")
		}
		if direct.AdditionalAddress == nil || *direct.AdditionalAddress != host {
			t.Fatal("direct switch lost the additional address")
		}
		if tunnel.Enabled || tunnel.State != koewire.RemoteStateOff || tunnel.Relay == nil || tunnel.Relay.Kind != koewire.RelayKindNone {
			t.Fatal("direct switch changed tunnel settings")
		}
	}
	rpctest.Decode[koewire.LocalNetworkSetResult](t, current.Call(koewire.MethodLocalNetworkSet, map[string]any{"enabled": true}))
	want := koewire.DirectAddress{Kind: koewire.DirectAddressKindAdditional, Host: "office.example", Port: 4321}
	if st := localNetwork(t, current); st.Tcp.State != koewire.TcpStateListening || !slices.Contains(st.Addresses, want) {
		t.Fatalf("direct route after reopening: %+v", st)
	}
}

func TestServeBrokenLocalNetwork(t *testing.T) {
	for _, host := range []string{"", "seed.example"} {
		t.Run("remote-host="+host, func(t *testing.T) {
			data := t.TempDir()
			if err := os.WriteFile(filepath.Join(data, localnet.SettingsFile), []byte(`{"enab`), 0o600); err != nil {
				t.Fatal(err)
			}
			flags := []string{serveTCP}
			if host != "" {
				flags = append(flags, "--remote-host", host)
			}
			r := startServeFlags(t, data, t.TempDir(), script.Script{}, nil, flags)
			c := r.dialKoeWire(t)
			st := localNetwork(t, c)
			if st.Enabled || st.Tcp.State != koewire.TcpStateOff || st.AdditionalAddress == nil || *st.AdditionalAddress != host {
				t.Fatalf("unexpected defaults: %+v", st)
			}
			if !bytes.Contains(mustReadFile(t, r.engine.logPath), []byte("cannot read direct settings")) {
				t.Error("missing warning about broken settings")
			}
			rpctest.Decode[koewire.LocalNetworkSetResult](t, c.Call(koewire.MethodLocalNetworkSet, map[string]any{"enabled": true}))
			const addr = "office.example"
			rpctest.Decode[koewire.LocalNetworkSetResult](t, c.Call(koewire.MethodLocalNetworkSet, map[string]any{"additional_address": addr}))
			saved, err := localnet.Read(data)
			if err != nil || saved.Enabled == nil || !*saved.Enabled || saved.AdditionalAddress == nil || *saved.AdditionalAddress != addr {
				t.Fatalf("recovered settings: %+v, %v", saved, err)
			}
		})
	}
}

func TestConnectionRoles(t *testing.T) {
	for _, role := range []rpc.Role{rpc.RoleCLI, rpc.RoleDesktopApp, rpc.RoleMacApp, rpc.RoleDevice, rpc.RoleSession, rpc.RoleUnauthenticated} {
		t.Run(string(role), func(t *testing.T) {
			r := connectionEngine(t)
			var c *testclient.KoeWire
			switch role {
			case rpc.RoleCLI:
				c = r.dialKoeWire(t)
			case rpc.RoleDevice:
				c = r.dialDeviceKoeWire(t, "phone")
			}
			for _, change := range connectionChanges {
				t.Run(change.name, func(t *testing.T) {
					before := connectionFiles(t, r)
					var res *koewire.RPCResult
					if c != nil {
						res = c.Call(change.method, change.params)
					} else {
						res = r.callAs(t, rpctest.Principal(role), change.method, change.params)
					}
					if role == rpc.RoleSession || role == rpc.RoleUnauthenticated {
						if errCode(res) != koewire.RPCErrorCodeUnauthorized || connectionFiles(t, r) != before {
							t.Fatalf("expected rejection without changes, got %+v", res)
						}
						return
					}
					switch change.name {
					case "relay":
						st := rpctest.Decode[koewire.RemoteSetResult](t, res).Status
						saved, err := remote.ReadSettings(r.data)
						if err != nil || st.Enabled || st.Relay == nil || st.Relay.Kind != koewire.RelayKindNone || !reflect.DeepEqual(st.Relay, saved.Relay) {
							t.Fatalf("relay: %+v, saved %+v, %v", st, saved, err)
						}
					case "address", "direct":
						st := rpctest.Decode[koewire.LocalNetworkSetResult](t, res).Status
						saved, err := localnet.Read(r.data)
						if st.Enabled != (change.name == "address") || st.AdditionalAddress == nil || *st.AdditionalAddress != "office.example:4321" {
							t.Fatalf("unexpected settings: %+v", st)
						}
						if err != nil || !reflect.DeepEqual(saved.AdditionalAddress, st.AdditionalAddress) || saved.Enabled == nil || *saved.Enabled != st.Enabled {
							t.Fatalf("direct: %+v, saved %+v, %v", st, saved, err)
						}
						if !st.Enabled && (st.Addresses == nil || len(st.Addresses) != 0 || st.Tcp.State != koewire.TcpStateOff) {
							t.Fatalf("off: %+v", st)
						}
					}
				})
			}
		})
	}
}

// TestHelperConnectionSettings runs as a child of a session shell.
func TestHelperConnectionSettings(t *testing.T) {
	sock := os.Getenv(envHelperSocket)
	if sock == "" {
		t.Skip("helper process only")
	}
	out := os.Getenv(envHelperOut)
	result := "failed"
	defer func() {
		if err := os.WriteFile(out+".tmp", []byte(result), 0o600); err == nil {
			_ = os.Rename(out+".tmp", out)
		}
	}()
	raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), testclient.Options{Socket: sock})
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	c, auth := testclient.HelloKoeWire(t, raw, true)
	if auth.Authenticated || auth.Reason == nil || *auth.Reason != koewire.AuthStatusReasonSessionProcess {
		t.Fatalf("auth: %+v", auth)
	}
	testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	for _, change := range connectionChanges {
		if res := c.Call(change.method, change.params); errCode(res) != koewire.RPCErrorCodeUnauthorized {
			result = fmt.Sprintf("%s: %+v", change.name, res)
			return
		}
	}
	result = "unauthorized"
}

func TestConnectionRolesSessionProcess(t *testing.T) {
	r := connectionEngine(t)
	c := r.dialKoeWire(t)
	proj := clientJSON[koewire.Project](t, r, "project", "create", "Project", r.cwd)
	session := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID, Name: new("session")})
	waitState(t, r, session.ID, "ready")
	before := connectionFiles(t, r)
	path := r.sessionHelper(t, c, session.ID, "TestHelperConnectionSettings")
	if b, err := os.ReadFile(path); err != nil || string(b) != "unauthorized" || connectionFiles(t, r) != before {
		t.Fatalf("session process: %q, %v", b, err)
	}
}

// Inspect the raw bytes too, as the decoder can ignore unknown fields.
func privateFrame(t *testing.T, c *testclient.KoeWire) koewire.Message {
	t.Helper()
	f, raw, err := c.Frame(testutil.Context(t, 5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"addresses", "additional_address", "office.example", "studio.local", "192.0.2.1"} {
		if bytes.Contains(raw.Data, []byte(field)) {
			t.Fatalf("%s exposed %q", f.Type, field)
		}
	}
	return f.Msg
}

func (r *serveRun) pendingTCP(t *testing.T, cert *tls.Certificate) *testclient.KoeWire {
	t.Helper()
	raw, err := testclient.Dial(testutil.Context(t, 5*time.Second), testclient.Options{Addr: r.tcpAddr(t), FP: r.engine.id.FingerprintHex(), Certificate: cert})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	return testclient.NewKoeWire(t, raw, false)
}

func (r *serveRun) unpairedTCP(t *testing.T, cert *tls.Certificate) *testclient.KoeWire {
	t.Helper()
	c := r.pendingTCP(t, cert)
	auth, ok := privateFrame(t, c).(*koewire.AuthStatus)
	if !ok || auth.Authenticated || auth.Reason == nil || *auth.Reason != koewire.AuthStatusReasonPairingRequired {
		t.Fatalf("auth: %+v", auth)
	}
	c.SendKoeWire(client.NewHello(client.Options{Kind: koewire.ClientKindAndroid, DeviceName: "phone", AppVersion: "1"}))
	welcome, ok := privateFrame(t, c).(*koewire.Welcome)
	if !ok || welcome.Authenticated {
		t.Fatalf("welcome: %+v", welcome)
	}
	c.Welcome = welcome
	return c
}

func TestConnectionRolesUnpaired(t *testing.T) {
	r := connectionEngine(t)
	stranger, err := testclient.NewCertificate("stranger")
	if err != nil {
		t.Fatal(err)
	}
	dev, revoked := r.pairTCP(t, "old")
	if res := r.macCall(t, koewire.MethodDeviceRevoke, map[string]any{"device_id": *dev.Welcome.DeviceID}); res.Error != nil {
		t.Fatal(res.Error)
	}
	revokedClose(t, dev, time.Now(), "revoked")
	for _, window := range []bool{false, true} {
		if window {
			if _, err := r.engine.pairing.Open(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		for name, cert := range map[string]*tls.Certificate{"stranger": &stranger, "revoked": revoked} {
			t.Run(fmt.Sprintf("%s/window=%t", name, window), func(t *testing.T) {
				for _, change := range connectionChanges {
					t.Run(change.name, func(t *testing.T) {
						before := connectionFiles(t, r)
						c := r.unpairedTCP(t, cert)
						c.SendKoeWire(&koewire.RPC{ID: "set", Method: change.method, Params: change.params})
						m, ok := privateFrame(t, c).(*koewire.Close)
						if !ok || m.Code != koewire.CloseCodeUnauthorized || connectionFiles(t, r) != before {
							t.Fatalf("expected unauthorized close without changes: %+v", m)
						}
					})
				}
			})
		}
	}
}

func TestConnectionEvents(t *testing.T) {
	r := connectionEngine(t)
	writer := r.dialKoeWire(t)
	cli := r.dialKoeWire(t)
	phone := r.dialDeviceKoeWire(t, "phone")
	port, _ := r.engine.srv.DirectAddresses()
	base := []koewire.DirectAddress{
		{Kind: "local_name", Host: "studio.local", Port: int64(port)},
		{Kind: "short_name", Host: "studio", Port: int64(port)},
		{Kind: "ip", Host: "192.0.2.1", Port: int64(port)},
	}
	// A separate writer leaves both readers' queues intact. Read through
	// the next status answer to count all events, including duplicates.
	for _, step := range []struct {
		address, host string
		port          int64
		changed       bool
	}{
		{"office.example", "office.example", int64(port), true},
		{"office.example", "office.example", int64(port), false},
		{"other.example:4321", "other.example", 4321, true},
		{"", "", 0, true},
		{"", "", 0, false},
	} {
		st := rpctest.Decode[koewire.LocalNetworkSetResult](t, writer.Call(koewire.MethodLocalNetworkSet, map[string]any{"additional_address": step.address})).Status
		want := slices.Clone(base)
		if step.host != "" {
			want = slices.Insert(want, 2, koewire.DirectAddress{Kind: "additional", Host: step.host, Port: step.port})
		}
		if !slices.Equal(st.Addresses, want) || st.AdditionalAddress == nil || *st.AdditionalAddress != step.address {
			t.Fatalf("%q: %+v", step.address, st)
		}
		checkDirectEvents(t, st, step.changed, cli, phone)
	}
	second := r.dialKoeWire(t)
	for i, on := range []bool{false, false, true, true} {
		st := rpctest.Decode[koewire.LocalNetworkSetResult](t, writer.Call(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{Enabled: &on})).Status
		if st.Enabled != on || st.Addresses == nil || on != (len(st.Addresses) > 0) {
			t.Fatalf("enabled %t: %+v", on, st)
		}
		checkDirectEvents(t, st, i%2 == 0, cli, second)
	}
}

func checkDirectEvents(t *testing.T, st koewire.LocalNetworkStatus, changed bool, readers ...*testclient.KoeWire) {
	t.Helper()
	for _, c := range readers {
		res, frames := c.CallKeep(koewire.MethodLocalNetworkStatus, nil)
		got := rpctest.Decode[koewire.LocalNetworkStatusResult](t, res).Status
		var events []koewire.LocalNetworkStatus
		for _, fr := range frames {
			if m, ok := fr.Msg.(*koewire.LocalNetworkChanged); ok {
				events = append(events, m.Status)
			}
		}
		var expected []koewire.LocalNetworkStatus
		if changed {
			expected = append(expected, st)
		}
		if !reflect.DeepEqual(got, st) || !reflect.DeepEqual(events, expected) {
			t.Fatalf("client %s: status %+v, events %+v, want %+v", c.Welcome.ClientID, got, events, expected)
		}
	}
}

func TestConnectionEventsRelay(t *testing.T) {
	r := connectionEngine(t)
	cli := r.dialKoeWire(t)
	phone := r.dialDeviceKoeWire(t, "phone")
	writer := r.dialKoeWire(t)
	// The next distinct relay fences the unchanged write in the event stream.
	for _, kind := range []koewire.RelayKind{"none", "none", "koecode"} {
		st := rpctest.Decode[koewire.RemoteSetResult](t, writer.Call(koewire.MethodRemoteSet, &koewire.RemoteSetParams{Relay: &koewire.Relay{Kind: kind}})).Status
		if st.Enabled || st.Relay == nil || st.Relay.Kind != kind {
			t.Fatalf("relay %s: %+v", kind, st)
		}
	}
	for _, c := range []*testclient.KoeWire{cli, phone} {
		for _, want := range []koewire.RelayKind{"none", "koecode"} {
			m, _ := testclient.ExpectKoeWire[koewire.RemoteChanged](t, c, nil)
			if m.Enabled || m.State != koewire.RemoteStateOff || m.Relay == nil || m.Relay.Kind != want {
				t.Fatalf("client %s: %+v, want %s", c.Welcome.ClientID, m, want)
			}
		}
	}
}

func TestConnectionEventsUnpaired(t *testing.T) {
	r := connectionEngine(t)
	if _, err := r.engine.pairing.Open(t.Context()); err != nil {
		t.Fatal(err)
	}
	cert, err := testclient.NewCertificate("stranger")
	if err != nil {
		t.Fatal(err)
	}
	writer := r.dialKoeWire(t)
	t.Run("no_certificate", func(t *testing.T) {
		c := r.pendingTCP(t, nil)
		auth, ok := privateFrame(t, c).(*koewire.AuthStatus)
		if !ok || auth.Authenticated || auth.Reason == nil || *auth.Reason != koewire.AuthStatusReasonNoCertificate {
			t.Fatalf("auth: %+v", auth)
		}
	})
	for i, action := range []string{"status", "resync"} {
		t.Run(action, func(t *testing.T) {
			c := r.unpairedTCP(t, &cert)
			patch := map[string]any{"additional_address": fmt.Sprintf("office.example:%d", 4321+i)}
			st := rpctest.Decode[koewire.LocalNetworkSetResult](t, writer.Call(koewire.MethodLocalNetworkSet, patch)).Status
			if len(st.Addresses) != 4 || c.Welcome.BootID == nil {
				t.Fatalf("missing addresses or boot id: %+v", st)
			}
			c.SendKoeWire(&koewire.RPC{ID: "ping", Method: koewire.MethodEnginePing, Params: map[string]any{}})
			if m, ok := privateFrame(t, c).(*koewire.RPCResult); !ok || m.ID != "ping" || m.Error != nil {
				t.Fatalf("ping: %+v", m)
			}
			if action == "status" {
				c.SendKoeWire(&koewire.RPC{ID: "status", Method: koewire.MethodLocalNetworkStatus, Params: map[string]any{}})
			} else {
				// The very same cursor must replay the list for an authenticated reader.
				cursor := &koewire.Resync{BootID: c.Welcome.BootID, LastSeq: c.Welcome.LastSeq}
				reader := r.dialKoeWire(t)
				reader.SendKoeWire(cursor)
				m, _ := testclient.ExpectKoeWire[koewire.LocalNetworkChanged](t, reader, nil)
				if !reflect.DeepEqual(m.Status, st) {
					t.Fatalf("replayed %+v, want %+v", m.Status, st)
				}
				c.SendKoeWire(cursor)
			}
			if m, ok := privateFrame(t, c).(*koewire.Close); !ok || m.Code != koewire.CloseCodeUnauthorized {
				t.Fatalf("%s: %+v", action, m)
			}
		})
	}
}

func TestDirectWritten(t *testing.T) {
	data := t.TempDir()
	if err := localnet.Save(data, false); err != nil {
		t.Fatal(err)
	}
	r := startServeFlags(t, data, t.TempDir(), script.Script{}, nil, []string{serveTCP})
	listeners := make(chan *heldnet.Listener, 1)
	r.engine.tcp.bind(r.engine.srv, func(addr string, _ func(string) (net.Listener, error)) (net.Listener, error) {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			return nil, err
		}
		held := heldnet.Wrap(l)
		listeners <- held
		return r.engine.srv.WrapTLS(held), nil
	})
	cli := r.dialKoeWire(t)
	st := rpctest.Decode[koewire.LocalNetworkSetResult](t, cli.Call(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{Enabled: new(true)})).Status
	if st.Tcp.Address == nil {
		t.Fatal("no TCP listener")
	}
	held := <-listeners
	// Hold the writer across both the changed event and the answer.
	dev, err := r.dialDeviceAt(t, *st.Tcp.Address, "phone")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	holdWriter(t, held, func() {
		dev.SendKoeWire(&koewire.RPC{ID: "off", Method: koewire.MethodLocalNetworkSet, Params: map[string]any{"enabled": false}})
	})
	select {
	case <-held.Closed():
	default:
		t.Fatal("listener still accepting while answer held")
	}
	if localNetwork(t, cli).Enabled {
		t.Fatal("direct connection still enabled")
	}
	var open bool
	for _, conn := range r.engine.srv.Conns() {
		if conn.ID() == dev.Welcome.ClientID {
			open = true
		}
	}
	if !open {
		t.Fatal("device closing before the writer was released")
	}
	held.Release()
	event, _ := testclient.ExpectKoeWire[koewire.LocalNetworkChanged](t, dev, nil)
	frame, _, err := dev.Frame(testutil.Context(t, 5*time.Second))
	res, ok := frame.Msg.(*koewire.RPCResult)
	if err != nil || !ok || res.ID != "off" {
		t.Fatalf("expected off result before close, got %s, %v", frame.Type, err)
	}
	off := rpctest.Decode[koewire.LocalNetworkSetResult](t, res).Status
	if !reflect.DeepEqual(event.Status, off) || off.Enabled || off.Tcp.State != koewire.TcpStateOff || off.Addresses == nil || len(off.Addresses) != 0 {
		t.Fatalf("off: %+v", off)
	}
	wantGoingAway(t, "device after local_network.set", dev.Client)
}
