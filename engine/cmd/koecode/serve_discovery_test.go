// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/discovery"
	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestServeNetworkChange(t *testing.T) {
	network := platform.NewFakeNetwork(platform.NetOnline)
	var next atomic.Bool
	reads := make(chan struct{}, 8)
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) {
		h.network = network
		h.hosts = func(context.Context) pairlink.LinkHosts {
			defer func() { reads <- struct{}{} }()
			if next.Load() {
				return pairlink.LinkHosts{Hostname: "studio", IPs: []string{"192.0.2.2"}}
			}
			return pairlink.LinkHosts{Hostname: "old", IPs: []string{"192.0.2.1"}}
		}
	})
	cli := r.dialKoeWire(t)
	phone, err := r.dialDeviceAt(t, r.engine.tcpAddr, "phone")
	if err != nil {
		t.Fatal(err)
	}
	if st := localNetwork(t, cli); len(st.Addresses) != 3 || st.Addresses[0].Host != "old.local" {
		t.Fatalf("initial: %+v", st)
	}
	<-reads
	next.Store(true)
	// Reaching the third read means the watcher processed both the change
	// and an identical snapshot. No timer or scheduling assumptions.
	for range 3 {
		network.InvalidateAddresses()
		select {
		case <-reads:
		case <-time.After(5 * time.Second):
			t.Fatal("missed address notification")
		}
	}
	for _, c := range []*testclient.KoeWire{cli, phone} {
		res, frames := c.CallKeep(koewire.MethodLocalNetworkStatus, nil)
		st := rpctest.Decode[koewire.LocalNetworkStatusResult](t, res).Status
		var events []koewire.LocalNetworkStatus
		for _, fr := range frames {
			if m, ok := fr.Msg.(*koewire.LocalNetworkChanged); ok {
				events = append(events, m.Status)
			}
		}
		if len(st.Addresses) != 3 || st.Addresses[0].Host != "studio.local" || st.Addresses[2].Host != "192.0.2.2" || !reflect.DeepEqual(events, []koewire.LocalNetworkStatus{st}) {
			t.Fatalf("status %+v, events %+v", st, events)
		}
	}
}

func TestServeRemoteHost(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	for i, addr := range []string{"office.example", "new.example:123", ""} {
		flag := "invalid flag"
		if i == 0 {
			flag = addr
		}
		r := startServeFlags(t, data, cwd, script.Script{}, func(h *serveHooks) {
			h.hosts = func(context.Context) pairlink.LinkHosts {
				return pairlink.LinkHosts{Hostname: "desk", IPs: []string{"192.0.2.8"}}
			}
		}, []string{serveTCP, "--remote-host", flag})
		c := r.dialKoeWire(t)
		st := localNetwork(t, c)
		if st.AdditionalAddress == nil || *st.AdditionalAddress != addr {
			t.Fatalf("import %d: %+v", i, st)
		}
		bad := c.Call(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{Enabled: new(false), AdditionalAddress: new("bad host")})
		if bad.Error == nil || bad.Error.Code != koewire.RPCErrorCodeInvalidParams || !reflect.DeepEqual(localNetwork(t, c), st) {
			t.Fatal("invalid combined change")
		}
		w := rpctest.Decode[koewire.PairingOpenResult](t, c.Call(koewire.MethodPairingOpen, nil))
		link, err := pairlink.ParseLink(w.Link)
		port := portOfAddr(r.engine.tcpAddr)
		if err != nil || link.Port != port || !slices.Equal(link.Hosts, pairlink.HostsForLink(st.Addresses, port)) {
			t.Fatal("link and direct addresses differ")
		}
		if i == 1 && (len(st.Addresses) != 4 || st.Addresses[2].Port != 123 || slices.Contains(link.Hosts, "new.example")) {
			t.Fatal("wrong port projection")
		}
		if i < 2 {
			update := ""
			if i == 0 {
				update = "new.example:123"
			}
			rpctest.Decode[koewire.LocalNetworkSetResult](t, c.Call(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{AdditionalAddress: &update}))
		}
		r.stopServe(t)
	}
}

type discoveryDouble struct {
	name   string
	starts chan discovery.Request
	stops  chan struct{}
	state  discovery.State
}

func (d *discoveryDouble) Run(ctx context.Context, req discovery.Request, _ <-chan struct{}, confirm func(string)) discovery.State {
	d.starts <- req
	if d.state == discovery.Denied {
		return discovery.Denied
	}
	if d.state == discovery.Announced {
		confirm("Office")
	}
	<-ctx.Done()
	confirm("late")
	d.stops <- struct{}{}
	return discovery.Off
}
func discoveryServe(t *testing.T, state discovery.State, expiry time.Duration) (*serveRun, *testclient.KoeWire, *discoveryDouble) {
	t.Helper()
	d := &discoveryDouble{starts: make(chan discovery.Request, 10), stops: make(chan struct{}, 10), state: state}
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) {
		h.backend = d
		h.pairingWindow = expiry
		h.hosts = func(context.Context) pairlink.LinkHosts { return pairlink.LinkHosts{Hostname: "Desk"} }
	})
	d.name = r.engine.names.Name()
	return r, r.dialKoeWire(t), d
}

func (d *discoveryDouble) started(t *testing.T, port int) {
	t.Helper()
	select {
	case req := <-d.starts:
		if req.Port != uint16(port) || req.Name != d.name || req.TXT != "v=1" || req.Service != "_koecode._tcp" {
			t.Fatalf("registration %+v", req)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no registration")
	}
}
func (d *discoveryDouble) withdrawn(t *testing.T) {
	t.Helper()
	select {
	case <-d.stops:
	case <-time.After(5 * time.Second):
		t.Fatal("no withdrawal")
	}
}
func waitAnnouncement(t *testing.T, c *testclient.KoeWire, state discovery.State) {
	t.Helper()
	testutil.Eventually(t, string(state), 5*time.Second, func() bool {
		a := localNetwork(t, c).Announcement
		return a != nil && a.State == state && (state != discovery.Denied || a.Reason != nil) && (state != discovery.Announced || a.Name != nil && *a.Name == "Office")
	})
}

func TestServeDiscoveryWindow(t *testing.T) {
	r, c, d := discoveryServe(t, discovery.Announced, 0)
	waitAnnouncement(t, c, discovery.Off)
	if code, _, errOut := r.cli(t, "pair", "--json"); code != 0 {
		t.Fatal(errOut)
	}
	port := portOfAddr(r.engine.tcpAddr)
	d.started(t, port)
	waitAnnouncement(t, c, discovery.Announced)
	rpctest.Decode[koewire.PairingOpenResult](t, c.Call(koewire.MethodPairingOpen, nil))
	d.withdrawn(t)
	d.started(t, port)
	for _, on := range []bool{false, true} {
		st := rpctest.Decode[koewire.LocalNetworkSetResult](t, c.Call(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{Enabled: &on})).Status
		if !on {
			d.withdrawn(t)
			waitAnnouncement(t, c, discovery.Off)
		} else {
			d.started(t, portOfAddr(*st.Tcp.Address))
			waitAnnouncement(t, c, discovery.Announced)
		}
	}
	for i := range pairing.DefaultMaxFailures {
		_, err := r.engine.pairing.Claim(pairing.Claim{CertificateDER: []byte{1}, Token: "wrong", Remote: fmt.Sprintf("192.0.2.%d", i+1)})
		if err != pairing.ErrWrongToken {
			t.Fatal(err)
		}
	}
	d.withdrawn(t)
	waitAnnouncement(t, c, discovery.Off)
}

func TestServeDiscoveryLateConfirmation(t *testing.T) {
	for _, how := range []string{"close", "expire", "stop"} {
		t.Run(how, func(t *testing.T) {
			expiry := time.Minute
			if how == "expire" {
				expiry = 300 * time.Millisecond
			}
			r, c, d := discoveryServe(t, discovery.Starting, expiry)
			rpctest.Decode[koewire.PairingOpenResult](t, c.Call(koewire.MethodPairingOpen, nil))
			d.started(t, portOfAddr(r.engine.tcpAddr))
			switch how {
			case "close":
				if res := c.Call(koewire.MethodPairingClose, nil); res.Error != nil {
					t.Fatal(res.Error)
				}
			case "stop":
				r.stopServe(t)
				if len(d.stops) != 1 {
					t.Fatal("stop returned before withdrawal")
				}
			}
			d.withdrawn(t)
			if how != "stop" {
				waitAnnouncement(t, c, discovery.Off)
			}
		})
	}
}

func TestServeDiscoveryDeniedPairingByPINAndQR(t *testing.T) {
	r, c, d := discoveryServe(t, discovery.Denied, 0)
	for _, name := range []string{"PIN", "QR"} {
		w := rpctest.Decode[koewire.PairingOpenResult](t, c.Call(koewire.MethodPairingOpen, nil))
		d.started(t, portOfAddr(r.engine.tcpAddr))
		waitAnnouncement(t, c, discovery.Denied)
		link, err := pairlink.ParseLink(w.Link)
		if err != nil {
			t.Fatal(err)
		}
		cert, err := testclient.NewCertificate(name)
		if err != nil {
			t.Fatal(err)
		}
		req := testclient.ClaimRequest{DeviceName: name}
		if name == "PIN" {
			req.PIN = w.Pin
		} else {
			req.Token = link.Token
		}
		if _, failure := testclient.Claim(t, testclient.Options{Addr: r.engine.tcpAddr, FP: link.FP, Certificate: &cert}, req); failure != nil {
			t.Fatal(failure)
		}
		waitAnnouncement(t, c, discovery.Off)
	}
}

// A tunnel-only window commits without a PIN. Turning on direct access
// advertises that same window, and a successful tunnel claim withdraws it.
func TestTailcatDefaultWindowDiscovery(t *testing.T) {
	region := derptest.Start(t, nil)
	d := &discoveryDouble{starts: make(chan discovery.Request, 4), stops: make(chan struct{}, 4), state: discovery.Announced}
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
		h.backend = d
		h.hosts = func(context.Context) pairlink.LinkHosts { return pairlink.LinkHosts{Hostname: "Desk"} }
	}, []string{serveRemoteUnset, serveTCP, serveLocalNetworkUnset})
	d.name = r.engine.names.Name()
	c := r.dialKoeWire(t)
	w := rpctest.Decode[koewire.PairingOpenResult](t, c.Call(koewire.MethodPairingOpen, nil))
	link, err := pairlink.ParseLink(w.Link)
	if err != nil || w.Pin != "" || len(link.Hosts) != 0 || link.Tailcat == "" || len(d.starts) != 0 {
		t.Fatal("expected a tunnel-only window")
	}
	waitAnnouncement(t, c, discovery.Off)
	st := rpctest.Decode[koewire.LocalNetworkSetResult](t, c.Call(koewire.MethodLocalNetworkSet, &koewire.LocalNetworkSetParams{Enabled: new(true)})).Status
	d.started(t, portOfAddr(*st.Tcp.Address))
	waitAnnouncement(t, c, discovery.Announced)
	cert, err := testclient.NewCertificate("phone")
	if err != nil {
		t.Fatal(err)
	}
	opts := testclient.Options{Addr: tailcatAddr, NetDial: tailcatDial(t, link.Tailcat), Certificate: &cert, FP: link.FP}
	if _, failure := testclient.Claim(t, opts, testclient.ClaimRequest{Token: link.Token, DeviceName: "phone"}); failure != nil {
		t.Fatal(failure)
	}
	d.withdrawn(t)
	waitAnnouncement(t, c, discovery.Off)
}
