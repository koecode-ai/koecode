// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tailscale.com/tailcfg"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/remote"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Limit trust in the shared httptest and derptest certificate to this process.
func withRelayRoots(t *testing.T, run func(*testing.T)) {
	t.Helper()
	const child = "KOECODE_SERVE_RELAY_ROOTS"
	if os.Getenv(child) == "" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), child+"=1", "GODEBUG=x509usefallbackroots=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	srv.Close()
	x509.SetFallbackRoots(roots)
	run(t)
}

func TestRelayConnections(t *testing.T) {
	t.Parallel()
	withRelayRoots(t, func(t *testing.T) {
		t.Run("Handover", testRelayHandover)
		t.Run("UpgradeConnections", testUpgradeConnections)
	})
}

type testRelay struct {
	origin, url       string
	defaultMap        tailcatnet.RelayMap
	contacts, fetches atomic.Int32
	down              atomic.Bool
}

// Count even a bare TCP probe that never sends an HTTP request.
type relayListener struct {
	net.Listener
	contacts *atomic.Int32
}

func (l relayListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		l.contacts.Add(1)
	}
	return c, err
}

func newTestRelay(t *testing.T) *testRelay {
	r := new(testRelay)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	region := derptest.StartOn(t, relayListener{ln, &r.contacts}, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {

			if r.down.Load() {
				w.WriteHeader(503)
				return
			}
			next.ServeHTTP(w, req)
		})
	})
	node := region.Nodes[0]
	node.InsecureForTests = false
	r.origin = fmt.Sprintf("https://127.0.0.1:%d", node.DERPPort)
	encode := func(unsafe bool) []byte {
		n := *node
		n.InsecureForTests = unsafe
		reg := *region
		reg.Nodes = []*tailcfg.DERPNode{&n}
		b, err := json.Marshal(tailcfg.DERPMap{Regions: map[tailcfg.DERPRegionID]*tailcfg.DERPRegion{reg.RegionID: &reg}})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	valid, unsafe := encode(false), encode(true)
	m := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.fetches.Add(1)
		if req.URL.Path == "/private-map" && req.URL.Query().Get("token") != "secret" {
			http.NotFound(w, req)
			return
		}
		b := valid
		if req.URL.Path == "/unsafe" {
			b = unsafe
		}
		w.Write(b)
		if req.URL.Path == "/huge" {
			fmt.Fprint(w, strings.Repeat(" ", (1<<20)+1-len(b)))
		}
	}))
	t.Cleanup(m.Close)
	r.url = m.URL
	r.defaultMap = tailcatnet.RelayMap{URL: m.URL, BuiltIn: valid}
	return r
}

func (r *testRelay) counts() [2]int32 { return [2]int32{r.fetches.Load(), r.contacts.Load()} }

func relayPatch(url string) map[string]any {
	return map[string]any{"relay": map[string]any{"kind": "own", "url": url}}
}

func relayLink(t *testing.T, r *serveRun) pairlink.Link {
	t.Helper()
	w, err := r.engine.pairing.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	link, err := pairlink.ParseLink(w.Link)
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func testRelayHandover(t *testing.T) {
	a, b, defaultRelay := newTestRelay(t), newTestRelay(t), newTestRelay(t)
	data, cwd := t.TempDir(), t.TempDir()
	held := new(heldTunnels)
	start := func() *serveRun {
		return startServeWithMap(t, data, cwd, script.Script{}, func(h *serveHooks) { h.tunnelListener = held.hook }, []string{serveRemoteUnset, serveTCP}, defaultRelay.defaultMap)
	}
	r := start()
	local := r.dialKoeWire(t)
	set := func(params map[string]any) koewire.RemoteStatus {
		t.Helper()
		return rpctest.Decode[koewire.RemoteSetResult](t, r.remoteCall(t, koewire.MethodRemoteSet, params)).Status
	}
	st := set(relayPatch(a.origin))
	if !st.Enabled || st.State != koewire.RemoteStateOff || st.Reason.Code != texts.CodeRemoteWaitingForDevice {
		t.Fatal("relay alone started a node")
	}
	testclient.ExpectKoeWire[koewire.RemoteChanged](t, local, func(c *koewire.RemoteChanged) bool {
		return c.Relay != nil && c.Relay.Kind == koewire.RelayKindOwn && *c.Relay.URL == a.origin
	})
	// With TCP listening the first window can open before Tailcat is ready.
	relayLink(t, r)
	r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	link := relayLink(t, r)
	k := newTunnelKey()
	cert, err := testclient.NewCertificate("phone")
	if err != nil {
		t.Fatal(err)
	}
	if _, e := testclient.Claim(t, r.tunnelOpts(t, k, link.Tailcat, &cert), testclient.ClaimRequest{Token: link.Token, DeviceName: "phone"}); e != nil {
		t.Fatal(e)
	}
	dev := r.deviceOverTunnel(t, k, link.Tailcat, &cert)
	id := *dev.Welcome.DeviceID
	before := link.Tailcat
	for _, url := range []string{b.url + "/map", a.origin, b.url + "/map"} {
		old := held.current(t)
		defer old.Release()
		holdWriter(t, old, func() {
			dev.SendKoeWire(&koewire.RPC{ID: "move", Method: koewire.MethodRemoteSet, Params: relayPatch(url)})
		})
		// Wait for a separate observer to see the committed setting, even if
		// the device's first blocked write was an event.
		testclient.ExpectKoeWire[koewire.RemoteChanged](t, local, func(c *koewire.RemoteChanged) bool {
			return c.Relay != nil && c.Relay.URL != nil && *c.Relay.URL == url
		})
		stillUp(t, old, "relay change")
		old.Release()
		res, _ := testclient.ExpectKoeWire[koewire.RPCResult](t, dev, func(m *koewire.RPCResult) bool { return m.ID == "move" })
		next := rpctest.Decode[koewire.RemoteSetResult](t, res).Status
		if next.Address == nil || *next.Address == before {
			t.Fatal("missing replacement address")
		}
		wantGoingAway(t, "relay change", dev.Client)
		gone(t, old, "relay change")
		st = r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
		before = *next.Address
		if *st.Address != before || *st.Relay.URL != url || (url == a.origin && before != link.Tailcat) {
			t.Fatal("running address or source differs")
		}
		dev = r.deviceOverTunnel(t, k, before, &cert)
		if *dev.Welcome.DeviceID != id {
			t.Fatal("device changed")
		}
	}
	checkRejectedRelays(t, r, dev, b.url)
	// Pair a second device entirely over the map's relay.
	t.Run("MapPairing", func(t *testing.T) { r.pairOverTailcat(t, "tablet") })
	old := held.current(t)
	set(map[string]any{"relay": map[string]any{"kind": "none"}})
	gone(t, old, "none")
	k.live.Load().Close()
	countsA, countsB := a.counts(), b.counts()
	for i := range 2 {
		if i == 1 {
			r.stopServe(t)
			r = start()
		}
		st = r.remoteStatus(t)
		if !st.Enabled || st.Relay.Kind != koewire.RelayKindNone || st.State != koewire.RemoteStateOff || st.Reason.Code != texts.CodeRemoteNoRelay || st.Address != nil {
			t.Fatal("expected no relay")
		}
		if relayLink(t, r).Tailcat != "" {
			t.Fatal("tc with none")
		}
		r.engine.pairing.Close()
		raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), testclient.Options{Addr: r.engine.tcpAddr, Certificate: &cert, FP: link.FP})
		if err != nil {
			t.Fatal(err)
		}
		direct := testclient.ConnectKoeWire(t, raw, true)
		if *direct.Welcome.DeviceID != id || direct.Call(koewire.MethodEnginePing, nil).Error != nil {
			t.Fatal("direct session failed with none")
		}
		raw.Close()
	}
	if countsA[1] == 0 || countsB[0] == 0 || countsB[1] == 0 {
		t.Fatal("missing own relay contacts")
	}
	if a.counts() != countsA || b.counts() != countsB || defaultRelay.counts() != [2]int32{} {
		t.Fatal("unexpected relay contacts")
	}
	set(map[string]any{"relay": map[string]any{"kind": "koecode"}})
	if st = r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second); st.Relay.Kind != koewire.RelayKindKoecode || defaultRelay.fetches.Load() == 0 {
		t.Fatal("default map not selected")
	}
	set(relayPatch(a.origin))
	if *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address != link.Tailcat {
		t.Fatal("original address lost")
	}
}

func checkRejectedRelays(t *testing.T, r *serveRun, dev *testclient.KoeWire, base string) {
	closed := httptest.NewTLSServer(http.NotFoundHandler())
	closed.Close()
	path := filepath.Join(r.engine.dirs.Config, remote.SettingsFile)
	keyPath := filepath.Join(r.engine.dirs.State, tailcatnet.KeyFile)
	settings, keys := string(mustReadFile(t, path)), string(mustReadFile(t, keyPath))
	node := r.engine.remote.Node()
	for name, url := range map[string]string{
		"http":        "http://127.0.0.1",
		"file":        "file:///tmp",
		"bad port":    "https://127.0.0.1:bad",
		"credentials": "https://bad-user:private-pass@" + strings.TrimPrefix(base, "https://"),
		"long":        base + "/" + strings.Repeat("x", 2048-len(base)),
		"unsafe":      base + "/unsafe",
		"huge":        base + "/huge",
		"closed":      closed.URL + "/map?key=private-query",
	} {
		patch := relayPatch(url)
		patch["enabled"] = false
		res := dev.Call(koewire.MethodRemoteSet, patch)
		if name == "closed" {
			if errCode(res) != koewire.RPCErrorCodeUnavailable || res.Error.Detail == nil {
				t.Fatalf("%s: missing reason: %+v", name, res.Error)
			}
		} else if errCode(res) != koewire.RPCErrorCodeInvalidParams {
			t.Fatalf("%s: %+v", name, res.Error)
		}
		if st := r.remoteStatus(t); !st.Enabled || st.State != koewire.RemoteStateRunning || r.engine.remote.Node() != node || settings != string(mustReadFile(t, path)) || keys != string(mustReadFile(t, keyPath)) {
			t.Fatalf("%s changed the running service", name)
		}
	}
	log := string(mustReadFile(t, r.engine.logPath))
	for _, secret := range []string{"bad-user", "private-pass", "private-query"} {
		if strings.Contains(log, secret) {
			t.Error("rejected URL leaked to engine.log")
		}
	}
}

func testUpgradeConnections(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	own, fallback := newTestRelay(t), newTestRelay(t)
	start := func(flags ...string) *serveRun {
		return startServeWithMap(t, data, cwd, script.Script{}, nil, append([]string{serveRemoteUnset, serveLocalNetworkUnset, serveTCP}, flags...), fallback.defaultMap)
	}
	r := start()
	st := r.remoteStatus(t)
	if !st.Enabled || st.State != koewire.RemoteStateOff || st.Relay.Kind != koewire.RelayKindKoecode || *st.RelayFixed || st.Reason.Code != texts.CodeRemoteWaitingForDevice {
		t.Fatal("unexpected empty configuration")
	}
	local := r.dialKoeWire(t)
	if localNetwork(t, local).Enabled {
		t.Fatal("direct enabled by default")
	}
	path := filepath.Join(r.engine.dirs.Config, remote.SettingsFile)
	r.stopServe(t)

	// A root URL in the old file is always a map. Populate the stores
	// with a real device, certificate, admitted node key and tunnel keys.
	legacy := fmt.Sprintf(`{"derp_map_url":%q}`, own.url)
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	turnOnLocalNetwork(t, data)
	r = start()
	link := relayLink(t, r)
	cert, err := testclient.NewCertificate("phone")
	if err != nil {
		t.Fatal(err)
	}
	opts := testclient.Options{Addr: r.engine.tcpAddr, Certificate: &cert, FP: link.FP}
	if _, e := testclient.Claim(t, opts, testclient.ClaimRequest{Token: link.Token, DeviceName: "phone"}); e != nil {
		t.Fatal(e)
	}
	raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), opts)
	if err != nil {
		t.Fatal(err)
	}
	tcp := testclient.ConnectKoeWire(t, raw, true)
	k := newTunnelKey()
	r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	res := tcp.Call(koewire.MethodRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k.public()})
	registered := rpctest.Decode[koewire.RemoteTailcatResult](t, res)
	if registered.Address == nil {
		t.Fatal("no address after registering device key")
	}
	addr := *registered.Address
	raw.Close()
	r.stopServe(t)
	if string(mustReadFile(t, path)) != legacy {
		t.Fatal("legacy settings rewritten at startup")
	}
	r = start()
	check := func() {
		t.Helper()
		st := r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
		if *st.Address != addr || st.Relay.Kind != koewire.RelayKindOwn || *st.Relay.URL != own.url || *st.RelayFixed {
			t.Fatal("lost address or legacy map")
		}
		dev := r.deviceOverTunnel(t, k, addr, &cert)
		if *dev.Welcome.DeviceID != *tcp.Welcome.DeviceID {
			t.Fatal("lost trusted device")
		}
	}
	check()
	for _, enabled := range []bool{false, true} {
		st = rpctest.Decode[koewire.RemoteSetResult](t, r.remoteCall(t, koewire.MethodRemoteSet, map[string]any{"enabled": enabled})).Status
		if st.Enabled != enabled || *st.Relay.URL != own.url {
			t.Fatal("boolean patch changed relay")
		}
	}
	check()
	r.stopServe(t)
	saved := string(mustReadFile(t, path))
	r = start("--tailcat-derp", strings.TrimPrefix(own.origin, "https://"))
	st = r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second)
	if !*st.RelayFixed || *st.Relay.URL != own.origin || errCode(r.remoteCall(t, koewire.MethodRemoteSet, relayPatch(own.url))) != koewire.RPCErrorCodeConflict || string(mustReadFile(t, path)) != saved {
		t.Fatal("fixed relay override")
	}
	r.stopServe(t)
	own.down.Store(true)
	r = start()
	st = r.waitRemote(t, koewire.RemoteStateFailed, 20*time.Second)
	if st.Reason == nil || st.Reason.Code != texts.CodeRemoteRelayUnreachable || st.Address != nil {
		t.Fatal("missing failure reason")
	}
	own.down.Store(false)
	check()
	if fallback.counts() != [2]int32{} {
		t.Fatal("contacted default map or relay")
	}
}
