// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/wire/koewire"
)

// deadPort is a 127.0.0.1 port nothing listens on.
func deadPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

// tailcatLink opens a pairing window on r and returns its link, with its
// hosts replaced by hosts on port (none when hosts is nil).
func tailcatLink(t *testing.T, r *serveRun, hosts []string, port int) pairlink.Link {
	t.Helper()
	w, err := r.engine.pairing.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	link, err := pairlink.ParseLink(w.Link)
	if err != nil {
		t.Fatal(err)
	}
	if link.Tailcat == "" {
		t.Fatalf("link without tc: %s", w.Link)
	}
	if hosts != nil {
		link.Hosts, link.Port = hosts, port
	}
	return link
}

// savedEngine is the one engine in the client configuration cfg.
func savedEngine(t *testing.T, cfg string) client.Engine {
	t.Helper()
	c, err := client.OpenConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	list, err := c.Engines()
	if err != nil || len(list) != 1 {
		t.Fatalf("engines %+v %v", list, err)
	}
	return list[0]
}

// `koecode client pair <link>` with a link whose h does not answer pairs
// through Tailcat, keeps tc and a stable node key (0600), and
// `koecode client --engine <name> sessions` works through Tailcat after it.
func TestClientPairOverTailcat(t *testing.T) {
	t.Parallel()
	region := derptest.Start(t, nil)
	r := startServeHooks(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	cfg := t.TempDir()

	link := tailcatLink(t, r, []string{"127.0.0.1"}, deadPort(t))
	code, out, errOut := r.clientCLI(t, "pair", link.String(), "--config-dir", cfg, "--device-name", "cliente tc")
	if code != 0 || !strings.Contains(out, "Paired with «motor-de-prueba»") {
		t.Fatalf("pair through Tailcat: %d\n%s%s", code, out, errOut)
	}
	e := savedEngine(t, cfg)
	if e.Tailcat != link.Tailcat || e.FP != link.FP || e.EngineID != r.engine.id.EngineID() {
		t.Fatalf("saved engine %+v", e)
	}
	private.Check(t, filepath.Join(cfg, tailcatnet.ClientKeyFile))
	key1, _ := os.ReadFile(filepath.Join(cfg, tailcatnet.ClientKeyFile))

	// The window is closed now: the tunnel admits this client by its key.
	code, out, errOut = r.clientCLI(t, "sessions", "--engine", "motor-de-prueba", "--config-dir", cfg)
	if code != 0 {
		t.Fatalf("sessions through Tailcat: %d\n%s%s", code, out, errOut)
	}
	code, out, errOut = r.clientCLI(t, "info", "--engine", "motor-de-prueba", "--config-dir", cfg)
	if code != 0 || !strings.Contains(out, "Connected over Tailcat+mTLS") {
		t.Fatalf("info through Tailcat: %d\n%s%s", code, out, errOut)
	}
	if key2, _ := os.ReadFile(filepath.Join(cfg, tailcatnet.ClientKeyFile)); string(key2) != string(key1) {
		t.Fatal("the client's node key changed between connections")
	}

	// A link with only tc (no h, as with --listen none) pairs too.
	cfg2 := t.TempDir()
	only := tailcatLink(t, r, []string{}, 0)
	code, out, errOut = r.clientCLI(t, "pair", only.String(), "--config-dir", cfg2, "--device-name", "cliente solo tc")
	if code != 0 {
		t.Fatalf("pair with only tc: %d\n%s%s", code, out, errOut)
	}
	if e := savedEngine(t, cfg2); len(e.Hosts) != 0 || e.Tailcat == "" {
		t.Fatalf("saved engine %+v", e)
	}

	// A link whose tc is not a Tailcat address is refused, clearly.
	bad := link
	bad.Tailcat = link.Tailcat[:len(link.Tailcat)/2]
	code, _, errOut = r.clientCLI(t, "pair", bad.String(), "--config-dir", t.TempDir())
	if code == 0 || !strings.Contains(errOut, "not a Tailcat address") {
		t.Fatalf("pair with a truncated tc: %d %s", code, errOut)
	}
}

// With the engine reachable by its address and by Tailcat, the client
// connects by the address; paired that way, it registers its
// node key with remote.tailcat, so Tailcat admits it later when the address
// no longer answers.
func TestClientPrefersLANAndRegistersKey(t *testing.T) {
	region := derptest.Start(t, nil)
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	cfg := t.TempDir()

	host, port, err := net.SplitHostPort(r.engine.tcpAddr)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := net.LookupPort("tcp", port)
	link := tailcatLink(t, r, []string{host}, p)
	code, out, errOut := r.clientCLI(t, "pair", link.String(), "--config-dir", cfg, "--device-name", "cliente lan")
	if code != 0 {
		t.Fatalf("pair: %d\n%s%s", code, out, errOut)
	}
	for range 3 {
		code, out, errOut = r.clientCLI(t, "info", "--engine", "motor-de-prueba", "--config-dir", cfg)
		if code != 0 || !strings.Contains(out, "Connected over TCP+mTLS to "+r.engine.tcpAddr) {
			t.Fatalf("info with the LAN up: %d\n%s%s", code, out, errOut)
		}
	}

	// The address goes dead: Tailcat takes over, by the key registered
	// when pairing (the window is closed).
	c, err := client.OpenConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	e := savedEngine(t, cfg)
	e.Hosts, e.Port = []string{"127.0.0.1"}, deadPort(t)
	if err := c.SaveEngine(e); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = r.clientCLI(t, "info", "--engine", "motor-de-prueba", "--config-dir", cfg)
	if code != 0 || !strings.Contains(out, "Connected over Tailcat+mTLS") {
		t.Fatalf("info with the LAN down: %d\n%s%s", code, out, errOut)
	}
}
