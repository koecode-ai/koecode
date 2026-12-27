// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/cpace"
	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// pinConn is an unauthenticated KoeWire connection with a certificate the engine
// does not trust yet, ready for pairing.pin_exchange.
func (f *pairingFixture) pinConn(t *testing.T, name string) (*testclient.KoeWire, []byte) {
	t.Helper()
	cert := newCert(t, name)
	raw := f.dialTLS(t, &cert)
	if st, _ := authStatus(t, raw); st.Authenticated {
		t.Fatalf("auth_status %+v, want unauthenticated", st)
	}
	c := welcomeKoeWire(t, raw, false)
	if c.Welcome.Authenticated {
		t.Fatalf("welcome %+v, want unauthenticated", c.Welcome)
	}
	return c, cert.Certificate[0]
}

func pinExchangeParams(a *cpace.Initiator, name string) *koewire.PairingPinExchangeParams {
	return &koewire.PairingPinExchangeParams{Sid: a.SID(), Share: a.Share(), DeviceName: name,
		Client: koewire.ClientInfo{Kind: koewire.ClientKindIos, DeviceName: name, AppVersion: "1.0"}}
}

// TestPINExchangeHandlers runs pairing.pin_exchange and pairing.pin_confirm
// against the server: the engine's Tb verifies, the device is stored with
// the connection's certificate and the engine closes the connection after
// the answer.
func TestPINExchangeHandlers(t *testing.T) {
	f := newPairingFixture(t, nil)
	win := f.openWindow(t)
	c, clientDER := f.pinConn(t, "iphone")

	a, err := cpace.NewInitiator(win.Pin, f.id.CertificateDER(), clientDER, nil)
	if err != nil {
		t.Fatal(err)
	}
	ex, err := koewire.RPCPairingPinExchange.ParseResult(c.Call(koewire.MethodPairingPinExchange, pinExchangeParams(a, "iPhone")))
	if err != nil {
		t.Fatal(err)
	}
	ta, err := a.Confirm(ex.Share)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := koewire.RPCPairingPinConfirm.ParseResult(c.Call(koewire.MethodPairingPinConfirm, &koewire.PairingPinConfirmParams{Confirmation: ta}))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Verify(ok.Confirmation); err != nil {
		t.Fatalf("the engine's confirmation does not verify: %v", err)
	}
	if !bytes.Equal(ok.EngineCertificate, f.id.CertificateDER()) {
		t.Error("engine_certificate is not the engine's DER")
	}
	dev, found := f.devices.Get(ok.DeviceID)
	if !found || dev.Name != "iPhone" || !bytes.Equal(dev.CertificateDER, clientDER) {
		t.Fatalf("stored device %+v found=%v", dev, found)
	}
	if _, err := c.WaitClosed(ctxT(t)); err != nil {
		t.Fatalf("the engine did not close the connection after pairing: %v", err)
	}
	if _, open := f.pairing.Current(); open {
		t.Error("window still open after pairing")
	}
}

// TestPINExchangeOutOfOrder: a confirmation with no exchange pending and a
// second exchange while one is pending are invalid_params; the pending one
// is spent, and a wrong confirmation is invalid_credentials (edge cases).
func TestPINExchangeOutOfOrder(t *testing.T) {
	f := newPairingFixture(t, nil)
	win := f.openWindow(t)
	c, clientDER := f.pinConn(t, "iphone")

	wantCode := func(res *koewire.RPCResult, code koewire.RPCErrorCode) {
		t.Helper()
		if res.Error == nil || res.Error.Code != code {
			t.Fatalf("result %+v, want %s", res, code)
		}
	}
	wantCode(c.Call(koewire.MethodPairingPinConfirm, &koewire.PairingPinConfirmParams{Confirmation: make([]byte, 64)}), koewire.RPCErrorCodeInvalidParams)

	a, err := cpace.NewInitiator(win.Pin, f.id.CertificateDER(), clientDER, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res := c.Call(koewire.MethodPairingPinExchange, pinExchangeParams(a, "iPhone")); res.Error != nil {
		t.Fatal(res.Error)
	}
	// A second exchange: invalid_params, and the first is gone with it.
	wantCode(c.Call(koewire.MethodPairingPinExchange, pinExchangeParams(a, "iPhone")), koewire.RPCErrorCodeInvalidParams)
	wantCode(c.Call(koewire.MethodPairingPinConfirm, &koewire.PairingPinConfirmParams{Confirmation: make([]byte, 64)}), koewire.RPCErrorCodeInvalidParams)

	// A wrong PIN: invalid_credentials, the connection stays.
	b, err := cpace.NewInitiator(wrongPIN(win.Pin), f.id.CertificateDER(), clientDER, nil)
	if err != nil {
		t.Fatal(err)
	}
	ex, err := koewire.RPCPairingPinExchange.ParseResult(c.Call(koewire.MethodPairingPinExchange, pinExchangeParams(b, "iPhone")))
	if err != nil {
		t.Fatal(err)
	}
	tb, err := b.Confirm(ex.Share)
	if err != nil {
		t.Fatal(err)
	}
	wantCode(c.Call(koewire.MethodPairingPinConfirm, &koewire.PairingPinConfirmParams{Confirmation: tb}), koewire.RPCErrorCodeInvalidCredentials)
	if n := len(f.devices.List()); n != 0 {
		t.Errorf("%d devices stored", n)
	}
	if _, open := f.pairing.Current(); !open {
		t.Error("the window closed after two failed attempts")
	}
}

// wrongPIN is a 6-digit PIN other than pin.
func wrongPIN(pin string) string {
	if pin == "000000" {
		return "111111"
	}
	return "000000"
}

// recordedExchange is a PIN exchange as it travelled: every frame both ways
// from pairing.pin_exchange on, as written and read on the socket, with the
// public values of the exchange.
type recordedExchange struct {
	frames              [][]byte
	cert                tls.Certificate
	sid, shareA, shareB []byte
	result              *koewire.PairingPinConfirmResult
}

// recordExchange runs pairing.pin_exchange (and pairing.pin_confirm when
// confirm) with pin on a new connection in MessagePack or JSON. random
// draws the client's sid and scalar (crypto/rand when nil).
func (f *pairingFixture) recordExchange(t *testing.T, pin string, binary, confirm bool, random io.Reader) recordedExchange {
	t.Helper()
	var (
		mu        sync.Mutex
		rec       recordedExchange
		recording bool
	)
	rec.cert = newCert(t, "recorded")
	raw, err := testclient.Dial(ctxT(t), testclient.Options{Addr: f.tcpAddr(t), Certificate: &rec.cert, FP: f.id.FingerprintHex(),
		OnFrame: func(b []byte) {
			mu.Lock()
			defer mu.Unlock()
			if recording {
				rec.frames = append(rec.frames, bytes.Clone(b))
			}
		}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	authStatus(t, raw)
	c := welcomeKoeWire(t, raw, binary)
	mu.Lock()
	recording = true
	mu.Unlock()

	call := func(id, method string, params any) *koewire.RPCResult {
		t.Helper()
		m, _ := koewire.ToMap(params)
		fr := koewire.NewFrame(&koewire.RPC{ID: id, Method: method, Params: m})
		encode := koewire.EncodeJSON
		if binary {
			encode = koewire.Encode
		}
		data, err := encode(fr)
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		rec.frames = append(rec.frames, data)
		mu.Unlock()
		if err := c.SendRaw(ctxT(t), data, binary); err != nil {
			t.Fatal(err)
		}
		res, _ := testclient.ExpectKoeWire(t, c, func(r *koewire.RPCResult) bool { return r.ID == id })
		return res
	}
	a, err := cpace.NewInitiator(pin, f.id.CertificateDER(), rec.cert.Certificate[0], random)
	if err != nil {
		t.Fatal(err)
	}
	ex, err := koewire.RPCPairingPinExchange.ParseResult(call("x1", koewire.MethodPairingPinExchange, pinExchangeParams(a, "iPhone")))
	if err != nil {
		t.Fatal(err)
	}
	rec.sid, rec.shareA, rec.shareB = a.SID(), a.Share(), ex.Share
	if confirm {
		ta, err := a.Confirm(ex.Share)
		if err != nil {
			t.Fatal(err)
		}
		ok, err := koewire.RPCPairingPinConfirm.ParseResult(call("x2", koewire.MethodPairingPinConfirm, &koewire.PairingPinConfirmParams{Confirmation: ta}))
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Verify(ok.Confirmation); err != nil {
			t.Fatal(err)
		}
		rec.result = ok
		if _, err := c.WaitClosed(ctxT(t)); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	rec.frames = slices.Clone(rec.frames)
	return rec
}

// encodings are the ways a secret could show in a frame or a log line.
func encodings(b []byte) [][]byte {
	return [][]byte{b, []byte(hex.EncodeToString(b)), []byte(strings.ToUpper(hex.EncodeToString(b))),
		[]byte(base64.StdEncoding.EncodeToString(b)), []byte(base64.RawStdEncoding.EncodeToString(b)),
		[]byte(base64.URLEncoding.EncodeToString(b)), []byte(base64.RawURLEncoding.EncodeToString(b))}
}

// foundIn is whether s, in any of its encodings, is in one of haystacks.
func foundIn(haystacks [][]byte, s []byte) bool {
	for _, enc := range encodings(s) {
		for _, h := range haystacks {
			if bytes.Contains(h, enc) {
				return true
			}
		}
	}
	return false
}

// wantAbsent fails when any of secrets, in any of its encodings, is in one
// of haystacks.
func wantAbsent(t *testing.T, haystacks [][]byte, secrets map[string][]byte) {
	t.Helper()
	for name, s := range secrets {
		if foundIn(haystacks, s) {
			t.Errorf("%s found", name)
		}
	}
}

// keysOf is the sorted keys of m.
func keysOf(m map[string]any) []string {
	return slices.Sorted(maps.Keys(m))
}

// TestPINExchangeFramesCarryNoPIN: what the network sees of an exchange, in
// MessagePack and in JSON, holds neither the PIN nor its SHA-256 or SHA-512
// nor the generator g it gives, and its only exchange fields are sid, share
// and confirmation (next to the device's name and client, and the result
// pairing.claim has always had). Two exchanges with the same PIN show
// different shares on both sides.
func TestPINExchangeFramesCarryNoPIN(t *testing.T) {
	f := newPairingFixture(t, nil)
	win := f.openWindow(t)
	cut := f.recordExchange(t, win.Pin, true, false, nil) // dropped after pin_exchange
	paired := f.recordExchange(t, win.Pin, false, true, nil)
	if paired.result == nil || len(f.devices.List()) != 1 {
		t.Fatal("the second exchange did not pair")
	}
	if bytes.Equal(cut.shareA, paired.shareA) || bytes.Equal(cut.shareB, paired.shareB) || bytes.Equal(cut.sid, paired.sid) {
		t.Error("two exchanges with the same PIN repeat a share or a sid")
	}

	win2 := f.openWindow(t)
	binary := f.recordExchange(t, win2.Pin, true, true, nil)

	for _, tc := range []struct {
		name string
		pin  string
		rec  recordedExchange
	}{{"cut, MessagePack", win.Pin, cut}, {"paired, JSON", win.Pin, paired}, {"paired, MessagePack", win2.Pin, binary}} {
		t.Run(tc.name, func(t *testing.T) {
			s256, s512 := sha256.Sum256([]byte(tc.pin)), sha512.Sum512([]byte(tc.pin))
			wantAbsent(t, tc.rec.frames, map[string][]byte{
				"the PIN":      []byte(tc.pin),
				"SHA-256(PIN)": s256[:],
				"SHA-512(PIN)": s512[:],
				"g":            oracleGenerator(tc.pin, f.id.CertificateDER(), tc.rec.cert.Certificate[0], tc.rec.sid),
			})
			// The search finds what does travel: the shares.
			if !foundIn(tc.rec.frames, tc.rec.shareA) || !foundIn(tc.rec.frames, tc.rec.shareB) {
				t.Fatal("the shares are not found in the recorded frames: the search is blind")
			}
			want := map[string][]string{
				"rpc " + koewire.MethodPairingPinExchange:    {"client", "device_name", "share", "sid"},
				"result " + koewire.MethodPairingPinExchange: {"share"},
				"rpc " + koewire.MethodPairingPinConfirm:     {"confirmation"},
				"result " + koewire.MethodPairingPinConfirm:  {"confirmation", "device_id", "engine", "engine_certificate"},
			}
			methods := map[string]string{"x1": koewire.MethodPairingPinExchange, "x2": koewire.MethodPairingPinConfirm}
			seen := 0
			for _, raw := range tc.rec.frames {
				fr, err := koewire.Decode(raw)
				if err != nil {
					t.Fatalf("recorded frame does not decode: %v", err)
				}
				var kind string
				var keys []string
				switch m := fr.Msg.(type) {
				case *koewire.RPC:
					kind, keys = "rpc "+m.Method, keysOf(m.Params)
				case *koewire.RPCResult:
					kind, keys = "result "+methods[m.ID], keysOf(m.Result)
				default:
					t.Errorf("unexpected %s frame during the exchange", fr.Type)
					continue
				}
				if !slices.Equal(keys, want[kind]) {
					t.Errorf("%s carries %v, want %v", kind, keys, want[kind])
				}
				seen++
			}
			if n := 2 + 2*btoi(tc.rec.result != nil); seen != n {
				t.Errorf("%d exchange frames recorded, want %d", seen, n)
			}
		})
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// TestPairingClaimWithPINIsInvalid: pairing.claim with the right PIN in
// clear and no token is invalid_params; it neither pairs nor counts, so
// five exchanges still fit in the window afterwards.
func TestPairingClaimWithPINIsInvalid(t *testing.T) {
	f := newPairingFixture(t, func(pc *pairing.Config) { pc.MaxFailuresPerIP = 100 })
	win := f.openWindow(t)
	c, _ := f.pinConn(t, "old-app")
	params, _ := koewire.ToMap(&koewire.PairingClaimParams{DeviceName: "iPhone",
		Client: koewire.ClientInfo{Kind: koewire.ClientKindIos, DeviceName: "iPhone", AppVersion: "1.0"}})
	delete(params, "token")
	params["pin"] = win.Pin
	for i := 0; i < 6; i++ {
		id := "claim" + strconv.Itoa(i)
		c.SendKoeWire(&koewire.RPC{ID: id, Method: koewire.MethodPairingClaim, Params: params})
		res, _ := testclient.ExpectKoeWire(t, c, func(r *koewire.RPCResult) bool { return r.ID == id })
		if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams {
			t.Fatalf("pairing.claim with a PIN: %+v, want invalid_params", res)
		}
	}
	if len(f.devices.List()) != 0 || f.pairedCount() != 0 {
		t.Fatal("pairing.claim with a PIN paired")
	}
	// Four wrong exchanges and the right one: all five fit.
	for i := 0; i < 4; i++ {
		cert := newCert(t, "guess")
		out, e := claim(t, f.tlsOptions(&cert), claimRequest{PIN: wrongPIN(win.Pin), DeviceName: "x"})
		wantClaimError(t, out, e, koewire.RPCErrorCodeInvalidCredentials)
	}
	cert := newCert(t, "iphone")
	if _, e := claim(t, f.tlsOptions(&cert), claimRequest{PIN: win.Pin, DeviceName: "iPhone"}); e != nil {
		t.Fatalf("the fifth exchange after six pairing.claim with a PIN: %+v (they counted)", e)
	}
}

// TestPINExchangeIsPerConnection (edge case): pairing.pin_confirm on
// another connection does not see the first one's exchange, and leaves it
// pending: the first connection still pairs with its confirmation.
func TestPINExchangeIsPerConnection(t *testing.T) {
	f := newPairingFixture(t, nil)
	win := f.openWindow(t)
	c1, der1 := f.pinConn(t, "iphone")
	c2, _ := f.pinConn(t, "other")

	a, err := cpace.NewInitiator(win.Pin, f.id.CertificateDER(), der1, nil)
	if err != nil {
		t.Fatal(err)
	}
	ex, err := koewire.RPCPairingPinExchange.ParseResult(c1.Call(koewire.MethodPairingPinExchange, pinExchangeParams(a, "iPhone")))
	if err != nil {
		t.Fatal(err)
	}
	ta, err := a.Confirm(ex.Share)
	if err != nil {
		t.Fatal(err)
	}
	res := c2.Call(koewire.MethodPairingPinConfirm, &koewire.PairingPinConfirmParams{Confirmation: ta})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("pin_confirm on another connection: %+v, want invalid_params", res)
	}
	ok, err := koewire.RPCPairingPinConfirm.ParseResult(c1.Call(koewire.MethodPairingPinConfirm, &koewire.PairingPinConfirmParams{Confirmation: ta}))
	if err != nil {
		t.Fatalf("the first connection's exchange after the other's confirm: %v", err)
	}
	if err := a.Verify(ok.Confirmation); err != nil {
		t.Fatal(err)
	}
	if dev, found := f.devices.Get(ok.DeviceID); !found || !bytes.Equal(dev.CertificateDER, der1) {
		t.Fatalf("stored %+v found=%v", dev, found)
	}
}

// TestPINExchangeFromTrustedDevice (edge case): a device the engine already
// trusts runs the exchange on its authenticated connection as it ran
// pairing.claim: it pairs again with its certificate.
func TestPINExchangeFromTrustedDevice(t *testing.T) {
	f := newPairingFixture(t, nil)
	cert, _ := f.pairDevice(t, "iPhone")
	c := f.expectAuthenticated(t, &cert, "iPhone")
	win := f.openWindow(t)
	ok, e := c.ClaimPIN(win.Pin, koewire.ClientInfo{Kind: koewire.ClientKindIos, DeviceName: "iPhone 2", AppVersion: "1.0"})
	if e != nil {
		t.Fatalf("PIN exchange from a trusted device: %+v", e)
	}
	if dev, found := f.devices.Get(ok.DeviceID); !found || !bytes.Equal(dev.CertificateDER, cert.Certificate[0]) {
		t.Fatalf("stored %+v found=%v", dev, found)
	}
	if _, open := f.pairing.Current(); open {
		t.Error("window still open after pairing")
	}
}
