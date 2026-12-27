// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/tailcfg"
	tskey "tailscale.com/types/key"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/transport"
	"koecode.ai/engine/internal/wire/koewire"
)

// tunnelWatch counts what the tunnel's listener accepts, before the
// engine's caps and TLS (serveHooks.tunnelListener), by node key.
type tunnelWatch struct {
	mu       sync.Mutex
	accepted map[string]int
	open     map[string]int
	// maxOpen is the most connections open at once; maxStrangers the most
	// open at once of keys that are not in devices.
	maxOpen, maxStrangers int
	devices               map[string]bool
}

func newTunnelWatch(devices ...string) *tunnelWatch {
	w := &tunnelWatch{accepted: map[string]int{}, open: map[string]int{}, devices: map[string]bool{}}
	for _, k := range devices {
		w.devices[k] = true
	}
	return w
}

// hook is serveHooks.tunnelListener.
func (w *tunnelWatch) hook(l net.Listener, keyOf func(net.Addr) string) net.Listener {
	return &watchListener{Listener: l, w: w, keyOf: keyOf}
}

// strangers counts the keys outside devices in m; w.mu is held.
func (w *tunnelWatch) strangersLocked(m map[string]int) (n int) {
	for k, v := range m {
		if !w.devices[k] {
			n += v
		}
	}
	return n
}

// acceptedStrangers is how many connections of keys that are no device's
// the listener accepted.
func (w *tunnelWatch) acceptedStrangers() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.strangersLocked(w.accepted)
}

func (w *tunnelWatch) maxima() (open, strangers int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.maxOpen, w.maxStrangers
}

type watchListener struct {
	net.Listener
	w     *tunnelWatch
	keyOf func(net.Addr) string
}

func (l *watchListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	key := l.keyOf(c.RemoteAddr())
	w := l.w
	w.mu.Lock()
	w.accepted[key]++
	w.open[key]++
	all := 0
	for _, v := range w.open {
		all += v
	}
	w.maxOpen = max(w.maxOpen, all)
	w.maxStrangers = max(w.maxStrangers, w.strangersLocked(w.open))
	w.mu.Unlock()
	return &watchConn{Conn: c, done: func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.open[key]--; w.open[key] <= 0 {
			delete(w.open, key)
		}
	}}, nil
}

type watchConn struct {
	net.Conn
	once sync.Once
	done func()
}

func (c *watchConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.done)
	return err
}

// spyRelay is a DERP relay that keeps every byte it relays after its own
// TLS: what a malicious relay operator could read.
type spyRelay struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *spyRelay) bytes() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bytes.Clone(s.buf.Bytes())
}

// spyConn records what its relay reads (through r, the HTTP server's
// buffer, so nothing read ahead is lost) and writes.
type spyConn struct {
	net.Conn
	r *bufio.Reader
	s *spyRelay
}

func (c *spyConn) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.s.mu.Lock()
	c.s.buf.Write(b[:n])
	c.s.mu.Unlock()
	return n, err
}

func (c *spyConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.s.mu.Lock()
	c.s.buf.Write(b[:n])
	c.s.mu.Unlock()
	return n, err
}

// spyWriter hands the DERP handler a spyConn when it hijacks.
type spyWriter struct {
	http.ResponseWriter
	s *spyRelay
}

func (w spyWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c, brw, err := w.ResponseWriter.(http.Hijacker).Hijack()
	if err != nil {
		return nil, nil, err
	}
	sc := &spyConn{Conn: c, r: brw.Reader, s: w.s}
	return sc, bufio.NewReadWriter(bufio.NewReader(sc), bufio.NewWriter(sc)), nil
}

// spyDERP runs a DERP relay in the test that records everything it relays
// after its TLS (spyRelay) and returns its region.
func spyDERP(t *testing.T) (*tailcfg.DERPRegion, *spyRelay) {
	t.Helper()
	spy := &spyRelay{}
	region := derptest.Start(t, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(spyWriter{ResponseWriter: w, s: spy}, r)
		})
	})
	return region, spy
}

// Stolen address: with the window closed, new keys get no tunnel and
// the tunnel's listener accepts nothing of theirs, also while the engine
// has devices with keys; with the window open a stranger gets no device
// without the token, and the PIN is refused through the tunnel (it is for
// the LAN only).
func TestRemoteStolenAddress(t *testing.T) {
	t.Parallel()
	region := derptest.Start(t, nil)
	watch := newTunnelWatch()
	r := startServeHooks(t, script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
		h.tunnelListener = watch.hook
	})
	tc := *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address

	cert, err := testclient.NewCertificate("Owner phone")
	if err != nil {
		t.Fatal(err)
	}
	owner := newTunnelKey()
	if _, err := r.engine.devices.AddWithNodeKey("Owner phone", cert.Certificate[0], "ios", owner.public()); err != nil {
		t.Fatal(err)
	}
	watch.devices[owner.public()] = true
	for i := range 3 {
		r.noTunnel(t, newTunnelKey(), tc, fmt.Sprintf("stolen address, new key %d, window closed", i))
	}
	if n := watch.acceptedStrangers(); n != 0 {
		t.Fatalf("the tunnel's listener accepted %d connections of new keys with the window closed", n)
	}
	r.deviceOverTunnel(t, owner, tc, &cert)

	// Window open: the attacker is an unauthenticated client, and pairs
	// nothing without the token.
	w, err := r.engine.pairing.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	link, err := pairlink.ParseLink(w.Link)
	if err != nil {
		t.Fatal(err)
	}
	attacker := newTunnelKey()
	attackerCert, err := testclient.NewCertificate("attacker")
	if err != nil {
		t.Fatal(err)
	}
	// One Tailcat client for the attacker's key: two at once with the same
	// key would take each other's place at the relay.
	opts := r.tunnelOpts(t, attacker, tc, &attackerCert)
	for _, token := range []string{"", strings.Repeat("00", len(link.Token)/2), "not-a-token"} {
		if _, e := testclient.Claim(t, opts, testclient.ClaimRequest{Token: token, DeviceName: "attacker"}); e == nil {
			t.Fatalf("pairing.claim through the tunnel with token %q paired", token)
		}
	}
	raw, err := testclient.Dial(testutil.Context(t, 20*time.Second), opts)
	if err != nil {
		t.Fatalf("the attacker through the tunnel with the window open: %v", err)
	}
	defer raw.Close()
	s := testclient.ConnectKoeWire(t, raw, true)
	if s.Welcome == nil || s.Welcome.Authenticated {
		t.Fatalf("the attacker's welcome %+v, want unauthenticated", s.Welcome)
	}
	pins := map[string]any{
		koewire.MethodPairingPinExchange: &koewire.PairingPinExchangeParams{Sid: make([]byte, 16), Share: make([]byte, 32), DeviceName: "attacker"},
		koewire.MethodPairingPinConfirm:  &koewire.PairingPinConfirmParams{Confirmation: make([]byte, 32)},
	}
	for m, params := range pins {
		if res := s.Call(m, params); errCode(res) != koewire.RPCErrorCodeUnauthorized {
			t.Fatalf("%s through the tunnel: %+v, want unauthorized", m, res.Error)
		}
	}
	if _, dev := r.engine.devices.Lookup(attackerCert.Certificate[0]); dev {
		t.Fatal("the attacker's certificate is trusted")
	}
	if n := len(r.engine.devices.List()); n != 1 {
		t.Fatalf("%d devices, want only the owner's", n)
	}
	if keys := r.engine.devices.NodeKeys(); len(keys) != 1 || keys[attacker.public()] != "" {
		t.Fatalf("node keys %v, want only the owner's", keys)
	}
}

// Malicious relay: a relay that records everything it relays sees,
// while a device pairs and talks KoeWire through it, neither the token, the
// device's certificate, the engine's, nor any KoeWire text (it does see the
// client's public node key: that is the metadata relays see). A tc that
// leads to another engine fails on the link's pinned fp before the token
// goes out.
func TestRemoteMaliciousRelay(t *testing.T) {
	t.Parallel()
	region, spy := spyDERP(t)
	r := startServeHooks(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	tc := *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address
	local := r.dialKoeWire(t)

	w, err := r.engine.pairing.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	link, err := pairlink.ParseLink(w.Link)
	if err != nil {
		t.Fatal(err)
	}
	const name = "Zeta spy-test phone"
	cert, err := testclient.NewCertificate(name)
	if err != nil {
		t.Fatal(err)
	}
	k := newTunnelKey()

	// The device's UDP is off: everything it sends goes through the relay
	// (relayDevice, in a process of its own). It pairs with the link's
	// token, connects again as the device and talks KoeWire.
	calls := []string{koewire.MethodEngineInfo, koewire.MethodEnginePing, koewire.MethodRemoteStatus}
	res, end := relayDevice(t, relayDeviceJob{TC: tc, FP: link.FP, Token: link.Token, Name: name, Calls: calls}, cert, k)
	if !res.Authenticated {
		t.Fatal("the device's welcome through the spy relay is not authenticated")
	}
	for _, m := range calls {
		if res.Codes[m] != "" {
			t.Fatalf("%s through the spy relay: %s", m, res.Codes[m])
		}
	}
	if d := devicesByName(t, local)[name]; routeOf(d) != string(koewire.DeviceRouteTailcatRelay) {
		t.Fatalf("the device's route is %s, want tailcat_relay", routeOf(d))
	}
	end()
	time.Sleep(300 * time.Millisecond)

	seen := spy.bytes()
	t.Logf("the spy relay recorded %d bytes", len(seen))
	pub := k.priv.Public().AppendTo(nil)
	if !bytes.Contains(seen, pub) {
		t.Fatal("the spy relay did not see the device's public node key: it records nothing useful")
	}
	if len(seen) < len(cert.Certificate[0])+len(r.engine.id.CertificateDER()) {
		t.Fatalf("the spy relay recorded only %d bytes: the device did not go through it", len(seen))
	}
	secrets := map[string][]byte{
		"the token":                        []byte(link.Token),
		"the device's certificate":         cert.Certificate[0],
		"a part of the device certificate": cert.Certificate[0][len(cert.Certificate[0])/2:][:48],
		"the engine's certificate":         r.engine.id.CertificateDER(),
		"the device's name":                []byte(name),
		"the engine's fingerprint":         []byte(link.FP),
	}
	for _, text := range []string{
		koewire.MethodPairingClaim, koewire.MethodEngineInfo, koewire.MethodEnginePing, koewire.MethodRemoteStatus,
		"hello", "welcome", "auth_status", "Sec-WebSocket", "koecode",
	} {
		secrets["KoeWire text "+strconv.Quote(text)] = []byte(text)
	}
	if token, err := hex.DecodeString(link.Token); err == nil && len(token) > 0 {
		secrets["the token's bytes"] = token
	} else if token, err := base64.RawURLEncoding.DecodeString(link.Token); err == nil && len(token) > 0 {
		secrets["the token's bytes"] = token
	}
	for what, b := range secrets {
		if len(b) == 0 {
			t.Fatalf("%s is empty", what)
		}
		if bytes.Contains(seen, b) {
			t.Errorf("the spy relay saw %s", what)
		}
	}

	// A tc that leads to another engine: the client checks the link's fp
	// in TLS, fails, and never sends the token.
	b := startServeHooks(t, script.Script{}, func(h *serveHooks) { h.tailcatRegion = region })
	other := *b.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address
	if _, err := b.engine.pairing.Open(context.Background()); err != nil {
		t.Fatal(err)
	}
	w, err = r.engine.pairing.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	link, err = pairlink.ParseLink(w.Link)
	if err != nil {
		t.Fatal(err)
	}
	forged := link
	forged.Hosts, forged.Port, forged.Tailcat = nil, 0, other
	cfg, err := client.OpenConfig(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.PairLink(testutil.Context(t, 30*time.Second), cfg, forged.String(), "victim", "test")
	if err == nil {
		t.Fatal("paired with another engine through a forged tc")
	}
	if !errors.Is(err, client.ErrPinMismatch) {
		t.Fatalf("pairing through a forged tc: %v, want the pinned certificate's mismatch", err)
	}
	if n := len(b.engine.devices.List()); n != 0 {
		t.Fatalf("the other engine has %d devices", n)
	}
	logData, err := os.ReadFile(filepath.Join(b.data, LogsDir, EngineLogName))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"pairing failed", "device paired"} {
		if strings.Contains(string(logData), line) {
			t.Fatalf("the other engine got a claim: its log says %q", line)
		}
	}
	if strings.Contains(string(logData), link.Token) {
		t.Fatal("the other engine's log holds the token")
	}
	// The token is still good for its own engine.
	if cur, open := r.engine.pairing.Current(); !open || cur.Link != w.Link {
		t.Fatal("the engine's window closed after the forged attempt")
	}

	// A device paired and talked through the tunnel: the engine's log has
	// none of the tunnel's secrets, nor the link's token.
	logSecrets := tailcatSecrets{"the pairing token": link.Token}
	r.checkNoTailcatSecrets(t, logSecrets.addresses(tc).keyFile(t, r.readKeyFile(t)).devices(t, k))
}

// flood keeps n new keys connecting through the tunnel to tc, each holding
// per streams with no TLS (unauthenticated), until ctx ends; dialed counts
// the streams that opened.
func flood(ctx context.Context, t *testing.T, tc string, n, per int, dialed *atomic.Int64) *sync.WaitGroup {
	wg, _ := floodClients(ctx, t, tc, n, per, dialed)
	return wg
}

// floodClients is flood that also returns the attackers' clients.
func floodClients(ctx context.Context, t *testing.T, tc string, n, per int, dialed *atomic.Int64) (*sync.WaitGroup, []*tailcat.Client) {
	var wg sync.WaitGroup
	var clients []*tailcat.Client
	for range n {
		cl := tailcat.NewClient(tailcat.Addr(tc))
		cl.Key = tskey.NewNode()
		cl.Logf = func(string, ...any) {}
		t.Cleanup(func() { cl.Close() })
		clients = append(clients, cl)
		for range per {
			wg.Go(func() {
				for ctx.Err() == nil {
					c, err := cl.DialTCPPort(ctx, pairlink.DefaultPort)
					if err != nil {
						time.Sleep(100 * time.Millisecond)
						continue
					}
					dialed.Add(1)
					stop := context.AfterFunc(ctx, func() { c.Close() })
					// Hold it until the engine closes it, then come again.
					_, _ = c.Read(make([]byte, 1))
					c.Close()
					stop()
					select {
					case <-ctx.Done():
					case <-time.After(250 * time.Millisecond):
					}
				}
			})
		}
	}
	return &wg, clients
}

// A hostile peer that floods: with the window open, 64 new
// keys hold unauthenticated connections through the tunnel; a paired
// device through Tailcat and another over TCP reach an authenticated
// welcome in under 10 s, and the tunnel's caps hold.
func TestRemoteFloodKeepsDevicesIn(t *testing.T) {
	region := derptest.Start(t, nil)
	devKey := newTunnelKey()
	watch := newTunnelWatch(devKey.public())
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
		h.tunnelListener = watch.hook
	})
	tc := *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address
	cert, err := testclient.NewCertificate("Phone tunnel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.engine.devices.AddWithNodeKey("Phone tunnel", cert.Certificate[0], "ios", devKey.public()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.engine.pairing.Open(context.Background()); err != nil {
		t.Fatal(err)
	}

	const keys, per = 64, 2
	ctx, cancel := context.WithCancel(context.Background())
	var dialed atomic.Int64
	wg := flood(ctx, t, tc, keys, per, &dialed)
	defer func() {
		cancel()
		wg.Wait()
	}()
	for deadline := time.Now().Add(60 * time.Second); watch.acceptedStrangers() < keys; {
		if time.Now().After(deadline) {
			t.Fatalf("the flood got only %d connections accepted", watch.acceptedStrangers())
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, strangers := watch.maxima(); strangers < transport.MaxTunnelPending {
		t.Fatalf("at most %d connections of new keys open at once: the flood does not fill the pending cap", strangers)
	}

	start := time.Now()
	r.deviceOverTunnel(t, devKey, tc, &cert)
	tunnelIn := time.Since(start)
	start = time.Now()
	tcpDev, _ := r.pairTCP(t, "Phone TCP")
	tcpIn := time.Since(start)
	if !tcpDev.Welcome.Authenticated {
		t.Fatalf("TCP welcome %+v", tcpDev.Welcome)
	}
	t.Logf("under the flood (%d streams opened by %d keys): welcome through Tailcat in %v, over TCP in %v", dialed.Load(), keys, tunnelIn, tcpIn)
	if tunnelIn >= 10*time.Second || tcpIn >= 10*time.Second {
		t.Fatalf("welcome through Tailcat in %v, over TCP in %v: want under 10 s", tunnelIn, tcpIn)
	}
	if res := tcpDev.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Fatalf("engine.ping over TCP under the flood: %+v", res.Error)
	}

	// The caps held: the listener never had more open than the tunnel's
	// cap, nor more of new keys than the pending cap (one more at most:
	// the one being judged right after it was accepted).
	open, strangers := watch.maxima()
	t.Logf("most open at once: %d, of new keys %d", open, strangers)
	if open > transport.MaxTunnelConns || strangers > transport.MaxTunnelPending+1 {
		t.Fatalf("open at once %d (cap %d), of new keys %d (cap %d)", open, transport.MaxTunnelConns, strangers, transport.MaxTunnelPending)
	}
}

// Many new keys: with the window closed, 200 new keys try
// the tunnel and none gets a connection accepted by its listener, while
// the paired devices are still served through Tailcat and over TCP.
func TestRemoteManyNewKeysWindowClosed(t *testing.T) {
	region := derptest.Start(t, nil)
	devKey := newTunnelKey()
	watch := newTunnelWatch(devKey.public())
	r := startServeTCP(t, script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
		h.tunnelListener = watch.hook
	})
	tc := *r.waitRemote(t, koewire.RemoteStateRunning, 20*time.Second).Address
	cert, err := testclient.NewCertificate("Phone tunnel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.engine.devices.AddWithNodeKey("Phone tunnel", cert.Certificate[0], "ios", devKey.public()); err != nil {
		t.Fatal(err)
	}

	const keys, atOnce = 200, 50
	var tried, got atomic.Int64
	var wg sync.WaitGroup
	sem := make(chan struct{}, atOnce)
	for range keys {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			cl := tailcat.NewClient(tailcat.Addr(tc))
			cl.Key = tskey.NewNode()
			cl.Logf = func(string, ...any) {}
			defer cl.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			tried.Add(1)
			if c, err := cl.DialTCPPort(ctx, pairlink.DefaultPort); err == nil {
				got.Add(1)
				c.Close()
			}
		})
	}
	// Meanwhile the paired devices are served.
	r.deviceOverTunnel(t, devKey, tc, &cert)
	tcpDev, _ := r.pairTCP(t, "Phone TCP")
	wg.Wait()
	if tried.Load() != keys {
		t.Fatalf("%d keys tried, want %d", tried.Load(), keys)
	}
	if n := got.Load(); n != 0 {
		t.Fatalf("%d of %d new keys got a stream through the tunnel with the window closed", n, keys)
	}
	if n := watch.acceptedStrangers(); n != 0 {
		t.Fatalf("the tunnel's listener accepted %d connections of new keys with the window closed", n)
	}
	r.deviceOverTunnel(t, devKey, tc, &cert)
	if res := tcpDev.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Fatalf("engine.ping over TCP after the keys: %+v", res.Error)
	}
}
