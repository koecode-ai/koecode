// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil/devserver/devservertest"
	"koecode.ai/engine/internal/testutil/testbin"
)

func TestMain(m *testing.M) { testbin.Main(m) }

// get asks the server at [::1]:port for path with the Host header host and
// headers h, and returns the answer with its body read.
func get(t *testing.T, method string, port int, path, host string, h map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, "http://[::1]:"+strconv.Itoa(port)+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	for k, v := range h {
		req.Header.Set(k, v)
	}
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("%s %s Host %s: %v", method, path, host, err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

// The server built and run as the clients' tests run it: its first line
// gives both ports, its page answers only to the loopback's names, the
// API answers CORS for a loopback origin, and the echo wants one.
func TestDevServer(t *testing.T) {
	s := devservertest.Start(t)
	p, q := strconv.Itoa(s.PagePort), strconv.Itoa(s.APIPort)

	for _, host := range []string{"localhost:" + p, "e-abc.localhost:" + p, "LOCALHOST:" + p, "127.0.0.1:" + p, "[::1]:" + p, "localhost"} {
		res, body := get(t, http.MethodGet, s.PagePort, "/", host, nil)
		if res.StatusCode != http.StatusOK || !strings.Contains(body, `id="api"`) || !strings.Contains(body, ":"+q+"/api") {
			t.Fatalf("page with Host %s: %d %q", host, res.StatusCode, body)
		}
		if got := res.Header.Get("X-Devserver-Host"); got != host {
			t.Fatalf("X-Devserver-Host %q, want %q", got, host)
		}
	}
	for _, host := range []string{"mac.local:" + p, "192.168.1.10:" + p, "localhost.evil.com:" + p, "evil.com"} {
		if res, _ := get(t, http.MethodGet, s.PagePort, "/", host, nil); res.StatusCode != http.StatusForbidden {
			t.Fatalf("page with Host %s: %d, want 403", host, res.StatusCode)
		}
	}

	// The API, on the second port, with CORS for the page's origin.
	origin := "http://localhost:" + p
	res, body := get(t, http.MethodGet, s.APIPort, "/api", "localhost:"+q, map[string]string{"Origin": origin})
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"ok":true`) || res.Header.Get("Access-Control-Allow-Origin") != origin {
		t.Fatalf("api: %d %q CORS %q", res.StatusCode, body, res.Header.Get("Access-Control-Allow-Origin"))
	}
	res, _ = get(t, http.MethodOptions, s.APIPort, "/api", "localhost:"+q, map[string]string{
		"Origin": "http://e-abc.localhost:" + p, "Access-Control-Request-Method": "GET", "Access-Control-Request-Headers": "x-test"})
	if res.StatusCode != http.StatusNoContent || res.Header.Get("Access-Control-Allow-Origin") != "http://e-abc.localhost:"+p ||
		res.Header.Get("Access-Control-Allow-Headers") != "x-test" {
		t.Fatalf("preflight: %d %v", res.StatusCode, res.Header)
	}
	res, _ = get(t, http.MethodGet, s.APIPort, "/api", "localhost:"+q, map[string]string{"Origin": "http://evil.com"})
	if res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("CORS for another origin: %v", res.Header)
	}

	// The echo, with a loopback Origin; another Origin is refused.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, o := range []string{origin, "http://[::1]:" + p, "http://e-abc.localhost:" + p} {
		c, _, err := websocket.Dial(ctx, "ws://[::1]:"+p+"/echo", &websocket.DialOptions{Host: "localhost:" + p, HTTPHeader: http.Header{"Origin": {o}}})
		if err != nil {
			t.Fatalf("echo with Origin %s: %v", o, err)
		}
		for _, msg := range []string{"hello", "again"} {
			if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
				t.Fatal(err)
			}
			if _, got, err := c.Read(ctx); err != nil || string(got) != msg {
				t.Fatalf("echo %q %v, want %q", got, err, msg)
			}
		}
		c.Close(websocket.StatusNormalClosure, "")
	}
	_, res, err := websocket.Dial(ctx, "ws://[::1]:"+p+"/echo", &websocket.DialOptions{Host: "localhost:" + p, HTTPHeader: http.Header{"Origin": {"http://evil.com"}}})
	if err == nil || res == nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("echo with another Origin: %v %v, want 403", err, res)
	}
}

// By default the server listens only on ::1, the page and the API: a
// connection to 127.0.0.1 is refused, and the system's table shows only
// IPv6 loopback sockets on its ports.
func TestDevServerListensOnlyOnIPv6Loopback(t *testing.T) {
	s := devservertest.Start(t)
	for _, port := range []int{s.PagePort, s.APIPort} {
		if c, err := net.DialTimeout("tcp4", "127.0.0.1:"+strconv.Itoa(port), time.Second); err == nil {
			c.Close()
			t.Fatalf("127.0.0.1:%d answers", port)
		}
		if c, err := net.DialTimeout("tcp6", "[::1]:"+strconv.Itoa(port), time.Second); err != nil {
			t.Fatalf("[::1]:%d: %v", port, err)
		} else {
			c.Close()
		}
	}
	socks, ok := platform.ReadListeners()
	if !ok {
		t.Skip("no reader of the listening sockets on this system")
	}
	for _, port := range []int{s.PagePort, s.APIPort} {
		var found int
		for _, sk := range socks {
			if sk.Port != port {
				continue
			}
			found++
			if sk.Family != platform.FamilyV6 || sk.Addr != platform.AddrLoopback || sk.Owner != platform.OwnerSelf || sk.Engine {
				t.Fatalf("port %d: socket %+v, want only the user's [::1]", port, sk)
			}
		}
		if found == 0 {
			t.Fatalf("port %d not in the table", port)
		}
	}
}

// -bind and the ports by flag: the server listens where it is told, on
// the ports it is given.
func TestDevServerBindAndPorts(t *testing.T) {
	free := func() int {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}
	page, api := free(), free()
	s := devservertest.Start(t, "-bind", "127.0.0.1", "-page-port", strconv.Itoa(page), "-api-port", strconv.Itoa(api))
	if s.PagePort != page || s.APIPort != api {
		t.Fatalf("ports %+v, want %d and %d", s, page, api)
	}
	if c, err := net.DialTimeout("tcp4", "127.0.0.1:"+strconv.Itoa(page), time.Second); err != nil {
		t.Fatalf("127.0.0.1:%d: %v", page, err)
	} else {
		c.Close()
	}
	if c, err := net.DialTimeout("tcp6", "[::1]:"+strconv.Itoa(page), time.Second); err == nil {
		c.Close()
		t.Fatalf("[::1]:%d answers with -bind 127.0.0.1", page)
	}
}

// The names the server answers to, and the origins its echo and API take.
func TestLoopbackNames(t *testing.T) {
	for _, h := range []string{"localhost", "localhost:5173", "LocalHost:1", "127.0.0.1:5173", "[::1]:5173", "[::1]", "a.b.localhost:5173"} {
		if !loopbackHost(h) {
			t.Errorf("Host %q refused", h)
		}
	}
	for _, h := range []string{"", "mac.local:5173", "192.168.1.10:5173", "localhost.evil.com", "127.0.0.2:5173", "[::ffff:127.0.0.1]:1", "xlocalhost:1"} {
		if loopbackHost(h) {
			t.Errorf("Host %q accepted", h)
		}
	}
	for _, o := range []string{"http://localhost:5173", "https://e-abc.localhost", "http://[::1]:1", "http://127.0.0.1"} {
		if !loopbackOrigin(o) {
			t.Errorf("Origin %q refused", o)
		}
	}
	for _, o := range []string{"null", "http://evil.com", "file://localhost", "http://localhost.evil.com"} {
		if loopbackOrigin(o) {
			t.Errorf("Origin %q accepted", o)
		}
	}
	if _, err := networkOf("192.168.1.10"); err == nil {
		t.Error("-bind of a LAN address accepted")
	}
}
