// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"errors"
	"log/slog"
	"net"
	"reflect"
	"slices"
	"testing"

	"koecode.ai/engine/internal/localnet"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil/heldnet"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// changedIn is the local_network.changed among frames, or the next one
// the client gets.
func changedIn(t *testing.T, c *testclient.KoeWire, frames []koewire.Frame) *koewire.LocalNetworkChanged {
	t.Helper()
	for _, f := range frames {
		if m, ok := f.Msg.(*koewire.LocalNetworkChanged); ok {
			return m
		}
	}
	m, _ := testclient.ExpectKoeWire[koewire.LocalNetworkChanged](t, c, nil)
	return m
}

// local_network.status and local_network.set: a local client reads the
// setting with the port, turns it off and on, and the clients get local_network.changed; a setting the port cannot keep is
// an internal error, and nothing changes.
func TestLocalNetworkSetting(t *testing.T) {
	h := newHandoverFixture(t)
	h.tcp.IdentityImported()
	c := testclient.ConnectKoeWire(t, h.dialLocal(t), true)

	st := rpctest.Decode[koewire.LocalNetworkStatusResult](t, c.Call(koewire.MethodLocalNetworkStatus, nil)).Status
	if !st.Enabled || st.Tcp.State != koewire.TcpStateListening {
		t.Fatalf("status: %+v", st)
	}

	if res := c.Call(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams || !h.tcp.read().Enabled {
		t.Fatalf("empty patch: %+v", res)
	}
	res, frames := c.CallKeep(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{Enabled: new(false)})
	st = rpctest.Decode[koewire.LocalNetworkSetResult](t, res).Status
	if st.Enabled || st.Tcp.State != koewire.TcpStateOff || st.Tcp.Address == nil {
		t.Fatalf("set off: %+v", st)
	}
	if ev := changedIn(t, c, frames); ev.Status.Enabled || ev.Status.Tcp.State != koewire.TcpStateOff {
		t.Fatalf("local_network.changed after off: %+v", ev.Status)
	}

	h.tcp.mu.Lock()
	h.tcp.saveErr = errors.New("disk full")
	h.tcp.mu.Unlock()
	if res := c.Call(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{Enabled: new(true)}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInternal {
		t.Fatalf("a setting that cannot be kept: %+v", res)
	}
	if st := rpctest.Decode[koewire.LocalNetworkStatusResult](t, c.Call(koewire.MethodLocalNetworkStatus, nil)).Status; st.Enabled || st.Tcp.State != koewire.TcpStateOff {
		t.Fatalf("after a failed change: %+v", st)
	}
	h.tcp.mu.Lock()
	h.tcp.saveErr = nil
	h.tcp.mu.Unlock()

	res, frames = c.CallKeep(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{Enabled: new(true)})
	if st := rpctest.Decode[koewire.LocalNetworkSetResult](t, res).Status; !st.Enabled || st.Tcp.State != koewire.TcpStateListening {
		t.Fatalf("set on: %+v", st)
	}
	if ev := changedIn(t, c, frames); !ev.Status.Enabled || ev.Status.Tcp.State != koewire.TcpStateListening {
		t.Fatalf("local_network.changed after on: %+v", ev.Status)
	}
}

func TestDirectAddressEventsAndDevicePatch(t *testing.T) {
	dir := t.TempDir()
	d := server.DirectState{Enabled: true, TCP: tcpStatus(koewire.TcpStateListening), Port: 47651, Hosts: pairlink.LinkHosts{Hostname: "Desk", IPs: []string{"192.0.2.3"}}}
	announcement := koewire.AnnouncementStateOff
	f := newPairingFixtureServer(t, nil, func(c *server.Config) {
		c.Direct = &server.DirectConfig{
			Read:         func() server.DirectState { return d },
			Announcement: func(server.DirectState) *koewire.Announcement { return &koewire.Announcement{State: announcement} },
			Apply: func(p localnet.Settings) (net.Listener, error) {
				s, err := localnet.Update(dir, p, slog.Default())
				if err == nil {
					d.AdditionalAddress = *s.AdditionalAddress
				}
				return nil, err
			},
		}
	})
	f.openWindow(t)
	unknown := newCert(t, "unknown")
	stranger := testclient.ConnectKoeWire(t, f.dialTLS(t, &unknown), true)
	if stranger.Welcome.Authenticated {
		t.Fatal("unexpected admission")
	}
	cert := newCert(t, "phone")
	if _, err := f.devices.Add("phone", cert.Certificate[0], "ios"); err != nil {
		t.Fatal(err)
	}
	phone := testclient.ConnectKoeWire(t, f.dialTLS(t, &cert), true)
	cli := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	events := func(c *testclient.KoeWire, frames []koewire.Frame, want ...koewire.LocalNetworkStatus) {
		t.Helper()
		res, more := c.CallKeep(koewire.MethodEnginePing, nil)
		if res.Error != nil {
			t.Fatal(res.Error)
		}
		var got []koewire.LocalNetworkStatus
		for _, fr := range append(frames, more...) {
			if m, ok := fr.Msg.(*koewire.LocalNetworkChanged); ok {
				got = append(got, m.Status)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("events %+v, want %+v", got, want)
		}
	}
	status := func() koewire.LocalNetworkStatus {
		return rpctest.Decode[koewire.LocalNetworkStatusResult](t, cli.Call(koewire.MethodLocalNetworkStatus, nil)).Status
	}
	res, frames := phone.CallKeep(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{AdditionalAddress: new("other.example:99")})
	st := rpctest.Decode[koewire.LocalNetworkSetResult](t, res).Status
	want := []koewire.DirectAddress{
		{Host: "desk.local", Kind: koewire.DirectAddressKindLocalName, Port: 47651},
		{Host: "desk", Kind: koewire.DirectAddressKindShortName, Port: 47651},
		{Host: "other.example", Kind: koewire.DirectAddressKindAdditional, Port: 99},
		{Host: "192.0.2.3", Kind: koewire.DirectAddressKindIP, Port: 47651},
	}
	if !slices.Equal(st.Addresses, want) || !st.Enabled {
		t.Fatalf("patch: %+v", st)
	}
	port, list := f.srv.DirectAddresses()
	if port != 47651 || !slices.Equal(list, want) {
		t.Fatalf("pairing: %d %+v", port, list)
	}
	list[0].Host = "mutated"
	f.srv.RefreshDirect()
	events(phone, frames, st)
	events(cli, nil, st)
	events(stranger, nil)
	if !reflect.DeepEqual(status(), st) {
		t.Fatal("inconsistent status")
	}
	d.Hosts.Hostname = "New"
	f.srv.RefreshDirect()
	d.Hosts.Hostname = "new.local"
	f.srv.RefreshDirect()
	announcement = koewire.AnnouncementStateStarting
	f.srv.RefreshDirect()
	f.srv.RefreshDirect()
	st.Addresses[0].Host = "new.local"
	st.Addresses[1].Host = "new"
	next := st
	next.Announcement = &koewire.Announcement{State: announcement}
	events(phone, nil, st, next)
	events(cli, nil, st, next)
	events(stranger, nil)
	d.TCP = tcpStatus(koewire.TcpStateAwaitingPort)
	f.srv.RefreshDirect()
	st = status()
	if st.Addresses == nil || len(st.Addresses) != 0 || *st.AdditionalAddress != "other.example:99" {
		t.Fatalf("no listener: %+v", st)
	}
	for _, value := range []string{"changed.example", ""} {
		st = rpctest.Decode[koewire.LocalNetworkSetResult](t, cli.Call(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{AdditionalAddress: &value})).Status
		if *st.AdditionalAddress != value {
			t.Fatal(st)
		}
	}
	stranger.SendKoeWire(&koewire.RPC{ID: "denied", Method: koewire.MethodLocalNetworkStatus, Params: map[string]any{}})
	frame, _, err := stranger.Frame(ctxT(t))
	if msg, ok := frame.Msg.(*koewire.Close); err != nil || !ok || msg.Code != koewire.CloseCodeUnauthorized {
		t.Fatalf("unexpected unauthenticated response: %v %v", frame, err)
	}
}

func TestTCPDeviceAnswerWrittenBeforeCloseAndReopen(t *testing.T) {
	var current net.Listener
	var srv *server.Server
	f := newFixture(t, func(cfg *server.Config) {
		cfg.Direct = &server.DirectConfig{
			Read: func() server.DirectState {
				if current == nil {
					return server.DirectState{TCP: tcpStatus(koewire.TcpStateOff)}
				}
				return server.DirectState{Enabled: true, TCP: tcpStatus(koewire.TcpStateListening), Port: current.Addr().(*net.TCPAddr).Port}
			},
			Apply: func(p localnet.Settings) (net.Listener, error) {
				if !*p.Enabled {
					old := current
					current = nil
					return old, old.Close()
				}
				l, err := srv.ListenTLS("127.0.0.1:0")
				if err == nil {
					current = l
					go srv.Serve(l)
				}
				return nil, err
			},
		}
	})
	srv = f.srv
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	held := heldnet.Wrap(raw)
	current = srv.WrapTLS(held)
	go srv.Serve(current)
	srv.RefreshDirect()
	cert := newCert(t, "phone")
	if _, err := f.devices.Add("phone", cert.Certificate[0], "ios"); err != nil {
		t.Fatal(err)
	}
	dial := func(addr string) *testclient.Client {
		c, err := testclient.Dial(ctxT(t), testclient.Options{Addr: addr, Certificate: &cert, FP: f.id.FingerprintHex()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	old := dial(raw.Addr().String())
	phone := testclient.ConnectKoeWire(t, old, true)
	local := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	held.Hold()
	defer held.Release()
	phone.SendKoeWire(&koewire.RPC{ID: "disable", Method: koewire.MethodLocalNetworkSet, Params: map[string]any{"enabled": false}})
	ctx := ctxT(t)
	select {
	case <-held.Blocked():
	case <-ctx.Done():
		t.Fatal("answer did not reach writer")
	}
	select {
	case <-held.Closed():
	case <-ctx.Done():
		t.Fatal("listener still open")
	}
	st := rpctest.Decode[koewire.LocalNetworkSetResult](t, local.Call(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{Enabled: new(true)})).Status
	if !st.Enabled {
		t.Fatal(st)
	}
	port, _ := srv.DirectAddresses()
	next := testclient.ConnectKoeWire(t, dial((&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}).String()), true)
	held.Release()
	answer, _ := testclient.ExpectKoeWire[koewire.RPCResult](t, phone, nil)
	if answer.ID != "disable" || rpctest.Decode[koewire.LocalNetworkSetResult](t, answer).Status.Enabled {
		t.Fatal(answer)
	}
	waitGoingAway(t, "old listener", old)
	for _, c := range []*testclient.KoeWire{local, next} {
		if r := c.Call(koewire.MethodEnginePing, nil); r.Error != nil {
			t.Fatal(r.Error)
		}
	}
}
