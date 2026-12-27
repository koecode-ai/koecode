// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/remote"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/devserver/devservertest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The loopback tunnel through a forward of tunnels (remote.forward with
// tunnels): a desktop app with no Tailcat of
// its own reaches a remote engine's KoeWire through one forward of its engine
// and that engine's loopback through another, whose connections are each
// one tunnel.

// openTunnelsForward asks c (a local client) for a forward of tunnels to
// tc.
func openTunnelsForward(t *testing.T, c *testclient.KoeWire, tc string) koewire.RemoteForwardResult {
	t.Helper()
	on := true
	res := c.Call(koewire.MethodRemoteForward, &koewire.RemoteForwardParams{Address: tc, Tunnels: &on})
	if res.Error != nil {
		t.Fatalf("remote.forward with tunnels: %+v", res.Error)
	}
	f := rpctest.Decode[koewire.RemoteForwardResult](t, res)
	if f.ForwardID == "" || f.Port <= 0 {
		t.Fatalf("remote.forward with tunnels %+v", f)
	}
	return f
}

// forwardFullLines is how many times the engine logged forward id as full,
// and the max each line gave.
func (r *serveRun) forwardFullLines(t *testing.T, id string) []int {
	t.Helper()
	raw, err := os.ReadFile(r.engine.logPath)
	if err != nil {
		t.Fatal(err)
	}
	var out []int
	for line := range strings.Lines(string(raw)) {
		var entry struct {
			Msg, Forward string
			Max          int
		}
		if json.Unmarshal([]byte(line), &entry) == nil && entry.Forward == id && strings.Contains(entry.Msg, "too many connections") {
			out = append(out, entry.Max)
		}
	}
	return out
}

// A desktop app's engine A, which announces localhost_tunnel to its local
// client, opens a forward for the KoeWire connection and a forward of tunnels
// to engine B. The client pairs with B through the first and connects its
// KoeWire with localhost_tunnel, and its tunnels through the second reach the
// devserver on B's machine, listening only on ::1: the page with its
// Host, the WebSocket echo and the API on the second port.
func TestLoopbackTunnelThroughRemoteForward(t *testing.T) {
	needListenersReader(t)
	region := derptest.Start(t, nil)
	a := startServeHooks(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	b := startServeHooks(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	a.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	tcB := *b.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address
	s := devservertest.Start(t)

	local := a.dialKoeWire(t, koewire.CapabilityLocalhostTunnel)
	if !slices.Contains(local.Welcome.Capabilities, koewire.CapabilityLocalhostTunnel) {
		t.Fatalf("A's welcome to its local client %v, want localhost_tunnel", local.Welcome.Capabilities)
	}
	fwKoeWire := openForward(t, local, tcB)
	fwTunnels := openTunnelsForward(t, local, tcB)

	// Pairing with B through the KoeWire's forward, B pinned by the link's fp.
	w, err := b.engine.pairing.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	link, err := pairlink.ParseLink(w.Link)
	if err != nil {
		t.Fatal(err)
	}
	const name = "Linux de prueba"
	cert, err := testclient.NewCertificate(name)
	if err != nil {
		t.Fatal(err)
	}
	opts := testclient.Options{Addr: forwardAddr(fwKoeWire), Certificate: &cert, FP: link.FP}
	if _, e := testclient.Claim(t, opts, testclient.ClaimRequest{Token: link.Token, DeviceName: name}); e != nil {
		t.Fatalf("pairing.claim through the forward: %+v", e)
	}
	b.engine.pairing.Close()
	d := &loopbackDevice{r: b, name: name, cert: &cert, addr: forwardAddr(fwTunnels)}
	for _, dev := range b.engine.devices.List() {
		if dev.Name == name {
			d.id = dev.ID
		}
	}
	raw, err := testclient.Dial(testutil.Context(t, 20*time.Second), opts)
	if err != nil {
		t.Fatalf("device through the KoeWire's forward: %v", err)
	}
	t.Cleanup(func() { raw.Close() })
	dev := testclient.ConnectKoeWireWith(t, raw, true, koewire.CapabilityLocalhostTunnel)
	if dev.Welcome == nil || !dev.Welcome.Authenticated || dev.Welcome.DeviceID == nil || *dev.Welcome.DeviceID != d.id {
		t.Fatalf("welcome through the forward %+v, want the device %s", dev.Welcome, d.id)
	}
	if !slices.Contains(dev.Welcome.Capabilities, koewire.CapabilityLocalhostTunnel) {
		t.Fatalf("B's welcome %v, want localhost_tunnel", dev.Welcome.Capabilities)
	}
	testutil.Eventually(t, "the device may open tunnels on B", 5*time.Second, func() bool { return b.engine.srv.TunnelDevice(d.id) })

	origin := "http://" + s.Page()
	pageTunnel := d.open(t, s.Page())
	pageTunnel.page(t, s.Page())
	d.echoThrough(t, s.Page(), "hello", strings.Repeat("x", 64<<10))
	res, body := d.open(t, s.API()).get(t, s.API(), "/api", http.Header{"Origin": {origin}})
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"ok":true`) || res.Header.Get("Access-Control-Allow-Origin") != origin {
		t.Fatalf("API through the forward of tunnels: %d %q, CORS %q", res.StatusCode, body, res.Header.Get("Access-Control-Allow-Origin"))
	}
	pageTunnel.page(t, s.Page())
	if n := b.engine.srv.Tunnels().Open(d.id); n < 2 {
		t.Fatalf("%d tunnels of the device open on B, want the page's and the API's", n)
	}
	// The KoeWire through its own forward still answers.
	if res := dev.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Fatalf("engine.ping through the KoeWire's forward: %+v", res.Error)
	}
}

// remoteNeverAnswers is serveHooks.forwardRemote for a forward's remote
// that never answers: its dial waits for ForwardDialTimeout or the
// forward's close, so only the caps close a connection to the port.
func remoteNeverAnswers(ctx context.Context) (net.Conn, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// fillForward opens limit+extra connections to the forward's port, one
// after the other, with its remote held (remoteNeverAnswers): the cap
// closes the last extra at once, and the first limit stay open. The port
// accepts them in the order they were dialed, so once the last extra have
// been closed any wrong close of the first ones has already happened.
func fillForward(t *testing.T, what string, f koewire.RemoteForwardResult, limit, extra int) {
	t.Helper()
	conns := make([]net.Conn, 0, limit+extra)
	for range limit + extra {
		c, err := net.DialTimeout("tcp", forwardAddr(f), 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		conns = append(conns, c)
	}
	for i, c := range conns[limit:] {
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		if _, err := c.Read(make([]byte, 1)); err == nil || isTimeout(err) {
			t.Fatalf("%s: connection %d of %d over the cap: %v, want it closed", what, i+1, extra, err)
		}
	}
	errs := make([]error, limit)
	var wg sync.WaitGroup
	for i, c := range conns[:limit] {
		_ = c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		wg.Go(func() { _, errs[i] = c.Read(make([]byte, 1)) })
	}
	wg.Wait()
	for i, err := range errs {
		if !isTimeout(err) {
			t.Fatalf("%s: connection %d of %d to the port: %v, want it open", what, i+1, limit, err)
		}
	}
}

func isTimeout(err error) bool {
	ne, ok := err.(net.Error)
	return ok && ne.Timeout()
}

// A forward of tunnels carries MaxForwardTunnelConns connections at once
// and closes the next ones, logged once; a normal forward still carries
// MaxForwardConns. Forwards of tunnels count against MaxForwardsPerConn
// and MaxForwards like any other.
func TestRemoteForwardOfTunnelsCaps(t *testing.T) {
	region := derptest.Start(t, nil)
	a := startServeHooks(t, script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
		// The remote never answers: its connections stay pending as long
		// as the test looks at them.
		h.forwardDial = 30 * time.Second
		h.forwardRemote = remoteNeverAnswers
	})
	b := startServeHooks(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	a.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	tcB := *b.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address
	b.remoteCall(t, koewire.MethodRemoteSet, map[string]any{"enabled": false})
	b.waitRemote(t, koewire.RemoteStateOff, 5*time.Second)

	local := a.dialKoeWire(t, koewire.CapabilityLocalhostTunnel)
	tunnels := openTunnelsForward(t, local, tcB)
	normal := openForward(t, local, tcB)

	const extra = 3
	for _, c := range []struct {
		what string
		f    koewire.RemoteForwardResult
		max  int
	}{
		{"forward of tunnels", tunnels, remote.MaxForwardTunnelConns},
		{"normal forward", normal, remote.MaxForwardConns},
	} {
		fillForward(t, c.what, c.f, c.max, extra)
		var lines []int
		testutil.Eventually(t, c.what+": its line in the log", 5*time.Second, func() bool {
			lines = a.forwardFullLines(t, c.f.ForwardID)
			return len(lines) > 0
		})
		if len(lines) != 1 || lines[0] != c.max {
			t.Fatalf("%s: full logged as %v, want once with max %d", c.what, lines, c.max)
		}
	}
	if res := local.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Fatalf("engine.ping after the caps: %+v", res.Error)
	}

	// The forwards of tunnels count in the caps of forwards.
	on := true
	for range remote.MaxForwardsPerConn - 2 {
		openForward(t, local, tcB)
	}
	res := local.Call(koewire.MethodRemoteForward, &koewire.RemoteForwardParams{Address: tcB, Tunnels: &on})
	if errCode(res) != koewire.RPCErrorCodeRateLimited || !strings.Contains(res.Error.Message, "per connection") {
		t.Fatalf("forward of tunnels %d of one connection: %+v, want rate_limited per connection", remote.MaxForwardsPerConn+1, res)
	}
	for opened := remote.MaxForwardsPerConn; opened < remote.MaxForwards; {
		other := a.dialKoeWire(t, koewire.CapabilityLocalhostTunnel)
		for range min(remote.MaxForwardsPerConn, remote.MaxForwards-opened) {
			openTunnelsForward(t, other, tcB)
			opened++
		}
	}
	last := a.dialKoeWire(t, koewire.CapabilityLocalhostTunnel)
	res = last.Call(koewire.MethodRemoteForward, &koewire.RemoteForwardParams{Address: tcB, Tunnels: &on})
	if errCode(res) != koewire.RPCErrorCodeRateLimited || !strings.Contains(res.Error.Message, "in all") {
		t.Fatalf("forward of tunnels %d in all: %+v, want rate_limited in all", remote.MaxForwards+1, res)
	}
}
