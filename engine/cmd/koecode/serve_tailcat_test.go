// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/tailcfg"
	tskey "tailscale.com/types/key"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/appfixture"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// remoteCall calls a remote.* method as the Mac app.
func (r *serveRun) remoteCall(t *testing.T, method string, params map[string]any) *koewire.RPCResult {
	t.Helper()
	return r.callAs(t, rpctest.Principal(rpc.RoleMacApp), method, params)
}

// remoteStatus is remote.status as the Mac app reads it.
func (r *serveRun) remoteStatus(t *testing.T) koewire.RemoteStatus {
	t.Helper()
	return rpctest.Decode[koewire.RemoteStatusResult](t, r.remoteCall(t, koewire.MethodRemoteStatus, nil)).Status
}

// waitRemote waits until remote access is in state.
func (r *serveRun) waitRemote(t *testing.T, state koewire.RemoteState, within time.Duration) koewire.RemoteStatus {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		st := r.remoteStatus(t)
		if st.State == state {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("remote access %s (%+v), want %s", st.State, st.Reason, state)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// tailcatDial is a device's side of the tunnel to tc: one Tailcat client,
// a stream per connection to the engine's port inside it.
func tailcatDial(t *testing.T, tc string) func(context.Context, string, string) (net.Conn, error) {
	t.Helper()
	cl := tailcat.NewClient(tailcat.Addr(tc))
	cl.Logf = t.Logf
	t.Cleanup(func() { cl.Close() })
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		return cl.DialTCPPort(ctx, pairlink.DefaultPort)
	}
}

// tailcatAddr is the address the test clients dial through the tunnel:
// never resolved, NetDial opens the stream.
const tailcatAddr = "tailcat.invalid:8765"

// pairOverTailcat opens a pairing window, pairs a device using only the
// link's tc, fp and t, and connects it again as a trusted device.
func (r *serveRun) pairOverTailcat(t *testing.T, name string) (*testclient.KoeWire, pairlink.Link) {
	t.Helper()
	w, err := r.engine.pairing.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	link, err := pairlink.ParseLink(w.Link)
	if err != nil {
		t.Fatal(err)
	}
	if link.Tailcat == "" || link.Tailcat != r.engine.remote.Address() {
		t.Fatalf("link without the Tailcat address: %s", w.Link)
	}
	cert, err := testclient.NewCertificate(name)
	if err != nil {
		t.Fatal(err)
	}
	opts := testclient.Options{Addr: tailcatAddr, NetDial: tailcatDial(t, link.Tailcat), Certificate: &cert, FP: link.FP}
	start := time.Now()
	if _, e := testclient.Claim(t, opts, testclient.ClaimRequest{Token: link.Token, DeviceName: name}); e != nil {
		t.Fatalf("pairing.claim through Tailcat: %+v", e)
	}
	raw, err := testclient.Dial(testutil.Context(t, 20*time.Second), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	c := testclient.ConnectKoeWire(t, raw, true)
	if c.Welcome == nil || !c.Welcome.Authenticated || c.Welcome.DeviceID == nil {
		t.Fatalf("welcome %+v, want a trusted device", c.Welcome)
	}
	t.Logf("paired over Tailcat in %v; link of %d bytes, tc of %d", time.Since(start), len(w.Link), len(link.Tailcat))
	return c, link
}

// Remote access is on with no flag nor setting, and with no device paired it opens nothing until a pairing
// begins: remote.status says off and waiting for a device, with no node.
// A pairing window starts it: remote.status says running with the address, and the pairing link carries tc next
// to h. A device that only has tc, fp and t pairs through the tunnel and
// comes back as a trusted device by its certificate; without one it is
// unauthenticated. With the device paired the tunnel outlives the window,
// and with the device revoked it waits for a device again.
func TestRemoteAccessOnByDefault(t *testing.T) {
	region := derptest.Start(t, nil)
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, func(h *serveHooks) { h.tailcatRegion = region }, []string{serveTCP, serveRemoteUnset})

	waiting := func() {
		t.Helper()
		st := r.waitRemote(t, koewire.RemoteStateOff, 20*time.Second)
		if !st.Enabled || st.Address != nil || st.Reason == nil || st.Reason.Code != texts.CodeRemoteWaitingForDevice || r.engine.remote.Node() != nil {
			t.Fatalf("remote.status %+v, want on and waiting for a device, with no node", st)
		}
	}
	waiting()

	first, err := r.engine.pairing.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	st := r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	current, ok := r.engine.pairing.Refresh(t.Context(), first.Link)
	linkNow, parseErr := pairlink.ParseLink(current.Link)
	if !ok || parseErr != nil || linkNow.Tailcat == "" || first.PIN == "" || first.PIN != current.PIN || first.Token != linkNow.Token || first.ExpiresAt != current.ExpiresAt {
		t.Fatal("cold relay did not complete the original TCP window")
	}
	if !st.Enabled || st.Address == nil || *st.Address == "" || st.Reason != nil {
		t.Fatalf("remote.status %+v", st)
	}
	if st.RelayRegion == nil || *st.RelayRegion != "test" {
		t.Fatalf("relay_region %v, want test", st.RelayRegion)
	}

	device, link := r.pairOverTailcat(t, "Android de prueba")
	if len(link.Hosts) == 0 {
		t.Fatal("link without h")
	}

	// A stranger with the address but no certificate is unauthenticated
	// (the window is open: with it closed, its key gets no tunnel).
	if _, err := r.engine.pairing.Open(context.Background()); err != nil {
		t.Fatal(err)
	}
	anon, err := testclient.Dial(testutil.Context(t, 20*time.Second), testclient.Options{Addr: tailcatAddr, NetDial: tailcatDial(t, link.Tailcat), FP: link.FP})
	if err != nil {
		t.Fatal(err)
	}
	defer anon.Close()
	// The engine answers auth_status and may close at once (no
	// certificate): only that first frame is read.
	if st, _ := testclient.ExpectKoeWire[koewire.AuthStatus](t, testclient.NewKoeWire(t, anon, true), nil); st.Authenticated {
		t.Fatalf("auth_status %+v without a certificate", st)
	}

	// The device keeps the tunnel once no window is open.
	r.engine.pairing.Close()
	if st := r.remoteStatus(t); st.State != koewire.RemoteStateRunning {
		t.Fatalf("remote access %s with a device paired and no window, want running", st.State)
	}
	if res := r.macCall(t, koewire.MethodDeviceRevoke, map[string]any{"device_id": *device.Welcome.DeviceID}); res.Error != nil {
		t.Fatalf("device.revoke: %+v", res.Error)
	}
	waiting()
}

// remote.set turns remote access off and on: a
// device may call it, also through the tunnel it closes, and gets its
// answer first; its connection then closes, links carry no tc, the setting
// outlives a restart and turning it on again brings back the same address.
func TestRemoteSetOffAndOn(t *testing.T) {
	region := derptest.Start(t, nil)
	data, cwd := t.TempDir(), t.TempDir()
	hooks := func(h *serveHooks) { h.tailcatRegion = region }
	r := startServeFlags(t, data, cwd, script.Script{}, hooks, []string{serveTCP})
	before := r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)

	// A local client hears of every change (remote.changed, no address).
	local := r.dialKoeWire(t)

	dev, _ := r.pairOverTailcat(t, "iPhone de prueba")
	if res := dev.Call(koewire.MethodRemoteStatus, nil); res.Error != nil {
		t.Fatalf("remote.status from a device: %+v", res.Error)
	}
	res := dev.Call(koewire.MethodRemoteSet, &koewire.RemoteSetParams{Enabled: new(false)})
	if res.Error != nil {
		t.Fatalf("remote.set off from a device through the tunnel: %+v", res.Error)
	}
	off := rpctest.Decode[koewire.RemoteSetResult](t, res).Status
	if off.Enabled || off.State != koewire.RemoteStateOff || off.Address != nil {
		t.Fatalf("remote.set off: %+v", off)
	}
	if _, _, err := dev.Frame(testutil.Context(t, 10*time.Second)); err == nil {
		// One frame may still be on its way; the next read must fail.
		if _, _, err := dev.Frame(testutil.Context(t, 10*time.Second)); err == nil {
			t.Fatal("the device's tunnel connection is still open")
		}
	}
	changed, _ := testclient.ExpectKoeWire[koewire.RemoteChanged](t, local, func(m *koewire.RemoteChanged) bool { return m.State == koewire.RemoteStateOff })
	if changed.Enabled {
		t.Fatalf("remote.changed %+v", changed)
	}
	w, err := r.engine.pairing.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(w.Link, "tc=") {
		t.Fatalf("link with tc while off: %s", w.Link)
	}

	// The setting outlives a restart.
	r.stopServe(t)
	r = startServeFlags(t, data, cwd, script.Script{}, hooks, []string{serveTCP})
	time.Sleep(200 * time.Millisecond)
	if st := r.remoteStatus(t); st.Enabled || st.State != koewire.RemoteStateOff {
		t.Fatalf("after a restart: %+v, want off", st)
	}
	on := rpctest.Decode[koewire.RemoteSetResult](t, r.remoteCall(t, koewire.MethodRemoteSet, map[string]any{"enabled": true})).Status
	if !on.Enabled {
		t.Fatalf("remote.set on: %+v", on)
	}
	after := r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	if *after.Address != *before.Address {
		t.Fatal("remote access came back with another address")
	}
	r.pairOverTailcat(t, "iPad de prueba")
}

// A relay that does not answer when the engine starts leaves it serving on
// the socket and TCP; remote.status says failed with a catalog Text, and
// the engine tries again on its own until the relay answers.
func TestRemoteRelayDownThenRunning(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	_, portStr, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portStr)
	region := derptest.Region(port)
	derptest.NoCaptivePortal()
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
		h.remoteRetry = 200 * time.Millisecond
	})
	st := r.waitRemote(t, koewire.RemoteStateFailed, 20*time.Second)
	if st.Reason == nil || st.Reason.Code != texts.CodeRemoteRelayUnreachable || st.Address != nil {
		t.Fatalf("remote.status %+v, want failed with remote_relay_unreachable", st)
	}
	window, err := r.engine.pairing.Open(context.Background())
	if err != nil || window.PIN == "" || window.RelayState != "failed" {
		t.Fatal("failed relay must report failure and keep local pairing available")
	}
	// The engine serves meanwhile.
	if r.engine.tcpAddr == "" {
		t.Fatal("no TCP port")
	}
	r.dialKoeWire(t)

	ln, err = net.Listen("tcp", addr)
	if err != nil {
		t.Skipf("the relay's port was taken meanwhile: %v", err)
	}
	derptest.StartOn(t, ln, nil)
	r.waitRemote(t, koewire.RemoteStateRunning, 30*time.Second)
	r.pairOverTailcat(t, "Android de prueba")
}

// With --listen none the engine is reached only through Tailcat (and its
// socket): on by default and with no device, the first pairing.open starts
// the tunnel and waits for it, its link has no h nor p, and a device pairs
// with tc.
func TestRemoteWithListenNone(t *testing.T) {
	region := derptest.Start(t, nil)
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, func(h *serveHooks) { h.tailcatRegion = region }, []string{"--listen", "none", serveRemoteUnset})
	// On by default and with no device, the tunnel waits for a pairing:
	// pairing.open starts it and waits for its address.
	if st := r.remoteStatus(t); st.State != koewire.RemoteStateOff || !st.Enabled {
		t.Fatalf("remote.status %+v before any pairing, want on and off", st)
	}
	_, link := r.pairOverTailcat(t, "Android de prueba")
	if len(link.Hosts) != 0 || link.Port != 0 {
		t.Fatalf("link with hosts %v port %d under --listen none", link.Hosts, link.Port)
	}
	// koecode pair --json prints such a link with no address (a script
	// pairs through tc, as the Android client's end-to-end test does).
	code, out, errOut := r.cli(t, "pair", "--json")
	if code != 0 {
		t.Fatalf("koecode pair --json = %d, stderr %q", code, errOut)
	}
	var got pairJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not the pair JSON: %v\n%s", err, out)
	}
	if got.Address != "" || got.Addresses == nil || len(got.Addresses) != 0 || !strings.Contains(got.Link, "tc=") {
		t.Fatalf("pair --json under --listen none: %s", out)
	}
}

// A full host list and a two-node Tailcat address still fit
// in a 120-column terminal.
func TestPairQRWithTailcatFits(t *testing.T) {
	// A real address as long as the engine makes: keys, pre-shared key and
	// a relay region with two nodes inside.
	ci := tailcat.ConnInfo{
		ServerPublic:      tailcat.NodePublic{NodePublic: tskey.NewNode().Public()},
		ServerDiscoPublic: tailcat.DiscoPublic{DiscoPublic: tskey.NewDisco().Public()},
		PresharedKey:      tailcat.NewPresharedKey(),
		Region: []*tailcfg.DERPRegion{{RegionID: 901, RegionCode: "relay", Nodes: []*tailcfg.DERPNode{
			{HostName: "relay-eu-west-1a.relays.example.org", IPv4: "203.0.113.10", IPv6: "2001:db8::10", DERPPort: 443},
			{HostName: "relay-eu-west-1b.relays.example.org", IPv4: "203.0.113.11", IPv6: "2001:db8::11", DERPPort: 443},
		}}},
	}
	tc := string(ci.Addr())
	if len(tc) < 250 {
		t.Fatalf("test address of %d bytes, want at least 250", len(tc))
	}
	found := pairlink.LinkHosts{
		Hostname: "studio-workstation.local",
		IPs: []string{
			"192.168.100.200", "10.200.100.250", "100.64.10.11",
			"fd7a:115c:a1e0:ab12:4843:cd96:6258:b240", "2001:db8:1234:abcd:9876:5432:1000:2222",
		},
	}
	hosts := pairlink.HostsForLink(found.Addresses(true, 8765, "studio.example.org"), 8765)
	if len(hosts) != 8 {
		t.Fatalf("expected a full list, got %v", hosts)
	}
	link := pairlink.Link{
		Hosts: hosts,
		Port:  8765, FP: strings.Repeat("ab", 32), Token: strings.Repeat("cd", 16), Name: "A long engine name",
		Tailcat: tc,
	}.String()
	var b strings.Builder
	pairlink.RenderQR(&b, link)
	if !strings.ContainsAny(b.String(), "▀▄█") {
		t.Fatalf("no QR for a link of %d bytes", len(link))
	}
	for line := range strings.SplitSeq(b.String(), "\n") {
		if len([]rune(line)) > 120 {
			t.Fatalf("QR wider than 120 columns for %d bytes", len(link))
		}
	}
	if _, err := pairlink.ParseLink(link); err != nil {
		t.Fatal(err)
	}
}

// The Mac app's own engine (serve --embedded on macOS) serves nothing
// through Tailcat until it holds the app's identity: remote.status says
// starting with remote_awaiting_identity and the link has no tc. After
// identity.import it runs and a device pairs with the app's certificate
// through the tunnel. An engine restarted with the identity imported serves
// Tailcat at once.
func TestRemoteEmbeddedAwaitsIdentity(t *testing.T) {
	region := derptest.Start(t, nil)
	t.Setenv(platform.EnvAppDir, "")
	t.Setenv(appimport.EnvVar, "")
	data, cwd := t.TempDir(), t.TempDir()
	addr := freeTCPAddr(t)
	wantLoopback(t, addr)
	hooks := func(h *serveHooks) { h.tailcatRegion = region }
	r := startServeFlags(t, data, cwd, script.Script{}, hooks, handoverFlags(addr))

	wantAwaiting := func(what string) {
		t.Helper()
		st := r.waitRemote(t, koewire.RemoteStateStarting, 10*time.Second)
		if !st.Enabled || st.Address != nil || st.Reason == nil || st.Reason.Code != texts.CodeRemoteAwaitingIdentity {
			t.Fatalf("%s: remote.status %s, want starting with remote_awaiting_identity", what, mustJSON(t, st))
		}
		if a := r.engine.remote.Address(); a != "" {
			t.Fatalf("%s: a Tailcat address without the app's identity", what)
		}
	}
	wantAwaiting("before identity.import")
	// It waits, it does not try.
	time.Sleep(300 * time.Millisecond)
	wantAwaiting("a moment later")

	_, macCert := appfixture.MacIdentity(t)
	rpctest.Decode[koewire.IdentityImportResult](t, r.macCall(t, koewire.MethodIdentityImport, appfixture.ImportParams(t, appfixture.TrustedDevices(t))))
	r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	if r.engine.id.EngineID() != identity.EngineIDFor(macCert) {
		t.Fatal("the engine does not serve the app's identity")
	}
	r.pairOverTailcat(t, "iPhone de prueba")

	// Restarted: Tailcat comes up without a new import.
	r.stopServe(t)
	r = startServeFlags(t, data, cwd, script.Script{}, hooks, handoverFlags(addr))
	r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
}

// A tailcat.json that cannot be read leaves remote access failed with
// remote_keys_unreadable, without trying again (new keys would be a new
// address), and the file as it was; the engine serves meanwhile, and
// remote.rotate gets it running again.
func TestRemoteBrokenKeysFile(t *testing.T) {
	region := derptest.Start(t, nil)
	data := t.TempDir()
	keys := filepath.Join(data, tailcatnet.KeyFile)
	broken := []byte(`{"node": "not a key`)
	if err := os.WriteFile(keys, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	r := startServeFlags(t, data, t.TempDir(), script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
		h.remoteRetry = 50 * time.Millisecond
	}, nil)
	st := r.waitRemote(t, koewire.RemoteStateFailed, 20*time.Second)
	if !st.Enabled || st.Address != nil || st.Reason == nil || st.Reason.Code != texts.CodeRemoteKeysUnreadable {
		t.Fatalf("remote.status %s, want failed with remote_keys_unreadable", mustJSON(t, st))
	}
	time.Sleep(500 * time.Millisecond)
	if st := r.remoteStatus(t); st.State != koewire.RemoteStateFailed {
		t.Fatalf("remote.status %s after a while, want failed still", mustJSON(t, st))
	}
	if b, err := os.ReadFile(keys); err != nil || !bytes.Equal(b, broken) {
		t.Fatalf("tailcat.json changed: %q, %v", b, err)
	}
	r.dialKoeWire(t)

	// Rotating is the way out: new keys, and the tunnel runs.
	st = rpctest.Decode[koewire.RemoteRotateResult](t, r.remoteCall(t, koewire.MethodRemoteRotate, nil)).Status
	if st.State != koewire.RemoteStateRunning || st.Address == nil {
		t.Fatalf("remote.rotate on broken keys: %s, want running", mustJSON(t, st))
	}
}
