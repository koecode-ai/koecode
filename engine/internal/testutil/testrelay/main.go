// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command testrelay is the DERP relay on 127.0.0.1 of every test that runs
// the engine as a process (the Apple apps' scenarios, Android's real-engine
// test, the desktop harness scripts/real-engines.sh): the engine's
// `serve --tailcat-derp 127.0.0.1:<port> --tailcat-derp-insecure` and the
// apps' Tailcat clients meet on it, so no test reaches tailcat.dev or the
// Internet. It serves TLS with a certificate made at start (the clients
// skip its check only for a loopback relay in test builds), prints
// `relay 127.0.0.1:<port>` as its first line once it listens, and runs
// until stdin closes or it gets SIGINT or SIGTERM. With -until-signal it
// ignores stdin, for a harness that starts it in the background with no
// stdin. Go tests run their relay in the process (internal/testutil/
// derptest).
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http/httptest"
	"os"
	"os/signal"
	"syscall"

	"tailscale.com/derp/derpserver"
	tskey "tailscale.com/types/key"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "where to listen (loopback only)")
	quiet := flag.Bool("quiet", false, "do not log the relay's own messages")
	untilSignal := flag.Bool("until-signal", false, "ignore stdin: run until SIGINT or SIGTERM")
	flag.Parse()

	host, _, err := net.SplitHostPort(*addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		log.Fatalf("testrelay: -addr must be a loopback address, not %q", *addr)
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("testrelay: %v", err)
	}
	logf := log.Printf
	if *quiet {
		logf = func(string, ...any) {}
	}
	d := derpserver.New(tskey.NewNode(), logf)
	srv := httptest.NewUnstartedServer(derpserver.Handler(d))
	srv.Listener.Close()
	srv.Listener = ln
	srv.StartTLS()
	fmt.Printf("relay %s\n", ln.Addr())
	os.Stdout.Sync()

	done := make(chan struct{})
	if !*untilSignal {
		go func() {
			// The harness keeps stdin open; it closing means the harness
			// died.
			_, _ = io.Copy(io.Discard, os.Stdin)
			close(done)
		}()
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	select {
	case <-done:
	case <-sig:
	}
	srv.Close()
	d.Close()
}
