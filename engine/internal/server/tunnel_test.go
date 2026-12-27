// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"bufio"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// tunnelFixture is a pairing fixture whose user listens, on 127.0.0.1, on
// an echo server at port.
type tunnelFixture struct {
	*pairingFixture
	port int
}

func newTunnelFixture(t *testing.T, edit func(*loopback.TunnelsConfig)) *tunnelFixture {
	t.Helper()
	port := echoOnLoopback(t)
	socks := &fakeSockets{}
	socks.add(mine(platform.FamilyV4, platform.AddrLoopback, port))
	f := newPairingFixtureServer(t, nil, func(cfg *server.Config) {
		cfg.Loopback = loopback.ListenersConfig{Read: socks.read, Reserved: &loopback.Reserved{}}
		if edit != nil {
			edit(&cfg.Tunnels)
		}
	})
	return &tunnelFixture{pairingFixture: f, port: port}
}

func echoOnLoopback(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

// tunnelConn is a device's end of a CONNECT.
type tunnelConn struct {
	c *tls.Conn
	r *bufio.Reader
}

// connect sends CONNECT localhost:port on a new TLS connection with cert
// and returns the answer's status (0: closed without one).
func (f *tunnelFixture) connect(t *testing.T, cert *tls.Certificate) (int, *tunnelConn) {
	t.Helper()
	c, err := tls.Dial("tcp", f.tcpAddr(t), &tls.Config{InsecureSkipVerify: true, Certificates: []tls.Certificate{*cert}, NextProtos: []string{"http/1.1"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	target := "localhost:" + strconv.Itoa(f.port)
	if _, err := io.WriteString(c, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	tc := &tunnelConn{c: c, r: bufio.NewReader(c)}
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	defer c.SetReadDeadline(time.Time{})
	line, err := tc.r.ReadString('\n')
	if err != nil {
		return 0, tc
	}
	for {
		if h, err := tc.r.ReadString('\n'); err != nil || h == "\r\n" {
			break
		}
	}
	code, _ := strconv.Atoi(strings.Fields(line)[1])
	return code, tc
}

// open is connect that must give a tunnel.
func (f *tunnelFixture) open(t *testing.T, cert *tls.Certificate) *tunnelConn {
	t.Helper()
	code, tc := f.connect(t, cert)
	if code != http.StatusOK {
		t.Fatalf("CONNECT answered %d, want 200", code)
	}
	tc.echo(t, "hello")
	return tc
}

// refused checks that a CONNECT with cert is closed without an answer.
func (f *tunnelFixture) refused(t *testing.T, cert *tls.Certificate, why string) {
	t.Helper()
	if code, _ := f.connect(t, cert); code != 0 {
		t.Fatalf("%s: CONNECT answered %d, want the close without an answer", why, code)
	}
}

func (tc *tunnelConn) echo(t *testing.T, msg string) {
	t.Helper()
	if _, err := io.WriteString(tc.c, msg); err != nil {
		t.Fatalf("tunnel write: %v", err)
	}
	_ = tc.c.SetReadDeadline(time.Now().Add(10 * time.Second))
	defer tc.c.SetReadDeadline(time.Time{})
	got := make([]byte, len(msg))
	if _, err := io.ReadFull(tc.r, got); err != nil || string(got) != msg {
		t.Fatalf("tunnel echo %q %v, want %q", got, err, msg)
	}
}

// closed checks the engine closed the tunnel within d.
func (tc *tunnelConn) closed(t *testing.T, d time.Duration) {
	t.Helper()
	_ = tc.c.SetReadDeadline(time.Now().Add(d))
	if _, err := io.ReadAll(tc.r); err != nil {
		t.Fatalf("tunnel not closed within %v: %v", d, err)
	}
}

// A tunnel needs the device's certificate, a live KoeWire connection of that
// same device and the capability announced in its hello: without any of
// them the CONNECT is closed without an answer.
func TestTunnelNeedsALiveKoeWireWithTheCapability(t *testing.T) {
	f := newTunnelFixture(t, nil)
	certA, idA := f.pairDevice(t, "phone a")
	certB, _ := f.pairDevice(t, "phone b")

	f.refused(t, &certA, "no KoeWire connection")
	old := f.expectAuthenticated(t, &certA, "phone a")
	f.refused(t, &certA, "a KoeWire connection without localhost_tunnel")
	f.connectTunnelDevice(t, &certB)
	f.refused(t, &certA, "another device's KoeWire connection")
	if n := f.srv.Tunnels().Open(""); n != 0 {
		t.Fatalf("%d tunnels open after the refusals, want 0", n)
	}

	f.connectTunnelDevice(t, &certA)
	f.open(t, &certA)
	if n := f.srv.Tunnels().Open(idA); n != 1 {
		t.Fatalf("device a has %d tunnels, want 1", n)
	}
	// The refusals touched no KoeWire connection.
	if res := old.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Fatalf("engine.ping after the refusals: %+v", res.Error)
	}
}

// Revoking a device (device.revoke) or its own device.unpair closes its
// tunnels before the answer; its certificate gets no tunnel afterwards.
// Another device's tunnels stay.
func TestTunnelsCloseWhenTheDeviceIsRevoked(t *testing.T) {
	f := newTunnelFixture(t, nil)
	certA, idA := f.pairDevice(t, "phone a")
	certB, idB := f.pairDevice(t, "phone b")
	f.connectTunnelDevice(t, &certA)
	b := f.connectTunnelDevice(t, &certB)
	a1, a2 := f.open(t, &certA), f.open(t, &certA)
	tb := f.open(t, &certB)

	local := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	if res := local.Call(koewire.MethodDeviceRevoke, &koewire.DeviceRevokeParams{DeviceID: idA}); res.Error != nil {
		t.Fatalf("device.revoke: %+v", res.Error)
	}
	if n := f.srv.Tunnels().Open(idA); n != 0 {
		t.Fatalf("device a has %d tunnels after device.revoke answered, want 0", n)
	}
	a1.closed(t, time.Second)
	a2.closed(t, time.Second)
	f.refused(t, &certA, "a revoked device")
	tb.echo(t, "untouched")

	if res := b.Call(koewire.MethodDeviceUnpair, nil); res.Error != nil {
		t.Fatalf("device.unpair: %+v", res.Error)
	}
	if n := f.srv.Tunnels().Open(idB); n != 0 {
		t.Fatalf("device b has %d tunnels after device.unpair answered, want 0", n)
	}
	tb.closed(t, time.Second)
}

// A device's tunnels outlive its last KoeWire connection for the grace: no new
// tunnel opens meanwhile; back in time, they stay; not back, they close.
func TestTunnelsGraceAfterTheLastKoeWire(t *testing.T) {
	const grace = 300 * time.Millisecond
	f := newTunnelFixture(t, func(c *loopback.TunnelsConfig) { c.OfflineGrace = grace })
	cert, id := f.pairDevice(t, "phone")
	p1 := f.connectTunnelDevice(t, &cert)
	p2 := f.connectTunnelDevice(t, &cert) // the app and its extension
	tun := f.open(t, &cert)

	p1.Close()
	testutil.Eventually(t, "one KoeWire connection left", 5*time.Second, func() bool { return f.srv.TunnelDevice(id) })
	p2.Close()
	testutil.Eventually(t, "no KoeWire connection left", 5*time.Second, func() bool { return !f.srv.TunnelDevice(id) })
	f.refused(t, &cert, "during the grace")
	tun.echo(t, "still open")
	p3 := f.connectTunnelDevice(t, &cert)
	time.Sleep(3 * grace)
	tun.echo(t, "back in time")

	// Gone for good this time: the tunnel closes after the grace.
	p3.Close()
	tun.closed(t, 10*time.Second)
	if n := f.srv.Tunnels().Open(id); n != 0 {
		t.Fatalf("%d tunnels after the grace, want 0", n)
	}
}

// CloseTLS (identity.import) closes every tunnel, and
// stopping the engine too.
func TestTunnelsCloseWithCloseTLSAndShutdown(t *testing.T) {
	f := newTunnelFixture(t, nil)
	cert, _ := f.pairDevice(t, "phone")
	f.connectTunnelDevice(t, &cert)
	tun := f.open(t, &cert)
	f.srv.CloseTLS()
	tun.closed(t, time.Second)
	if n := f.srv.Tunnels().Open(""); n != 0 {
		t.Fatalf("%d tunnels after CloseTLS, want 0", n)
	}

	f.connectTunnelDevice(t, &cert)
	tun = f.open(t, &cert)
	if err := f.srv.Close(); err != nil {
		t.Fatal(err)
	}
	tun.closed(t, time.Second)
}
