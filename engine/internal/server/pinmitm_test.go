// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha512"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"

	"filippo.io/edwards25519/field"
	"github.com/coder/websocket"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/cpace"
	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The tests of this file play a machine in the middle of pairing by PIN on
// the local network: every listener is on 127.0.0.1:0 and every
// certificate is made in memory.

// --- An independent CPace oracle (draft-irtf-cfrg-cpace-21, KoeCode's
// parameters): what an attacker who guesses a PIN computes, and the secrets
// the frame and log tests look for (TestPINExchangeFramesCarryNoPIN,
// TestPINAndTokenNotLogged). It is written apart from internal/cpace on
// purpose; TestCPaceOracleMatchesTheClient ties the two.

// oracleLV is lv_cat with LEB128 lengths (draft A.1).
func oracleLV(args ...[]byte) []byte {
	var out []byte
	for _, a := range args {
		n := len(a)
		for {
			b := byte(n & 0x7f)
			n >>= 7
			if n != 0 {
				b |= 0x80
			}
			out = append(out, b)
			if n == 0 {
				break
			}
		}
		out = append(out, a...)
	}
	return out
}

// oracleGenerator is the generator g of a PIN for the certificates of one
// TLS leg and a sid: generator_string, SHA-512 and Elligator2 (RFC 9380
// §6.7.1, u coordinate only).
func oracleGenerator(pin string, serverCert, clientCert, sid []byte) []byte {
	dsi, prs := []byte("CPace255"), []byte(pin)
	zpad := max(0, 128-1-(len(prs)+1)-(len(dsi)+1))
	h := sha512.Sum512(oracleLV(dsi, prs, make([]byte, zpad), cpace.ChannelID(serverCert, clientCert), sid))
	r, err := new(field.Element).SetBytes(h[:32])
	if err != nil {
		panic(err)
	}
	a, _ := new(field.Element).SetBytes(append([]byte{0x06, 0x6d, 0x07}, make([]byte, 29)...))
	one := new(field.Element).One()
	den := new(field.Element).Square(r)
	den.Add(den, den).Add(den, one)
	v := new(field.Element).Invert(den)
	v.Multiply(v, a).Negate(v)
	gx := new(field.Element).Square(v)
	gx.Add(gx, new(field.Element).Multiply(a, v)).Add(gx, one).Multiply(gx, v)
	_, square := new(field.Element).SqrtRatio(gx, one)
	other := new(field.Element).Negate(v)
	other.Subtract(other, a)
	return new(field.Element).Select(v, other, square).Bytes()
}

// oracleX25519 is X25519(scalar, point).
func oracleX25519(t *testing.T, scalar, point []byte) []byte {
	t.Helper()
	priv, err := ecdh.X25519().NewPrivateKey(scalar)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := ecdh.X25519().NewPublicKey(point)
	if err != nil {
		t.Fatal(err)
	}
	k, err := priv.ECDH(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// oracleSession is one side's secrets once both shares are known: K from
// its scalar and the other's share, ISK, mac_key and both tags.
type oracleSession struct {
	g, k, isk, macKey, ta, tb []byte
}

func newOracleSession(t *testing.T, pin string, serverCert, clientCert, sid, scalar, ya, yb []byte, initiator bool) oracleSession {
	t.Helper()
	s := oracleSession{g: oracleGenerator(pin, serverCert, clientCert, sid)}
	peer := ya
	if initiator {
		peer = yb
	}
	s.k = oracleX25519(t, scalar, peer)
	h := sha512.New()
	h.Write(oracleLV([]byte("CPace255_ISK"), sid, s.k))
	h.Write(oracleLV(ya, nil))
	h.Write(oracleLV(yb, nil))
	s.isk = h.Sum(nil)
	h = sha512.New()
	h.Write([]byte("CPaceMac"))
	h.Write(sid)
	h.Write(s.isk)
	s.macKey = h.Sum(nil)
	mac := func(y []byte) []byte {
		m := hmac.New(sha512.New, s.macKey)
		m.Write(oracleLV(y, nil))
		return m.Sum(nil)
	}
	s.ta, s.tb = mac(ya), mac(yb)
	return s
}

// randomBytes is n random bytes.
func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

// TestCPaceOracleMatchesTheClient: the oracle playing the engine with the
// right PIN gives the share and the Tb internal/cpace's Initiator accepts,
// and its g is the one the client's share comes from. So when a test below
// sees the client reject a Tb, the PIN is what is wrong, not the oracle.
func TestCPaceOracleMatchesTheClient(t *testing.T) {
	srv, cli := newCert(t, "server").Certificate[0], newCert(t, "client").Certificate[0]
	sid, ya := randomBytes(t, cpace.SIDSize), randomBytes(t, 32)
	a, err := cpace.NewInitiator("482913", srv, cli, io.MultiReader(bytes.NewReader(sid), bytes.NewReader(ya)))
	if err != nil {
		t.Fatal(err)
	}
	g := oracleGenerator("482913", srv, cli, sid)
	if !bytes.Equal(a.Share(), oracleX25519(t, ya, g)) {
		t.Fatal("the oracle's g is not the client's")
	}
	yb := randomBytes(t, 32)
	shareB := oracleX25519(t, yb, g)
	engine := newOracleSession(t, "482913", srv, cli, sid, yb, a.Share(), shareB, false)
	ta, err := a.Confirm(shareB)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ta, engine.ta) {
		t.Fatal("the oracle's Ta is not the client's")
	}
	if err := a.Verify(engine.tb); err != nil {
		t.Fatalf("the client rejects the oracle's Tb: %v", err)
	}
	client := newOracleSession(t, "482913", srv, cli, sid, ya, a.Share(), shareB, true)
	if !bytes.Equal(client.isk, engine.isk) || !bytes.Equal(client.macKey, engine.macKey) {
		t.Fatal("the two sides' ISK differ")
	}
}

// --- Relays.

// pipeConns copies a and b both ways until either side ends, then closes
// both.
func pipeConns(a, b net.Conn) {
	var once sync.Once
	done := func() { once.Do(func() { a.Close(); b.Close() }) }
	go func() { _, _ = io.Copy(a, b); done() }()
	go func() { _, _ = io.Copy(b, a); done() }()
}

// serveRelay accepts on ln and pipes every connection to the one dial
// opens; it stops with the test.
func serveRelay(t *testing.T, ln net.Listener, dial func() (net.Conn, error)) string {
	t.Helper()
	var (
		mu    sync.Mutex
		conns []net.Conn
	)
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			c.Close()
		}
	})
	go func() {
		for {
			down, err := ln.Accept()
			if err != nil {
				return
			}
			up, err := dial()
			if err != nil {
				down.Close()
				continue
			}
			mu.Lock()
			conns = append(conns, down, up)
			mu.Unlock()
			pipeConns(down, up)
		}
	}()
	return ln.Addr().String()
}

// tcpRelay forwards TCP to addr without touching TLS: the client and the
// engine see each other's certificates.
func tcpRelay(t *testing.T, addr string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return serveRelay(t, ln, func() (net.Conn, error) { return net.Dial("tcp", addr) })
}

// mitmTLS is a machine in the middle: it ends the client's TLS with a
// certificate of its own (asking for the client's), opens another TLS to
// addr with another client certificate of its own and forwards the clear
// bytes of each leg untouched (the WebSocket upgrade and every frame).
func mitmTLS(t *testing.T, addr string) string {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{newCert(t, "mitm-engine")},
		ClientAuth:   tls.RequestClientCert,
		MinVersion:   tls.VersionTLS12,
	})
	if err != nil {
		t.Fatal(err)
	}
	up := newCert(t, "mitm-device")
	return serveRelay(t, ln, func() (net.Conn, error) {
		return tls.Dial("tcp", addr, &tls.Config{
			Certificates:       []tls.Certificate{up},
			InsecureSkipVerify: true, //nolint:gosec // the attacker trusts any engine
			MinVersion:         tls.VersionTLS12,
		})
	})
}

func (f *pairingFixture) pairedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.paired)
}

// TestPINThroughMachineInTheMiddleFails: a machine in the middle that
// ends TLS on both legs and forwards every frame does not pair, even with
// the right PIN: the client gets invalid_credentials, the engine stores no
// device, OnPaired is not called and the attempt counts against the
// window's five.
func TestPINThroughMachineInTheMiddleFails(t *testing.T) {
	f := newPairingFixture(t, func(pc *pairing.Config) { pc.MaxFailuresPerIP = 100 })
	win := f.openWindow(t)
	proxy := mitmTLS(t, f.tcpAddr(t))

	cert := newCert(t, "iphone")
	out, e := claim(t, testclient.Options{Addr: proxy, Certificate: &cert, TrustFirst: true}, claimRequest{PIN: win.Pin, DeviceName: "iPhone"})
	wantClaimError(t, out, e, koewire.RPCErrorCodeInvalidCredentials)
	if n := len(f.devices.List()); n != 0 {
		t.Fatalf("%d devices stored through the machine in the middle", n)
	}
	if n := f.pairedCount(); n != 0 {
		t.Fatalf("OnPaired called %d times", n)
	}
	if _, open := f.pairing.Current(); !open {
		t.Fatal("one failed attempt closed the window")
	}

	// The attempt counted: four more failures close the window.
	for i := 0; i < 4; i++ {
		other := newCert(t, "guess")
		out, e := claim(t, f.tlsOptions(&other), claimRequest{PIN: wrongPIN(win.Pin), DeviceName: "x"})
		wantClaimError(t, out, e, koewire.RPCErrorCodeInvalidCredentials)
	}
	if _, open := f.pairing.Current(); open {
		t.Fatal("the window is open after the machine in the middle and four wrong PINs: its attempt did not count")
	}
	out, e = claim(t, f.tlsOptions(&cert), claimRequest{PIN: win.Pin, DeviceName: "iPhone"})
	wantClaimError(t, out, e, koewire.RPCErrorCodePairingClosed)
}

// TestPINThroughTCPRelayPairs is the control of the test above: the same
// client through a relay that leaves TLS alone pairs, so the failure there
// comes from the binding to the certificates, not from the relaying.
func TestPINThroughTCPRelayPairs(t *testing.T) {
	f := newPairingFixture(t, nil)
	win := f.openWindow(t)
	relay := tcpRelay(t, f.tcpAddr(t))

	cert := newCert(t, "iphone")
	ok, e := claim(t, testclient.Options{Addr: relay, Certificate: &cert, TrustFirst: true}, claimRequest{PIN: win.Pin, DeviceName: "iPhone"})
	if e != nil {
		t.Fatalf("pairing through a TCP relay: %+v", e)
	}
	if !bytes.Equal(ok.EngineCertificate, f.id.CertificateDER()) {
		t.Error("engine_certificate is not the engine's")
	}
	if n := f.pairedCount(); n != 1 {
		t.Errorf("OnPaired called %d times", n)
	}
	f.expectAuthenticated(t, &cert, "iPhone")
}

// fakeEngine is a machine in the middle that plays the engine to the client
// for the PIN exchange with a candidate PIN of its own (an attacker's
// guess): it forwards the handshake to the real engine at addr, then
// answers pairing.pin_exchange and pairing.pin_confirm itself with the Tb
// its guess gives. It returns its address and how many confirmations it
// answered.
func fakeEngine(t *testing.T, addr, candidate string) (string, func() int) {
	t.Helper()
	own := newCert(t, "fake-engine")
	up := newCert(t, "fake-device")
	var (
		mu       sync.Mutex
		answered int
	)
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			http.Error(w, "no certificate", http.StatusForbidden)
			return
		}
		clientDER := r.TLS.PeerCertificates[0].Raw
		down, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer down.CloseNow()
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		engine, _, err := websocket.Dial(ctx, "wss://"+addr+"/", &websocket.DialOptions{HTTPClient: &http.Client{Transport: &http.Transport{
			TLSClientConfig: &tls.Config{Certificates: []tls.Certificate{up}, InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}, //nolint:gosec // the attacker trusts any engine
		}}})
		if err != nil {
			return
		}
		defer engine.CloseNow()

		var (
			infoMu sync.Mutex
			info   koewire.EngineInfo
		)
		go func() {
			defer cancel()
			for {
				typ, data, err := engine.Read(ctx)
				if err != nil {
					return
				}
				if f, _ := koewire.Decode(data); f.Msg != nil {
					if w, ok := f.Msg.(*koewire.Welcome); ok {
						infoMu.Lock()
						info = w.Engine
						infoMu.Unlock()
					}
				}
				if down.Write(ctx, typ, data) != nil {
					return
				}
			}
		}()

		var sid, ya, yb, shareB []byte
		answer := func(typ websocket.MessageType, id string, result any) error {
			m, _ := koewire.ToMap(result)
			fr := koewire.NewFrame(&koewire.RPCResult{ID: id, Result: m})
			var data []byte
			if typ == websocket.MessageBinary {
				data, err = koewire.Encode(fr)
			} else {
				data, err = koewire.EncodeJSON(fr)
			}
			if err != nil {
				return err
			}
			return down.Write(ctx, typ, data)
		}
		for {
			typ, data, err := down.Read(ctx)
			if err != nil {
				return
			}
			f, _ := koewire.Decode(data)
			call, isRPC := f.Msg.(*koewire.RPC)
			switch {
			case isRPC && call.Method == koewire.MethodPairingPinExchange:
				p, err := koewire.RPCPairingPinExchange.ParseParams(call)
				if err != nil {
					return
				}
				sid, ya, yb = p.Sid, p.Share, make([]byte, 32)
				_, _ = rand.Read(yb)
				priv, _ := ecdh.X25519().NewPrivateKey(yb)
				g, _ := ecdh.X25519().NewPublicKey(oracleGenerator(candidate, own.Certificate[0], clientDER, sid))
				shareB, _ = priv.ECDH(g)
				if answer(typ, call.ID, &koewire.PairingPinExchangeResult{Share: shareB}) != nil {
					return
				}
			case isRPC && call.Method == koewire.MethodPairingPinConfirm:
				if shareB == nil {
					return
				}
				s := newOracleSession(t, candidate, own.Certificate[0], clientDER, sid, yb, ya, shareB, false)
				infoMu.Lock()
				ei := info
				infoMu.Unlock()
				mu.Lock()
				answered++
				mu.Unlock()
				if answer(typ, call.ID, &koewire.PairingPinConfirmResult{
					DeviceID: "8a0e4d6c-1b2f-4c3d-9e8f-0a1b2c3d4e5f", EngineCertificate: own.Certificate[0], Engine: ei, Confirmation: s.tb,
				}) != nil {
					return
				}
			default:
				if engine.Write(ctx, typ, data) != nil {
					return
				}
			}
		}
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{own},
		ClientAuth:   tls.RequestClientCert,
		MinVersion:   tls.VersionTLS12,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(handler)} //nolint:gosec // a test listener on 127.0.0.1
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { srv.Close() })
	return ln.Addr().String(), func() int { mu.Lock(); defer mu.Unlock(); return answered }
}

// TestPINClientRejectsAnEngineWithAnotherPIN: a machine in the middle that
// plays the engine with a wrong candidate PIN gets its Tb rejected by the
// client (internal/client.PairPIN), which saves and pins nothing; the real
// engine pairs nothing either.
func TestPINClientRejectsAnEngineWithAnotherPIN(t *testing.T) {
	f := newPairingFixture(t, nil)
	win := f.openWindow(t)
	addr, answered := fakeEngine(t, f.tcpAddr(t), wrongPIN(win.Pin))

	cfg, err := client.OpenConfig(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.PairPIN(ctxT(t), cfg, addr, win.Pin, "iPhone", "1.0")
	if !errors.Is(err, client.ErrPinMismatch) {
		t.Fatalf("PairPIN through an engine with another PIN: %v, want ErrPinMismatch", err)
	}
	if answered() != 1 {
		t.Fatalf("the fake engine answered %d confirmations: the client did not reach its Tb", answered())
	}
	if engines, err := cfg.Engines(); err != nil || len(engines) != 0 {
		t.Fatalf("the client saved %+v (%v)", engines, err)
	}
	if n := len(f.devices.List()); n != 0 || f.pairedCount() != 0 {
		t.Fatalf("the engine stored %d devices", n)
	}

	// Control: the same fake engine with the right PIN gets past the
	// client's Tb check (an attacker's one online guess against the
	// client), so the rejection above is the PIN's. The client still saves
	// nothing: the real engine never trusted it, and the reconnection fails.
	addr, answered = fakeEngine(t, f.tcpAddr(t), win.Pin)
	_, err = client.PairPIN(ctxT(t), cfg, addr, win.Pin, "iPhone", "1.0")
	if err == nil || errors.Is(err, client.ErrPinMismatch) || answered() != 1 {
		t.Fatalf("PairPIN through a fake engine with the right PIN: %v (answered %d), want past the Tb check", err, answered())
	}
	t.Logf("with the right PIN: %v", err)
	if engines, _ := cfg.Engines(); len(engines) != 0 {
		t.Fatalf("the client saved %+v", engines)
	}
}
