// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tskey "tailscale.com/types/key"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/remote"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// openForward asks c (a local client) for a forward to tc.
func openForward(t *testing.T, c *testclient.KoeWire, tc string) koewire.RemoteForwardResult {
	t.Helper()
	res := c.Call(koewire.MethodRemoteForward, &koewire.RemoteForwardParams{Address: tc})
	if res.Error != nil {
		t.Fatalf("remote.forward: %+v", res.Error)
	}
	f := rpctest.Decode[koewire.RemoteForwardResult](t, res)
	if f.ForwardID == "" || f.Port <= 0 {
		t.Fatalf("remote.forward %+v", f)
	}
	return f
}

// forwardAddr is the forward's port on 127.0.0.1.
func forwardAddr(f koewire.RemoteForwardResult) string {
	return net.JoinHostPort("127.0.0.1", strconv.FormatInt(f.Port, 10))
}

// stopsListening checks that nothing listens on the forward's port once
// the engine has logged it closed (its port is closed before that line):
// one dial, refused.
func stopsListening(t *testing.T, r *serveRun, f koewire.RemoteForwardResult, what string) {
	t.Helper()
	testutil.Eventually(t, what+": the forward's closing line in the engine log", 5*time.Second, func() bool {
		log, err := os.ReadFile(r.engine.logPath)
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(log)) {
			var entry struct{ Msg, Forward string }
			if json.Unmarshal([]byte(line), &entry) == nil && entry.Msg == "remote forward closed" && entry.Forward == f.ForwardID {
				return true
			}
		}
		return false
	})
	if c, err := net.Dial("tcp", forwardAddr(f)); err == nil {
		c.Close()
		t.Fatalf("%s: the forward's port still listens", what)
	}
}

// A desktop app reaches a remote engine through its own engine's forward: engine A forwards a port of 127.0.0.1 to
// engine B's address; a TLS client there pins B and pairs with it (A does
// not end the TLS), and B keeps A's client key with the new device, so the
// forward gets in again with B's window closed. forward_node_key is A's
// client key, kept apart from its address's. A device may not forward. The
// forward closes on request and with the connection that opened it.
func TestRemoteForward(t *testing.T) {
	t.Parallel()
	region := derptest.Start(t, nil)
	a := startServeTCP(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	b := startServeTCP(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	a.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	bst := b.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	tcB := *bst.Address

	// The client key is in its own 0600 file, not the address's.
	ast := a.remoteStatus(t)
	var fk tskey.NodePublic
	if err := fk.UnmarshalText([]byte(ast.ForwardNodeKey)); err != nil || fk.IsZero() {
		t.Fatalf("forward_node_key %q: %v", ast.ForwardNodeKey, err)
	}
	if own, ok := tailcatnet.ServerKey(a.engine.dirs.State); !ok || own == fk {
		t.Fatalf("forward_node_key is the address's key (%v)", ok)
	}
	private.Check(t, filepath.Join(a.engine.dirs.State, tailcatnet.ClientKeyFile))

	// A local client gets a port on 127.0.0.1.
	local := a.dialKoeWire(t)
	fw := openForward(t, local, tcB)

	query := &koewire.RemoteForwardRouteParams{ForwardID: fw.ForwardID}
	path := func() koewire.ForwardRoute {
		res := local.Call(koewire.MethodRemoteForwardRoute, query)
		if res.Error != nil {
			t.Fatal(res.Error)
		}
		return rpctest.Decode[koewire.RemoteForwardRouteResult](t, res).Route
	}
	if got := path(); got != koewire.ForwardRouteUndetermined {
		t.Fatalf("before dial: %s", got)
	}
	// Pairing with B through it, B pinned by the link's fp.
	w, err := b.engine.pairing.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	link, err := pairlink.ParseLink(w.Link)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := testclient.NewCertificate("Linux de prueba")
	if err != nil {
		t.Fatal(err)
	}
	opts := testclient.Options{Addr: forwardAddr(fw), Certificate: &cert, FP: link.FP}
	if _, e := testclient.Claim(t, opts, testclient.ClaimRequest{Token: link.Token, DeviceName: "Linux de prueba"}); e != nil {
		t.Fatalf("pairing.claim through the forward: %+v", e)
	}

	// B keeps A's client key with the device, and the forward gets
	// in with the window closed.
	var bound bool
	for _, d := range b.engine.devices.List() {
		if d.Name == "Linux de prueba" {
			bound = d.NodeKey == ast.ForwardNodeKey
		}
	}
	if !bound {
		t.Fatalf("B did not bind A's client key %s to the device: %+v", ast.ForwardNodeKey, b.engine.devices.List())
	}
	b.engine.pairing.Close()
	raw, err := testclient.Dial(testutil.Context(t, 20*time.Second), opts)
	if err != nil {
		t.Fatalf("device through the forward with B's window closed: %v", err)
	}
	t.Cleanup(func() { raw.Close() })
	dev := testclient.ConnectKoeWire(t, raw, true)
	if dev.Welcome == nil || !dev.Welcome.Authenticated || dev.Welcome.DeviceID == nil {
		t.Fatalf("welcome through the forward %+v, want a trusted device", dev.Welcome)
	}
	if res := dev.Call(koewire.MethodRemoteStatus, &koewire.RemoteStatusParams{}); res.Error != nil {
		t.Fatalf("remote.status as B's device through the forward: %+v", res.Error)
	}

	if got := path(); got != koewire.ForwardRouteDirect && got != koewire.ForwardRouteRelay {
		t.Fatalf("live path: %s", got)
	}
	// A device (over TCP) may not forward.
	phone := a.dialDeviceKoeWire(t, "iPhone de prueba")
	if res := phone.Call(koewire.MethodRemoteForwardRoute, query); errCode(res) != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("route via phone: %+v", res)
	}
	if res := phone.Call(koewire.MethodRemoteForward, &koewire.RemoteForwardParams{Address: tcB}); errCode(res) != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("remote.forward as a device: %+v, want unauthorized", res)
	}

	// Another connection does not close a forward it did not open.
	other := a.dialKoeWire(t)
	if res := other.Call(koewire.MethodRemoteForwardRoute, query); errCode(res) != koewire.RPCErrorCodeNotFound {
		t.Fatalf("route via other: %+v", res)
	}
	if res := other.Call(koewire.MethodRemoteForwardClose, &koewire.RemoteForwardCloseParams{ForwardID: fw.ForwardID}); errCode(res) != koewire.RPCErrorCodeNotFound {
		t.Fatalf("remote.forward_close from another connection: %+v, want not_found", res)
	}

	// forward_close stops the port and its connections.
	if res := local.Call(koewire.MethodRemoteForwardClose, &koewire.RemoteForwardCloseParams{ForwardID: fw.ForwardID}); res.Error != nil {
		t.Fatalf("remote.forward_close: %+v", res.Error)
	}
	stopsListening(t, a, fw, "forward_close")
	if res := local.Call(koewire.MethodRemoteForwardRoute, query); errCode(res) != koewire.RPCErrorCodeNotFound {
		t.Fatalf("route via local: %+v", res)
	}
	cut(t, dev, "forward_close")
	if res := local.Call(koewire.MethodRemoteForwardClose, &koewire.RemoteForwardCloseParams{ForwardID: fw.ForwardID}); errCode(res) != koewire.RPCErrorCodeNotFound {
		t.Fatalf("remote.forward_close again: %+v, want not_found", res)
	}

	// Closing the connection that opened it closes it too; two
	// forwards to one address share the client.
	fw2 := openForward(t, other, tcB)
	fw3 := openForward(t, other, tcB)
	raw2, err := testclient.Dial(testutil.Context(t, 20*time.Second), testclient.Options{Addr: forwardAddr(fw3), Certificate: &cert, FP: link.FP})
	if err != nil {
		t.Fatalf("device through a second forward: %v", err)
	}
	t.Cleanup(func() { raw2.Close() })
	dev2 := testclient.ConnectKoeWire(t, raw2, true)
	if dev2.Welcome == nil || !dev2.Welcome.Authenticated {
		t.Fatalf("welcome through the second forward %+v", dev2.Welcome)
	}
	other.Client.Close()
	stopsListening(t, a, fw2, "requester gone")
	stopsListening(t, a, fw3, "requester gone")
	cut(t, dev2, "requester gone")
}

// A forward to the engine's own address or to something that is not a
// Tailcat address is invalid_params; one to an address that leads nowhere
// opens, and its connections close with a line in the log while the
// engine keeps answering.
func TestRemoteForwardRefused(t *testing.T) {
	region := derptest.Start(t, nil)
	a := startServeHooks(t, script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
		h.forwardDial = 2 * time.Second
	})
	b := startServeHooks(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	ast := a.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	tcB := *b.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address

	local := a.dialKoeWire(t)
	for name, tc := range map[string]string{
		"own":       *ast.Address,
		"empty":     "",
		"garbage":   "not-a-tailcat-address",
		"truncated": tcB[:len(tcB)/2],
		"too long":  strings.Repeat("A", tailcatnet.MaxAddressLen+1),
	} {
		if res := local.Call(koewire.MethodRemoteForward, &koewire.RemoteForwardParams{Address: tc}); errCode(res) != koewire.RPCErrorCodeInvalidParams {
			t.Errorf("remote.forward to %s: %+v, want invalid_params", name, res)
		}
	}
	// With A's remote access off its address is still its own.
	a.remoteCall(t, koewire.MethodRemoteSet, map[string]any{"enabled": false})
	if res := local.Call(koewire.MethodRemoteForward, &koewire.RemoteForwardParams{Address: *ast.Address}); errCode(res) != koewire.RPCErrorCodeInvalidParams {
		t.Errorf("remote.forward to its own address while off: %+v, want invalid_params", res)
	}

	// B goes off: its address leads nowhere.
	b.remoteCall(t, koewire.MethodRemoteSet, map[string]any{"enabled": false})
	b.waitRemote(t, koewire.RemoteStateOff, 5*time.Second)
	time.Sleep(time.Second)
	fw := openForward(t, local, tcB)
	c, err := net.DialTimeout("tcp", forwardAddr(fw), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	start := time.Now()
	c.SetReadDeadline(time.Now().Add(15 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("bytes from an address that leads nowhere")
	} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatal("the local connection to an unreachable remote is still open")
	}
	t.Logf("unreachable remote closed the local connection in %v", time.Since(start))
	if st := a.remoteStatus(t); st.Enabled {
		t.Fatalf("remote.status %+v", st)
	}
	logPath := filepath.Join(a.data, LogsDir, EngineLogName)
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, _ := os.ReadFile(logPath)
		if strings.Contains(string(b), "the remote engine does not answer") {
			if strings.Contains(string(b), tcB) {
				t.Fatal("the log carries the remote address")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no log line for the unreachable remote:\n%s", b)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// The forwards are capped: one local connection holds at most
// MaxForwardsPerConn and all of them MaxForwards, and the next gets
// rate_limited with no port opened until one closes; one forward's port
// carries at most MaxForwardConns connections at once, and those over the
// cap are closed at once while the others stay. A place is taken until the
// carry ends (the remote answers or ForwardDialTimeout), not when the
// local side hangs up.
func TestRemoteForwardCaps(t *testing.T) {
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

	first := a.dialKoeWire(t)
	var mine []koewire.RemoteForwardResult
	for range remote.MaxForwardsPerConn {
		mine = append(mine, openForward(t, first, tcB))
	}
	res := first.Call(koewire.MethodRemoteForward, &koewire.RemoteForwardParams{Address: tcB})
	if errCode(res) != koewire.RPCErrorCodeRateLimited || !strings.Contains(res.Error.Message, "per connection") {
		t.Fatalf("forward %d of one connection: %+v, want rate_limited per connection", remote.MaxForwardsPerConn+1, res)
	}
	for opened := remote.MaxForwardsPerConn; opened < remote.MaxForwards; {
		other := a.dialKoeWire(t)
		for range min(remote.MaxForwardsPerConn, remote.MaxForwards-opened) {
			openForward(t, other, tcB)
			opened++
		}
	}
	last := a.dialKoeWire(t)
	res = last.Call(koewire.MethodRemoteForward, &koewire.RemoteForwardParams{Address: tcB})
	if errCode(res) != koewire.RPCErrorCodeRateLimited || !strings.Contains(res.Error.Message, "in all") {
		t.Fatalf("forward %d in all: %+v, want rate_limited in all", remote.MaxForwards+1, res)
	}
	if res := first.Call(koewire.MethodRemoteForwardClose, &koewire.RemoteForwardCloseParams{ForwardID: mine[0].ForwardID}); res.Error != nil {
		t.Fatalf("remote.forward_close: %+v", res.Error)
	}
	openForward(t, last, tcB)

	// Connections to one port: the first MaxForwardConns stay open (they
	// wait for the remote), the next ones are closed at once.
	fillForward(t, "forward", mine[1], remote.MaxForwardConns, remote.MaxForwardConns/2)
	if res := first.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Fatalf("engine.ping after the caps: %+v", res.Error)
	}
}

// certIdentity is a client's identity for remote.forward: the SHA-256 of
// its certificate in lower-case hex.
func certIdentity(cert tls.Certificate) string {
	sum := sha256.Sum256(cert.Certificate[0])
	return hex.EncodeToString(sum[:])
}

// Two local clients of one machine pair with the same remote engine
// through forwards, each with its own key: the
// first identity adopts the legacy key, the second gets a new one, B binds
// each device to its own key, and both get in with B's window closed.
// Removing one device on B leaves the other able to reconnect.
// remote.forward_key is local only and checks the identity.
func TestRemoteForwardIdentities(t *testing.T) {
	region := derptest.Start(t, nil)
	a := startServeTCP(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	b := startServeTCP(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	a.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	tcB := *b.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address
	legacy := a.remoteStatus(t).ForwardNodeKey
	local := a.dialKoeWire(t)

	forwardKey := func(id string) (string, koewire.RPCErrorCode) {
		res := local.Call(koewire.MethodRemoteForwardKey, &koewire.RemoteForwardKeyParams{Identity: id})
		if res.Error != nil {
			return "", res.Error.Code
		}
		return rpctest.Decode[koewire.RemoteForwardKeyResult](t, res).NodeKey, ""
	}
	if _, code := forwardKey(strings.Repeat("A", 64)); code != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("an upper-case identity: %s, want invalid_params", code)
	}
	phone := a.dialDeviceKoeWire(t, "iPhone de prueba")
	if res := phone.Call(koewire.MethodRemoteForwardKey, &koewire.RemoteForwardKeyParams{Identity: strings.Repeat("a", 64)}); errCode(res) != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("remote.forward_key as a device: %+v, want unauthorized", res)
	}

	type client struct {
		name, id, key string
		cert          tls.Certificate
		fw            koewire.RemoteForwardResult
		deviceID      string
	}
	var clients []*client
	var fp string
	for _, name := range []string{"Mac de prueba", "Linux de prueba"} {
		cert, err := testclient.NewCertificate(name)
		if err != nil {
			t.Fatal(err)
		}
		c := &client{name: name, id: certIdentity(cert), cert: cert}
		k, code := forwardKey(c.id)
		if code != "" {
			t.Fatalf("remote.forward_key of %s: %s", name, code)
		}
		c.key = k
		res := local.Call(koewire.MethodRemoteForward, &koewire.RemoteForwardParams{Address: tcB, Identity: &c.id})
		if res.Error != nil {
			t.Fatalf("remote.forward of %s: %+v", name, res.Error)
		}
		c.fw = rpctest.Decode[koewire.RemoteForwardResult](t, res)
		w, err := b.engine.pairing.Open(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		link, err := pairlink.ParseLink(w.Link)
		if err != nil {
			t.Fatal(err)
		}
		fp = link.FP
		opts := testclient.Options{Addr: forwardAddr(c.fw), Certificate: &c.cert, FP: link.FP}
		if _, e := testclient.Claim(t, opts, testclient.ClaimRequest{Token: link.Token, DeviceName: name}); e != nil {
			t.Fatalf("pairing.claim of %s through its forward: %+v", name, e)
		}
		b.engine.pairing.Close()
		clients = append(clients, c)
	}
	if clients[0].key != legacy || clients[1].key == legacy || clients[1].key == "" {
		t.Fatalf("keys %s and %s, legacy %s: the first identity adopts the legacy key, the second gets its own", clients[0].key, clients[1].key, legacy)
	}
	for _, d := range b.engine.devices.List() {
		for _, c := range clients {
			if d.Name == c.name {
				if d.NodeKey != c.key {
					t.Fatalf("B bound %s to %s, want %s", c.name, d.NodeKey, c.key)
				}
				c.deviceID = d.ID
			}
		}
	}
	reach := func(c *client, what string) {
		t.Helper()
		raw, err := testclient.Dial(testutil.Context(t, 20*time.Second), testclient.Options{Addr: forwardAddr(c.fw), Certificate: &c.cert, FP: fp})
		if err != nil {
			t.Fatalf("%s through its forward (%s): %v", c.name, what, err)
		}
		t.Cleanup(func() { raw.Close() })
		dev := testclient.ConnectKoeWire(t, raw, true)
		if dev.Welcome == nil || !dev.Welcome.Authenticated {
			t.Fatalf("%s's welcome (%s): %+v", c.name, what, dev.Welcome)
		}
	}
	for _, c := range clients {
		reach(c, "both paired")
	}
	if _, _, err := b.engine.devices.Remove(clients[0].deviceID); err != nil {
		t.Fatal(err)
	}
	reach(clients[1], "the other removed")
}
