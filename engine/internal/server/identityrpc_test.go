// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/localnet"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/appfixture"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// fakeTCP is the engine's TCP port as serve keeps it, without opening
// anything: it waits for an identity and listens once one is imported.
type fakeTCP struct {
	mu       sync.Mutex
	status   koewire.TcpStatus
	refresh  func()
	imported int
	// lanOff is connections from the local network turned off; saveErr
	// fails the next change of the setting.
	lanOff  bool
	saveErr error
}

const fakeTCPAddr = "127.0.0.1:47651"

func newFakeTCP() *fakeTCP {
	return &fakeTCP{status: tcpStatus(koewire.TcpStateAwaitingIdentity)}
}

func tcpStatus(state koewire.TcpState) koewire.TcpStatus {
	addr := fakeTCPAddr
	return koewire.TcpStatus{State: state, Address: &addr}
}

func (f *fakeTCP) Status() koewire.TcpStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}

func (f *fakeTCP) IdentityImported() {
	defer f.refresh()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.imported++
	f.status = tcpStatus(koewire.TcpStateListening)
}

func (f *fakeTCP) read() server.DirectState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return server.DirectState{Enabled: !f.lanOff, TCP: f.status}
}

func (f *fakeTCP) apply(p localnet.Settings) (net.Listener, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return nil, f.saveErr
	}
	if p.Enabled != nil {
		f.lanOff = !*p.Enabled
		if f.lanOff {
			f.status = tcpStatus(koewire.TcpStateOff)
		} else if f.status.State == koewire.TcpStateOff {
			f.status = tcpStatus(koewire.TcpStateListening)
		}
	}
	return nil, nil
}

func (f *fakeTCP) imports() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.imported
}

// handoverFixture is a server whose hand-over is kept on disk and whose TCP
// port is a fakeTCP.
type handoverFixture struct {
	*fixture
	tcp      *fakeTCP
	handover *appimport.Handover
	mac      *rpc.Principal
}

func newHandoverFixture(t *testing.T) *handoverFixture {
	t.Helper()
	h := &handoverFixture{tcp: newFakeTCP(), mac: rpctest.Principal(rpc.RoleMacApp)}
	var cfg server.Config
	h.fixture = newFixture(t, func(c *server.Config) {
		var err error
		if h.handover, err = appimport.OpenHandover(t.TempDir(), c.Identity, c.Devices); err != nil {
			t.Fatal(err)
		}
		c.Direct = &server.DirectConfig{Read: h.tcp.read, Apply: h.tcp.apply}
		cfg = *c
	})
	h.tcp.refresh = h.srv.RefreshDirect
	appimport.RegisterIdentity(h.srv.Registry(), &appimport.Identity{
		Handover: h.handover, Identity: cfg.Identity, Devices: cfg.Devices,
		Server: h.srv, Pairing: cfg.Pairing, TCP: h.tcp,
	})
	return h
}

func (h *handoverFixture) call(t *testing.T, p *rpc.Principal, method string, params map[string]any) *koewire.RPCResult {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	return rpctest.Dispatch(t, h.srv.Registry(), p, &koewire.RPC{ID: "1", Method: method, Params: params})
}

// welcomeOf connects by TLS with cert and returns the engine's welcome.
func (h *handoverFixture) welcomeOf(t *testing.T, cert *tls.Certificate) (*testclient.Client, *testclient.KoeWire) {
	t.Helper()
	raw := h.dialTLS(t, cert)
	return raw, testclient.ConnectKoeWire(t, raw, true)
}

func (h *handoverFixture) devicesByID(t *testing.T) map[string]koewire.PairedDevice {
	t.Helper()
	res := rpctest.Decode[koewire.DeviceListResult](t, h.call(t, h.mac, koewire.MethodDeviceList, nil))
	out := map[string]koewire.PairedDevice{}
	for _, d := range res.Devices {
		out[d.DeviceID] = d
	}
	return out
}

func wantRPCCode(t *testing.T, what string, res *koewire.RPCResult, code koewire.RPCErrorCode) {
	t.Helper()
	if res.Error == nil || res.Error.Code != code {
		t.Errorf("%s: %+v (error %+v), want %s", what, res.Result, res.Error, code)
	}
}

func waitGoingAway(t *testing.T, what string, c *testclient.Client) {
	t.Helper()
	if code, err := c.WaitClosed(testutil.Context(t, 5*time.Second)); err != nil || code != websocket.StatusGoingAway {
		t.Errorf("%s: close %v, %v; want going away", what, code, err)
	}
}

// TestIdentityImportFixtureIsTheAppsFile: the app_trusted_devices
// of the schema's identity.import fixture is the app fixture's
// trusted_devices.json, byte for byte as the Mac app's CertificateService
// writes it (a JSON array of CertificateService.TrustedDevice), and reads
// as the app's devices.
func TestIdentityImportFixtureIsTheAppsFile(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "protocol", "schema", "koewire", "fixtures", "rpc@identity.import.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Params struct {
			AppTrustedDevices []byte `json:"app_trusted_devices"`
		} `json:"params"`
	}
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fx.Params.AppTrustedDevices, appfixture.File(t, "support/"+appfixture.TrustedDevicesFile)) {
		t.Fatal("the fixture's app_trusted_devices is not the app fixture's trusted_devices.json")
	}
	devs, err := appimport.ParseAppTrustedDevices(fx.Params.AppTrustedDevices)
	if err != nil || len(devs) != 2 || devs[0].ID != appfixture.DeviceA || devs[1].ID != appfixture.DeviceB {
		t.Fatalf("the fixture's devices: %+v, %v", devs, err)
	}
}

// TestIdentityImportTakesTheAppsTrustedDevices: identity.import with the
// app's trusted_devices.json as the app writes it. The result gives the
// engine_id of the app's certificate and the TCP port listening;
// device.list gives each device with the app's id, name and instant (to
// the ms); each certificate authenticates its device without pairing, with
// the app's id; a device the engine trusted with the certificate of an app
// device is kept once, as the app's; the engine's other devices stay.
func TestIdentityImportTakesTheAppsTrustedDevices(t *testing.T) {
	h := newHandoverFixture(t)
	devs := appfixture.Devices(t)
	own, err := testclient.NewCertificate("Mac mini")
	if err != nil {
		t.Fatal(err)
	}
	ownDev, err := h.devices.Add("Mac mini", own.Certificate[0], "mac")
	if err != nil {
		t.Fatal(err)
	}
	// The engine paired A itself too, under its own id.
	if _, err := h.devices.Add("iPhone (motor)", devs[0].TLS.Certificate[0], "ios"); err != nil {
		t.Fatal(err)
	}
	local := testclient.ConnectKoeWire(t, h.dialLocal(t), true)

	_, macCert := appfixture.MacIdentity(t)
	wantID := identity.EngineIDFor(macCert)
	res := rpctest.Decode[koewire.IdentityImportResult](t, h.call(t, h.mac, koewire.MethodIdentityImport, appfixture.ImportParams(t, appfixture.TrustedDevices(t))))
	if res.EngineID != wantID || res.Devices != 3 || res.DevicesAdded != 1 {
		t.Errorf("result %+v, want engine_id %s, 3 devices, 1 added (B; A's certificate was trusted)", res, wantID)
	}
	if res.Tcp.State != koewire.TcpStateListening || res.Tcp.Address == nil || *res.Tcp.Address != fakeTCPAddr {
		t.Errorf("result tcp %+v, want listening on %s", res.Tcp, fakeTCPAddr)
	}
	if h.tcp.imports() != 1 {
		t.Errorf("the TCP port was told of %d imports, want 1", h.tcp.imports())
	}
	if !h.handover.Imported() || !bytes.Equal(h.id.CertificateDER(), macCert.Raw) || h.id.EngineID() != wantID {
		t.Fatal("the engine does not hold the app's identity")
	}
	// The socket's connection stays open.
	if r := local.Call(koewire.MethodEnginePing, &koewire.EnginePingParams{}); r.Error != nil {
		t.Errorf("the local connection after the import: %+v", r.Error)
	}

	got := h.devicesByID(t)
	if len(got) != 3 {
		t.Errorf("device.list %+v, want A, B and the Mac mini", got)
	}
	for _, d := range devs {
		g, ok := got[d.ID]
		if !ok || g.Name != d.Name || g.PairedAt != d.AddedAtMs || g.LastSeenAt != nil {
			t.Errorf("device.list %s = %+v, want %q paired at %d", d.ID, g, d.Name, d.AddedAtMs)
		}
	}
	if g, ok := got[ownDev.ID]; !ok || g.Name != "Mac mini" {
		t.Errorf("the engine's own device: %+v", got)
	}
	for _, d := range h.devices.List() {
		if d.Name == "iPhone (motor)" {
			t.Errorf("the engine's entry with A's certificate is still trusted: %+v", d)
		}
	}

	for _, d := range devs {
		_, c := h.welcomeOf(t, &d.TLS)
		w := c.Welcome
		if !w.Authenticated || w.DeviceID == nil || *w.DeviceID != d.ID || w.Engine.EngineID != wantID {
			t.Errorf("welcome of %s: authenticated %v, device %v, engine %s", d.Name, w.Authenticated, w.DeviceID, w.Engine.EngineID)
		}
	}
	if _, c := h.welcomeOf(t, &own); !c.Welcome.Authenticated || *c.Welcome.DeviceID != ownDev.ID {
		t.Errorf("the engine's own device after the import: %+v", c.Welcome)
	}
	if st := rpctest.Decode[koewire.EngineTcpStatusResult](t, h.call(t, h.mac, koewire.MethodEngineTcpStatus, nil)); st.Tcp.State != koewire.TcpStateListening {
		t.Errorf("engine.tcp_status %+v, want listening", st.Tcp)
	}
}

// TestIdentityImportOfNoAppDevices: an empty
// trusted_devices.json imports the identity without app devices, and the
// TCP port opens all the same.
func TestIdentityImportOfNoAppDevices(t *testing.T) {
	h := newHandoverFixture(t)
	res := rpctest.Decode[koewire.IdentityImportResult](t, h.call(t, h.mac, koewire.MethodIdentityImport, appfixture.ImportParams(t, []byte("[]"))))
	if res.Devices != 0 || res.DevicesAdded != 0 || res.Tcp.State != koewire.TcpStateListening {
		t.Errorf("result %+v, want no devices and TCP listening", res)
	}
	if !h.handover.Imported() {
		t.Error("the identity was not imported")
	}
}

// TestIdentityImportRefusesWhatDoesNotRead: a
// trusted_devices.json that is not a JSON array, or a device without
// certificateDER, with a certificate that cannot be read, an id that is not
// a UUID or an addedAt that is missing or not a number: invalid_params
// naming the device or the field, and the identity, the devices and the TCP
// port stay as they were.
func TestIdentityImportRefusesWhatDoesNotRead(t *testing.T) {
	h := newHandoverFixture(t)
	entries := appfixture.TrustedDeviceEntries(t)
	with := func(field string, v any) []byte {
		return appfixture.TrustedDevicesOf(t, entries[1], appfixture.TrustedDeviceWith(entries[0], field, v))
	}
	cases := []struct {
		what, file, want string
	}{
		{"not a JSON array", `{"id":"` + appfixture.DeviceA + `"}`, "not a JSON array"},
		{"not JSON", "trusted devices", "not a JSON array"},
		{"no certificateDER", string(with("certificateDER", nil)), "certificateDER"},
		{"a certificate that cannot be read", string(with("certificateDER", base64.StdEncoding.EncodeToString([]byte{0x30, 0x03, 0x01}))), "certificateDER"},
		{"certificateDER not base64", string(with("certificateDER", "%%%")), "certificateDER"},
		{"an id that is not a UUID", string(with("id", "iphone-1")), "iphone-1"},
		{"no addedAt", string(with("addedAt", nil)), "addedAt"},
		{"addedAt not a number", string(with("addedAt", "ayer")), "addedAt"},
	}
	oldID := h.id.EngineID()
	oldDER := bytes.Clone(h.id.CertificateDER())
	oldDevices := h.devices.List()
	for _, c := range cases {
		res := h.call(t, h.mac, koewire.MethodIdentityImport, appfixture.ImportParams(t, []byte(c.file)))
		wantRPCCode(t, c.what, res, koewire.RPCErrorCodeInvalidParams)
		if res.Error != nil && !strings.Contains(res.Error.Message, c.want) {
			t.Errorf("%s: message %q does not name %q", c.what, res.Error.Message, c.want)
		}
		// The device is named by its id, past the first one.
		if res.Error != nil && c.want != "not a JSON array" && !strings.Contains(res.Error.Message, "device 1") {
			t.Errorf("%s: message %q does not name the device", c.what, res.Error.Message)
		}
	}
	if h.id.EngineID() != oldID || !bytes.Equal(h.id.CertificateDER(), oldDER) || h.handover.Imported() {
		t.Error("a refused identity.import changed the engine's identity")
	}
	if !slices.EqualFunc(h.devices.List(), oldDevices, sameDevice) {
		t.Errorf("a refused identity.import changed the devices: %+v", h.devices.List())
	}
	if h.tcp.imports() != 0 || h.tcp.Status().State != koewire.TcpStateAwaitingIdentity {
		t.Errorf("a refused identity.import told the TCP port (%d), which is %+v", h.tcp.imports(), h.tcp.Status())
	}
}

func sameDevice(a, b identity.Device) bool {
	return a.ID == b.ID && a.Name == b.Name && bytes.Equal(a.CertificateDER, b.CertificateDER) && a.Source == b.Source
}

// TestIdentityReimportReplacesTheAppsDevices: a new identity.import with a
// list without B and with a new C: B is no longer trusted (its connection
// is closed and it comes back as an unknown client), C is, A stays the
// same, and the engine's own devices do not change.
func TestIdentityReimportReplacesTheAppsDevices(t *testing.T) {
	h := newHandoverFixture(t)
	devs := appfixture.Devices(t)
	own, err := testclient.NewCertificate("Mac mini")
	if err != nil {
		t.Fatal(err)
	}
	ownDev, err := h.devices.Add("Mac mini", own.Certificate[0], "mac")
	if err != nil {
		t.Fatal(err)
	}
	rpctest.Decode[koewire.IdentityImportResult](t, h.call(t, h.mac, koewire.MethodIdentityImport, appfixture.ImportParams(t, appfixture.TrustedDevices(t))))
	bConn, b := h.welcomeOf(t, &devs[1].TLS)
	if !b.Welcome.Authenticated {
		t.Fatal("B is not authenticated after the first import")
	}

	c, err := testclient.NewCertificate("iPhone nuevo")
	if err != nil {
		t.Fatal(err)
	}
	const cID = "3C2B1A09-8F7E-4D6C-9B5A-4E3F2A1B0C9D"
	file := appfixture.TrustedDevicesOf(t, appfixture.TrustedDeviceEntries(t)[0], appfixture.TrustedDevice(cID, "iPhone nuevo", c.Certificate[0], 790000000.25))
	res := rpctest.Decode[koewire.IdentityImportResult](t, h.call(t, h.mac, koewire.MethodIdentityImport, appfixture.ImportParams(t, file)))
	if res.Devices != 3 || res.DevicesAdded != 1 {
		t.Errorf("second import %+v, want 3 devices, 1 added (C)", res)
	}
	waitGoingAway(t, "B's connection", bConn)

	if _, b := h.welcomeOf(t, &devs[1].TLS); b.Welcome.Authenticated || b.Welcome.DeviceID != nil {
		t.Errorf("B after the second import: %+v, want unauthenticated", b.Welcome)
	}
	if _, cc := h.welcomeOf(t, &c); !cc.Welcome.Authenticated || *cc.Welcome.DeviceID != cID {
		t.Errorf("C after the second import: %+v", cc.Welcome)
	}
	if _, a := h.welcomeOf(t, &devs[0].TLS); !a.Welcome.Authenticated || *a.Welcome.DeviceID != appfixture.DeviceA {
		t.Errorf("A after the second import: %+v", a.Welcome)
	}
	got := h.devicesByID(t)
	if _, ok := got[appfixture.DeviceB]; ok || len(got) != 3 {
		t.Errorf("device.list after the second import: %+v", got)
	}
	if g, ok := got[ownDev.ID]; !ok || g.Name != "Mac mini" {
		t.Errorf("the engine's own device after the second import: %+v", got)
	}
	if g := got[cID]; g.Name != "iPhone nuevo" || g.PairedAt != time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()+790000000250 {
		t.Errorf("C in device.list: %+v", g)
	}
}

// TestTCPStatusIsTheMacAppsOnTheSocket: engine.tcp_status answers
// unauthorized to the CLI, a device, a session and anything by TCP.
func TestTCPStatusIsTheMacAppsOnTheSocket(t *testing.T) {
	h := newHandoverFixture(t)
	rpctest.Decode[koewire.IdentityImportResult](t, h.call(t, h.mac, koewire.MethodIdentityImport, appfixture.ImportParams(t, appfixture.TrustedDevices(t))))
	for what, p := range map[string]*rpc.Principal{
		"the CLI":            rpctest.Principal(rpc.RoleCLI),
		"a device":           rpctest.Principal(rpc.RoleDevice),
		"a session":          rpctest.Principal(rpc.RoleSession),
		"the Mac app by TCP": rpctest.TCP(rpctest.Principal(rpc.RoleMacApp)),
		"the CLI by TCP":     rpctest.TCP(rpctest.Principal(rpc.RoleCLI)),
	} {
		wantRPCCode(t, what, h.call(t, p, koewire.MethodEngineTcpStatus, nil), koewire.RPCErrorCodeUnauthorized)
	}
	// Real connections: the CLI on the socket and a device by TLS.
	cli := testclient.ConnectKoeWire(t, h.dialLocal(t), true)
	wantRPCCode(t, "the CLI's connection", cli.Call(koewire.MethodEngineTcpStatus, &koewire.EngineTcpStatusParams{}), koewire.RPCErrorCodeUnauthorized)
	_, dev := h.welcomeOf(t, &appfixture.Devices(t)[0].TLS)
	wantRPCCode(t, "a device's connection", dev.Call(koewire.MethodEngineTcpStatus, &koewire.EngineTcpStatusParams{}), koewire.RPCErrorCodeUnauthorized)
}

// TestTCPStatusWithoutAPort: an engine without a TCP port
// (serve --listen none) says so, in engine.tcp_status and in
// identity.import's result.
func TestTCPStatusWithoutAPort(t *testing.T) {
	var cfg server.Config
	f := newFixture(t, func(c *server.Config) { cfg = *c })
	h, err := appimport.OpenHandover("", cfg.Identity, cfg.Devices)
	if err != nil {
		t.Fatal(err)
	}
	appimport.RegisterIdentity(f.srv.Registry(), &appimport.Identity{Handover: h, Identity: cfg.Identity, Devices: cfg.Devices, Server: f.srv})
	mac := rpctest.Principal(rpc.RoleMacApp)
	st := rpctest.Decode[koewire.EngineTcpStatusResult](t, rpctest.Dispatch(t, f.srv.Registry(), mac, &koewire.RPC{ID: "1", Method: koewire.MethodEngineTcpStatus, Params: map[string]any{}}))
	if st.Tcp.State != koewire.TcpStateNone || st.Tcp.Address != nil {
		t.Errorf("engine.tcp_status %+v, want none", st.Tcp)
	}
	res := rpctest.Decode[koewire.IdentityImportResult](t, rpctest.Dispatch(t, f.srv.Registry(), mac, &koewire.RPC{ID: "2", Method: koewire.MethodIdentityImport, Params: appfixture.ImportParams(t, appfixture.TrustedDevices(t))}))
	if res.Tcp.State != koewire.TcpStateNone || res.Devices != 2 {
		t.Errorf("identity.import %+v, want 2 devices and no TCP", res)
	}
}
