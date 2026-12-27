// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package loopback

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
)

// syncBuffer is a log the tunnels' goroutines write while the test reads.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// tunnelHarness is a registry over a table of listening sockets the test
// sets, with a dialer that records what it is asked.
type tunnelHarness struct {
	ts    *Tunnels
	log   *syncBuffer
	mu    sync.Mutex
	socks []platform.ListenSocket
	dials []string
	// dial replaces the real dial when set.
	dial func(ctx context.Context, network, addr string) (net.Conn, error)
	now  atomic.Int64
}

func newTunnelHarness(t *testing.T, edit func(*TunnelsConfig)) *tunnelHarness {
	t.Helper()
	h := &tunnelHarness{log: &syncBuffer{}}
	h.now.Store(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC).UnixNano())
	l := NewListeners(ListenersConfig{
		Read: func() ([]platform.ListenSocket, bool) {
			h.mu.Lock()
			defer h.mu.Unlock()
			return append([]platform.ListenSocket(nil), h.socks...), true
		},
		Reserved: &Reserved{},
		TTL:      time.Nanosecond, // every question reads the table
	})
	cfg := TunnelsConfig{
		Listeners: l,
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			h.mu.Lock()
			h.dials = append(h.dials, network+" "+addr)
			dial := h.dial
			h.mu.Unlock()
			if dial != nil {
				return dial(ctx, network, addr)
			}
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		},
		Now:    func() time.Time { return time.Unix(0, h.now.Load()) },
		Logger: slog.New(slog.NewTextHandler(h.log, nil)),
	}
	if edit != nil {
		edit(&cfg)
	}
	h.ts = NewTunnels(cfg)
	t.Cleanup(h.ts.Close)
	return h
}

func (h *tunnelHarness) listen(s ...platform.ListenSocket) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.socks = append(h.socks, s...)
}

func (h *tunnelHarness) dialed() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.dials...)
}

func (h *tunnelHarness) advance(d time.Duration) { h.now.Add(int64(d)) }

// echoServer listens on network's loopback and echoes every connection;
// it returns the port.
func echoServer(t *testing.T, network string) int {
	t.Helper()
	addr := "127.0.0.1:0"
	if network == "tcp6" {
		addr = "[::1]:0"
	}
	l, err := net.Listen(network, addr)
	if err != nil {
		t.Skipf("cannot listen on %s: %v", addr, err)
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

func userSock(fam platform.SocketFamily, port int) platform.ListenSocket {
	return platform.ListenSocket{Family: fam, Addr: platform.AddrLoopback, Port: port, Owner: platform.OwnerSelf}
}

// tunnelClient is the device's end of one CONNECT.
type tunnelClient struct {
	conn net.Conn
	r    *bufio.Reader
	done chan struct{}
}

// connect sends raw (a CONNECT request) on a new TCP connection that the
// registry serves for device, authorized or not, and returns the client's
// end once the request was read.
func (h *tunnelHarness) connect(t *testing.T, device, raw string, authorized bool) *tunnelClient {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	client, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	server, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(client, raw); err != nil {
		t.Fatal(err)
	}
	sr := bufio.NewReader(server)
	req, err := http.ReadRequest(sr)
	if err != nil {
		t.Fatalf("request %q: %v", raw, err)
	}
	tc := &tunnelClient{conn: client, r: bufio.NewReader(client), done: make(chan struct{})}
	go func() {
		defer close(tc.done)
		h.ts.Serve(Request{Device: device, Conn: server, Reader: sr, HTTP: req, Remote: client.LocalAddr().String()},
			func() bool { return authorized })
	}()
	return tc
}

func connectTo(target string) string {
	return "CONNECT " + target + " HTTP/1.1\r\nHost: " + target + "\r\n\r\n"
}

// status reads the answer's status code; 0 when the connection closed
// without one.
func (c *tunnelClient) status(t *testing.T) int {
	t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	defer c.conn.SetReadDeadline(time.Time{})
	line, err := c.r.ReadString('\n')
	if err != nil {
		if line != "" {
			t.Fatalf("partial answer %q: %v", line, err)
		}
		return 0
	}
	for {
		h, err := c.r.ReadString('\n')
		if err != nil {
			t.Fatalf("answer headers: %v", err)
		}
		if h == "\r\n" {
			break
		}
	}
	f := strings.Fields(line)
	if len(f) < 2 || f[0] != "HTTP/1.1" {
		t.Fatalf("answer line %q", line)
	}
	code, _ := strconv.Atoi(f[1])
	return code
}

// closed waits until the engine closed the connection.
func (c *tunnelClient) closed(t *testing.T) {
	t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.ReadAll(c.r); err != nil {
		t.Fatalf("connection not closed: %v", err)
	}
	select {
	case <-c.done:
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return")
	}
}

func (c *tunnelClient) echo(t *testing.T, msg string) {
	t.Helper()
	if _, err := io.WriteString(c.conn, msg); err != nil {
		t.Fatal(err)
	}
	_ = c.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	defer c.conn.SetReadDeadline(time.Time{})
	got := make([]byte, len(msg))
	if _, err := io.ReadFull(c.r, got); err != nil || string(got) != msg {
		t.Fatalf("echo %q %v, want %q", got, err, msg)
	}
}

func (h *tunnelHarness) open(t *testing.T, device string, port int) *tunnelClient {
	t.Helper()
	c := h.connect(t, device, connectTo("localhost:"+strconv.Itoa(port)), true)
	if code := c.status(t); code != http.StatusOK {
		t.Fatalf("CONNECT localhost:%d = %d, want 200", port, code)
	}
	return c
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A tunnel to an admitted port carries bytes both ways untouched, passes
// on the device's end of stream, and leaves one line in the log with the
// device, the port and the bytes each way, never their contents.
func TestTunnelCarriesBytesAndLogsTheirCount(t *testing.T) {
	h := newTunnelHarness(t, nil)
	port := echoServer(t, "tcp4")
	h.listen(userSock(platform.FamilyV4, port))
	c := h.open(t, "dev-a", port)
	c.echo(t, "hello, server")
	if n := h.ts.Open("dev-a"); n != 1 {
		t.Fatalf("open tunnels %d, want 1", n)
	}
	// The device finishes sending: the server sees its end, closes, and
	// the tunnel ends.
	if err := c.conn.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	c.closed(t)
	log := h.log.String()
	want := fmt.Sprintf("port=%d family=v4 bytes_to_server=13 bytes_to_device=13", port)
	if !strings.Contains(log, "loopback tunnel closed") || !strings.Contains(log, "device=dev-a") || !strings.Contains(log, want) {
		t.Errorf("log %q, want a closed line with %q", log, want)
	}
	if strings.Contains(log, "hello") {
		t.Errorf("log %q has the tunnel's contents", log)
	}
	if n := h.ts.Open(""); n != 0 {
		t.Errorf("open tunnels %d after the close, want 0", n)
	}
}

// A CONNECT the caller does not authorize is closed without an answer and
// takes no tunnel.
func TestTunnelUnauthorizedClosesWithoutAnswer(t *testing.T) {
	h := newTunnelHarness(t, nil)
	port := echoServer(t, "tcp4")
	h.listen(userSock(platform.FamilyV4, port))
	c := h.connect(t, "dev-a", connectTo("localhost:"+strconv.Itoa(port)), false)
	if code := c.status(t); code != 0 {
		t.Fatalf("unauthorized CONNECT answered %d, want no answer", code)
	}
	c.closed(t)
	if d := h.dialed(); len(d) != 0 || h.ts.Open("") != 0 {
		t.Errorf("dialled %v with %d tunnels open, want nothing", d, h.ts.Open(""))
	}
	if !strings.Contains(h.log.String(), "why=unauthorized") {
		t.Errorf("log %q, want the refusal", h.log.String())
	}
}

// Each malformed, oversized or forbidden request gets its answer and the
// close, and none of them dials.
func TestTunnelRequestChecks(t *testing.T) {
	h := newTunnelHarness(t, nil)
	port := echoServer(t, "tcp4")
	h.listen(userSock(platform.FamilyV4, port))
	p := strconv.Itoa(port)
	big := "CONNECT localhost:" + p + " HTTP/1.1\r\nHost: localhost:" + p + "\r\nX-Pad: " + strings.Repeat("a", MaxRequestBytes) + "\r\n\r\n"
	cases := []struct {
		name, raw string
		want      int
	}{
		{"HTTP/1.0", "CONNECT localhost:" + p + " HTTP/1.0\r\nHost: localhost:" + p + "\r\n\r\n", http.StatusBadRequest},
		{"a body", "CONNECT localhost:" + p + " HTTP/1.1\r\nHost: localhost:" + p + "\r\nContent-Length: 3\r\n\r\nabc", http.StatusBadRequest},
		{"chunked", "CONNECT localhost:" + p + " HTTP/1.1\r\nHost: localhost:" + p + "\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\r\n", http.StatusBadRequest},
		{"no port", connectTo("localhost"), http.StatusBadRequest},
		{"port 0", connectTo("localhost:0"), http.StatusBadRequest},
		{"port 65536", connectTo("localhost:65536"), http.StatusBadRequest},
		{"a path", "CONNECT /x HTTP/1.1\r\nHost: localhost:" + p + "\r\n\r\n", http.StatusBadRequest},
		{"absolute", "CONNECT http://localhost:" + p + "/ HTTP/1.1\r\nHost: localhost:" + p + "\r\n\r\n", http.StatusBadRequest},
		{"too large", big, http.StatusRequestHeaderFieldsTooLarge},
		{"a name", connectTo("evil.com:" + p), http.StatusForbidden},
		{"a LAN address", connectTo("192.168.1.10:" + p), http.StatusForbidden},
		{"another loopback spelling", connectTo("127.0.0.2:" + p), http.StatusForbidden},
		{"mapped loopback", connectTo("[::ffff:127.0.0.1]:" + p), http.StatusForbidden},
		{"nobody listens", connectTo("localhost:" + strconv.Itoa(port+1)), http.StatusForbidden},
		{"below 1024", connectTo("localhost:80"), http.StatusForbidden},
		{"the engine's port", connectTo("localhost:8765"), http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := h.connect(t, "dev-a", tc.raw, true)
			if got := c.status(t); got != tc.want {
				t.Fatalf("answer %d, want %d", got, tc.want)
			}
			c.closed(t)
		})
	}
	if d := h.dialed(); len(d) != 0 {
		t.Errorf("dialled %v, want nothing", d)
	}
	if n := h.ts.Open(""); n != 0 {
		t.Errorf("open tunnels %d, want 0", n)
	}
}

// The engine dials only IP literals of the admitted families, ::1 first:
// a port where the user listens on 127.0.0.1 only is dialled there, never
// on ::1, and one admitted on both is tried on ::1 first.
func TestTunnelDialsAdmittedFamiliesOnly(t *testing.T) {
	h := newTunnelHarness(t, nil)
	v4 := echoServer(t, "tcp4")
	h.listen(userSock(platform.FamilyV4, v4))
	c := h.open(t, "dev-a", v4)
	c.echo(t, "x")
	if d := h.dialed(); len(d) != 1 || d[0] != "tcp4 127.0.0.1:"+strconv.Itoa(v4) {
		t.Fatalf("dialled %v, want only 127.0.0.1", d)
	}

	// Admitted on both, the server on 127.0.0.1 only: ::1 is tried first,
	// refused, then 127.0.0.1.
	h.mu.Lock()
	h.dials = nil
	h.mu.Unlock()
	h.listen(userSock(platform.FamilyV6, v4))
	h.dial = nil
	c2 := h.open(t, "dev-a", v4)
	c2.echo(t, "y")
	want := []string{"tcp6 [::1]:" + strconv.Itoa(v4), "tcp4 127.0.0.1:" + strconv.Itoa(v4)}
	if d := h.dialed(); len(d) != 2 || d[0] != want[0] || d[1] != want[1] {
		t.Fatalf("dialled %v, want %v", d, want)
	}
}

// A port whose families all fail to answer within the dial timeout each is
// answered 502 within twice that timeout.
func TestTunnelNoAnswerIs502(t *testing.T) {
	const timeout = 100 * time.Millisecond
	h := newTunnelHarness(t, func(c *TunnelsConfig) { c.DialTimeout = timeout })
	h.dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	h.listen(userSock(platform.FamilyV6, 5173), userSock(platform.FamilyV4, 5173))
	start := time.Now()
	c := h.connect(t, "dev-a", connectTo("localhost:5173"), true)
	if code := c.status(t); code != http.StatusBadGateway {
		t.Fatalf("answer %d, want 502", code)
	}
	if took := time.Since(start); took > 2*timeout+time.Second {
		t.Errorf("502 after %v, want within about %v", took, 2*timeout)
	}
	if d := h.dialed(); len(d) != 2 {
		t.Errorf("dialled %v, want both families once", d)
	}
	c.closed(t)
}

// One device may have MaxTunnelsPerDevice tunnels open, all devices
// together MaxTunnels: one more is answered 503, and another device still
// gets in until the total is reached. Closing one lets the next in.
func TestTunnelCaps(t *testing.T) {
	h := newTunnelHarness(t, nil)
	port := echoServer(t, "tcp4")
	h.listen(userSock(platform.FamilyV4, port))
	target := connectTo("localhost:" + strconv.Itoa(port))
	var a []*tunnelClient
	for range MaxTunnelsPerDevice {
		a = append(a, h.open(t, "dev-a", port))
	}
	c := h.connect(t, "dev-a", target, true)
	if code := c.status(t); code != http.StatusServiceUnavailable {
		t.Fatalf("tunnel %d of one device: %d, want 503", MaxTunnelsPerDevice+1, code)
	}
	c.closed(t)
	if !strings.Contains(h.log.String(), "why=device_cap") {
		t.Errorf("log %q, want the device cap's refusal", h.log.String())
	}
	for range MaxTunnels - MaxTunnelsPerDevice {
		h.open(t, "dev-b", port)
	}
	c = h.connect(t, "dev-c", target, true)
	if code := c.status(t); code != http.StatusServiceUnavailable {
		t.Fatalf("tunnel %d in all: %d, want 503", MaxTunnels+1, code)
	}
	c.closed(t)
	if !strings.Contains(h.log.String(), "why=total_cap") {
		t.Errorf("log %q, want the total cap's refusal", h.log.String())
	}
	a[0].conn.Close()
	waitFor(t, "a closed tunnel to leave the caps", func() bool { return h.ts.Open("") == MaxTunnels-1 })
	h.open(t, "dev-c", port).echo(t, "in")
}

// A device may make MaxOpensPerWindow CONNECTs in OpenWindow, refused ones
// included: one more is answered 429, and once the window passed (on the
// injected clock) it may again.
func TestTunnelRate(t *testing.T) {
	h := newTunnelHarness(t, nil)
	target := connectTo("localhost:5173") // nobody listens: 403, still counted
	for i := range MaxOpensPerWindow {
		c := h.connect(t, "dev-a", target, true)
		if code := c.status(t); code != http.StatusForbidden {
			t.Fatalf("CONNECT %d: %d, want 403", i+1, code)
		}
		c.closed(t)
	}
	c := h.connect(t, "dev-a", target, true)
	if code := c.status(t); code != http.StatusTooManyRequests {
		t.Fatalf("CONNECT %d: %d, want 429", MaxOpensPerWindow+1, code)
	}
	c.closed(t)
	// Another device has its own window.
	c = h.connect(t, "dev-b", target, true)
	if code := c.status(t); code != http.StatusForbidden {
		t.Fatalf("another device's CONNECT: %d, want 403", code)
	}
	c.closed(t)
	h.advance(OpenWindow)
	c = h.connect(t, "dev-a", target, true)
	if code := c.status(t); code != http.StatusForbidden {
		t.Fatalf("CONNECT after the window: %d, want 403", code)
	}
	c.closed(t)
}

// A tunnel with no byte either way for the idle timeout is closed; one
// with traffic stays open.
func TestTunnelIdle(t *testing.T) {
	const idle = 150 * time.Millisecond
	h := newTunnelHarness(t, func(c *TunnelsConfig) { c.IdleTimeout = idle })
	port := echoServer(t, "tcp4")
	h.listen(userSock(platform.FamilyV4, port))
	quiet := h.open(t, "dev-a", port)
	busy := h.open(t, "dev-a", port)
	end := time.Now().Add(4 * idle)
	for time.Now().Before(end) {
		busy.echo(t, "ping")
		time.Sleep(idle / 5)
	}
	quiet.closed(t)
	if !strings.Contains(h.log.String(), "why=idle") {
		t.Errorf("log %q, want the idle close", h.log.String())
	}
	busy.echo(t, "still open")
}

// CloseDevice closes every tunnel of one device before it returns, and
// leaves the others; CloseAll closes the rest.
func TestTunnelCloseDeviceAndAll(t *testing.T) {
	h := newTunnelHarness(t, nil)
	port := echoServer(t, "tcp4")
	h.listen(userSock(platform.FamilyV4, port))
	a1, a2 := h.open(t, "dev-a", port), h.open(t, "dev-a", port)
	b := h.open(t, "dev-b", port)
	if n := h.ts.CloseDevice("dev-a", WhyRevoked); n != 2 {
		t.Fatalf("CloseDevice closed %d, want 2", n)
	}
	if n := h.ts.Open("dev-a"); n != 0 {
		t.Fatalf("dev-a has %d tunnels right after CloseDevice, want 0", n)
	}
	a1.closed(t)
	a2.closed(t)
	b.echo(t, "untouched")
	if n := h.ts.CloseAll(WhyIdentity); n != 1 {
		t.Fatalf("CloseAll closed %d, want 1", n)
	}
	b.closed(t)
	if log := h.log.String(); !strings.Contains(log, "why=revoked") || !strings.Contains(log, "why=identity_changed") {
		t.Errorf("log %q, want both closes", log)
	}
}

// A device's tunnels outlive its last KoeWire connection for the grace: back
// before it ends, they stay; not back, they close.
func TestTunnelOfflineGrace(t *testing.T) {
	const grace = 100 * time.Millisecond
	h := newTunnelHarness(t, func(c *TunnelsConfig) { c.OfflineGrace = grace })
	port := echoServer(t, "tcp4")
	h.listen(userSock(platform.FamilyV4, port))
	c := h.open(t, "dev-a", port)
	h.ts.Offline("dev-a")
	time.Sleep(grace / 2)
	h.ts.Online("dev-a")
	time.Sleep(3 * grace)
	c.echo(t, "back in time")

	h.ts.Offline("dev-a")
	h.ts.Offline("dev-a") // a second notice does not restart the grace
	c.closed(t)
	if !strings.Contains(h.log.String(), "why=offline") {
		t.Errorf("log %q, want the grace's close", h.log.String())
	}
}

// Once closed (the engine stopping) the registry closes its tunnels and
// refuses new CONNECTs without an answer.
func TestTunnelsClose(t *testing.T) {
	h := newTunnelHarness(t, nil)
	port := echoServer(t, "tcp4")
	h.listen(userSock(platform.FamilyV4, port))
	c := h.open(t, "dev-a", port)
	h.ts.Close()
	c.closed(t)
	late := h.connect(t, "dev-a", connectTo("localhost:"+strconv.Itoa(port)), true)
	if code := late.status(t); code != 0 {
		t.Fatalf("CONNECT after Close answered %d, want no answer", code)
	}
	late.closed(t)
}

// A tunnel killed while it dials is not opened.
func TestTunnelKilledWhileDialling(t *testing.T) {
	h := newTunnelHarness(t, nil)
	started := make(chan struct{})
	h.dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
		close(started)
		<-ctx.Done()
		return nil, errors.New("cancelled")
	}
	h.listen(userSock(platform.FamilyV4, 5173))
	c := h.connect(t, "dev-a", connectTo("localhost:5173"), true)
	<-started
	h.ts.CloseDevice("dev-a", WhyRevoked)
	if code := c.status(t); code != 0 {
		t.Fatalf("answer %d, want none", code)
	}
	c.closed(t)
	if d := h.dialed(); len(d) != 1 {
		t.Errorf("dialled %v, want one attempt only", d)
	}
}
