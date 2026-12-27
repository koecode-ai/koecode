// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// What the server exposes for the device rpcs: the connected clients with
// their device capabilities, and who sent each session's last prompt
// (session.send).

import (
	"context"
	"crypto/tls"
	"os"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/devices"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// helloKoeWireDevice connects raw as a KoeWire client that serves the device rpcs of
// caps, and returns it after its welcome.
func helloKoeWireDevice(t *testing.T, raw *testclient.Client, caps ...koewire.DeviceCapability) *testclient.KoeWire {
	t.Helper()
	c := testclient.NewKoeWire(t, raw, true)
	if _, _, err := c.Frame(ctxT(t)); err != nil { // auth_status
		t.Fatal(err)
	}
	c.SendKoeWire(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion, MinProtocolVersion: koewire.MinProtocolVersion,
		Client:             koewire.ClientInfo{Kind: koewire.ClientKindAndroid, DeviceName: "Pixel", AppVersion: "1.0"},
		Capabilities:       []koewire.Capability{koewire.CapabilityDeviceRPC},
		DeviceCapabilities: caps})
	c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	return c
}

// helloKoeWirePhone connects an iPhone speaking KoeWire with device_rpc and caps
// (and the welcome it got).
func helloKoeWirePhone(t *testing.T, raw *testclient.Client, caps ...koewire.DeviceCapability) *testclient.KoeWire {
	t.Helper()
	c := testclient.NewKoeWire(t, raw, true)
	if _, _, err := c.Frame(ctxT(t)); err != nil { // auth_status
		t.Fatal(err)
	}
	c.SendKoeWire(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion, MinProtocolVersion: koewire.MinProtocolVersion,
		Client:             koewire.ClientInfo{Kind: koewire.ClientKindIos, DeviceName: "iPhone", AppVersion: "1.0"},
		Capabilities:       []koewire.Capability{koewire.CapabilityDeviceRPC},
		DeviceCapabilities: caps})
	c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	return c
}

// pairedCert is a certificate the engine trusts as a device; it returns
// the device's id.
func pairedCert(t *testing.T, f *fixture, name string) (tls.Certificate, string) {
	t.Helper()
	cert, err := testclient.NewCertificate(name)
	if err != nil {
		t.Fatal(err)
	}
	dev, err := f.devices.Add(name, cert.Certificate[0], "ios")
	if err != nil {
		t.Fatal(err)
	}
	return cert, dev.ID
}

// eventually waits until ok holds.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func clientByID(cs []devices.Client, clientID string) (devices.Client, bool) {
	i := slices.IndexFunc(cs, func(c devices.Client) bool { return c.ClientID == clientID })
	if i < 0 {
		return devices.Client{}, false
	}
	return cs[i], true
}

// The connected clients: each with what its hello announced, oldest first,
// each with its connection for reg.Call. The last prompt's client is its
// device (session.send by a device) or the local client's connection
// (session.send by a local client).
func TestDeviceClientsAndLastPrompt(t *testing.T) {
	turn := []script.Step{script.Say("ok"), script.Stop()}
	f := newDispatchFixture(t, script.Script{Turns: [][]script.Step{turn, turn, turn, turn}})
	local := helloKoeWireDevice(t, f.dialLocal(t), koewire.DeviceCapabilityEditor)
	id := f.createSessionKoeWire(t, local, koewireCreateProject(t, local, f.cwd))

	phoneCaps := []koewire.DeviceCapability{koewire.DeviceCapabilityWebview, koewire.DeviceCapabilityScreenshot, koewire.DeviceCapabilityConsoleLogs,
		koewire.DeviceCapabilityClipboard, koewire.DeviceCapabilitySelectSession}
	phoneCert, phoneID := pairedCert(t, f.fixture, "iPhone")
	phone := helloKoeWirePhone(t, f.dialTLS(t, &phoneCert), phoneCaps...)
	pixelCert, pixelID := pairedCert(t, f.fixture, "Pixel")
	pixel := helloKoeWireDevice(t, f.dialTLS(t, &pixelCert), koewire.DeviceCapabilityClipboard, koewire.DeviceCapabilityWebview)

	var cs []devices.Client
	eventually(t, "three clients", func() bool { cs = f.srv.DeviceClients(); return len(cs) == 3 })
	for i := 1; i < len(cs); i++ {
		if !cs[i-1].ConnectedAt.Before(cs[i].ConnectedAt) {
			t.Fatalf("clients not oldest first: %v then %v", cs[i-1].ConnectedAt, cs[i].ConnectedAt)
		}
	}
	for _, c := range cs {
		if c.Conn == nil {
			t.Errorf("client %s without connection", c.ClientID)
		}
	}
	ph, ok := clientByID(cs, phone.Welcome.ClientID)
	if !ok || ph.Identity != phoneID || ph.DeviceID != phoneID || ph.Role != koewire.RoleDevice || ph.Kind != koewire.ClientKindIos || !slices.Equal(ph.Caps, phoneCaps) {
		t.Errorf("iPhone %+v, want role device with %v", ph, phoneCaps)
	}
	px, ok := clientByID(cs, pixel.Welcome.ClientID)
	if !ok || px.Identity != pixelID || px.DeviceID != pixelID || px.Role != koewire.RoleDevice || px.Kind != koewire.ClientKindAndroid ||
		!slices.Equal(px.Caps, []koewire.DeviceCapability{koewire.DeviceCapabilityClipboard, koewire.DeviceCapabilityWebview}) {
		t.Errorf("KoeWire device %+v", px)
	}
	lc, ok := clientByID(cs, local.Welcome.ClientID)
	if !ok || lc.Identity != local.Welcome.ClientID || lc.DeviceID != "" || lc.Role == koewire.RoleDevice ||
		!slices.Equal(lc.Caps, []koewire.DeviceCapability{koewire.DeviceCapabilityEditor}) {
		t.Errorf("local KoeWire client %+v", lc)
	}

	if _, ok := f.srv.LastPrompt(id); ok {
		t.Fatal("a last prompt before any")
	}
	// session.send by the iPhone marks it (by its device).
	if res := phone.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M1", Text: "hola"}); res.Error != nil {
		t.Fatalf("session.send: %+v", res.Error)
	}
	if v, _ := f.srv.LastPrompt(id); v.Identity != phoneID {
		t.Fatalf("last prompt %q, want the iPhone %q", v, phoneID)
	}

	svc := devices.New(f.srv, f.srv.Registry())
	if tg, err := svc.Resolve(id, koewire.MethodWebviewScreenshot, devices.Where{}); err != nil || tg.Identity != phoneID || !tg.LastPrompt {
		t.Errorf("screenshot would go to %+v (%v), want the iPhone", tg, err)
	}
	// The iPhone has no editor: this computer's client gets it.
	if tg, err := svc.Resolve(id, koewire.MethodEditorState, devices.Where{}); err != nil || tg.ClientID != local.Welcome.ClientID || !tg.Computer() || tg.LastPrompt {
		t.Errorf("editor.state would go to %+v (%v), want the local client", tg, err)
	}

	// session.send by a KoeWire device marks it.
	if res := pixel.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M2", Text: "otra"}); res.Error != nil {
		t.Fatalf("session.send: %+v", res.Error)
	}
	if v, _ := f.srv.LastPrompt(id); v.Identity != pixelID {
		t.Errorf("last prompt %q, want the Pixel %q", v, pixelID)
	}
	if tg, err := svc.Resolve(id, koewire.MethodClipboardCopy, devices.Where{}); err != nil || tg.Identity != pixelID || !tg.LastPrompt {
		t.Errorf("clipboard.copy would go to %+v (%v), want the Pixel", tg, err)
	}

	// session.send by a local client marks its connection; it lacks the
	// clipboard, and no device gets it for having connected later.
	if res := local.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M3", Text: "y otra"}); res.Error != nil {
		t.Fatalf("session.send: %+v", res.Error)
	}
	if v, _ := f.srv.LastPrompt(id); v.Identity != local.Welcome.ClientID {
		t.Errorf("last prompt %q, want the local client %q", v, local.Welcome.ClientID)
	}
	if tg, err := svc.Resolve(id, koewire.MethodClipboardCopy, devices.Where{}); err == nil {
		t.Errorf("clipboard.copy would go to %+v, want none", tg)
	}
	// Named, a device takes it.
	if tg, err := svc.Resolve(id, koewire.MethodClipboardCopy, devices.Where{Name: pixelID}); err != nil || tg.Identity != pixelID {
		t.Errorf("clipboard.copy on the Pixel would go to %+v (%v)", tg, err)
	}

	// A closed connection is no longer listed.
	pixel.Close()
	eventually(t, "the Pixel gone", func() bool { _, ok := clientByID(f.srv.DeviceClients(), pixel.Welcome.ClientID); return !ok })
	if tg, err := svc.Resolve(id, koewire.MethodClipboardCopy, devices.Where{Name: pixelID}); err == nil {
		t.Errorf("clipboard.copy on the gone Pixel would go to %+v", tg)
	}

	// A deleted session is forgotten, whoever deletes it (here the
	// manager, as Koe's tools do).
	if err := f.m.Delete(context.Background(), id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	eventually(t, "the last prompt forgotten", func() bool { _, ok := f.srv.LastPrompt(id); return !ok })
}

// A connection of role session is never a client of the device rpcs,
// whatever its hello says.
func TestDeviceClientsSkipSessionRole(t *testing.T) {
	f := newFixture(t, func(c *server.Config) {
		c.SessionOf = func(pid int) (string, bool) { return "s-1", pid == os.Getpid() }
	})
	helloKoeWireDevice(t, f.dialLocal(t), koewire.DeviceCapabilityClipboard)
	if n := len(f.srv.Conns()); n != 1 {
		t.Fatalf("%d connections, want the session's", n)
	}
	if cs := f.srv.DeviceClients(); len(cs) != 0 {
		t.Fatalf("device clients %+v, want none", cs)
	}
	svc := devices.New(f.srv, f.srv.Registry())
	if tg, err := svc.Resolve("s-1", koewire.MethodClipboardCopy, devices.Where{}); err == nil {
		t.Fatalf("a session connection was picked: %+v", tg)
	}
}

// A KoeWire client that lists device_capabilities without announcing device_rpc
// gets no device rpc: the engine sends rpc frames only with that addition
// (Capability).
func TestDeviceCapabilitiesNeedDeviceRPC(t *testing.T) {
	f := newFixture(t, nil)
	c := testclient.NewKoeWire(t, f.dialLocal(t), true)
	if _, _, err := c.Frame(ctxT(t)); err != nil { // auth_status
		t.Fatal(err)
	}
	c.SendKoeWire(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion, MinProtocolVersion: koewire.MinProtocolVersion,
		Client:             koewire.ClientInfo{Kind: koewire.ClientKindAndroid, DeviceName: "Pixel", AppVersion: "1.0"},
		DeviceCapabilities: []koewire.DeviceCapability{koewire.DeviceCapabilityClipboard}})
	c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	if !slices.Contains(c.Welcome.Capabilities, koewire.CapabilityDeviceRPC) {
		t.Errorf("welcome capabilities %v: the engine does not announce device_rpc", c.Welcome.Capabilities)
	}
	var got devices.Client
	for i := 0; i < 100; i++ {
		for _, dc := range f.srv.DeviceClients() {
			if dc.ClientID == c.Welcome.ClientID {
				got = dc
			}
		}
		if got.ClientID != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got.ClientID == "" {
		t.Fatal("the client is not listed")
	}
	if len(got.Caps) != 0 {
		t.Errorf("device caps %v without device_rpc, want none", got.Caps)
	}
}
