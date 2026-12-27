// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/appfixture"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// appIdentity is a P-256 identity as the Mac app keeps it: the key in ANSI
// X9.63 form (what SecKeyCopyExternalRepresentation gives) and its
// self-signed certificate.
type appIdentity struct {
	x963 []byte
	cert *x509.Certificate
}

func newAppIdentity(t *testing.T, name string) appIdentity {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := identity.SelfSigned(key, name)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	d, err := key.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return appIdentity{x963: append(pub, d...), cert: cert}
}

// identityImport calls identity.import on the engine as p, on a connection
// of its own that it closes after the answer (one left open would hold the
// registry when the test restarts the engine).
func (r *serveRun) identityImport(t *testing.T, p *rpc.Principal, params map[string]any) *koewire.RPCResult {
	t.Helper()
	c := rpctest.NewConn(t)
	defer c.Close()
	r.engine.srv.Registry().Dispatch(c, p, &koewire.RPC{ID: "identity", Method: koewire.MethodIdentityImport, Params: params})
	return c.Next(t)
}

// dialTLS connects to the engine's port with cert, checking that the engine
// presents exactly the certificate pinned (DER), and returns its welcome.
func (r *serveRun) dialTLS(t *testing.T, cert *tls.Certificate, pinned []byte) (*testclient.Client, *testclient.KoeWire) {
	t.Helper()
	raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), testclient.Options{
		Addr: r.tcpAddr(t), Certificate: cert, PinnedDER: pinned})
	if err != nil {
		t.Fatalf("TLS to the engine with the pin %x…: %v", pinned[:8], err)
	}
	t.Cleanup(func() { raw.Close() })
	return raw, testclient.ConnectKoeWire(t, raw, true)
}

// identityFiles is the content of the identity's files and the devices'
// store in the engine's config folder (a --data-dir is both).
func identityFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, name := range []string{identity.KeyFile, identity.CertFile, identity.DevicesFile} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		out[name] = string(b)
	}
	return out
}

// The Mac app hands its identity to the engine with identity.import over
// the local socket, its devices as its trusted_devices.json
// (app_trusted_devices, the one way for devices). Every new TLS connection
// then gets the app's certificate (the same DER), without restarting the
// engine; the old identity's connections are closed; a device the app
// trusted is authenticated without pairing; one the engine trusted too is
// trusted once, as the app's; and the engine's own devices stay. It
// survives a restart, in 0600 files of a 0700 folder. Bad parameters and
// any caller but the Mac app on the socket change nothing.
func TestIdentityImportServesTheAppsCertificate(t *testing.T) {
	data := t.TempDir()
	r := startServeFlags(t, data, t.TempDir(), script.Script{}, nil, []string{"--embedded", serveTCP})
	oldID := r.engine.id.EngineID()
	oldDER := bytes.Clone(r.engine.id.CertificateDER())

	// A device the engine already trusts, connected with the old identity.
	known, err := testclient.NewCertificate("iPad")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.engine.devices.Add("iPad", known.Certificate[0], "ios"); err != nil {
		t.Fatal(err)
	}
	oldConn, _ := r.dialTLS(t, &known, oldDER)
	// A device of the engine's own that the app does not have.
	mini, err := testclient.NewCertificate("Mac mini")
	if err != nil {
		t.Fatal(err)
	}
	miniDev, err := r.engine.devices.Add("Mac mini", mini.Certificate[0], "mac")
	if err != nil {
		t.Fatal(err)
	}

	app := newAppIdentity(t, "Mac de prueba")
	phone, err := testclient.NewCertificate("iPhone")
	if err != nil {
		t.Fatal(err)
	}
	const phoneID = "6F1C2A4E-9B7D-4C3E-8A21-5D0E9F8B7C6A"
	const ipadID = "0B9E3F1A-2C4D-4E5F-8A6B-7C8D9E0F1A2B"
	withDevices := func(devices ...map[string]any) map[string]any {
		return map[string]any{"private_key": app.x963, "certificate": app.cert.Raw,
			"app_trusted_devices": appfixture.TrustedDevicesOf(t, devices...)}
	}
	good := withDevices(
		appfixture.TrustedDevice(phoneID, "iPhone de prueba", phone.Certificate[0], 784000000.5),
		// The same certificate the engine already trusts.
		appfixture.TrustedDevice(ipadID, "iPad en la app", known.Certificate[0], 760000000.0),
	)
	mac := rpctest.Principal(rpc.RoleMacApp)
	// The CLI on the socket and a device by TLS (whose connection records
	// when it was last seen, before the snapshot).
	cli := r.dialKoeWire(t)
	wantCode(t, "the CLI on the socket", cli.Call(koewire.MethodIdentityImport, &koewire.IdentityImportParams{PrivateKey: app.x963, Certificate: app.cert.Raw}), koewire.RPCErrorCodeUnauthorized)
	_, ipad := r.dialTLS(t, &known, oldDER)
	wantCode(t, "a device by TLS", ipad.Call(koewire.MethodIdentityImport, &koewire.IdentityImportParams{PrivateKey: app.x963, Certificate: app.cert.Raw}), koewire.RPCErrorCodeUnauthorized)
	before := identityFiles(t, data)

	// What does not hold together is invalid_params, and nothing changes.
	other := newAppIdentity(t, "otro")
	bad := map[string]map[string]any{
		"a key that is not the certificate's":       {"private_key": other.x963, "certificate": app.cert.Raw},
		"a certificate that cannot be read":         {"private_key": app.x963, "certificate": []byte("not a certificate")},
		"a key that is not X9.63":                   {"private_key": app.x963[:65], "certificate": app.cert.Raw},
		"a device without a certificate":            withDevices(appfixture.TrustedDevice(phoneID, "iPhone", []byte{}, 784000000.5)),
		"a device whose certificate cannot be read": withDevices(appfixture.TrustedDevice(phoneID, "iPhone", []byte{0x30, 0x03, 0x01}, 784000000.5)),
	}
	for what, params := range bad {
		wantCode(t, what, r.identityImport(t, mac, params), koewire.RPCErrorCodeInvalidParams)
	}
	// The Mac app by TCP, a session, a device.
	wantCode(t, "the Mac app by TCP", r.identityImport(t, rpctest.TCP(rpctest.Principal(rpc.RoleMacApp)), good), koewire.RPCErrorCodeUnauthorized)
	wantCode(t, "a session", r.identityImport(t, rpctest.Principal(rpc.RoleSession), good), koewire.RPCErrorCodeUnauthorized)
	wantCode(t, "a device (dispatch)", r.identityImport(t, rpctest.Principal(rpc.RoleDevice), good), koewire.RPCErrorCodeUnauthorized)
	if after := identityFiles(t, data); !maps.Equal(after, before) || r.engine.id.EngineID() != oldID {
		t.Fatal("a refused identity.import changed the engine's identity or devices")
	}
	if _, ok := r.engine.devices.Lookup(phone.Certificate[0]); ok {
		t.Fatal("a refused identity.import trusted a device")
	}

	// The import.
	res := rpctest.Decode[koewire.IdentityImportResult](t, r.identityImport(t, mac, good))
	wantID := identity.EngineIDFor(app.cert)
	if res.EngineID != wantID || res.DevicesAdded != 1 || res.Devices != 3 {
		t.Errorf("result = %+v, want engine_id %s, 1 added, 3 in all", res, wantID)
	}
	if wantID == oldID {
		t.Fatal("the app's identity is the engine's own")
	}
	// The connection of the old identity is closed.
	if code, err := oldConn.WaitClosed(testutil.Context(t, 10*time.Second)); err != nil || code != websocket.StatusGoingAway {
		t.Errorf("old identity's connection: close %v, %v; want going away", code, err)
	}
	// A new connection gets the app's certificate and the app's device is a
	// device, without pairing; the one the engine trusted too is the app's
	// entry, kept once; the engine's own stays.
	checkImported := func(r *serveRun, when string) {
		t.Helper()
		_, c := r.dialTLS(t, &phone, app.cert.Raw)
		w := c.Welcome
		if !w.Authenticated || w.DeviceID == nil || *w.DeviceID != phoneID || w.Engine.EngineID != wantID {
			t.Errorf("%s: welcome of the app's device = %s", when, mustJSON(t, w))
		}
		info := rpctest.Decode[koewire.EngineInfoResult](t, c.Call(koewire.MethodEngineInfo, &koewire.EngineInfoParams{}))
		if info.Engine.EngineID != wantID {
			t.Errorf("%s: engine.info engine_id %s, want %s", when, info.Engine.EngineID, wantID)
		}
		if _, k := r.dialTLS(t, &known, app.cert.Raw); k.Welcome.DeviceID == nil || *k.Welcome.DeviceID != ipadID {
			t.Errorf("%s: the device the engine and the app trust: welcome %s", when, mustJSON(t, k.Welcome))
		}
		if _, m := r.dialTLS(t, &mini, app.cert.Raw); m.Welcome.DeviceID == nil || *m.Welcome.DeviceID != miniDev.ID {
			t.Errorf("%s: the engine's own device: welcome %s", when, mustJSON(t, m.Welcome))
		}
		devs := r.engine.devices.List()
		if len(devs) != 3 {
			t.Errorf("%s: %d trusted devices, want 3: %+v", when, len(devs), devs)
		}
		for _, d := range devs {
			if bytes.Equal(d.CertificateDER, known.Certificate[0]) && (d.ID != ipadID || d.Name != "iPad en la app") {
				t.Errorf("%s: the device the engine and the app trust is %+v, want the app's entry", when, d)
			}
			if bytes.Equal(d.CertificateDER, mini.Certificate[0]) && (d.ID != miniDev.ID || d.Name != "Mac mini") {
				t.Errorf("%s: the engine's own device became %+v", when, d)
			}
		}
		// Private files in a private folder.
		for _, p := range []string{filepath.Join(data, identity.KeyFile), filepath.Join(data, identity.CertFile), filepath.Join(data, identity.DevicesFile), data} {
			if err := private.Err(p); err != nil {
				t.Errorf("%s: %v", when, err)
			}
		}
	}
	checkImported(r, "after the import")
	// Importing it again adds nothing and closes nothing.
	_, still := r.dialTLS(t, &phone, app.cert.Raw)
	if again := rpctest.Decode[koewire.IdentityImportResult](t, r.identityImport(t, mac, good)); again.DevicesAdded != 0 || again.Devices != 3 || again.EngineID != wantID {
		t.Errorf("second import = %+v", again)
	}
	if res := still.Call(koewire.MethodEnginePing, &koewire.EnginePingParams{}); res.Error != nil {
		t.Errorf("a connection of the same identity after the second import: %+v", res.Error)
	}

	// After a restart, the same.
	r.stopServe(t)
	r = startServeFlags(t, data, t.TempDir(), script.Script{}, nil, []string{"--embedded", serveTCP})
	if got := r.engine.id.EngineID(); got != wantID {
		t.Fatalf("after a restart engine_id %s, want %s", got, wantID)
	}
	checkImported(r, "after a restart")
}
