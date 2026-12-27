// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package transport_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/transport"
)

// connectFixture is a transport with a TLS listener and the local socket
// whose CONNECTs go to a tunnel registry that authorizes every trusted
// device, over a table where the user listens on echoPort.
type connectFixture struct {
	srv      *transport.Server
	id       *identity.Identity
	addr     string
	sock     string
	echoPort int
	tunnels  *loopback.Tunnels
	// served counts the CONNECTs handed to the hook.
	served atomic.Int32
	device tls.Certificate
}

func newConnectFixture(t *testing.T, edit func(*transport.Config)) *connectFixture {
	t.Helper()
	dir := t.TempDir()
	id, err := identity.LoadOrCreate(dir, "test-engine")
	if err != nil {
		t.Fatal(err)
	}
	devices, _, err := identity.OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &connectFixture{id: id, echoPort: echoListener(t)}
	f.device = newDeviceCert(t, "phone")
	if _, err := devices.Add("phone", f.device.Certificate[0], "ios"); err != nil {
		t.Fatal(err)
	}
	f.tunnels = loopback.NewTunnels(loopback.TunnelsConfig{Listeners: loopback.NewListeners(loopback.ListenersConfig{
		Read: func() ([]platform.ListenSocket, bool) {
			return []platform.ListenSocket{{Family: platform.FamilyV4, Addr: platform.AddrLoopback, Port: f.echoPort, Owner: platform.OwnerSelf}}, true
		},
		Reserved: &loopback.Reserved{},
	})})
	t.Cleanup(f.tunnels.Close)
	cfg := transport.Config{
		Identity: id, Devices: devices, Handler: &echo{peers: make(chan transport.Peer, 64)},
		Connect: func(req transport.ConnectRequest) {
			f.served.Add(1)
			f.tunnels.Serve(loopback.Request{Device: req.Device.ID, Conn: req.Conn, Reader: req.Reader, HTTP: req.Request}, func() bool { return true })
		},
	}
	if edit != nil {
		edit(&cfg)
	}
	srv, err := transport.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	f.srv = srv
	t.Cleanup(func() { srv.Close() })
	l, err := srv.ListenTLS("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.addr = l.Addr().String()
	go srv.Serve(l)
	f.sock = filepath.Join(testutil.SocketDir(t), "run", "koecode.sock")
	ul, err := srv.ListenUnix(f.sock)
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ul)
	return f
}

func newDeviceCert(t *testing.T, name string) tls.Certificate {
	t.Helper()
	d, err := identity.New(name)
	if err != nil {
		t.Fatal(err)
	}
	return d.TLSCertificate()
}

// echoListener is a server of the user on 127.0.0.1 that echoes.
func echoListener(t *testing.T) int {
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

// dialTLS opens a TLS connection to the fixture, with cert when not nil.
func (f *connectFixture) dialTLS(t *testing.T, cert *tls.Certificate) *tls.Conn {
	t.Helper()
	cfg := &tls.Config{InsecureSkipVerify: true, NextProtos: []string{"http/1.1"}}
	if cert != nil {
		cfg.Certificates = []tls.Certificate{*cert}
	}
	c, err := tls.Dial("tcp", f.addr, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func connectRequest(port int) string {
	target := "localhost:" + strconv.Itoa(port)
	return "CONNECT " + target + " HTTP/1.1\r\nHost: " + target + "\r\n\r\n"
}

// answer sends raw on c and reads the status of the answer: 0 when the
// connection closed without one.
func answer(t *testing.T, c net.Conn, raw string) (int, *bufio.Reader) {
	t.Helper()
	if _, err := io.WriteString(c, raw); err != nil {
		return 0, nil
	}
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	defer c.SetReadDeadline(time.Time{})
	r := bufio.NewReader(c)
	line, err := r.ReadString('\n')
	if err != nil {
		if line != "" {
			t.Fatalf("partial answer %q: %v", line, err)
		}
		return 0, r
	}
	for {
		h, err := r.ReadString('\n')
		if err != nil || h == "\r\n" {
			break
		}
	}
	f := strings.Fields(line)
	if len(f) < 2 {
		t.Fatalf("answer %q", line)
	}
	code, _ := strconv.Atoi(f[1])
	return code, r
}

// wantClosedWithoutAnswer checks that the engine closes c, after raw,
// without a byte.
func wantClosedWithoutAnswer(t *testing.T, c net.Conn, raw string) {
	t.Helper()
	code, r := answer(t, c, raw)
	if code != 0 {
		t.Fatalf("answered %d, want the close without an answer", code)
	}
	if r != nil {
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		if rest, err := io.ReadAll(r); len(rest) > 0 {
			t.Fatalf("got %q (%v), want nothing", rest, err)
		}
	}
}

// A trusted device's CONNECT is a tunnel: 200, then the bytes of the
// user's server.
func TestConnectOfATrustedDevice(t *testing.T) {
	f := newConnectFixture(t, nil)
	c := f.dialTLS(t, &f.device)
	code, r := answer(t, c, connectRequest(f.echoPort))
	if code != http.StatusOK {
		t.Fatalf("CONNECT answered %d, want 200", code)
	}
	if _, err := io.WriteString(c, "ping"); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 4)
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.ReadFull(r, got); err != nil || string(got) != "ping" {
		t.Fatalf("echo %q %v", got, err)
	}
}

// A CONNECT on the local socket is not served: closed without an answer.
func TestConnectOnTheLocalSocketIsNotServed(t *testing.T) {
	f := newConnectFixture(t, nil)
	c, err := platform.DialLocal(context.Background(), f.sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	wantClosedWithoutAnswer(t, c, connectRequest(f.echoPort))
	if n := f.served.Load(); n != 0 {
		t.Fatalf("%d CONNECTs reached the hook, want none", n)
	}
}

// Without a certificate, or with one of no trusted device, a CONNECT is
// closed without an answer, reaches no tunnel and takes no
// unauthenticated place.
func TestConnectWithoutATrustedCertificate(t *testing.T) {
	f := newConnectFixture(t, func(cfg *transport.Config) { cfg.MaxUnauthenticated, cfg.MaxUnauthenticatedPerIP = 1, 1 })
	stranger := newDeviceCert(t, "stranger")
	for _, cert := range []*tls.Certificate{nil, &stranger} {
		c := f.dialTLS(t, cert)
		wantClosedWithoutAnswer(t, c, connectRequest(f.echoPort))
	}
	if n := f.served.Load(); n != 0 {
		t.Fatalf("%d CONNECTs reached the hook, want none", n)
	}
	if n, timers := f.srv.UnauthenticatedPlaces(), f.srv.PendingAuthTimers(); n != 0 || timers != 0 {
		t.Fatalf("%d unauthenticated places and %d timers taken, want none", n, timers)
	}
}

// A connection served with an identity the engine has replaced since is
// closed without an answer, as its WebSocket would be.
func TestConnectWithAReplacedIdentity(t *testing.T) {
	f := newConnectFixture(t, nil)
	c := f.dialTLS(t, &f.device) // the handshake is done: served with the old identity
	other, err := identity.New("other-engine")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.id.Replace(other.Current()); err != nil {
		t.Fatal(err)
	}
	wantClosedWithoutAnswer(t, c, connectRequest(f.echoPort))
	if n := f.served.Load(); n != 0 {
		t.Fatalf("%d CONNECTs reached the hook, want none", n)
	}
}

// A CONNECT after another request on the same connection is not served.
func TestConnectAfterAnotherRequestIsNotServed(t *testing.T) {
	f := newConnectFixture(t, nil)
	c := f.dialTLS(t, &f.device)
	code, r := answer(t, c, "GET /x HTTP/1.1\r\nHost: localhost\r\n\r\n")
	if code != http.StatusNotFound {
		t.Fatalf("GET /x answered %d, want 404", code)
	}
	// The 404's body.
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := r.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Time{})
	if _, err := io.WriteString(c, connectRequest(f.echoPort)); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	if rest, _ := io.ReadAll(r); len(rest) > 0 {
		t.Fatalf("second request answered %q, want the close", rest)
	}
	if n := f.served.Load(); n != 0 {
		t.Fatalf("%d CONNECTs reached the hook, want none", n)
	}
}

// Malformed requests get 400 and oversized ones 431: from net/http before
// the handler (a broken request line, past its read limit) or from the
// tunnel's own checks (another version, no port, past MaxHeaderBytes). A
// missing Host is no fault: the request line decides.
func TestConnectMalformedAndOversized(t *testing.T) {
	f := newConnectFixture(t, nil)
	p := strconv.Itoa(f.echoPort)
	pad := func(n int) string { return "X-Pad: " + strings.Repeat("a", n) + "\r\n" }
	cases := []struct {
		name, raw string
		want      int
	}{
		{"a broken request line", "CONNECT localhost:" + p + "\r\nHost: localhost:" + p + "\r\n\r\n", http.StatusBadRequest},
		{"HTTP/1.0", "CONNECT localhost:" + p + " HTTP/1.0\r\nHost: localhost:" + p + "\r\n\r\n", http.StatusBadRequest},
		{"no port", "CONNECT localhost HTTP/1.1\r\nHost: localhost\r\n\r\n", http.StatusBadRequest},
		{"past 4 KiB", "CONNECT localhost:" + p + " HTTP/1.1\r\nHost: localhost:" + p + "\r\n" + pad(transport.MaxHeaderBytes) + "\r\n", http.StatusRequestHeaderFieldsTooLarge},
		{"past net/http's limit", "CONNECT localhost:" + p + " HTTP/1.1\r\nHost: localhost:" + p + "\r\n" + pad(3*transport.MaxHeaderBytes) + "\r\n", http.StatusRequestHeaderFieldsTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := f.dialTLS(t, &f.device)
			if code, _ := answer(t, c, tc.raw); code != tc.want {
				t.Fatalf("answered %d, want %d", code, tc.want)
			}
		})
	}
}

// A request that does not finish arriving within the header timeout is
// closed, and frees its place.
func TestConnectHeaderTimeout(t *testing.T) {
	const timeout = 300 * time.Millisecond
	f := newConnectFixture(t, func(cfg *transport.Config) { cfg.ReadHeaderTimeout = timeout })
	c := f.dialTLS(t, &f.device)
	if _, err := io.WriteString(c, "CONNECT localhost:"+strconv.Itoa(f.echoPort)+" HTTP/1.1\r\n"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, err := io.ReadAll(c)
	if took := time.Since(start); took > timeout+2*time.Second {
		t.Fatalf("closed after %v (%v), want about %v", took, err, timeout)
	}
	if n := f.served.Load(); n != 0 {
		t.Fatalf("%d CONNECTs reached the hook, want none", n)
	}
	// The place is free: a whole request on a new connection is served.
	c2 := f.dialTLS(t, &f.device)
	if code, _ := answer(t, c2, connectRequest(f.echoPort)); code != http.StatusOK {
		t.Fatalf("CONNECT after the timeout answered %d, want 200", code)
	}
}

// One device opens MaxTunnelsPerDevice tunnels from one address, all held
// open, past MaxTCPPendingPerIP: each is admitted as a trusted device's
// once its request is read, so none counts as pending.
func TestConnectManyTunnelsFromOneAddress(t *testing.T) {
	if loopback.MaxTunnelsPerDevice <= transport.MaxTCPPendingPerIP {
		t.Fatalf("the test needs more tunnels (%d) than pending places (%d)", loopback.MaxTunnelsPerDevice, transport.MaxTCPPendingPerIP)
	}
	f := newConnectFixture(t, nil)
	for i := range loopback.MaxTunnelsPerDevice {
		c := f.dialTLS(t, &f.device)
		if code, _ := answer(t, c, connectRequest(f.echoPort)); code != http.StatusOK {
			t.Fatalf("tunnel %d answered %d, want 200", i+1, code)
		}
	}
	if n := f.tunnels.Open(""); n != loopback.MaxTunnelsPerDevice {
		t.Fatalf("%d tunnels open, want %d", n, loopback.MaxTunnelsPerDevice)
	}
	// And the device's WebSocket still gets in from the same address.
	c := f.dialTLS(t, &f.device)
	code, _ := answer(t, c, "GET / HTTP/1.1\r\nHost: localhost\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n")
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("WebSocket upgrade answered %d, want 101", code)
	}
}
