// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package derptest runs a DERP relay on 127.0.0.1 inside a Go test, so
// that no test of remote access reaches tailcat.dev or the Internet. The
// relay of the clients' tests, which run the engine as a process, is the
// testrelay command.
package derptest

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"

	"tailscale.com/derp/derpserver"
	"tailscale.com/net/netcheck"
	"tailscale.com/syncs"
	"tailscale.com/tailcfg"
	"tailscale.com/types/key"
)

// RegionID is the test relay's region id.
const RegionID = 900

// Region is the region of a test relay on 127.0.0.1:port, whose
// certificate is not checked.
func Region(port int) *tailcfg.DERPRegion {
	return &tailcfg.DERPRegion{RegionID: RegionID, RegionCode: "test", Nodes: []*tailcfg.DERPNode{{
		Name: "900a", RegionID: RegionID, HostName: "127.0.0.1", IPv4: "127.0.0.1",
		DERPPort: port, STUNPort: -1, InsecureForTests: true,
	}}}
}

// Start runs a DERP relay with TLS on a free port of 127.0.0.1 until the
// test ends, and returns its region. wrap, when not nil, wraps the relay's
// handler (a test that records what the relay carries).
func Start(t testing.TB, wrap func(http.Handler) http.Handler) *tailcfg.DERPRegion {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return StartOn(t, ln, wrap)
}

// StartOn is Start serving on ln.
func StartOn(t testing.TB, ln net.Listener, wrap func(http.Handler) http.Handler) *tailcfg.DERPRegion {
	t.Helper()
	NoCaptivePortal()
	d := derpserver.New(key.NewNode(), t.Logf)
	var h http.Handler = derpserver.Handler(d)
	if wrap != nil {
		h = wrap(h)
	}
	srv := httptest.NewUnstartedServer(h)
	srv.Listener.Close()
	srv.Listener = ln
	srv.StartTLS()
	t.Cleanup(func() {
		srv.Close()
		d.Close()
	})
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return Region(port)
}

// NoCaptivePortal keeps netcheck from probing the Internet for a captive
// portal. The hook may be set only once per process, so it is set once.
var NoCaptivePortal = sync.OnceFunc(func() {
	netcheck.HookStartCaptivePortalDetection.Set(func(context.Context, *netcheck.Client, *tailcfg.DERPMap, tailcfg.DERPRegionID, func(bool)) (<-chan struct{}, func()) {
		return syncs.ClosedChan(), func() {}
	})
})
