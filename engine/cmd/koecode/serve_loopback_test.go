// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/devserver/devservertest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The loopback tunnel end to end over the engine's TCP port: a paired
// device with a KoeWire connection that announces localhost_tunnel opens
// CONNECTs to the test development server (devservertest), which runs as
// a process of its own, the way the user's servers run, and is admitted
// by the system's reader of the listening sockets.

// needListenersReader skips a test on a system whose engine reads no
// listening sockets (it admits no port there).
func needListenersReader(t *testing.T) {
	t.Helper()
	if _, ok := platform.ReadListeners(); !ok {
		t.Skip("no reader of the listening sockets on this system")
	}
}

// loopbackDevice is a trusted device of the engine.
type loopbackDevice struct {
	r    *serveRun
	name string
	id   string
	cert *tls.Certificate
	// addr, when set, is where its tunnels go instead of the engine's TCP
	// port (a forward's port, or tailcatAddr), and via the way there (nil:
	// TCP; Tailcat).
	addr string
	via  netDial
}

// netDial opens the connection under a client's TLS.
type netDial func(ctx context.Context, network, addr string) (net.Conn, error)

// tunnelAddr is where the device's tunnels go, and the way there.
func (d *loopbackDevice) tunnelAddr(t *testing.T) (string, netDial) {
	t.Helper()
	if d.addr != "" {
		return d.addr, d.via
	}
	return d.r.tcpAddr(t), nil
}

// pairLoopbackDevice trusts a new device named name, without connecting
// it.
func (r *serveRun) pairLoopbackDevice(t *testing.T, name string) *loopbackDevice {
	t.Helper()
	cert, err := testclient.NewCertificate(name)
	if err != nil {
		t.Fatal(err)
	}
	dev, err := r.engine.devices.Add(name, cert.Certificate[0], "ios")
	if err != nil {
		t.Fatal(err)
	}
	return &loopbackDevice{r: r, name: name, id: dev.ID, cert: &cert}
}

// connectKoeWire opens an authenticated KoeWire connection of the device over TCP
// announcing caps.
func (d *loopbackDevice) connectKoeWire(t *testing.T, caps ...koewire.Capability) *testclient.KoeWire {
	t.Helper()
	raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), testclient.Options{
		Addr: d.r.tcpAddr(t), Certificate: d.cert, FP: d.r.engine.id.FingerprintHex()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	c := testclient.ConnectKoeWireWith(t, raw, true, caps...)
	if c.Welcome == nil || !c.Welcome.Authenticated || c.Welcome.DeviceID == nil || *c.Welcome.DeviceID != d.id {
		t.Fatalf("welcome %+v, want the device %s", c.Welcome, d.id)
	}
	return c
}

// online connects the device's KoeWire with localhost_tunnel and waits until
// the engine counts it.
func (d *loopbackDevice) online(t *testing.T) *testclient.KoeWire {
	t.Helper()
	c := d.connectKoeWire(t, koewire.CapabilityLocalhostTunnel)
	testutil.Eventually(t, d.name+" may open tunnels", 5*time.Second, func() bool { return d.r.engine.srv.TunnelDevice(d.id) })
	return c
}

// loopbackDevice pairs a device and connects its KoeWire with localhost_tunnel.
func (r *serveRun) loopbackDevice(t *testing.T, name string) *loopbackDevice {
	t.Helper()
	d := r.pairLoopbackDevice(t, name)
	d.online(t)
	return d
}

// tunnel is a device's end of a CONNECT: the TLS connection, read through
// what read the answer.
type tunnel struct {
	*tls.Conn
	r *bufio.Reader
}

func (tn *tunnel) Read(p []byte) (int, error) { return tn.r.Read(p) }

// dialTunnelVia opens a TLS connection to addr through via (nil: TCP)
// with cert (nil: none) and sends CONNECT target. It returns the answer's
// status, 0 when the engine closed the connection without one, and the
// connection.
func dialTunnelVia(ctx context.Context, via netDial, addr string, cert *tls.Certificate, target string) (int, *tunnel, error) {
	tn, err := dialTLSConnVia(ctx, via, addr, cert)
	if err != nil {
		return 0, nil, err
	}
	code, err := tn.request(target)
	if err != nil {
		tn.Close()
		return 0, nil, err
	}
	return code, tn, nil
}

// dialTLSConn opens a TLS connection to addr with cert (nil: none), its
// handshake done, for a CONNECT not sent yet.
func dialTLSConn(ctx context.Context, addr string, cert *tls.Certificate) (*tunnel, error) {
	return dialTLSConnVia(ctx, nil, addr, cert)
}

// dialTLSConnVia is dialTLSConn with the connection under TLS opened by
// via (nil: TCP).
func dialTLSConnVia(ctx context.Context, via netDial, addr string, cert *tls.Certificate) (*tunnel, error) {
	cfg := &tls.Config{InsecureSkipVerify: true, NextProtos: []string{"http/1.1"}}
	if cert != nil {
		cfg.Certificates = []tls.Certificate{*cert}
	}
	if via == nil {
		via = (&net.Dialer{}).DialContext
	}
	raw, err := via(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	c := tls.Client(raw, cfg)
	if err := c.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, err
	}
	tn := &tunnel{Conn: c}
	tn.r = bufio.NewReader(tn.Conn)
	return tn, nil
}

// closedWithin checks the engine closed the tunnel within d.
func (tn *tunnel) closedWithin(t *testing.T, d time.Duration, what string) {
	t.Helper()
	_ = tn.Conn.SetReadDeadline(time.Now().Add(d))
	if _, err := io.ReadAll(tn.r); err != nil {
		t.Fatalf("%s: the tunnel is not closed within %v: %v", what, d, err)
	}
}

// request sends CONNECT target on the connection and reads its answer:
// its status, or 0 when the engine closed the connection without one.
func (tn *tunnel) request(target string) (int, error) {
	if _, err := io.WriteString(tn.Conn, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\n\r\n"); err != nil {
		return 0, nil
	}
	_ = tn.Conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	defer tn.Conn.SetReadDeadline(time.Time{})
	line, err := tn.r.ReadString('\n')
	if err != nil {
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			return 0, fmt.Errorf("CONNECT %s: no answer and no close in 10 s", target)
		}
		return 0, nil
	}
	for {
		h, err := tn.r.ReadString('\n')
		if err != nil || h == "\r\n" {
			break
		}
	}
	f := strings.Fields(line)
	if len(f) < 2 {
		return 0, fmt.Errorf("CONNECT %s: answer %q", target, line)
	}
	return strconv.Atoi(f[1])
}

// connect opens a tunnel to the engine (its TCP port, or the device's way)
// with the device's certificate; the test's end closes the connection.
func (d *loopbackDevice) connect(t *testing.T, target string) (int, *tunnel) {
	t.Helper()
	addr, via := d.tunnelAddr(t)
	return connectVia(t, via, addr, d.cert, target)
}

func connectWith(t *testing.T, addr string, cert *tls.Certificate, target string) (int, *tunnel) {
	t.Helper()
	return connectVia(t, nil, addr, cert, target)
}

// connectVia is connectWith through via (nil: TCP).
func connectVia(t *testing.T, via netDial, addr string, cert *tls.Certificate, target string) (int, *tunnel) {
	t.Helper()
	code, tn, err := dialTunnelVia(testutil.Context(t, 15*time.Second), via, addr, cert, target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tn.Close() })
	return code, tn
}

// open is connect that must give a tunnel.
func (d *loopbackDevice) open(t *testing.T, target string) *tunnel {
	t.Helper()
	code, tn := d.connect(t, target)
	if code != http.StatusOK {
		t.Fatalf("CONNECT %s answered %d, want 200", target, code)
	}
	return tn
}

// refused checks that CONNECT target with the device's certificate is
// closed without an answer.
func (d *loopbackDevice) refused(t *testing.T, target, why string) {
	t.Helper()
	if code, _ := d.connect(t, target); code != 0 {
		t.Fatalf("%s: CONNECT %s answered %d, want the close without an answer", why, target, code)
	}
}

// get sends GET path with Host host on the tunnel and reads the answer.
func (tn *tunnel) get(t *testing.T, host, path string, header http.Header) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, "http://"+host+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = header
	if err := req.Write(tn.Conn); err != nil {
		t.Fatalf("GET %s through the tunnel: %v", path, err)
	}
	_ = tn.Conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	defer tn.Conn.SetReadDeadline(time.Time{})
	res, err := http.ReadResponse(tn.r, req)
	if err != nil {
		t.Fatalf("GET %s through the tunnel: %v", path, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(body)
}

// page checks that GET / with Host host through the tunnel reaches the
// devserver with that same Host and gets its page.
func (tn *tunnel) page(t *testing.T, host string) {
	t.Helper()
	res, body := tn.get(t, host, "/", nil)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `id="ws"`) {
		t.Fatalf("page through the tunnel with Host %s: %d %q", host, res.StatusCode, body)
	}
	if got := res.Header.Get("X-Devserver-Host"); got != host {
		t.Fatalf("the devserver got Host %q, want %q", got, host)
	}
}

// httpClient is an HTTP client that reaches localhost:p through a tunnel
// of the device per connection, as a client's proxy does.
func (d *loopbackDevice) httpClient(t *testing.T) *http.Client {
	t.Helper()
	addr, via := d.tunnelAddr(t)
	tr := &http.Transport{DialContext: func(ctx context.Context, _, target string) (net.Conn, error) {
		code, tn, err := dialTunnelVia(ctx, via, addr, d.cert, target)
		if err != nil {
			return nil, err
		}
		if code != http.StatusOK {
			tn.Close()
			return nil, fmt.Errorf("CONNECT %s: %d", target, code)
		}
		return tn, nil
	}}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr}
}

// echoThrough checks the devserver's WebSocket echo at page (localhost:P)
// through the device's tunnels, with the page's Origin.
func (d *loopbackDevice) echoThrough(t *testing.T, page string, msgs ...string) {
	t.Helper()
	ctx := testutil.Context(t, 15*time.Second)
	c, _, err := websocket.Dial(ctx, "ws://"+page+"/echo", &websocket.DialOptions{
		HTTPClient: d.httpClient(t), HTTPHeader: http.Header{"Origin": {"http://" + page}}})
	if err != nil {
		t.Fatalf("WebSocket echo through the tunnel: %v", err)
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)
	for _, m := range msgs {
		if err := c.Write(ctx, websocket.MessageText, []byte(m)); err != nil {
			t.Fatal(err)
		}
		if _, got, err := c.Read(ctx); err != nil || string(got) != m {
			t.Fatalf("echo through the tunnel: %q %v, want %q", got, err, m)
		}
	}
	c.Close(websocket.StatusNormalClosure, "")
}

// startTCPLoopback is an engine with its TCP port open and the system's
// reader of the listening sockets.
func startTCPLoopback(t *testing.T, edit func(*serveHooks)) *serveRun {
	t.Helper()
	needListenersReader(t)
	return startServeTCP(t, script.Script{}, edit)
}

// tunnelLogLine is the engine's log line of a closed tunnel.
type tunnelLogLine struct {
	Msg           string `json:"msg"`
	Device        string `json:"device"`
	Port          int    `json:"port"`
	Family        string `json:"family"`
	BytesToServer int64  `json:"bytes_to_server"`
	BytesToDevice int64  `json:"bytes_to_device"`
}

// tunnelsClosedLog is every "loopback tunnel closed" line of the engine's
// log, and the whole log.
func (r *serveRun) tunnelsClosedLog(t *testing.T) ([]tunnelLogLine, string) {
	t.Helper()
	raw, err := os.ReadFile(r.engine.logPath)
	if err != nil {
		t.Fatal(err)
	}
	var out []tunnelLogLine
	for _, l := range strings.Split(string(raw), "\n") {
		var line tunnelLogLine
		if json.Unmarshal([]byte(l), &line) == nil && line.Msg == "loopback tunnel closed" {
			out = append(out, line)
		}
	}
	return out, string(raw)
}

// A user's server reached through the tunnel wherever it listens: only on
// ::1 (the devserver's default, Vite's), only on 127.0.0.1, or on every
// interface. Every loopback target leads to it, the engine picking the
// family; the Host the device sends inside is the Host the server gets.
func TestLoopbackTunnelReachesTheUsersServer(t *testing.T) {
	r := startTCPLoopback(t, nil)
	v6 := devservertest.Start(t)
	v4 := devservertest.Start(t, "-bind", "127.0.0.1")
	dual := devservertest.Start(t, "-bind", "::")
	any4 := devservertest.Start(t, "-bind", "0.0.0.0")
	d := r.loopbackDevice(t, "iPhone")

	p := strconv.Itoa(v6.PagePort)
	for _, target := range []string{"localhost:" + p, "LOCALHOST:" + p, "[::1]:" + p, "127.0.0.1:" + p, "0.0.0.0:" + p} {
		d.open(t, target).page(t, "localhost:"+p)
	}
	p = strconv.Itoa(v4.PagePort)
	for _, target := range []string{"localhost:" + p, "[::1]:" + p} {
		d.open(t, target).page(t, "localhost:"+p)
	}
	for _, s := range []devservertest.Server{dual, any4} {
		d.open(t, s.Page()).page(t, s.Page())
	}
	// The Host a page of a *.localhost alias sends passes untouched.
	d.open(t, v6.Page()).page(t, "e-abc.localhost:"+strconv.Itoa(v6.PagePort))
}

// The devserver's page as a client's preview loads it, through tunnels
// only: the page, its WebSocket echo while it carries traffic, and its API
// on the second port in a tunnel of its own beside the page's.
func TestLoopbackTunnelCarriesThePage(t *testing.T) {
	r := startTCPLoopback(t, nil)
	s := devservertest.Start(t)
	d := r.loopbackDevice(t, "iPhone")
	origin := "http://" + s.Page()

	pageTunnel := d.open(t, s.Page())
	pageTunnel.page(t, s.Page())
	d.echoThrough(t, s.Page(), "hello", "{\"type\":\"update\"}", strings.Repeat("x", 64<<10))

	apiTunnel := d.open(t, s.API())
	res, body := apiTunnel.get(t, s.API(), "/api", http.Header{"Origin": {origin}})
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"ok":true`) || res.Header.Get("Access-Control-Allow-Origin") != origin {
		t.Fatalf("API through its tunnel: %d %q, CORS %q", res.StatusCode, body, res.Header.Get("Access-Control-Allow-Origin"))
	}
	// Both tunnels live together: the page's still answers.
	pageTunnel.page(t, s.Page())
	if n := r.engine.srv.Tunnels().Open(d.id); n < 2 {
		t.Fatalf("%d tunnels of the device open, want the page's and the API's", n)
	}

	// The same, as a client's proxy does it: a tunnel per connection.
	hc := d.httpClient(t)
	req, _ := http.NewRequestWithContext(testutil.Context(t, 10*time.Second), http.MethodGet, "http://"+s.API()+"/api", nil)
	req.Header.Set("Origin", origin)
	res, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Access-Control-Allow-Origin") != origin {
		t.Fatalf("API through the proxy's tunnel: %d %v", res.StatusCode, res.Header)
	}
}

// A closed tunnel leaves one line in the engine's log, with the device,
// the port and the bytes each way, and never what went through it.
func TestLoopbackTunnelLogsItsBytes(t *testing.T) {
	r := startTCPLoopback(t, nil)
	s := devservertest.Start(t)
	d := r.loopbackDevice(t, "iPhone")

	const secret = "/never-in-the-log-7f3a"
	tn := d.open(t, s.Page())
	if res, _ := tn.get(t, s.Page(), secret, nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("GET %s: %d, want the devserver's 404", secret, res.StatusCode)
	}
	tn.page(t, s.Page())
	tn.Close()

	var line tunnelLogLine
	testutil.Eventually(t, "the tunnel's line in the log", 5*time.Second, func() bool {
		lines, _ := r.tunnelsClosedLog(t)
		for _, l := range lines {
			if l.Port == s.PagePort {
				line = l
				return true
			}
		}
		return false
	})
	if line.Device != d.id || line.Family != "v6" || line.BytesToServer < int64(len(secret)) || line.BytesToDevice < 100 {
		t.Fatalf("log line %+v, want device %s, v6 and the bytes each way", line, d.id)
	}
	if _, log := r.tunnelsClosedLog(t); strings.Contains(log, "never-in-the-log") || strings.Contains(log, "devserver ok") {
		t.Fatal("the engine's log holds what went through a tunnel")
	}
}
