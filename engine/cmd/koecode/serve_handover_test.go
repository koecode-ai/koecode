// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"maps"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/appfixture"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The hand-over seen from the engine's side: the Mac app's own engine
// (serve --embedded) opens its TCP port for devices only with the identity
// the app handed over (identity.import), on the deferred address
// (--handover-listen, :8765 by default), trying it once per start and per
// identity.import; and the app's trusted devices pass as the app keeps
// them.
//
// Every test here keeps the engine on temporary folders (--data-dir,
// --socket) and its TCP port on 127.0.0.1: none listens on 8765 or on
// every interface, and none reads the Keychain, the user's Application
// Support or the app's preferences (with --data-dir and neither
// KOECODE_APP_DIR nor KOECODE_APP_PREFS the engine reads none of the
// user's data; its identity is files of --data-dir). The Mac app's
// identity and devices are the app fixture's (internal/testutil/appfixture).

// startHandover starts serve on the data folder data with flags, its
// sources of the Mac app's data off: neither KOECODE_APP_DIR nor
// KOECODE_APP_PREFS (empty is unset), and --data-dir keeps the engine off
// the user's Application Support.
func startHandover(t *testing.T, data string, flags []string) *serveRun {
	t.Helper()
	t.Setenv(platform.EnvAppDir, "")
	t.Setenv(appimport.EnvVar, "")
	return startServeFlags(t, data, t.TempDir(), script.Script{}, nil, flags)
}

// handoverFlags starts the Mac app's own engine with its deferred address on
// addr, a free one of 127.0.0.1.
func handoverFlags(addr string) []string {
	return []string{"--embedded", "--handover-listen", addr}
}

// wantLoopback fails unless addr is on 127.0.0.1 and not on 8765.
func wantLoopback(t *testing.T, addr string) {
	t.Helper()
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host != "127.0.0.1" || port == "8765" {
		t.Fatalf("a test address must be 127.0.0.1 and not 8765: %q", addr)
	}
}

// callAs calls method as p, on a connection of its own that it closes after
// the answer.
func (r *serveRun) callAs(t *testing.T, p *rpc.Principal, method string, params map[string]any) *koewire.RPCResult {
	t.Helper()
	c := rpctest.NewConn(t)
	defer c.Close()
	if params == nil {
		params = map[string]any{}
	}
	r.engine.srv.Registry().Dispatch(c, p, &koewire.RPC{ID: "as", Method: method, Params: params})
	return c.Next(t)
}

// devicesByID is device.list as the Mac app reads it, by device_id.
func (r *serveRun) devicesByID(t *testing.T) map[string]koewire.PairedDevice {
	t.Helper()
	res := rpctest.Decode[koewire.DeviceListResult](t, r.macCall(t, koewire.MethodDeviceList, nil))
	out := map[string]koewire.PairedDevice{}
	for _, d := range res.Devices {
		out[d.DeviceID] = d
	}
	return out
}

// listed is device.list without what changes as devices come and go
// (connected, last seen), to compare before and after.
func listed(devs map[string]koewire.PairedDevice) map[string]string {
	out := map[string]string{}
	for id, d := range devs {
		out[id] = d.Name + "@" + strconv.FormatInt(d.PairedAt, 10)
	}
	return out
}

// tlsAt connects to addr with cert, checking that the engine
// presents exactly the DER pinned, and returns the connection and its
// welcome.
func tlsAt(t *testing.T, addr string, cert *tls.Certificate, pinned []byte) (*testclient.Client, *testclient.KoeWire) {
	t.Helper()
	raw, err := testclient.Dial(testutil.Context(t, 5*time.Second), testclient.Options{Addr: addr, Certificate: cert, PinnedDER: pinned})
	if err != nil {
		t.Fatalf("TLS to %s with the pin %x…: %v", addr, pinned[:8], err)
	}
	t.Cleanup(func() { raw.Close() })
	return raw, testclient.ConnectKoeWire(t, raw, true)
}

// peerDER is the certificate the engine presents on addr, DER, to a client
// without one.
func peerDER(t *testing.T, addr string) []byte {
	t.Helper()
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", addr, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatalf("TLS to %s: %v", addr, err)
	}
	defer c.Close()
	certs := c.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		t.Fatalf("TLS to %s: no certificate", addr)
	}
	return certs[0].Raw
}

// wantDevice checks that the welcome of c is that of the device id, of the
// engine engineID.
func wantDevice(t *testing.T, what string, c *testclient.KoeWire, id, engineID string) {
	t.Helper()
	if w := c.Welcome; !w.Authenticated || w.DeviceID == nil || *w.DeviceID != id || w.Engine.EngineID != engineID {
		t.Errorf("%s: welcome %s, want device %s of engine %s", what, mustJSON(t, w), id, engineID)
	}
}

// wantStranger checks that c is not authenticated: the engine does not
// trust its certificate.
func wantStranger(t *testing.T, what string, c *testclient.KoeWire) {
	t.Helper()
	if w := c.Welcome; w.Authenticated || w.DeviceID != nil {
		t.Errorf("%s: welcome %s, want unauthenticated", what, mustJSON(t, w))
	}
}

func wantGoingAway(t *testing.T, what string, c *testclient.Client) {
	t.Helper()
	if code, err := c.WaitClosed(testutil.Context(t, 5*time.Second)); err != nil || code != websocket.StatusGoingAway {
		t.Errorf("%s: close %v, %v; want going away", what, code, err)
	}
}

// wantTCP checks a TCP status.
func wantTCP(t *testing.T, what string, st koewire.TcpStatus, state koewire.TcpState, addr string) {
	t.Helper()
	got := ""
	if st.Address != nil {
		got = *st.Address
	}
	if st.State != state || got != addr {
		t.Errorf("%s: TCP %s, want %s %q", what, mustJSON(t, st), state, addr)
	}
}

// --- The embedded engine opens no TCP without the app's identity.

// TestEmbeddedWithoutIdentityHasNoTCP: serve --embedded with its deferred
// address on a free port and no identity imported: nothing listens there,
// the socket takes clients, pairing.open and koecode pair are unavailable,
// and engine.tcp_status says it waits for an imported identity.
func TestEmbeddedWithoutIdentityHasNoTCP(t *testing.T) {
	addr := freeTCPAddr(t)
	wantLoopback(t, addr)
	r := startHandover(t, t.TempDir(), handoverFlags(addr))
	wantRefused(t, "without an identity", addr)
	if r.engine.tcpAddr != "" || r.engine.tcp.address() != "" {
		t.Errorf("TCP listening on %q / %q without an identity", r.engine.tcpAddr, r.engine.tcp.address())
	}
	cli := r.dialKoeWire(t)
	if res := cli.Call(koewire.MethodEnginePing, &koewire.EnginePingParams{}); res.Error != nil {
		t.Fatalf("the socket without TCP: %+v", res.Error)
	}
	wantCode(t, "pairing.open without TCP", cli.Call(koewire.MethodPairingOpen, &koewire.PairingOpenParams{}), koewire.RPCErrorCodeUnavailable)
	if code, out, errOut := r.cli(t, "pair"); code == 0 || strings.Contains(out, "koecode://pair") {
		t.Errorf("koecode pair without TCP = %d %q %q, want a failure", code, out, errOut)
	}
	wantTCP(t, "engine.tcp_status", r.tcpStatus(t), koewire.TcpStateAwaitingIdentity, addr)
}

// TestEmbeddedWithoutTCPFlagsListensOnNothing: serve --embedded with no TCP
// flag at all waits for an imported identity on :8765, which it does not
// open: the process listens on no TCP socket. (It imports nothing, so it
// never listens on 8765.)
func TestEmbeddedWithoutTCPFlagsListensOnNothing(t *testing.T) {
	r := startHandover(t, t.TempDir(), []string{"--embedded", serveDefaultListen})
	wantTCP(t, "engine.tcp_status", r.tcpStatus(t), koewire.TcpStateAwaitingIdentity, DefaultListen)
	if r.engine.tcpAddr != "" || r.engine.tcp.address() != "" {
		t.Errorf("TCP listening on %q / %q without an identity", r.engine.tcpAddr, r.engine.tcp.address())
	}
}

// TestTCPPlanFromFlags: how serve's flags open the TCP port, without
// opening anything. The deferred address is :8765 by default, the port and
// interfaces of the app's own server; an explicit --listen opens at once,
// also with --embedded; none never opens.
func TestTCPPlanFromFlags(t *testing.T) {
	if DefaultListen != ":8765" {
		t.Fatalf("DefaultListen %q, want :8765", DefaultListen)
	}
	cases := []struct {
		args []string
		mode tcpMode
		addr string
	}{
		{nil, tcpImmediate, DefaultListen},
		{[]string{"--listen", "127.0.0.1:0"}, tcpImmediate, "127.0.0.1:0"},
		{[]string{"--embedded"}, tcpDeferred, ":8765"},
		{[]string{"--embedded", "--handover-listen", "127.0.0.1:9"}, tcpDeferred, "127.0.0.1:9"},
		{[]string{"--embedded", "--listen", "127.0.0.1:0"}, tcpImmediate, "127.0.0.1:0"},
		{[]string{"--embedded", "--listen", DefaultListen}, tcpImmediate, DefaultListen},
		{[]string{"--embedded", "--listen", "none"}, tcpNone, ""},
		{[]string{"--embedded", "--handover-listen", "none"}, tcpNone, ""},
		{[]string{"--listen", "none"}, tcpNone, ""},
	}
	for _, c := range cases {
		var errb bytes.Buffer
		o, err := parseServeFlags(&cliEnv{hooks: testHooks, stderr: &errb}, c.args)
		if err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		if mode, addr := o.tcpPlan(); mode != c.mode || addr != c.addr {
			t.Errorf("%v: plan %d %q, want %d %q", c.args, mode, addr, c.mode, c.addr)
		}
	}
}

// TestExplicitListenOpensAtOnce (with the edge cases of --listen none and
// the headless engine): serve --listen 127.0.0.1:0 and serve --embedded
// --listen 127.0.0.1:<port> (as the Mac app's test harness runs it) listen
// from the start; a headless engine that gets identity.import keeps its port,
// now with the app's certificate; --listen none never opens TCP, not even
// with the identity imported, and engine.tcp_status says so.
func TestExplicitListenOpensAtOnce(t *testing.T) {
	_, macCert := appfixture.MacIdentity(t)
	wantID := identity.EngineIDFor(macCert)

	// Headless, --listen 127.0.0.1:0.
	r := startHandover(t, t.TempDir(), []string{serveTCP})
	wantLoopback(t, r.engine.tcpAddr)
	wantTCP(t, "headless", r.tcpStatus(t), koewire.TcpStateListening, r.engine.tcpAddr)
	if !bytes.Equal(peerDER(t, r.engine.tcpAddr), r.engine.id.CertificateDER()) {
		t.Error("headless: not the engine's certificate")
	}
	res := rpctest.Decode[koewire.IdentityImportResult](t, r.macCall(t, koewire.MethodIdentityImport, appfixture.ImportParams(t, appfixture.TrustedDevices(t))))
	if res.EngineID != wantID {
		t.Errorf("headless import: engine_id %s, want %s", res.EngineID, wantID)
	}
	wantTCP(t, "headless, imported", res.Tcp, koewire.TcpStateListening, r.engine.tcpAddr)
	a := appfixture.Devices(t)[0]
	_, c := tlsAt(t, r.engine.tcpAddr, &a.TLS, macCert.Raw)
	wantDevice(t, "headless, A", c, a.ID, wantID)
	r.stopServe(t)

	// --embedded with an explicit --listen.
	addr := freeTCPAddr(t)
	wantLoopback(t, addr)
	r = startHandover(t, t.TempDir(), []string{"--embedded", "--listen", addr})
	if r.engine.tcpAddr != addr {
		t.Fatalf("--embedded --listen %s: TCP on %q", addr, r.engine.tcpAddr)
	}
	wantTCP(t, "--embedded --listen", r.tcpStatus(t), koewire.TcpStateListening, addr)
	if !bytes.Equal(peerDER(t, addr), r.engine.id.CertificateDER()) {
		t.Error("--embedded --listen: not the engine's certificate")
	}
	r.stopServe(t)

	// --listen none, before and after the import, and after a restart.
	data := t.TempDir()
	none := []string{"--embedded", "--listen", "none", "--handover-listen", addr}
	r = startHandover(t, data, none)
	wantTCP(t, "--listen none", r.tcpStatus(t), koewire.TcpStateNone, "")
	res = rpctest.Decode[koewire.IdentityImportResult](t, r.macCall(t, koewire.MethodIdentityImport, appfixture.ImportParams(t, appfixture.TrustedDevices(t))))
	wantTCP(t, "--listen none, imported", res.Tcp, koewire.TcpStateNone, "")
	wantRefused(t, "--listen none, imported", addr)
	r.stopServe(t)
	r = startHandover(t, data, none)
	wantTCP(t, "--listen none, imported, restarted", r.tcpStatus(t), koewire.TcpStateNone, "")
	wantRefused(t, "--listen none, imported, restarted", addr)
	if r.engine.id.EngineID() != wantID {
		t.Errorf("--listen none, restarted: engine_id %s, want the app's", r.engine.id.EngineID())
	}
}

// --- With the identity, the engine opens TCP with it.

// TestImportOpensTCPWithTheAppsIdentity: the app's identity (a certificate
// made as CertificateService makes it, without extensions) and its
// trusted_devices.json with A and B. identity.import gives the new
// engine_id and TCP listening; within 2 s a TLS client gets exactly the
// app's certificate; A and B are devices without pairing, with their ids;
// the engine_id of welcome, engine.info and EngineIDFor agree; pairing.open
// announces the port and the app's fingerprint, and a new device pairs and
// gets the app's certificate; a restart opens TCP at start with the same
// identity, and koecode version gives the same engine_id.
func TestImportOpensTCPWithTheAppsIdentity(t *testing.T) {
	data := t.TempDir()
	addr := freeTCPAddr(t)
	wantLoopback(t, addr)
	r := startHandover(t, data, handoverFlags(addr))
	_, macCert := appfixture.MacIdentity(t)
	if len(macCert.Extensions) != 0 || macCert.Version != 3 || macCert.SignatureAlgorithm != x509.ECDSAWithSHA256 {
		t.Fatalf("the fixture's certificate is not made as the app makes it: version %d, %v, %d extensions", macCert.Version, macCert.SignatureAlgorithm, len(macCert.Extensions))
	}
	wantID := identity.EngineIDFor(macCert)
	if wantID == r.engine.id.EngineID() {
		t.Fatal("the app's identity is the engine's own")
	}
	devs := appfixture.Devices(t)

	start := time.Now()
	res := rpctest.Decode[koewire.IdentityImportResult](t, r.macCall(t, koewire.MethodIdentityImport, appfixture.ImportParams(t, appfixture.TrustedDevices(t))))
	if res.EngineID != wantID || res.Devices != 2 || res.DevicesAdded != 2 {
		t.Errorf("import result %s, want engine_id %s and A and B added", mustJSON(t, res), wantID)
	}
	wantTCP(t, "the import's result", res.Tcp, koewire.TcpStateListening, addr)
	// Exactly the app's DER.
	if !bytes.Equal(peerDER(t, addr), macCert.Raw) {
		t.Error("after the import: not the app's certificate")
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("TLS with the app's certificate %v after the import, want < 2 s", took)
	}
	check := func(r *serveRun, when string) {
		t.Helper()
		for _, d := range devs {
			_, c := tlsAt(t, addr, &d.TLS, macCert.Raw)
			wantDevice(t, when+": "+d.Name, c, d.ID, wantID)
			info := rpctest.Decode[koewire.EngineInfoResult](t, c.Call(koewire.MethodEngineInfo, &koewire.EngineInfoParams{}))
			if info.Engine.EngineID != wantID || c.Welcome.Engine.EngineID != info.Engine.EngineID {
				t.Errorf("%s: engine.info engine_id %s, welcome %s, want %s", when, info.Engine.EngineID, c.Welcome.Engine.EngineID, wantID)
			}
		}
		if got := r.engine.id.EngineID(); got != wantID {
			t.Errorf("%s: engine_id %s, want %s", when, got, wantID)
		}
		wantTCP(t, when, r.tcpStatus(t), koewire.TcpStateListening, addr)
	}
	check(r, "after the import")

	// The pairing link and a new device.
	w := rpctest.Decode[koewire.PairingOpenResult](t, r.dialKoeWire(t).Call(koewire.MethodPairingOpen, &koewire.PairingOpenParams{}))
	link, err := pairlink.ParseLink(w.Link)
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(addr)
	if strconv.Itoa(link.Port) != port || !strings.EqualFold(link.FP, identity.SPKIFingerprintHex(macCert)) {
		t.Errorf("pairing link %s: want port %s and the app's fingerprint %s", w.Link, port, identity.SPKIFingerprintHex(macCert))
	}
	phone, err := testclient.NewCertificate("iPhone nuevo")
	if err != nil {
		t.Fatal(err)
	}
	claim, cerr := testclient.Claim(t, testclient.Options{Addr: addr, Certificate: &phone, PinnedDER: macCert.Raw}, testclient.ClaimRequest{PIN: w.Pin, DeviceName: "iPhone nuevo"})
	if cerr != nil {
		t.Fatalf("pairing.claim: %+v", cerr)
	}
	if !bytes.Equal(claim.EngineCertificate, macCert.Raw) || claim.Engine.EngineID != wantID {
		t.Errorf("pairing.claim gave engine_certificate %x… and engine_id %s, want the app's", claim.EngineCertificate[:8], claim.Engine.EngineID)
	}
	_, c := tlsAt(t, addr, &phone, macCert.Raw)
	wantDevice(t, "the paired device", c, claim.DeviceID, wantID)

	// A restart with the same flags.
	r.stopServe(t)
	wantRefused(t, "stopped", addr)
	r = startHandover(t, data, handoverFlags(addr))
	if r.engine.tcpAddr != addr {
		t.Fatalf("restarted with the identity: TCP on %q, want %s at start", r.engine.tcpAddr, addr)
	}
	check(r, "after a restart")
	if code, out, errOut := r.cli(t, "version"); code != 0 || !strings.Contains(out, "engine_id "+wantID) {
		t.Errorf("koecode version = %d %q %q, want engine_id %s", code, out, errOut, wantID)
	}
}

// listenAttempts counts the engine's attempts to listen on addr
// (serveHooks.listenTCP); the listening itself is the server's.
func listenAttempts(addr string, n *atomic.Int32) func(*serveHooks) {
	return func(h *serveHooks) {
		h.listenTCP = func(a string, listen func(string) (net.Listener, error)) (net.Listener, error) {
			if a == addr {
				n.Add(1)
			}
			return listen(a)
		}
	}
}

// takenWarnings counts the engine log's warnings of the deferred address
// not available, each checked to name addr, the listen error and what
// makes the engine try again.
func takenWarnings(t *testing.T, r *serveRun, addr string) int {
	t.Helper()
	log, err := os.ReadFile(r.engine.logPath)
	if err != nil {
		t.Fatal(err)
	}
	n, inUse := 0, addrInUse(t)
	for line := range strings.Lines(string(log)) {
		if !strings.Contains(line, "TCP address not available") {
			continue
		}
		n++
		if !strings.Contains(line, addr) || !strings.Contains(line, inUse) || !strings.Contains(line, tcpRetryHint) {
			t.Errorf("the warning does not name the address, the error and what tries again: %s", line)
		}
	}
	return n
}

// addrInUse is the system's own words for a TCP address another listener
// holds, which the engine's errors quote.
func addrInUse(t *testing.T) string {
	t.Helper()
	l := holdAddr(t, "127.0.0.1:0")
	_, err := net.Listen("tcp", l.Addr().String())
	var se *os.SyscallError
	if !platform.AddrInUse(err) || !errors.As(err, &se) {
		t.Fatalf("a second listener on %s: %v", l.Addr(), err)
	}
	return se.Err.Error()
}

// holdAddr listens on addr, as another program holding it would.
func holdAddr(t *testing.T, addr string) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

// TestImportTriesATakenPortOnce (with the edge case of the port never
// freed): the deferred address held by another listener. identity.import
// succeeds and says TCP waits for the port, after one attempt with one
// warning; nothing tries again on its own, so the port stays closed and
// reported once the other listener goes; each identity.import tries once more, also while waiting for
// the port, and listens once the address is free, with the app's certificate.
// A taken address is another program's, which no retry frees, so nothing
// polls for it.
func TestImportTriesATakenPortOnce(t *testing.T) {
	addr := freeTCPAddr(t)
	wantLoopback(t, addr)
	taken := holdAddr(t, addr)
	var attempts atomic.Int32
	t.Setenv(platform.EnvAppDir, "")
	t.Setenv(appimport.EnvVar, "")
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, listenAttempts(addr, &attempts), handoverFlags(addr))
	_, macCert := appfixture.MacIdentity(t)
	params := appfixture.ImportParams(t, appfixture.TrustedDevices(t))
	if n := attempts.Load(); n != 0 {
		t.Fatalf("%d attempts without an identity", n)
	}

	res := rpctest.Decode[koewire.IdentityImportResult](t, r.macCall(t, koewire.MethodIdentityImport, params))
	if res.EngineID != identity.EngineIDFor(macCert) {
		t.Errorf("import with the address taken: engine_id %s", res.EngineID)
	}
	wantTCP(t, "import with the address taken", res.Tcp, koewire.TcpStateAwaitingPort, addr)
	if n := attempts.Load(); n != 1 {
		t.Errorf("%d attempts for one import, want 1", n)
	}
	if n := takenWarnings(t, r, addr); n != 1 {
		t.Errorf("%d warnings for one attempt, want 1", n)
	}
	if res := r.dialKoeWire(t).Call(koewire.MethodEnginePing, &koewire.EnginePingParams{}); res.Error != nil {
		t.Errorf("the socket while the address is taken: %+v", res.Error)
	}
	wantTCP(t, "while taken", r.tcpStatus(t), koewire.TcpStateAwaitingPort, addr)

	// Freed, nothing takes it on its own: it waits for the next import.
	taken.Close()
	wantTCP(t, "freed", r.tcpStatus(t), koewire.TcpStateAwaitingPort, addr)
	wantRefused(t, "freed, before another import", addr)

	taken = holdAddr(t, addr)

	// Imported again with the address taken: one more attempt.
	res = rpctest.Decode[koewire.IdentityImportResult](t, r.macCall(t, koewire.MethodIdentityImport, params))
	wantTCP(t, "second import with the address taken", res.Tcp, koewire.TcpStateAwaitingPort, addr)
	if n := attempts.Load(); n != 2 {
		t.Errorf("%d attempts after two imports, want 2", n)
	}
	if n := takenWarnings(t, r, addr); n != 2 {
		t.Errorf("%d warnings for two attempts, want 2", n)
	}

	// Freed, the next import, while waiting for the port, listens.
	taken.Close()
	res = rpctest.Decode[koewire.IdentityImportResult](t, r.macCall(t, koewire.MethodIdentityImport, params))
	wantTCP(t, "import once free", res.Tcp, koewire.TcpStateListening, addr)
	if n := attempts.Load(); n != 3 {
		t.Errorf("%d attempts after three imports, want 3", n)
	}
	a := appfixture.Devices(t)[0]
	_, c := tlsAt(t, addr, &a.TLS, macCert.Raw)
	wantDevice(t, "A once free", c, a.ID, identity.EngineIDFor(macCert))

	// Listening, an import keeps the port: no attempt.
	rpctest.Decode[koewire.IdentityImportResult](t, r.macCall(t, koewire.MethodIdentityImport, params))
	if n := attempts.Load(); n != 3 {
		t.Errorf("%d attempts after an import while listening, want 3", n)
	}
}

// TestRestartTriesATakenPortOnce: an engine restarted with the identity
// imported tries the deferred address once at its start. Taken, it starts
// all the same, says TCP waits for the port and warns once; the next
// identity.import listens once the address is free.
func TestRestartTriesATakenPortOnce(t *testing.T) {
	data := t.TempDir()
	addr := freeTCPAddr(t)
	wantLoopback(t, addr)
	r := startHandover(t, data, handoverFlags(addr))
	params := appfixture.ImportParams(t, appfixture.TrustedDevices(t))
	wantTCP(t, "imported", rpctest.Decode[koewire.IdentityImportResult](t, r.macCall(t, koewire.MethodIdentityImport, params)).Tcp, koewire.TcpStateListening, addr)
	r.stopServe(t)

	taken := holdAddr(t, addr)
	var attempts atomic.Int32
	r = startServeFlags(t, data, t.TempDir(), script.Script{}, listenAttempts(addr, &attempts), handoverFlags(addr))
	if n := attempts.Load(); n != 1 {
		t.Errorf("%d attempts at the start, want 1", n)
	}
	wantTCP(t, "restarted with the address taken", r.tcpStatus(t), koewire.TcpStateAwaitingPort, addr)
	if r.engine.tcpAddr != "" {
		t.Errorf("restarted with the address taken: TCP on %q", r.engine.tcpAddr)
	}
	if n := takenWarnings(t, r, addr); n != 1 {
		t.Errorf("%d warnings for the start's attempt, want 1", n)
	}

	taken.Close()
	wantTCP(t, "freed, before an import", r.tcpStatus(t), koewire.TcpStateAwaitingPort, addr)
	res := rpctest.Decode[koewire.IdentityImportResult](t, r.macCall(t, koewire.MethodIdentityImport, params))
	wantTCP(t, "import once free", res.Tcp, koewire.TcpStateListening, addr)
	if n := attempts.Load(); n != 2 {
		t.Errorf("%d attempts after the import, want 2", n)
	}
}

// --- The app's trusted devices pass as the app keeps them.

// TestImportedDevicesAreTheAppsFile: the fixture's trusted_devices.json is
// the app's file byte for byte (CertificateService.TrustedDevice, see
// appfixture). device.list gives each device with the app's id, name and
// addedAt to the ms, and each certificate authenticates its device; a
// device the engine had paired itself with A's certificate is left once,
// as the app's; the engine's other devices stay. An empty file imports the
// identity without app devices and opens TCP all the same.
func TestImportedDevicesAreTheAppsFile(t *testing.T) {
	addr := freeTCPAddr(t)
	wantLoopback(t, addr)
	r := startHandover(t, t.TempDir(), handoverFlags(addr))
	_, macCert := appfixture.MacIdentity(t)
	wantID := identity.EngineIDFor(macCert)
	devs := appfixture.Devices(t)
	own, err := testclient.NewCertificate("Mac mini")
	if err != nil {
		t.Fatal(err)
	}
	ownDev, err := r.engine.devices.Add("Mac mini", own.Certificate[0], "mac")
	if err != nil {
		t.Fatal(err)
	}
	// The engine paired A itself too, under its own id.
	twin, err := r.engine.devices.Add("iPhone (motor)", devs[0].TLS.Certificate[0], "ios")
	if err != nil {
		t.Fatal(err)
	}

	res := rpctest.Decode[koewire.IdentityImportResult](t, r.macCall(t, koewire.MethodIdentityImport, appfixture.ImportParams(t, appfixture.TrustedDevices(t))))
	if res.Devices != 3 || res.DevicesAdded != 1 {
		t.Errorf("import %s, want 3 devices, 1 added (B; A's certificate was trusted)", mustJSON(t, res))
	}
	got := r.devicesByID(t)
	if len(got) != 3 {
		t.Errorf("device.list %s, want A, B and the Mac mini", mustJSON(t, got))
	}
	for _, d := range devs {
		g, ok := got[d.ID]
		if !ok || g.Name != d.Name || g.PairedAt != d.AddedAtMs || g.LastSeenAt != nil {
			t.Errorf("device.list %s = %s, want %q paired at %d", d.ID, mustJSON(t, g), d.Name, d.AddedAtMs)
		}
		_, c := tlsAt(t, addr, &d.TLS, macCert.Raw)
		wantDevice(t, d.Name, c, d.ID, wantID)
	}
	if _, ok := got[twin.ID]; ok {
		t.Errorf("the engine's entry with A's certificate is still listed: %s", mustJSON(t, got))
	}
	if g, ok := got[ownDev.ID]; !ok || g.Name != "Mac mini" {
		t.Errorf("the engine's own device: %s", mustJSON(t, got))
	}
	_, c := tlsAt(t, addr, &own, macCert.Raw)
	wantDevice(t, "the engine's own device", c, ownDev.ID, wantID)

	// An empty file, on an engine of its own.
	addr2 := freeTCPAddr(t)
	wantLoopback(t, addr2)
	r.stopServe(t)
	r = startHandover(t, t.TempDir(), handoverFlags(addr2))
	res = rpctest.Decode[koewire.IdentityImportResult](t, r.macCall(t, koewire.MethodIdentityImport, appfixture.ImportParams(t, []byte("[]"))))
	if res.EngineID != wantID || res.Devices != 0 || res.DevicesAdded != 0 {
		t.Errorf("import of []: %s, want the app's engine_id and no devices", mustJSON(t, res))
	}
	wantTCP(t, "import of []", res.Tcp, koewire.TcpStateListening, addr2)
	if got := r.devicesByID(t); len(got) != 0 {
		t.Errorf("device.list after importing []: %s", mustJSON(t, got))
	}
	_, c = tlsAt(t, addr2, &devs[0].TLS, macCert.Raw)
	wantStranger(t, "A after importing []", c)
}

// TestImportRefusesWhatDoesNotRead: a file that is not a JSON array, or a
// device without certificateDER, with a certificate that cannot be read or
// with an id that is not a UUID: invalid_params naming the device or the
// field, and the engine's identity, devices and TCP port stay as they were.
func TestImportRefusesWhatDoesNotRead(t *testing.T) {
	data := t.TempDir()
	addr := freeTCPAddr(t)
	wantLoopback(t, addr)
	r := startHandover(t, data, handoverFlags(addr))
	own, err := testclient.NewCertificate("Mac mini")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.engine.devices.Add("Mac mini", own.Certificate[0], "mac"); err != nil {
		t.Fatal(err)
	}
	entries := appfixture.TrustedDeviceEntries(t)
	with := func(field string, v any) []byte {
		return appfixture.TrustedDevicesOf(t, entries[1], appfixture.TrustedDeviceWith(entries[0], field, v))
	}
	cases := []struct{ what, file, want string }{
		{"not a JSON array", `{"id":"` + appfixture.DeviceA + `"}`, "not a JSON array"},
		{"no certificateDER", string(with("certificateDER", nil)), "certificateDER"},
		{"a certificate that cannot be read", string(with("certificateDER", base64.StdEncoding.EncodeToString([]byte{0x30, 0x03, 0x01}))), "certificateDER"},
		{"an id that is not a UUID", string(with("id", "iphone-1")), "iphone-1"},
		{"no addedAt", string(with("addedAt", nil)), "addedAt"},
	}
	oldID := r.engine.id.EngineID()
	before := identityFiles(t, data)
	beforeList := listed(r.devicesByID(t))
	for _, c := range cases {
		res := r.macCall(t, koewire.MethodIdentityImport, appfixture.ImportParams(t, []byte(c.file)))
		wantCode(t, c.what, res, koewire.RPCErrorCodeInvalidParams)
		if res.Error != nil && !strings.Contains(res.Error.Message, c.want) {
			t.Errorf("%s: message %q does not name %q", c.what, res.Error.Message, c.want)
		}
	}
	if after := identityFiles(t, data); !maps.Equal(after, before) || r.engine.id.EngineID() != oldID {
		t.Error("a refused identity.import changed the engine's identity or devices")
	}
	if after := listed(r.devicesByID(t)); !maps.Equal(after, beforeList) {
		t.Errorf("device.list after the refusals %v, want %v", after, beforeList)
	}
	wantTCP(t, "after the refusals", r.tcpStatus(t), koewire.TcpStateAwaitingIdentity, addr)
	wantRefused(t, "after the refusals", addr)
}

// TestFailedImportLeavesNoIdentity: an identity.import that fails while it
// changes the identity (the certificate's file cannot be replaced: a folder
// in its place) answers an error, and the engine is as before:
// engine.tcp_status still waits for an identity, nothing listens, no
// hand-over record stays, and the next start opens no TCP port either.
func TestFailedImportLeavesNoIdentity(t *testing.T) {
	data := t.TempDir()
	addr := freeTCPAddr(t)
	wantLoopback(t, addr)
	r := startHandover(t, data, handoverFlags(addr))
	oldID := r.engine.id.EngineID()
	certPath := filepath.Join(data, identity.CertFile)
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(certPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(certPath, 0o700); err != nil {
		t.Fatal(err)
	}
	res := r.macCall(t, koewire.MethodIdentityImport, appfixture.ImportParams(t, appfixture.TrustedDevices(t)))
	if res.Error == nil {
		t.Fatalf("identity.import with the certificate's file blocked succeeded: %s", mustJSON(t, res))
	}
	if r.engine.handover.Imported() || r.engine.id.EngineID() != oldID {
		t.Errorf("after the failed import: imported %v, engine_id %s (want %s)", r.engine.handover.Imported(), r.engine.id.EngineID(), oldID)
	}
	if devs := r.devicesByID(t); len(devs) != 0 {
		t.Errorf("the app's devices stayed after the failed import: %v", listed(devs))
	}
	if _, err := os.Stat(filepath.Join(data, appimport.HandoverFile)); !os.IsNotExist(err) {
		t.Errorf("the hand-over record stayed after the failed import: %v", err)
	}
	wantTCP(t, "after the failed import", r.tcpStatus(t), koewire.TcpStateAwaitingIdentity, addr)
	wantRefused(t, "after the failed import", addr)

	// The certificate's file back as it was, the next start has no
	// identity handed over and opens no TCP port.
	r.stopServe(t)
	if err := os.Remove(certPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	r = startHandover(t, data, handoverFlags(addr))
	if r.engine.handover.Imported() || r.engine.id.EngineID() != oldID || r.engine.tcpAddr != "" {
		t.Errorf("after a restart: imported %v, engine_id %s (want %s), TCP on %q", r.engine.handover.Imported(), r.engine.id.EngineID(), oldID, r.engine.tcpAddr)
	}
	wantTCP(t, "after a restart", r.tcpStatus(t), koewire.TcpStateAwaitingIdentity, addr)
	wantRefused(t, "after a restart", addr)
}

// TestReimportReplacesTheAppsDevices: imported with A and B, then again
// with A and a new C: B is no longer trusted (its connection closes and it
// comes back as an unknown client), C is, A stays the same, and the devices
// the engine paired itself do not change.
func TestReimportReplacesTheAppsDevices(t *testing.T) {
	addr := freeTCPAddr(t)
	wantLoopback(t, addr)
	r := startHandover(t, t.TempDir(), handoverFlags(addr))
	_, macCert := appfixture.MacIdentity(t)
	wantID := identity.EngineIDFor(macCert)
	devs := appfixture.Devices(t)
	own, err := testclient.NewCertificate("Mac mini")
	if err != nil {
		t.Fatal(err)
	}
	ownDev, err := r.engine.devices.Add("Mac mini", own.Certificate[0], "mac")
	if err != nil {
		t.Fatal(err)
	}
	rpctest.Decode[koewire.IdentityImportResult](t, r.macCall(t, koewire.MethodIdentityImport, appfixture.ImportParams(t, appfixture.TrustedDevices(t))))
	bConn, b := tlsAt(t, addr, &devs[1].TLS, macCert.Raw)
	wantDevice(t, "B after the first import", b, devs[1].ID, wantID)

	cCert, err := testclient.NewCertificate("iPhone nuevo")
	if err != nil {
		t.Fatal(err)
	}
	const cID = "3C2B1A09-8F7E-4D6C-9B5A-4E3F2A1B0C9D"
	file := appfixture.TrustedDevicesOf(t, appfixture.TrustedDeviceEntries(t)[0], appfixture.TrustedDevice(cID, "iPhone nuevo", cCert.Certificate[0], 790000000.25))
	res := rpctest.Decode[koewire.IdentityImportResult](t, r.macCall(t, koewire.MethodIdentityImport, appfixture.ImportParams(t, file)))
	if res.EngineID != wantID || res.Devices != 3 || res.DevicesAdded != 1 {
		t.Errorf("second import %s, want 3 devices, 1 added (C)", mustJSON(t, res))
	}
	wantTCP(t, "second import", res.Tcp, koewire.TcpStateListening, addr)
	wantGoingAway(t, "B's connection at the second import", bConn)

	_, b = tlsAt(t, addr, &devs[1].TLS, macCert.Raw)
	wantStranger(t, "B after the second import", b)
	_, c := tlsAt(t, addr, &cCert, macCert.Raw)
	wantDevice(t, "C after the second import", c, cID, wantID)
	_, a := tlsAt(t, addr, &devs[0].TLS, macCert.Raw)
	wantDevice(t, "A after the second import", a, devs[0].ID, wantID)
	_, o := tlsAt(t, addr, &own, macCert.Raw)
	wantDevice(t, "the engine's own device after the second import", o, ownDev.ID, wantID)

	got := r.devicesByID(t)
	if _, ok := got[appfixture.DeviceB]; ok || len(got) != 3 {
		t.Errorf("device.list after the second import: %s", mustJSON(t, got))
	}
	if g := got[devs[0].ID]; g.Name != devs[0].Name || g.PairedAt != devs[0].AddedAtMs {
		t.Errorf("A in device.list: %s", mustJSON(t, g))
	}
	if g, ok := got[ownDev.ID]; !ok || g.Name != "Mac mini" {
		t.Errorf("the engine's own device after the second import: %s", mustJSON(t, got))
	}
	if g := got[cID]; g.Name != "iPhone nuevo" || g.PairedAt != time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()+790000000250 {
		t.Errorf("C in device.list: %s", mustJSON(t, g))
	}
}
