// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vmihailenco/msgpack/v5"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The opening of a connection is KoeWire's alone (../protocol/schema/koewire/README.md
// §Connection): auth_status with versions 5/5 and only the fields of
// ../protocol/schema/koewire/messages/auth_status.json, then the client's hello.

// authStatusKeys are the properties of auth_status in the KoeWire schema.
func authStatusKeys(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "protocol", "schema", "koewire", "messages", "auth_status.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(b, &schema); err != nil {
		t.Fatal(err)
	}
	keys := []string{"type"}
	for k := range schema.Properties {
		keys = append(keys, k)
	}
	return keys
}

// rawKeys are the keys of a frame as it came, in MessagePack or JSON.
func rawKeys(t *testing.T, r testclient.Received) []string {
	t.Helper()
	var m map[string]any
	var err error
	if r.Binary {
		err = msgpack.Unmarshal(r.Data, &m)
	} else {
		err = json.Unmarshal(r.Data, &m)
	}
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// Every auth_status, of a local client, a device and a stranger, is KoeWire's:
// versions 5 and 5, and no field the schema does not have.
func TestAuthStatusIsKoeWire(t *testing.T) {
	f := newPairingFixture(t, nil)
	allowed := authStatusKeys(t)
	check := func(name string, c *testclient.Client, authenticated bool) {
		t.Helper()
		st, r := authStatus(t, c)
		if st.Authenticated != authenticated {
			t.Errorf("%s: authenticated %v", name, st.Authenticated)
		}
		if st.ProtocolVersion != 5 || st.MinProtocolVersion != 5 || st.Engine == nil || st.AppVersion == "" {
			t.Errorf("%s: auth_status %+v, want protocol 5 (min 5) with the engine", name, st)
		}
		for _, k := range rawKeys(t, r) {
			if !slices.Contains(allowed, k) {
				t.Errorf("%s: auth_status has %q, not in the KoeWire schema", name, k)
			}
		}
	}
	check("local", f.dialLocal(t), true)
	check("stranger", f.dialTLS(t, ptr(newCert(t, "stranger"))), false)

	win := f.openWindow(t)
	cert := newCert(t, "iphone")
	if _, e := claim(t, f.tlsOptions(&cert), claimRequest{PIN: win.Pin, DeviceName: "iPhone"}); e != nil {
		t.Fatal(e)
	}
	check("device", f.dialTLS(t, &cert), true)
}

// A first frame that is not a KoeWire hello (a protocol 2 frame, an older hello)
// gets close {protocol_incompatible} with an English message and the
// connection is closed (after the grace, since these clients do not hang
// up); nothing is paired, and the other clients go on.
func TestFirstFrameMustBeAKoeWireHello(t *testing.T) {
	f, _ := openingFixture(t, 500*time.Millisecond)
	other := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	win := f.openWindow(t)

	frames := []struct {
		name   string
		frame  map[string]any
		binary bool
		tls    bool
	}{
		{"get_sessions", map[string]any{"type": "get_sessions"}, true, false},
		{"protocol 2 hello", map[string]any{"type": "hello", "protocol_version": 2, "min_protocol_version": 2, "platform": "iOS", "app_version": "1.0"}, true, false},
		{"KoeWire hello of protocol 4", map[string]any{"type": "hello", "protocol_version": 4, "min_protocol_version": 4,
			"client": map[string]any{"kind": "ios", "device_name": "x", "app_version": "1"}}, false, false},
		{"pairing_verify", map[string]any{"type": "pairing_verify", "pin": win.Pin, "device_name": "iPhone"}, false, true},
		{"pairing_status", map[string]any{"type": "pairing_status"}, false, true},
	}
	for _, fr := range frames {
		t.Run(fr.name, func(t *testing.T) {
			var raw *testclient.Client
			if fr.tls {
				raw = f.dialTLS(t, ptr(newCert(t, "old-iphone")))
			} else {
				raw = f.dialLocal(t)
			}
			authStatus(t, raw)
			var data []byte
			var err error
			if fr.binary {
				data, err = msgpack.Marshal(fr.frame)
			} else {
				data, err = json.Marshal(fr.frame)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := raw.SendRaw(ctxT(t), data, fr.binary); err != nil {
				t.Fatal(err)
			}
			c := testclient.NewKoeWire(t, raw, fr.binary)
			cl, _ := testclient.ExpectKoeWire[koewire.Close](t, c, nil)
			if cl.Code != koewire.CloseCodeProtocolIncompatible || cl.Message == "" || !isASCII(cl.Message) {
				t.Errorf("close %+v, want protocol_incompatible with an English message", cl)
			}
			if _, err := raw.WaitClosed(ctxT(t)); err != nil {
				t.Errorf("not closed: %v", err)
			}
		})
	}
	if ds := f.devices.List(); len(ds) != 0 {
		t.Errorf("devices %+v paired by protocol 2 frames", ds)
	}
	if _, open := f.pairing.Current(); !open {
		t.Error("the pairing window closed: a protocol 2 pairing_verify reached it")
	}
	if res := other.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Errorf("the other client after the rejected ones: %+v", res.Error)
	}
	if n := len(f.srv.Conns()); n != 1 {
		t.Errorf("%d authenticated connections, want the other client only", n)
	}
}

// Pairing goes only through pairing.open, pairing.claim and pairing.close:
// an unknown certificate claims the PIN of the window pairing.open opened,
// reconnects authenticated, and pairing.close ends a window.
func TestPairingOnlyByKoeWire(t *testing.T) {
	f := newPairingFixture(t, nil)
	win := f.openWindow(t)
	cert := newCert(t, "iphone")
	ok, e := claim(t, f.tlsOptions(&cert), claimRequest{PIN: win.Pin, DeviceName: "iPhone de prueba"})
	if e != nil {
		t.Fatal(e)
	}
	c := f.expectAuthenticated(t, &cert, "iPhone de prueba")
	if !c.Welcome.Authenticated || c.Welcome.DeviceID == nil || *c.Welcome.DeviceID != ok.DeviceID {
		t.Fatalf("welcome %+v, want authenticated as %s", c.Welcome, ok.DeviceID)
	}

	f.openWindow(t)
	admin := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	if res := admin.Call(koewire.MethodPairingClose, nil); res.Error != nil {
		t.Fatalf("pairing.close %+v", res.Error)
	}
	testutil.Eventually(t, "the window to close", 5*time.Second, func() bool {
		_, open := f.pairing.Current()
		return !open
	})
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}
