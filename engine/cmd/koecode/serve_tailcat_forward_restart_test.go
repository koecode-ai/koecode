// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"crypto/tls"
	"net"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The remote engine restarts while a desktop app has a page of it open: the
// forward of tunnels stays, as the app keeps it, and the app's next
// connection asks for a forward of its own. Both reach the restarted engine,
// which knows no Tailcat client until it announces itself again.
func TestRemoteForwardAfterTheRemoteRestarts(t *testing.T) {
	t.Parallel()
	region := derptest.Start(t, nil)
	hooks := func(h *serveHooks) { h.tailcatRegion = region }
	a := startServeTCP(t, script.Script{}, hooks)
	data, cwd := t.TempDir(), t.TempDir()
	b := startServeFlags(t, data, cwd, script.Script{}, hooks, []string{serveTCP})
	tc := *b.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address

	app := a.dialKoeWire(t)
	fw := openForward(t, app, tc)
	res := app.Call(koewire.MethodRemoteForward, &koewire.RemoteForwardParams{Address: tc, Tunnels: new(true)})
	if res.Error != nil {
		t.Fatalf("remote.forward of tunnels: %+v", res.Error)
	}
	pages := rpctest.Decode[koewire.RemoteForwardResult](t, res)

	w, err := b.engine.pairing.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	link, err := pairlink.ParseLink(w.Link)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := testclient.NewCertificate("Linux de prueba")
	if err != nil {
		t.Fatal(err)
	}
	opts := testclient.Options{Addr: forwardAddr(fw), Certificate: &cert, FP: link.FP}
	if _, e := testclient.Claim(t, opts, testclient.ClaimRequest{Token: link.Token, DeviceName: "Linux de prueba"}); e != nil {
		t.Fatalf("pairing.claim through the forward: %+v", e)
	}
	// As long as a desktop app gives one attempt.
	connect := func(fw koewire.RemoteForwardResult) *testclient.Client {
		t.Helper()
		opts.Addr = forwardAddr(fw)
		start := time.Now()
		c, err := testclient.Dial(testutil.Context(t, 12*time.Second), opts)
		if err != nil {
			t.Fatalf("through the forward: %v", err)
		}
		t.Cleanup(func() { c.Close() })
		t.Logf("connected in %v", time.Since(start))
		return c
	}
	page := func() {
		t.Helper()
		d := tls.Dialer{
			NetDialer: &net.Dialer{},
			Config:    &tls.Config{Certificates: []tls.Certificate{cert}, InsecureSkipVerify: true}, //nolint:gosec // only that it gets there
		}
		c, err := d.DialContext(testutil.Context(t, 12*time.Second), "tcp", forwardAddr(pages))
		if err != nil {
			t.Fatalf("a page through the forward of tunnels: %v", err)
		}
		t.Cleanup(func() { c.Close() })
	}
	dev := connect(fw)
	page()

	// An orderly stop tells the app, which would otherwise wait for its own
	// ping to fail.
	b.stopServe(t)
	if code, err := dev.WaitClosed(testutil.Context(t, 5*time.Second)); err != nil || code != websocket.StatusGoingAway {
		t.Errorf("the connection through the forward closed with %v, %v; want going away", code, err)
	}
	b = startServeFlags(t, data, cwd, script.Script{}, hooks, []string{serveTCP})
	b.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)

	dev.Close()
	if res := app.Call(koewire.MethodRemoteForwardClose, &koewire.RemoteForwardCloseParams{ForwardID: fw.ForwardID}); res.Error != nil {
		t.Fatalf("remote.forward_close: %+v", res.Error)
	}
	connect(openForward(t, app, tc))
	page()
}
