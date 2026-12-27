// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/devserver/devservertest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// noTunnels checks that the engine holds no tunnel at all.
func (r *serveRun) noTunnels(t *testing.T, after string) {
	t.Helper()
	if n := r.engine.srv.Tunnels().Open(""); n != 0 {
		t.Fatalf("%d tunnels open after %s, want 0", n, after)
	}
}

// A tunnel needs a trusted device's certificate, a live KoeWire connection of
// that same device and localhost_tunnel announced in its hello. Without
// any of them, and on the local socket, the CONNECT is closed without an
// answer, holds no tunnel and touches no KoeWire connection.
func TestLoopbackTunnelOnlyForALiveDevice(t *testing.T) {
	r := startTCPLoopback(t, nil)
	s := devservertest.Start(t)
	target := s.Page()

	// No certificate, and one the engine does not trust.
	if code, _ := connectWith(t, r.tcpAddr(t), nil, target); code != 0 {
		t.Fatalf("CONNECT without a certificate answered %d", code)
	}
	stranger, err := testclient.NewCertificate("stranger")
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := connectWith(t, r.tcpAddr(t), &stranger, target); code != 0 {
		t.Fatalf("CONNECT with an unpaired certificate answered %d", code)
	}

	a := r.pairLoopbackDevice(t, "phone a")
	a.refused(t, target, "a paired device without a KoeWire connection")
	b := r.loopbackDevice(t, "phone b")
	a.refused(t, target, "another device's KoeWire connection")
	plain := a.connectKoeWire(t)
	a.refused(t, target, "a KoeWire connection without localhost_tunnel")
	r.noTunnels(t, "the refusals")

	// The local socket serves no CONNECT.
	local, err := platform.DialLocal(t.Context(), r.sock)
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	if _, err := io.WriteString(local, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\n\r\n"); err == nil {
		_ = local.SetReadDeadline(time.Now().Add(10 * time.Second))
		if line, _ := bufio.NewReader(local).ReadString('\n'); strings.Contains(line, " 200") {
			t.Fatalf("CONNECT on the local socket answered %q", line)
		}
	}
	r.noTunnels(t, "the local socket's CONNECT")

	a.online(t)
	a.open(t, target).page(t, target)
	b.open(t, target).page(t, target)
	if res := plain.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Fatalf("engine.ping after the refusals: %+v", res.Error)
	}
}

// Revoking a device (device.revoke) or its own device.unpair closes its
// tunnels by the answer, and its certificate opens none after; another
// device's tunnels stay.
func TestLoopbackTunnelsCloseOnRevokeAndUnpair(t *testing.T) {
	r := startTCPLoopback(t, nil)
	s := devservertest.Start(t)
	a := r.loopbackDevice(t, "phone a")
	b := r.pairLoopbackDevice(t, "phone b")
	bKoeWire := b.online(t)
	a1, a2 := a.open(t, s.Page()), a.open(t, s.API())
	tb := b.open(t, s.Page())
	tb.page(t, s.Page())

	cli := r.dialKoeWire(t)
	if res := cli.Call(koewire.MethodDeviceRevoke, &koewire.DeviceRevokeParams{DeviceID: a.id}); res.Error != nil {
		t.Fatalf("device.revoke: %+v", res.Error)
	}
	if n := r.engine.srv.Tunnels().Open(a.id); n != 0 {
		t.Fatalf("%d tunnels of the revoked device when device.revoke answered, want 0", n)
	}
	a1.closedWithin(t, time.Second, "device.revoke")
	a2.closedWithin(t, time.Second, "device.revoke")
	a.refused(t, s.Page(), "a revoked device")
	tb.page(t, s.Page())

	if res := bKoeWire.Call(koewire.MethodDeviceUnpair, nil); res.Error != nil {
		t.Fatalf("device.unpair: %+v", res.Error)
	}
	if n := r.engine.srv.Tunnels().Open(b.id); n != 0 {
		t.Fatalf("%d tunnels of the unpaired device when device.unpair answered, want 0", n)
	}
	tb.closedWithin(t, time.Second, "device.unpair")
	b.refused(t, s.Page(), "an unpaired device")
	r.noTunnels(t, "both devices left")
}

// A device's tunnels outlive its last KoeWire connection for the grace (made
// short here): meanwhile it opens no new one; back in time, they stay; not
// back, they close.
func TestLoopbackTunnelsGraceAfterTheLastKoeWire(t *testing.T) {
	const grace = 300 * time.Millisecond
	r := startTCPLoopback(t, func(h *serveHooks) { h.tunnels.OfflineGrace = grace })
	s := devservertest.Start(t)
	d := r.pairLoopbackDevice(t, "iPhone")
	app, ext := d.online(t), d.online(t) // the app and its extension
	tn := d.open(t, s.Page())

	app.Close()
	ext.Close()
	testutil.Eventually(t, "no KoeWire connection left", 5*time.Second, func() bool { return !r.engine.srv.TunnelDevice(d.id) })
	d.refused(t, s.Page(), "during the grace")
	tn.page(t, s.Page())
	back := d.online(t)
	time.Sleep(3 * grace)
	tn.page(t, s.Page())

	back.Close()
	tn.closedWithin(t, 10*time.Second, "the grace")
	if n := r.engine.srv.Tunnels().Open(d.id); n != 0 {
		t.Fatalf("%d tunnels after the grace, want 0", n)
	}
}

// A TLS connection served with an identity the engine has since replaced
// (identity.import) opens no tunnel, like a KoeWire connection in that case;
// the import closes the tunnels open, and the device opens new ones with
// the new identity.
func TestLoopbackTunnelRefusedAfterTheIdentityChanged(t *testing.T) {
	needListenersReader(t)
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, nil, []string{"--embedded", serveTCP})
	s := devservertest.Start(t)
	d := r.loopbackDevice(t, "iPhone")
	open := d.open(t, s.Page())
	pending, err := dialTLSConn(testutil.Context(t, 10*time.Second), r.tcpAddr(t), d.cert)
	if err != nil {
		t.Fatal(err)
	}
	defer pending.Close()

	app := newAppIdentity(t, "Mac de prueba")
	if res := r.identityImport(t, rpctest.Principal(rpc.RoleMacApp), map[string]any{"private_key": app.x963, "certificate": app.cert.Raw}); res.Error != nil {
		t.Fatalf("identity.import: %+v", res.Error)
	}
	open.closedWithin(t, 5*time.Second, "identity.import")
	d.online(t) // with the new identity
	if code, err := pending.request(s.Page()); err != nil || code != 0 {
		t.Fatalf("CONNECT on a connection of the old identity: %d %v, want the close without an answer", code, err)
	}
	if code, _ := d.connect(t, s.Page()); code != http.StatusOK {
		t.Fatalf("CONNECT with the new identity answered %d, want 200", code)
	}
}
