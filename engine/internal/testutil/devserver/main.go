// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command devserver is a development server for the tests of the loopback
// tunnel and of the clients' previews: it behaves like Vite where that
// matters to them.
//
//   - It listens only on ::1 by default (-bind), as Vite does when it
//     resolves localhost, on two ports the system picks unless -page-port
//     and -api-port name them: the page's, and an API's.
//   - Its first line on stdout is a JSON object with both ports:
//     {"page_port":P,"api_port":Q}.
//   - It answers 403 to a Host other than localhost, 127.0.0.1, [::1] or a
//     name under .localhost, with or without its port (Vite's
//     server.allowedHosts).
//   - GET / on P is a page whose script reaches the API on Q and the
//     WebSocket echo on P from its own location, writes "ok" or the error
//     into #api and #ws, and sets document.title to "devserver ok" when
//     both work.
//   - GET /echo on P upgrades to a WebSocket that sends every message
//     back, only with a loopback Origin (the same names as the Host), like
//     Vite's HMR; a client that sends no Origin (not a browser) is let in.
//   - GET /api on Q answers JSON with CORS for a loopback Origin, and its
//     preflight.
//   - Every answer carries X-Devserver-Host with the Host it got, so a
//     test sees what reached the server.
//
// It ends on SIGINT or SIGTERM, and when its stdin closes (-watch-stdin,
// on by default): a test gives it a pipe and its end stops the server.
// From engine/: go run ./internal/testutil/devserver [-bind 127.0.0.1].
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// Ports is the first line the server writes.
type Ports struct {
	Page int `json:"page_port"`
	API  int `json:"api_port"`
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("devserver", flag.ContinueOnError)
	fs.SetOutput(stderr)
	bind := fs.String("bind", "::1", "address to listen on: ::1, 127.0.0.1, 0.0.0.0 or ::")
	pagePort := fs.Int("page-port", 0, "port of the page (0: the system picks)")
	apiPort := fs.Int("api-port", 0, "port of the API (0: the system picks)")
	watchStdin := fs.Bool("watch-stdin", true, "end when stdin closes")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	network, err := networkOf(*bind)
	if err != nil {
		fmt.Fprintln(stderr, "devserver:", err)
		return 2
	}
	page, err := net.Listen(network, net.JoinHostPort(*bind, strconv.Itoa(*pagePort)))
	if err != nil {
		fmt.Fprintln(stderr, "devserver:", err)
		return 1
	}
	api, err := net.Listen(network, net.JoinHostPort(*bind, strconv.Itoa(*apiPort)))
	if err != nil {
		page.Close()
		fmt.Fprintln(stderr, "devserver:", err)
		return 1
	}
	ports := Ports{Page: portOf(page), API: portOf(api)}

	pageSrv := &http.Server{Handler: pageHandler(ports), ReadHeaderTimeout: 10 * time.Second}
	apiSrv := &http.Server{Handler: apiHandler(ports), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = pageSrv.Serve(page) }()
	go func() { _ = apiSrv.Serve(api) }()

	line, _ := json.Marshal(ports)
	if _, err := fmt.Fprintf(stdout, "%s\n", line); err != nil {
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *watchStdin {
		go func() {
			_, _ = io.Copy(io.Discard, stdin)
			stop()
		}()
	}
	<-ctx.Done()
	shut, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = pageSrv.Shutdown(shut)
	_ = apiSrv.Shutdown(shut)
	return 0
}

// networkOf is the network that listens on bind exactly: IPv4 addresses on
// tcp4, ::1 on tcp6 only, and :: on both families, as Vite's --host does.
func networkOf(bind string) (string, error) {
	switch bind {
	case "127.0.0.1", "0.0.0.0":
		return "tcp4", nil
	case "::1":
		return "tcp6", nil
	case "::":
		return "tcp", nil
	}
	return "", fmt.Errorf("-bind %q: not one of ::, ::1, 0.0.0.0 and 127.0.0.1", bind)
}

func portOf(l net.Listener) int { return l.Addr().(*net.TCPAddr).Port }

// loopbackName reports whether host (no port, no brackets) is one of the
// names the server answers to.
func loopbackName(host string) bool {
	host = strings.ToLower(host)
	return host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.HasSuffix(host, ".localhost")
}

// loopbackHost reports whether a Host header names the loopback.
func loopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	return host != "" && loopbackName(host)
}

// loopbackOrigin reports whether an Origin header is an http(s) origin on
// the loopback.
func loopbackOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return loopbackName(u.Hostname())
}

// guard answers 403 to a Host that is not the loopback, and marks every
// answer with the Host it got.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Devserver-Host", r.Host)
		if !loopbackHost(r.Host) {
			http.Error(w, "Blocked request. This host is not allowed.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func pageHandler(ports Ports) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, pageHTML(ports.API))
	})
	mux.HandleFunc("GET /echo", echo)
	return guard(mux)
}

// echo is the WebSocket echo, which wants a loopback Origin when there is
// one.
func echo(w http.ResponseWriter, r *http.Request) {
	if o := r.Header.Get("Origin"); o != "" && !loopbackOrigin(o) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return
	}
	// The Origin is checked above, with the loopback's names rather than
	// websocket's same-host rule.
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20) // an HMR update can pass websocket's 32 KiB
	ctx := r.Context()
	for {
		typ, msg, err := c.Read(ctx)
		if err != nil {
			return
		}
		if err := c.Write(ctx, typ, msg); err != nil {
			return
		}
	}
}

func apiHandler(ports Ports) http.Handler {
	cors := func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" && loopbackOrigin(o) {
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Add("Vary", "Origin")
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("OPTIONS /api", func(w http.ResponseWriter, r *http.Request) {
		cors(w, r)
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		if h := r.Header.Get("Access-Control-Request-Headers"); h != "" {
			w.Header().Set("Access-Control-Allow-Headers", h)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api", func(w http.ResponseWriter, r *http.Request) {
		cors(w, r)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "port": ports.API, "host": r.Host})
	})
	return guard(mux)
}

func pageHTML(apiPort int) string {
	return strings.ReplaceAll(pageTemplate, "API_PORT", strconv.Itoa(apiPort))
}

const pageTemplate = `<!doctype html>
<html>
<head><meta charset="utf-8"><title>devserver</title></head>
<body>
<h1>devserver</h1>
<p>API: <span id="api">…</span></p>
<p>WebSocket: <span id="ws">…</span></p>
<script>
(function () {
  var done = { api: false, ws: false };
  function set(id, ok, text) {
    document.getElementById(id).textContent = ok ? "ok" : text;
    done[id] = ok;
    if (done.api && done.ws) document.title = "devserver ok";
  }
  var api = location.protocol + "//" + location.hostname + ":API_PORT/api";
  fetch(api).then(function (r) { return r.json(); })
    .then(function (j) { set("api", j.ok === true, "bad answer"); })
    .catch(function (e) { set("api", false, String(e)); });
  var ws = new WebSocket((location.protocol === "https:" ? "wss://" : "ws://") + location.host + "/echo");
  ws.onopen = function () { ws.send("ping"); };
  ws.onmessage = function (m) { set("ws", m.data === "ping", "bad echo"); ws.close(); };
  ws.onerror = function () { set("ws", false, "error"); };
})();
</script>
</body>
</html>
`
