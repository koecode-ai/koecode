// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/cpace"
	"koecode.ai/engine/internal/enginename"
	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// pairingFixture is a fixture whose server has a Pairing.
type pairingFixture struct {
	*fixture
	pairing *pairing.Pairing
	port    atomic.Int32

	mu     sync.Mutex
	paired []identity.Device
}

func newPairingFixture(t *testing.T, edit func(*pairing.Config)) *pairingFixture {
	t.Helper()
	return newPairingFixtureServer(t, edit, nil)
}

// newPairingFixtureServer is newPairingFixture with editServer, when not
// nil, applied to the server's config last.
func newPairingFixtureServer(t *testing.T, edit func(*pairing.Config), editServer func(*server.Config)) *pairingFixture {
	t.Helper()
	pf := &pairingFixture{}
	f := newFixture(t, func(cfg *server.Config) {
		// The server and the pairing share the name, as in `koecode serve`.
		cfg.Names = enginename.InMemory(cfg.EngineName)
		pc := pairing.Config{
			Identity:   cfg.Identity,
			Devices:    cfg.Devices,
			EngineName: cfg.Names.Name,
			Direct: func() (int, []string) {
				port := int(pf.port.Load())
				found := pairlink.LinkHosts{IPs: []string{"192.0.2.1"}, Hostname: "test-host"}
				return port, pairlink.HostsForLink(found.Addresses(true, port, "box.example.org"), port)
			},
			OnPaired: func(d identity.Device) {
				pf.mu.Lock()
				pf.paired = append(pf.paired, d)
				pf.mu.Unlock()
			},
		}
		if edit != nil {
			edit(&pc)
		}
		if pc.Logger != nil {
			cfg.Logger = pc.Logger // the server's log too
		}
		p, err := pairing.New(pc)
		if err != nil {
			t.Fatal(err)
		}
		pf.pairing = p
		cfg.Pairing = p
		if editServer != nil {
			editServer(cfg)
		}
	})
	pf.fixture = f
	// Pairing is over TCP: its listener is open from the start.
	_, port, _ := net.SplitHostPort(f.tcpAddr(t))
	n, _ := strconv.Atoi(port)
	pf.port.Store(int32(n))
	return pf
}

// openWindow opens the pairing window by pairing.open on the local socket,
// as koecode pair does.
func (f *pairingFixture) openWindow(t *testing.T) koewire.PairingOpenResult {
	t.Helper()
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	res, err := koewire.RPCPairingOpen.ParseResult(c.Call(koewire.MethodPairingOpen, nil))
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	return *res
}

// tlsOptions dials the TLS listener newPairingFixture opened.
func (f *pairingFixture) tlsOptions(cert *tls.Certificate) testclient.Options {
	return testclient.Options{Addr: f.addr, Certificate: cert, FP: f.id.FingerprintHex()}
}

func newCert(t *testing.T, name string) tls.Certificate {
	t.Helper()
	c, err := testclient.NewCertificate(name)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// claimRequest is what a client claims a pairing with: the PIN the engine
// shows, or the token of its pairing link.
type claimRequest struct {
	PIN, Token, DeviceName string
}

// claim runs the app's pairing flow in KoeWire on a TLS connection (opts must
// carry a certificate the engine does not trust yet): auth_status
// pairing_required, hello, an unauthenticated welcome and claimOn. It
// returns the result, after the engine closed the connection, or its error.
func claim(t *testing.T, opts testclient.Options, req claimRequest) (*koewire.PairingClaimResult, *koewire.RPCError) {
	t.Helper()
	raw, err := testclient.Dial(ctxT(t), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if st, _ := authStatus(t, raw); st.Authenticated || st.Reason == nil || *st.Reason != koewire.AuthStatusReasonPairingRequired {
		t.Fatalf("auth_status %+v, want pairing_required", st)
	}
	c := welcomeKoeWire(t, raw, false)
	if c.Welcome.Authenticated {
		t.Fatalf("welcome %+v, want unauthenticated", c.Welcome)
	}
	return claimOn(t, c, req)
}

// claimOn pairs on the unauthenticated connection c: pairing.claim with the
// token, or pairing.pin_exchange and pairing.pin_confirm with the PIN; a
// claim that pairs is followed by the engine's close.
func claimOn(t *testing.T, c *testclient.KoeWire, req claimRequest) (*koewire.PairingClaimResult, *koewire.RPCError) {
	t.Helper()
	info := koewire.ClientInfo{Kind: koewire.ClientKindIos, DeviceName: req.DeviceName, AppVersion: "1.0"}
	var out koewire.PairingClaimResult
	if req.Token == "" {
		var e *koewire.RPCError
		if out, e = c.ClaimPIN(req.PIN, info); e != nil {
			if e.Message == "" {
				t.Errorf("pairing by PIN error %s without a message", e.Code)
			}
			return nil, e
		}
	} else {
		res := c.Call(koewire.MethodPairingClaim, &koewire.PairingClaimParams{DeviceName: req.DeviceName, Client: info, Token: req.Token})
		if res.Error != nil {
			if res.Error.Message == "" {
				t.Errorf("pairing.claim error %s without a message", res.Error.Code)
			}
			return nil, res.Error
		}
		claimed, err := koewire.RPCPairingClaim.ParseResult(res)
		if err != nil {
			t.Fatal(err)
		}
		out = *claimed
	}
	if _, err := c.WaitClosed(ctxT(t)); err != nil {
		t.Fatalf("the engine did not close the connection after pairing: %v", err)
	}
	return &out, nil
}

// wantClaimError checks that a claim failed with code.
func wantClaimError(t *testing.T, out *koewire.PairingClaimResult, e *koewire.RPCError, code koewire.RPCErrorCode) {
	t.Helper()
	if out != nil || e == nil || e.Code != code {
		t.Fatalf("pairing.claim %+v (error %+v), want %s", out, e, code)
	}
}

// expectAuthenticated dials with cert and checks that mTLS authenticates it
// as the device named name.
func (f *pairingFixture) expectAuthenticated(t *testing.T, cert *tls.Certificate, name string) *testclient.KoeWire {
	t.Helper()
	raw := f.dialTLS(t, cert)
	if st, _ := authStatus(t, raw); !st.Authenticated {
		t.Fatalf("reconnection auth_status %+v, want authenticated", st)
	}
	c := welcomeKoeWire(t, raw, true)
	if !c.Welcome.Authenticated || c.Welcome.DeviceID == nil {
		t.Fatalf("reconnection welcome %+v, want authenticated", c.Welcome)
	}
	if d, ok := f.devices.Get(*c.Welcome.DeviceID); !ok || d.Name != name {
		t.Fatalf("authenticated as %+v, want %q", d, name)
	}
	return c
}

func TestPairingByPIN(t *testing.T) {
	f := newPairingFixture(t, nil)
	win := f.openWindow(t)
	if len(win.Pin) != 6 || strings.Trim(win.Pin, "0123456789") != "" {
		t.Fatalf("pin %q is not 6 digits", win.Pin)
	}
	if until := time.Until(time.UnixMilli(win.ExpiresAt)); until < 4*time.Minute || until > 5*time.Minute+time.Second {
		t.Errorf("window expires in %v, want 5 min", until)
	}

	cert := newCert(t, "iphone")
	ok, e := claim(t, f.tlsOptions(&cert), claimRequest{PIN: win.Pin, DeviceName: "iPhone de prueba"})
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(ok.EngineCertificate, f.id.CertificateDER()) {
		t.Error("engine_certificate is not the engine's DER")
	}
	if ok.Engine.EngineID != f.id.EngineID() || ok.Engine.EngineName != "test-engine" {
		t.Errorf("engine %+v", ok.Engine)
	}
	dev, found := f.devices.Get(ok.DeviceID)
	if !found || dev.Name != "iPhone de prueba" || !bytes.Equal(dev.CertificateDER, cert.Certificate[0]) {
		t.Fatalf("stored device %+v found=%v", dev, found)
	}
	if _, open := f.pairing.Current(); open {
		t.Error("window still open after pairing")
	}
	f.mu.Lock()
	n := len(f.paired)
	f.mu.Unlock()
	if n != 1 {
		t.Errorf("OnPaired called %d times", n)
	}

	// The client reconnects with the same certificate: mTLS authenticates it.
	if c := f.expectAuthenticated(t, &cert, "iPhone de prueba"); *c.Welcome.DeviceID != ok.DeviceID {
		t.Errorf("welcome device %s, want %s", *c.Welcome.DeviceID, ok.DeviceID)
	}

	// The PIN is spent with the window.
	other := newCert(t, "other")
	out, e := claim(t, f.tlsOptions(&other), claimRequest{PIN: win.Pin, DeviceName: "x"})
	wantClaimError(t, out, e, koewire.RPCErrorCodePairingClosed)
}

// A device paired without a name (none, blanks or control
// characters) is stored and listed without one; the engine invents none.
func TestPairingWithoutNameKeepsItEmpty(t *testing.T) {
	f := newPairingFixture(t, nil)
	unnamed := map[string]bool{}
	for i, name := range []string{"", "   ", "\x00\t\x7f"} {
		win := f.openWindow(t)
		cert := newCert(t, "unnamed-"+strconv.Itoa(i))
		ok, e := claim(t, f.tlsOptions(&cert), claimRequest{PIN: win.Pin, DeviceName: name})
		if e != nil {
			t.Fatalf("claim with name %q: %+v", name, e)
		}
		if dev, found := f.devices.Get(ok.DeviceID); !found || dev.Name != "" {
			t.Errorf("stored device %+v found=%v, want no name", dev, found)
		}
		unnamed[ok.DeviceID] = true
	}

	admin := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	list, err := koewire.RPCDeviceList.ParseResult(admin.Call(koewire.MethodDeviceList, nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Devices) != len(unnamed) {
		t.Fatalf("device.list %+v", list.Devices)
	}
	for _, d := range list.Devices {
		if !unnamed[d.DeviceID] || d.Name != "" {
			t.Errorf("listed %+v, want no name", d)
		}
	}
}

func TestPairingByLinkToken(t *testing.T) {
	f := newPairingFixture(t, nil)
	win := f.openWindow(t)
	link, err := pairlink.ParseLink(win.Link)
	if err != nil {
		t.Fatalf("link %q: %v", win.Link, err)
	}
	if !reflect.DeepEqual(link.Hosts, []string{"test-host.local", "test-host", "box.example.org", "192.0.2.1"}) || link.Port != int(f.port.Load()) ||
		link.FP != f.id.FingerprintHex() || link.Name != "test-engine" || len(link.Token) != 22 {
		t.Fatalf("link %+v", link)
	}
	if strings.Contains(win.Link, win.Pin) {
		t.Error("the link carries the PIN")
	}

	// The client trusts the engine by the link's fp alone.
	cert := newCert(t, "android")
	opts := testclient.Options{Addr: f.addr, Certificate: &cert, FP: link.FP}
	if _, e := claim(t, opts, claimRequest{Token: link.Token, DeviceName: "Pixel"}); e != nil {
		t.Fatal(e)
	}
	f.expectAuthenticated(t, &cert, "Pixel")

	// The token is single-use.
	again := newCert(t, "again")
	opts.Certificate = &again
	if out, e := claim(t, opts, claimRequest{Token: link.Token, DeviceName: "x"}); e == nil {
		t.Fatalf("the token paired twice: %+v", out)
	}
	if len(f.devices.List()) != 1 {
		t.Errorf("%d devices stored", len(f.devices.List()))
	}
}

func TestPairingWrongTokenFails(t *testing.T) {
	f := newPairingFixture(t, nil)
	f.openWindow(t)
	cert := newCert(t, "x")
	out, e := claim(t, f.tlsOptions(&cert), claimRequest{Token: "AAAAAAAAAAAAAAAAAAAAAA", DeviceName: "x"})
	wantClaimError(t, out, e, koewire.RPCErrorCodeInvalidCredentials)
	if _, open := f.pairing.Current(); !open {
		t.Error("one wrong token closed the window")
	}
}

func TestWrongPINFiveTimesClosesWindow(t *testing.T) {
	// All test clients come from 127.0.0.1: lift the per-address limit to
	// see the total one.
	f := newPairingFixture(t, func(pc *pairing.Config) { pc.MaxFailuresPerIP = 100 })
	win := f.openWindow(t)
	wrong := "000000"
	if win.Pin == wrong {
		wrong = "111111"
	}
	cert := newCert(t, "attacker")
	raw := f.dialTLS(t, &cert)
	authStatus(t, raw)
	c := welcomeKoeWire(t, raw, false)
	for i := 1; i <= 5; i++ {
		if _, open := f.pairing.Current(); !open {
			t.Fatalf("window closed after %d failures", i-1)
		}
		out, e := claimOn(t, c, claimRequest{PIN: wrong, DeviceName: "x"})
		wantClaimError(t, out, e, koewire.RPCErrorCodeInvalidCredentials)
	}
	if _, open := f.pairing.Current(); open {
		t.Fatal("window open after 5 wrong PINs")
	}
	// Not even the right PIN pairs now.
	out, e := claimOn(t, c, claimRequest{PIN: win.Pin, DeviceName: "x"})
	wantClaimError(t, out, e, koewire.RPCErrorCodePairingClosed)
	if len(f.devices.List()) != 0 {
		t.Error("a device was stored")
	}
}

func TestWrongPINThreeTimesBlocksTheAddress(t *testing.T) {
	f := newPairingFixture(t, nil)
	win := f.openWindow(t)
	wrong := "000000"
	if win.Pin == wrong {
		wrong = "111111"
	}
	cert := newCert(t, "attacker")
	for i := 0; i < 3; i++ {
		out, e := claim(t, f.tlsOptions(&cert), claimRequest{PIN: wrong, DeviceName: "x"})
		wantClaimError(t, out, e, koewire.RPCErrorCodeInvalidCredentials)
	}
	out, e := claim(t, f.tlsOptions(&cert), claimRequest{PIN: win.Pin, DeviceName: "x"})
	wantClaimError(t, out, e, koewire.RPCErrorCodeRateLimited)
	if _, open := f.pairing.Current(); !open {
		t.Error("3 failures closed the window for everybody")
	}
}

func TestPairingWindowExpiresAndIsReplaced(t *testing.T) {
	var mu sync.Mutex
	now := time.Now()
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	f := newPairingFixture(t, func(pc *pairing.Config) { pc.Now = clock })

	first := f.openWindow(t)
	second := f.openWindow(t)
	if first.Pin == second.Pin && first.Link == second.Link {
		t.Error("reopening kept the same PIN and token")
	}
	cur, open := f.pairing.Current()
	if !open || cur.PIN != second.Pin {
		t.Fatal("the second window is not the open one")
	}

	mu.Lock()
	now = now.Add(pairing.DefaultWindow)
	mu.Unlock()
	cert := newCert(t, "late")
	out, e := claim(t, f.tlsOptions(&cert), claimRequest{PIN: second.Pin, DeviceName: "x"})
	wantClaimError(t, out, e, koewire.RPCErrorCodePairingClosed)

	// pairing.close closes a window at once.
	f.openWindow(t)
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	if res := c.Call(koewire.MethodPairingClose, nil); res.Error != nil {
		t.Fatal(res.Error)
	}
	if _, open := f.pairing.Current(); open {
		t.Error("pairing.close left the window open")
	}
}

// pairDevice pairs a new certificate by PIN and returns it with its id.
func (f *pairingFixture) pairDevice(t *testing.T, name string) (tls.Certificate, string) {
	t.Helper()
	win := f.openWindow(t)
	cert := newCert(t, name)
	ok, e := claim(t, f.tlsOptions(&cert), claimRequest{PIN: win.Pin, DeviceName: name})
	if e != nil {
		t.Fatal(e)
	}
	return cert, ok.DeviceID
}

func TestRevokeClosesLiveConnectionAndRejectsTheCertificate(t *testing.T) {
	f := newPairingFixture(t, nil)
	cert, id := f.pairDevice(t, "lost phone")
	keep, keepID := f.pairDevice(t, "kept phone")
	phone := f.expectAuthenticated(t, &cert, "lost phone")
	kept := f.expectAuthenticated(t, &keep, "kept phone")

	admin := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	list, err := koewire.RPCDeviceList.ParseResult(admin.Call(koewire.MethodDeviceList, nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Devices) != 2 || list.Devices[0].DeviceID != id || !list.Devices[0].Connected || list.Devices[0].Name != "lost phone" ||
		list.Devices[0].PairedAt == 0 || list.Devices[0].LastSeenAt == nil {
		t.Fatalf("device.list %+v", list.Devices)
	}

	start := time.Now()
	admin.SendKoeWire(koewire.RPCDeviceRevoke.NewCall("r1", &koewire.DeviceRevokeParams{DeviceID: id}))
	cl, _ := testclient.ExpectKoeWire[koewire.Close](t, phone, nil)
	if cl.Code != koewire.CloseCodeRevoked {
		t.Errorf("close %+v, want revoked", cl)
	}
	if _, err := phone.WaitClosed(testutil.Context(t, time.Second)); err != nil {
		t.Fatal("connection still open 1 s after the revocation:", err)
	}
	if d := time.Since(start); d >= time.Second {
		t.Fatalf("revocation took %v", d)
	}
	t.Logf("revoked and closed in %v", time.Since(start))
	if res, _ := testclient.ExpectKoeWire(t, admin, func(r *koewire.RPCResult) bool { return r.ID == "r1" }); res.Error != nil {
		t.Fatalf("device.revoke result %+v", res.Error)
	}

	// The other device stays.
	if res := kept.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Fatalf("the other device: %+v", res.Error)
	}

	// The revoked certificate is a stranger again: it may only pair.
	again := f.dialTLS(t, &cert)
	st, _ := authStatus(t, again)
	if st.Authenticated || st.Reason == nil || *st.Reason != koewire.AuthStatusReasonPairingRequired {
		t.Fatalf("revoked certificate: auth_status %+v", st)
	}

	list, _ = koewire.RPCDeviceList.ParseResult(admin.Call(koewire.MethodDeviceList, nil))
	if len(list.Devices) != 1 || list.Devices[0].DeviceID != keepID {
		t.Errorf("devices after revoke %+v", list.Devices)
	}
	res := admin.Call(koewire.MethodDeviceRevoke, &koewire.DeviceRevokeParams{DeviceID: id})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Errorf("revoking twice: %+v", res)
	}
}

func TestPairingRPCWithoutPairing(t *testing.T) {
	f := newFixture(t, nil)
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	res := c.Call(koewire.MethodPairingOpen, nil)
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnavailable {
		t.Errorf("pairing.open without pairing: %+v", res)
	}
	// A method no handler registered (no Dispatcher here) is answered
	// unknown_method by the registry.
	res = c.Call(koewire.MethodEngineInfo, nil)
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnknownMethod {
		t.Errorf("engine.info without a Dispatcher: %+v", res)
	}
}

// With no TCP listener (serve --listen none) there is no port for the link,
// and no device could pair: pairing.open says so.
func TestPairingOpenWithoutListener(t *testing.T) {
	f := newPairingFixture(t, nil)
	f.port.Store(0)
	if _, err := f.pairing.Open(ctxT(t)); !errors.Is(err, pairing.ErrNoListener) {
		t.Fatalf("Open without a port: %v, want ErrNoListener", err)
	}
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	res := c.Call(koewire.MethodPairingOpen, nil)
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnavailable || res.Error.Message == "" {
		t.Fatalf("pairing.open without a listener: %+v (error %+v)", res, res.Error)
	}
	if _, open := f.pairing.Current(); open {
		t.Fatal("a window was opened")
	}
}

// Without a TCP port (connections from the local network off), a window
// opened for Tailcat's link has no PIN, which only pairs over the local
// network, and its link no hosts; no PIN exchange starts against it. With
// the port back, the next window has its PIN again.
func TestPairingWithoutAPortHasNoPIN(t *testing.T) {
	f := newPairingFixture(t, func(pc *pairing.Config) {
		pc.Tailcat = func(context.Context, bool) (string, string) { return "100.64.0.7", "running" }
	})
	f.port.Store(0)
	win, err := f.pairing.Open(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	// The link as it goes: the test's Tailcat address is no real one, which
	// pairlink.ParseLink would refuse.
	link, err := url.Parse(win.Link)
	if err != nil {
		t.Fatal(err)
	}
	if q := link.Query(); win.PIN != "" || q.Get("h") != "" || q.Get("p") != "" || q.Get("tc") != "100.64.0.7" {
		t.Fatalf("window without a port: PIN %q, link %s", win.PIN, win.Link)
	}
	_, err = f.pairing.StartPIN(pairing.PINExchange{
		SID: randomBytes(t, cpace.SIDSize), Share: randomBytes(t, 32), DeviceName: "x",
		ServerCertificateDER: f.id.CertificateDER(), CertificateDER: f.id.CertificateDER(),
		Remote: "192.0.2.1:50000", Client: "c1",
	})
	if !errors.Is(err, pairing.ErrClosed) {
		t.Fatalf("a PIN exchange against a window without a PIN: %v, want ErrClosed", err)
	}
	f.port.Store(8765)
	if win, err = f.pairing.Open(ctxT(t)); err != nil || len(win.PIN) != 6 {
		t.Fatalf("window with a port: PIN %q, %v", win.PIN, err)
	}
}

func TestPINAndTokenNotLogged(t *testing.T) {
	var buf safeBuffer
	f := newPairingFixture(t, func(pc *pairing.Config) { pc.Logger = newTextLogger(&buf) })
	win := f.openWindow(t)
	link, _ := pairlink.ParseLink(win.Link)
	cert := newCert(t, "x")
	claim(t, f.tlsOptions(&cert), claimRequest{PIN: "999999x", DeviceName: "x"})

	// The right PIN, with a sid and a scalar the test knows: it can then
	// compute what both sides derive (the engine's own scalar stays inside
	// it, but K, ISK and mac_key are the same on both sides).
	sid, ya := randomBytes(t, cpace.SIDSize), randomBytes(t, 32)
	rec := f.recordExchange(t, win.Pin, true, true, io.MultiReader(bytes.NewReader(sid), bytes.NewReader(ya)))
	f.expectAuthenticated(t, &rec.cert, "iPhone")
	s := newOracleSession(t, win.Pin, f.id.CertificateDER(), rec.cert.Certificate[0], sid, ya, rec.shareA, rec.shareB, true)
	if !bytes.Equal(oracleX25519(t, ya, s.g), rec.shareA) || !bytes.Equal(s.tb, rec.result.Confirmation) {
		t.Fatal("the oracle's values are not the exchange's")
	}

	log := buf.String()
	if !strings.Contains(log, "device paired") || !strings.Contains(log, "device connected") {
		t.Fatalf("log does not record the pairing:\n%s", log)
	}
	for _, secret := range []string{win.Pin, link.Token, "999999x"} {
		if strings.Contains(log, secret) {
			t.Errorf("log contains a secret %q:\n%s", secret, log)
		}
	}
	s256, s512 := sha256.Sum256([]byte(win.Pin)), sha512.Sum512([]byte(win.Pin))
	wantAbsent(t, [][]byte{[]byte(log)}, map[string][]byte{
		"SHA-256(PIN)": s256[:], "SHA-512(PIN)": s512[:], "the client's scalar": ya,
		"g": s.g, "K": s.k, "ISK": s.isk, "mac_key": s.macKey,
	})
	if t.Failed() {
		t.Logf("log:\n%s", log)
	}
}

// safeBuffer is a bytes.Buffer for a logger written from several goroutines.
type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newTextLogger(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

// Without a TCP port the tunnel is the only way to pair, so the window
// waits for it. With TCP only the refresh waits for the relay.
func TestPairingWithoutAPortWaitsForTheTunnel(t *testing.T) {
	var waited []bool
	f := newPairingFixture(t, func(pc *pairing.Config) {
		pc.Tailcat = func(_ context.Context, wait bool) (string, string) {
			waited = append(waited, wait)
			if !wait {
				return "", "starting"
			}
			return "100.64.0.7", "running"
		}
	})
	f.port.Store(0)
	win, err := f.pairing.Open(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	if link, err := url.Parse(win.Link); err != nil || link.Query().Get("tc") != "100.64.0.7" {
		t.Fatalf("window without a port: link %s, %v", win.Link, err)
	}
	f.port.Store(8765)
	if win, err = f.pairing.Open(ctxT(t)); err != nil || len(win.PIN) != 6 {
		t.Fatalf("window with a port: PIN %q, %v", win.PIN, err)
	}
	if link, err := url.Parse(win.Link); err != nil || link.Query().Get("tc") != "" {
		t.Fatalf("window with a port and the tunnel starting: link %s, %v", win.Link, err)
	}
	updated, ok := f.pairing.Refresh(ctxT(t), win.Link)
	if !ok || win.RelayState != "starting" || updated.RelayState != "running" || updated.Token != win.Token {
		t.Fatal("refresh did not complete the pending window")
	}
	if _, ok := f.pairing.Refresh(ctxT(t), win.Link); ok {
		t.Fatal("stale refresh accepted")
	}
	if !slices.Equal(waited, []bool{true, false, true}) {
		t.Fatalf("waited for the tunnel: %v, want [true false true]", waited)
	}
}

// TestRevokeWithNoHandler revokes a device on a server given no Handler, as
// the command line's tests start one: the device leaves the store and the
// revocation answers, instead of an internal error from the Handler that is
// told the device is gone.
func TestRevokeWithNoHandler(t *testing.T) {
	var id string
	srv, _ := testclient.LocalServerWith(t, func(c *server.Config) {
		cert, err := testclient.NewCertificate("phone")
		if err != nil {
			t.Fatal(err)
		}
		dev, err := c.Devices.Add("Phone", cert.Certificate[0], "ios")
		if err != nil {
			t.Fatal(err)
		}
		id = dev.ID
	})
	dev, ok, err := srv.RevokeDevice(id)
	if err != nil || !ok || dev.Name != "Phone" {
		t.Fatalf("RevokeDevice: %+v, %v, %v", dev, ok, err)
	}
	if _, ok, _ := srv.RevokeDevice(id); ok {
		t.Fatal("the device is still in the store")
	}
}
